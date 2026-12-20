package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/FusionIA/internal/gitsafe"
)

type autoCommitMsg struct {
	hash, msg string
	dirty     []string // archivos que ya tenían cambios tuyos: no se hizo commit
	touched   []string // archivos que cambiaron después de la edición (¿a mano?): no se hizo commit
	noUndo    bool     // el commit se hizo, pero no se pudo apuntar para /deshacer tras reabrir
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
	ctx, cancel := context.WithCancel(context.Background())
	m = m.startBusy("commit")
	m.cancel = cancel
	a, snap, after, cs, request := m.app, r.snap, r.after, r.changes, m.lastPrompt
	work := func() tea.Msg {
		dirty, err := snap.DirtyBefore(cs)
		if err != nil || len(dirty) > 0 {
			return autoCommitMsg{dirty: dirty, err: err}
		}
		// Justo antes del commit: ¿alguien tocó esos archivos desde la edición?
		if after.Tree == "" {
			return autoCommitMsg{err: errors.New("no tengo la foto de después de la edición")}
		}
		now, err := gitsafe.Take(snap.Root)
		if err != nil {
			return autoCommitMsg{err: err}
		}
		if touched, err := now.ChangedSince(after, cs); err != nil || len(touched) > 0 {
			return autoCommitMsg{touched: touched, err: err}
		}
		diff, err := snap.Diff()
		if err != nil {
			return autoCommitMsg{err: err}
		}
		fallback := "Batuta: " + truncate(strings.Join(strings.Fields(request), " "), 60)
		msg := a.CommitMessage(ctx, request, diff, fallback)
		if ctx.Err() != nil {
			return autoCommitMsg{err: ctx.Err()}
		}
		hash, err := gitsafe.CommitChanges(snap.Root, cs, msg)
		return autoCommitMsg{hash: hash, msg: msg, err: err}
	}
	return m, tea.Batch(work, m.spin.Tick)
}

func (m model) handleAutoCommit(r autoCommitMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	var line string
	switch {
	case len(r.dirty) > 0:
		line = stWarn.Render("  ⚠ Sin commit automático: ") + stDim.Render(fmt.Sprintf("%s ya tenía%s cambios tuyos sin commitear y se mezclarían.",
			strings.Join(r.dirty, ", "), map[bool]string{true: "n", false: ""}[len(r.dirty) > 1]))
	case len(r.touched) > 0:
		line = stWarn.Render("  ⚠ Sin commit automático: ") + stDim.Render(strings.Join(r.touched, ", ")+" cambió después de la edición (¿lo tocaste a mano?).")
	case r.err != nil:
		line = stWarn.Render("  ⚠ No pude hacer el commit automático: ") + stDim.Render(r.err.Error())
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
	if r.err == nil && len(r.dirty) == 0 && len(r.touched) == 0 && m.app.Cfg.ReviewAfterEditOn() {
		mm, cmd := m.startReview("", "", true)
		return mm, tea.Sequence(print, cmd)
	}
	return m, print
}
