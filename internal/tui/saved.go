package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/FusionIA/internal/gitsafe"
)

const (
	maxUndo    = 20      // ediciones que se pueden deshacer (también tras cerrar Batuta)
	maxAuto    = 5       // fotos automáticas «auto-…» que se guardan antes de deshacer
	autoPrefix = "auto-" // nombre de las fotos automáticas
)

type savedMsg struct {
	name string
	err  error
}

type volverMsg struct {
	name  string
	cur   gitsafe.Snapshot // estado de antes de volver (para /deshacer)
	files []string
	err   error
}

type savedListMsg struct {
	list []gitsafe.Kept
	err  error
}

// loadUndo recupera la pila de /deshacer de sesiones anteriores.
func loadUndo(dir string) []undoEntry {
	ks, err := gitsafe.List(dir, gitsafe.KindUndo)
	if err != nil {
		return nil
	}
	var us []undoEntry
	for _, k := range ks {
		us = append(us, undoEntry{snap: k.Snap, label: k.Label, files: k.Files, ref: k.Name, commit: k.Commit})
	}
	return us
}

// pushUndo apunta una edición que se puede deshacer, también tras cerrar Batuta.
func (m model) pushUndo(snap gitsafe.Snapshot, files int, label string) model {
	if n := len(m.undo); n > 0 && m.undo[n-1].snap.Tree == snap.Tree {
		return m
	}
	ref := fmt.Sprintf("%019d", time.Now().UnixNano())
	if gitsafe.Keep(snap, gitsafe.KindUndo, ref, label, files) != nil {
		ref = "" // sin referencia solo dura esta sesión
	}
	m.undo = append(m.undo, undoEntry{snap: snap, label: label, files: files, ref: ref})
	for len(m.undo) > maxUndo {
		if r := m.undo[0].ref; r != "" {
			_ = gitsafe.Drop(snap.Root, gitsafe.KindUndo, r)
		}
		m.undo = m.undo[1:]
	}
	return m
}

// autoSave guarda el estado actual como «auto-<fecha>» antes de deshacer, para
// que nada se pierda (p.ej. cambios tuyos hechos después de la edición). Devuelve el nombre.
func autoSave(dir, label string) string {
	cur, err := gitsafe.Take(dir)
	if err != nil {
		return ""
	}
	name := autoPrefix + time.Now().Format("20060102-150405")
	if gitsafe.Keep(cur, gitsafe.KindSaved, name, label, 0) != nil {
		return ""
	}
	gitsafe.Trim(dir, gitsafe.KindSaved, autoPrefix, maxAuto)
	return name
}

func (m model) saveCmd(name string) tea.Cmd {
	dir := m.app.WorkDir
	return func() tea.Msg {
		if name == "" {
			name = time.Now().Format("2006-01-02-1504")
		}
		if !gitsafe.ValidName(name) {
			return savedMsg{err: fmt.Errorf("nombre no válido: %q (usa letras, números, «-», «_» o «.»)", name)}
		}
		s, err := gitsafe.Take(dir)
		if err == nil {
			err = gitsafe.Keep(s, gitsafe.KindSaved, name, "", 0)
		}
		return savedMsg{name: name, err: err}
	}
}

func (m model) volverCmd(name string) tea.Cmd {
	dir := m.app.WorkDir
	return func() tea.Msg {
		k, err := gitsafe.Find(dir, gitsafe.KindSaved, name)
		if err != nil {
			return volverMsg{name: name, err: err}
		}
		cur, err := gitsafe.Take(dir)
		if err != nil {
			return volverMsg{name: name, err: err}
		}
		files, err := k.Snap.Restore()
		return volverMsg{name: name, cur: cur, files: files, err: err}
	}
}

func (m model) savedListCmd() tea.Cmd {
	dir := m.app.WorkDir
	return func() tea.Msg {
		ks, err := gitsafe.List(dir, gitsafe.KindSaved)
		return savedListMsg{list: ks, err: err}
	}
}

// savedCommand atiende /guardar, /volver y /guardados.
func (m model) savedCommand(name, arg, echo string) (tea.Model, tea.Cmd) {
	out := func(s string) (tea.Model, tea.Cmd) {
		return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Println(m.wrap(s)))
	}
	if !m.inRepo {
		return out(stDim.Render("  /" + name + " necesita un repositorio git (las fotos se guardan en él)."))
	}
	arg = strings.TrimSpace(arg)
	var cmd tea.Cmd
	switch name {
	case "guardar":
		cmd = m.saveCmd(arg)
	case "volver":
		if arg == "" {
			cmd = m.savedListCmd()
		} else {
			cmd = m.volverCmd(arg)
		}
	case "guardados":
		if f := strings.Fields(arg); len(f) == 2 && (f[0] == "borrar" || f[0] == "rm") {
			err := gitsafe.Drop(m.app.WorkDir, gitsafe.KindSaved, f[1])
			if err != nil {
				return out(stErr.Render("  ✗ no pude borrar «" + f[1] + "»: " + err.Error()))
			}
			return out(stOK.Render("  🗑 Borrada la foto «" + f[1] + "»."))
		}
		cmd = m.savedListCmd()
	}
	m = m.startBusy(name)
	return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(cmd, m.spin.Tick))
}

func (m model) handleSaved(r savedMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude guardar: " + r.err.Error())))
	}
	return m, tea.Println(m.wrap("  " + stOK.Render("💾 Guardado como «"+r.name+"».") +
		stDim.Render(" /volver "+r.name+" vuelve aquí; /guardados los lista.")))
}

func (m model) handleVolver(r volverMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if errors.Is(r.err, gitsafe.ErrNoSaved) {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no hay ninguna foto «" + r.name + "». /guardados las lista.")))
	}
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude volver a «" + r.name + "»: " + r.err.Error())))
	}
	if len(r.files) == 0 {
		return m, tea.Println(m.wrap(stDim.Render("  Ya estabas en «" + r.name + "»: nada que cambiar.")))
	}
	m = m.pushUndo(r.cur, len(r.files), "volver a "+r.name)
	m.fix = nil
	var b strings.Builder
	fmt.Fprintf(&b, "  %s %d archivo%s", stOK.Render("↺ Vuelto a «"+r.name+"»:"), len(r.files), plural(len(r.files)))
	for i, f := range r.files {
		if i == 8 {
			b.WriteString("\n    " + stDim.Render(fmt.Sprintf("… y %d más", len(r.files)-8)))
			break
		}
		b.WriteString("\n    " + f)
	}
	b.WriteString("\n  " + stDim.Render("/deshacer vuelve a como estaba."))
	return m, tea.Println(m.wrap(b.String()))
}

func (m model) handleSavedList(r savedListMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ " + r.err.Error())))
	}
	if len(r.list) == 0 {
		return m, tea.Println(m.wrap(stDim.Render("  No hay fotos guardadas. /guardar [nombre] guarda el estado actual del proyecto.")))
	}
	var b strings.Builder
	b.WriteString("  Fotos guardadas (/volver <nombre> · /guardados borrar <nombre>):")
	for i := len(r.list) - 1; i >= 0; i-- {
		k := r.list[i]
		line := fmt.Sprintf("\n    %-22s %s", k.Name, stDim.Render(k.Time.Format("02/01 15:04")))
		if k.Label != k.Name {
			line += stDim.Render("  " + truncate(k.Label, 50))
		}
		b.WriteString(line)
	}
	return m, tea.Println(m.wrap(b.String()))
}
