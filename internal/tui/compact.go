package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/router"
)

const (
	maxCompactTranscript = 24_000
	compactTimeout       = 2 * time.Minute
)

type compactMsg struct {
	convID  string
	summary string
	target  string
	tokens  int
	before  int
	limits  *provider.Limits
	err     error
}

// startCompact resume la conversación actual con una IA barata en modo ligero
// y prepara sesiones limpias para ahorrar cuota en conversaciones largas.
func (m model) startCompact(echo string) (tea.Model, tea.Cmd) {
	if len(m.conv.Turns) < 2 {
		return m, tea.Println(m.wrap(echo + "\n" + stDim.Render("  No hay suficiente conversación que compactar.")))
	}
	transcript := m.conv.Transcript(maxCompactTranscript)
	prompt := compactPrompt(transcript)
	task := app.Task{
		Prompt:     "Resume la conversación para continuar",
		FullPrompt: prompt,
		ReadOnly:   true,
		Light:      true,
		Fresh:      true,
		Forced:     m.forced,
	}
	d, err := m.app.Router.ForKind(router.KindRead, len(prompt)/4, nil)
	if m.forced != nil {
		d, err = m.app.Decide(task)
	}
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+errText(err))))
	}
	convID := m.conv.ID
	before := len(m.conv.Turns)
	ctx, cancel := context.WithCancel(context.Background())
	m = m.startBusy("compactando conversación")
	m.cancel = cancel
	a := m.app
	work := func() tea.Msg {
		if a.Cfg.LightModeOn() {
			if empty, err := os.MkdirTemp("", "batuta-compact-"); err == nil {
				defer os.RemoveAll(empty)
				task.WorkDir = empty
			}
		}
		res, err := a.Run(ctx, task, d, app.RunOptions{Timeout: compactTimeout})
		if err != nil {
			return compactMsg{convID: convID, err: err}
		}
		return compactMsg{
			convID:  convID,
			summary: strings.TrimSpace(res.Text),
			target:  res.Target.String(),
			tokens:  res.Usage.Total(),
			before:  before,
			limits:  res.Limits,
		}
	}
	return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(work, m.spin.Tick))
}

func (m model) handleCompact(r compactMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.convID != "" && r.convID != m.conv.ID {
		return m, nil
	}
	if r.err != nil {
		if errors.Is(r.err, context.Canceled) {
			return m, tea.Println(m.wrap(stWarn.Render("  Compactación cancelada.")))
		}
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude compactar: " + errText(r.err))))
	}
	if r.summary == "" {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ el resumen llegó vacío; se mantiene la conversación tal cual.")))
	}
	if r.limits != nil {
		m.claudeLimits = r.limits
	}
	// Conservamos la última IA que llevaba la conversación (si no había, la que
	// resumió) para que un seguimiento corto siga con ella en sesión nueva.
	keep := m.lastTarget
	if keep == "" {
		keep = r.target
	}
	m.conv.Compact(r.summary, keep, r.tokens)
	var saveWarn string
	if m.convs != nil {
		if err := m.convs.Save(m.conv); err != nil {
			saveWarn = "\n  " + stWarn.Render("⚠ no pude guardar la conversación compactada: "+errText(err))
		}
	}
	m.calls++
	if r.tokens > 0 {
		m.sessionTokens += r.tokens
		if r.target != "" {
			if m.byTarget == nil {
				m.byTarget = map[string]int{}
			}
			m.byTarget[r.target] += r.tokens
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  %s %d mensajes → 1 resumen", stOK.Render("✓ Conversación compactada:"), r.before)
	if r.target != "" {
		b.WriteString(stDim.Render(" (" + r.target + ", " + thousands(r.tokens) + " tok)"))
	}
	b.WriteString("\n  " + stDim.Render("La próxima llamada abrirá sesión limpia con este resumen como contexto."))
	b.WriteString(saveWarn)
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
