package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/gitsafe"
	"github.com/Miguelas00/Batuta/internal/router"
	"github.com/Miguelas00/Batuta/internal/safetext"
)

// maxReviewDiff: tope del diff que se manda a revisar. agy recibe el prompt en
// un único argumento (~128 KB en Linux) y un diff enorme gasta mucho; si se
// recorta, la IA puede abrir los archivos para ver el resto.
const maxReviewDiff = 60_000

// reviewDiffMsg: diff listo para revisar.
type reviewDiffMsg struct {
	diff   string
	source string   // "la última edición" o "los cambios sin commit"
	focus  string   // en qué fijarse (opcional, lo escribe el usuario)
	auto   bool     // lanzada sola tras una edición verificada
	hidden []string // archivos con pinta de claves que no se le enseñan a la IA
	err    error
}

// startReview calcula el diff (en segundo plano) para /revisar.
// Con ediciones de Batuta en esta sesión: la última; si no, lo no commiteado.
func (m model) startReview(echo, focus string, auto bool) (tea.Model, tea.Cmd) {
	if !m.inRepo {
		return m, tea.Println(m.wrap(echo + "\n" + stDim.Render("  /revisar necesita un repositorio git para saber qué cambió.")))
	}
	var snap gitsafe.Snapshot
	source := "la última edición"
	if n := len(m.undo); n > 0 {
		snap = m.undo[n-1].snap
	}
	dir := m.app.WorkDir
	m = m.startBusy("preparando el diff")
	work := func() tea.Msg {
		s := snap
		src := source
		if s.Tree == "" {
			var err error
			if s, err = gitsafe.HeadSnapshot(dir); err != nil {
				return reviewDiffMsg{err: err}
			}
			src = "los cambios sin commit"
		}
		// Nunca mandar a la IA el contenido de archivos con claves (.env, *.pem…).
		// Una sola foto del momento actual: la lista que se filtra y el diff que
		// se manda salen de ella (un .env que aparezca entre medias no se cuela).
		now, err := gitsafe.Take(s.Root)
		if err != nil {
			return reviewDiffMsg{err: err}
		}
		cs, err := s.ChangesTo(now)
		if err != nil { // sin saber qué cambió, no se puede filtrar: no se manda nada
			return reviewDiffMsg{err: err}
		}
		var ps []string
		for _, c := range cs {
			ps = append(ps, c.Path)
		}
		secret := app.SecretPaths(s.Root, ps)
		var keep []gitsafe.Change
		for _, c := range cs {
			if !slices.Contains(secret, c.Path) {
				keep = append(keep, c)
			}
		}
		d, err := s.DiffPaths(now, keep)
		if len(secret) > 0 && err == nil && strings.TrimSpace(d) != "" {
			d += "\n[Batuta no incluye los cambios de " + strings.Join(secret, ", ") + ": parecen tener claves.]\n"
		}
		return reviewDiffMsg{diff: d, source: src, focus: focus, auto: auto, hidden: secret, err: err}
	}
	cmds := tea.Batch(work, m.spin.Tick)
	if echo == "" {
		return m, cmds
	}
	return m, tea.Sequence(tea.Println(m.wrap(echo)), cmds)
}

// handleReviewDiff manda el diff a la IA de revisar (solo lectura).
func (m model) handleReviewDiff(r reviewDiffMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude calcular el diff: " + errText(r.err))))
	}
	if strings.TrimSpace(r.diff) == "" { // nada que mandar: no se gasta una llamada
		switch {
		case len(r.hidden) > 0:
			return m, tea.Println(m.wrap(stWarn.Render("  ⚠ Solo cambiaron archivos con pinta de claves (" + safetext.Clean(strings.Join(r.hidden, ", ")) + "): no se los enseño a la IA.")))
		case r.auto:
			return m, nil
		}
		return m, tea.Println(m.wrap(stDim.Render("  No hay cambios que revisar.")))
	}
	label := "Revisa " + r.source
	if r.focus != "" {
		label += ": " + r.focus
	}
	task := app.Task{Prompt: label, FullPrompt: reviewPrompt(r.diff, r.focus), ReadOnly: true, Forced: m.forced, Fresh: true}
	d, err := m.app.Router.ForKind(router.KindReview, len(task.FullPrompt)/4, nil)
	if m.forced != nil {
		d, err = m.app.Decide(task)
	}
	if err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ " + errText(err))))
	}
	header := renderDecision(d)
	if r.auto {
		header = stDim.Render("  🔎 Revisión automática de la edición (revisar_tras_editar)") + "\n" + header
	}
	return m.launch(task, d, header)
}

// reviewPrompt: lo que recibe la IA revisora.
func reviewPrompt(diff, focus string) string {
	note := ""
	if len(diff) > maxReviewDiff {
		cut := diff[:maxReviewDiff]
		if i := strings.LastIndexByte(cut, '\n'); i > 0 {
			cut = cut[:i]
		} else {
			// Una sola línea enorme (p.ej. minificada): no partir un carácter UTF-8.
			for len(cut) > 0 && !utf8.RuneStart(diff[len(cut)]) {
				cut = cut[:len(cut)-1]
			}
		}
		note = fmt.Sprintf("\n(Diff recortado: %d de %d caracteres. Abre los archivos si necesitas ver el resto.)\n", len(cut), len(diff))
		diff = cut
	}
	var b strings.Builder
	b.WriteString("Revisa este diff de código. Busca SOLO problemas reales: errores de lógica, casos que fallan, " +
		"fallos de seguridad, cosas que rompen lo que ya funcionaba y tests que faltan para lo nuevo. " +
		"No comentes estilo ni gustos. Puedes abrir archivos del proyecto para tener contexto, pero NO edites nada.\n")
	if focus != "" {
		b.WriteString("Fíjate especialmente en: " + focus + "\n")
	}
	b.WriteString("Responde en español con una lista numerada breve: archivo:línea, qué falla y por qué. " +
		"Si no encuentras problemas, dilo en una frase.\n")
	b.WriteString(note)
	fence := codeFence(diff)
	b.WriteString("\n" + fence + "diff\n" + strings.TrimRight(diff, "\n") + "\n" + fence + "\n")
	return b.String()
}

// codeFence: una valla de markdown más larga que cualquier racha de ` del
// texto, para que un ``` dentro del diff (p.ej. al editar un .md) no la cierre.
func codeFence(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}
