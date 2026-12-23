package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/gitsafe"
	"github.com/Miguelas00/Batuta/internal/runner"
	"github.com/Miguelas00/Batuta/internal/safetext"
)

type autoCommitMsg struct {
	hash, msg string
	msgRes    *runner.Result // llamada a la IA para el mensaje del commit (nil si no hubo o falló)
	dirty     []string       // archivos que ya tenían cambios tuyos: no se hizo commit
	touched   []string       // archivos que cambiaron después de la edición (¿a mano?): no se hizo commit
	noUndo    bool           // el commit se hizo, pero no se pudo apuntar para /deshacer tras reabrir
	review    bool           // la edición pasó la verificación: toca /revisar si está activo
	err       error
}

func short(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// startAutoCommit lanza el commit automático de la edición r (en segundo plano).
func (m model) startAutoCommit(r editReportMsg) (model, tea.Cmd) {
	review := r.checked && r.vres.OK && m.app.Cfg.ReviewAfterEditOn()
	ctx, cancel := context.WithCancel(context.Background())
	m = m.startBusy("commit")
	m.cancel = cancel
	a, snap, after, cs, request := m.app, r.snap, r.after, r.changes, m.lastPrompt
	work := func() tea.Msg {
		msg := autoCommitMsg{review: review}
		msg.hash, msg.msg, msg.msgRes, msg.dirty, msg.touched, msg.err = autoCommit(ctx, a, snap, after, cs, request)
		return msg
	}
	return m, tea.Batch(work, m.spin.Tick)
}

func (m model) handleAutoCommit(r autoCommitMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.msgRes != nil {
		tokens := r.msgRes.Usage.Total()
		target := r.msgRes.Target.String()
		m.sessionTokens += tokens
		m.byTarget[target] += tokens
		m.calls++
		m.addJob(job{
			what:   "Mensaje del commit",
			target: target,
			tokens: tokens,
			dur:    r.msgRes.Duration,
			cached: r.msgRes.Cached,
		})
	}
	var line string
	switch {
	case len(r.dirty) > 0:
		line = stWarn.Render("  ⚠ Sin commit automático: ") + stDim.Render(fmt.Sprintf("%s ya tenía%s cambios tuyos sin commitear y se mezclarían.",
			safetext.Clean(strings.Join(r.dirty, ", ")), map[bool]string{true: "n", false: ""}[len(r.dirty) > 1]))
	case len(r.touched) > 0:
		line = stWarn.Render("  ⚠ Sin commit automático: ") + stDim.Render(safetext.Clean(strings.Join(r.touched, ", "))+" cambió después de la edición (¿lo tocaste a mano?).")
	case r.err != nil:
		line = stWarn.Render("  ⚠ No pude hacer el commit automático: ") + stDim.Render(errText(r.err))
	default:
		if n := len(m.undo); n > 0 {
			e := &m.undo[n-1]
			e.commit = r.hash
			if e.ref == "" || gitsafe.KeepCommit(e.snap, gitsafe.KindUndo, e.ref, e.label, e.files, r.hash) != nil {
				r.noUndo = true
			}
		}
		line = "  " + stOK.Render("● Commit "+short(r.hash)+":") + " " + r.msg + stDim.Render("  (sin push · /deshacer lo quita)")
		if r.noUndo {
			line += "\n  " + stDim.Render("(si cierras Batuta, /deshacer ya no quitará este commit: usa git reset --soft HEAD~1)")
		}
	}
	print := tea.Println(m.wrap(line))
	if r.review { // la edición pasó la verificación: se revisa aunque no haya commit
		mm, cmd := m.startReview("", "", true)
		return mm, tea.Sequence(print, cmd)
	}
	return m, print
}

// autoCommit hace el commit de la edición (snap → after) si nadie más ha tocado esos archivos.
func autoCommit(ctx context.Context, a *app.App, snap, after gitsafe.Snapshot, cs []gitsafe.Change, request string) (hash, msg string, msgRes *runner.Result, dirty, touched []string, err error) {
	var ps []string
	for _, c := range cs {
		ps = append(ps, c.Path)
	}
	if secret := app.SecretPaths(snap.Root, ps); len(secret) > 0 {
		return "", "", nil, nil, nil, fmt.Errorf("%s parece tener claves: no hago commit ni se lo enseño a la IA", safetext.Clean(strings.Join(secret, ", ")))
	}
	if dirty, err = snap.DirtyBefore(cs); err != nil || len(dirty) > 0 {
		return
	}
	if after.Tree == "" {
		return "", "", nil, nil, nil, errors.New("no tengo la foto de después de la edición")
	}
	// ¿Tocaste esos archivos durante la verificación? Entonces ni se pide el mensaje.
	changed := func() ([]string, error) {
		now, err := gitsafe.Take(snap.Root)
		if err != nil {
			return nil, err
		}
		return now.ChangedSince(after, cs)
	}
	if touched, err = changed(); err != nil || len(touched) > 0 {
		return
	}
	diff, err := snap.DiffPaths(after, cs) // solo lo que tocó la IA
	if err != nil {
		return
	}
	fallback := "Batuta: " + truncate(strings.Join(strings.Fields(request), " "), 60)
	msg = fallback
	if a.Cfg.AutoCommitAIMessage() {
		msg, msgRes = a.CommitMessage(ctx, request, diff, fallback)
	}
	if err = ctx.Err(); err != nil {
		return
	}
	// Justo antes del commit (después de esperar el mensaje): ¿alguien tocó esos archivos?
	if touched, err = changed(); err != nil || len(touched) > 0 {
		return
	}
	hash, err = gitsafe.CommitChanges(snap.Root, cs, msg)
	return
}
