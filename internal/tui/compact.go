package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/router"
)

const (
	maxCompactTranscript = 24_000
	compactTimeout       = 2 * time.Minute
)

type compactMsg struct {
	summary string
	target  string
	tokens  int
	before  int
	err     error
}

// startCompact resume la conversación actual con una IA barata en modo ligero
// y prepara sesiones limpias para ahorrar cuota en conversaciones largas.
func (m model) startCompact(echo string) (tea.Model, tea.Cmd) {
	if m.conv.Empty() {
		return m, tea.Println(m.wrap(echo + "\n" + stDim.Render("  No hay conversación que compactar.")))
	}
	transcript := m.conv.Transcript(maxCompactTranscript)
	prompt := compactPrompt(transcript)
	d, err := m.app.Router.ForKind(router.KindRead, len(prompt)/4, nil)
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+err.Error())))
	}
	before := len(m.conv.Turns)
	ctx, cancel := context.WithCancel(context.Background())
	m = m.startBusy("compactando conversación")
	m.cancel = cancel
	a := m.app
	work := func() tea.Msg {
		task := app.Task{
			Prompt:     "Resume la conversación para continuar",
			FullPrompt: prompt,
			ReadOnly:   true,
			Light:      true,
			Fresh:      true,
		}
		if a.Cfg.LightModeOn() {
			if empty, err := os.MkdirTemp("", "batuta-compact-"); err == nil {
				defer os.RemoveAll(empty)
				task.WorkDir = empty
			}
		}
		res, err := a.Run(ctx, task, d, app.RunOptions{Timeout: compactTimeout})
		if err != nil {
			return compactMsg{err: err}
		}
		return compactMsg{
			summary: strings.TrimSpace(res.Text),
			target:  res.Target.String(),
			tokens:  res.Usage.Total(),
			before:  before,
		}
	}
	return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(work, m.spin.Tick))
}

func (m model) handleCompact(r compactMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude compactar: " + r.err.Error())))
	}
	if r.summary == "" {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ el resumen llegó vacío; se mantiene la conversación tal cual.")))
	}
	// Conservamos la última IA que llevaba la conversación (no la que resumió)
	// para que un seguimiento corto siga con ella, pero en sesión nueva.
	keep := m.lastTarget
	m.conv.Compact(r.summary, keep, r.tokens)
	if m.convs != nil {
		_ = m.convs.Save(m.conv)
	}
	if r.tokens > 0 {
		m.sessionTokens += r.tokens
		if r.target != "" {
			m.byTarget[r.target] += r.tokens
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  %s %d mensajes → 1 resumen", stOK.Render("✓ Conversación compactada:"), r.before)
	if r.target != "" {
		b.WriteString(stDim.Render(" (" + r.target + ", " + thousands(r.tokens) + " tok)"))
	}
	b.WriteString("\n  " + stDim.Render("La próxima llamada abrirá sesión limpia con este resumen como contexto."))
	b.WriteString("\n\n" + stDim.Render(indent(r.summary, "  ")))
	return m, tea.Println(m.wrap(b.String()))
}

func compactPrompt(transcript string) string {
	return "Resume esta conversación en español de forma muy concisa (máximo 12-15 líneas) para poder continuar el trabajo en una sesión limpia.\n" +
		"Incluye SOLO lo necesario para seguir sin perder el hilo:\n" +
		"- Objetivo actual y decisiones tomadas.\n" +
		"- Archivos, funciones, comandos o errores concretos relevantes.\n" +
		"- Qué queda pendiente.\n" +
		"No añadas saludos ni relleno.\n\n" +
		"=== Conversación ===\n" + transcript + "\n=== Fin ===\n"
}
