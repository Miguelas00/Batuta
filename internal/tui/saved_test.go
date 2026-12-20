package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miguelas00/FusionIA/internal/gitsafe"
)

// run ejecuta el comando en segundo plano de un tea.Cmd y devuelve el modelo actualizado.
func runSaved(t *testing.T, m model, name, arg string) model {
	t.Helper()
	switch name {
	case "guardar":
		nm, _ := m.handleSaved(m.saveCmd(arg)().(savedMsg))
		return nm.(model)
	case "volver":
		nm, _ := m.handleVolver(m.volverCmd(arg)().(volverMsg))
		return nm.(model)
	case "deshacer":
		nm, _ := m.handleUndoDone(m.undoCmd()().(undoDoneMsg))
		return nm.(model)
	}
	t.Fatal(name)
	return m
}

func TestGuardarVolverDeshacer(t *testing.T) {
	a := testApp(t)
	if err := exec.Command("git", "-C", a.WorkDir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	f := filepath.Join(a.WorkDir, "a.txt")
	read := func() string { b, _ := os.ReadFile(f); return string(b) }
	os.WriteFile(f, []byte("uno\n"), 0o644)

	m := newModel(a, "dark", nil, nil)
	m = runSaved(t, m, "guardar", "bueno")
	os.WriteFile(f, []byte("roto\n"), 0o644)
	m = runSaved(t, m, "volver", "bueno")
	if read() != "uno\n" || len(m.undo) != 1 {
		t.Fatalf("volver: %q, pila %d", read(), len(m.undo))
	}

	// La pila de /deshacer sobrevive a cerrar y abrir Batuta.
	m2 := newModel(a, "dark", nil, nil)
	if len(m2.undo) != 1 || m2.undo[0].label != "volver a bueno" {
		t.Fatalf("pila tras reabrir: %+v", m2.undo)
	}
	m2 = runSaved(t, m2, "deshacer", "")
	if read() != "roto\n" || len(m2.undo) != 0 {
		t.Fatalf("deshacer: %q, pila %d", read(), len(m2.undo))
	}
	if ks, _ := gitsafe.List(a.WorkDir, gitsafe.KindUndo); len(ks) != 0 {
		t.Fatalf("la referencia de deshacer debería borrarse: %d", len(ks))
	}
	// Antes de deshacer se guardó el estado («uno»), recuperable con /volver auto-….
	ks, _ := gitsafe.List(a.WorkDir, gitsafe.KindSaved)
	var auto string
	for _, k := range ks {
		if strings.HasPrefix(k.Name, autoPrefix) {
			auto = k.Name
		}
	}
	if auto == "" {
		t.Fatal("falta la foto automática")
	}
	m2 = runSaved(t, m2, "volver", auto)
	if read() != "uno\n" {
		t.Fatalf("volver a %s: %q", auto, read())
	}
	if nm, _ := m2.handleVolver(m2.volverCmd("no-existe")().(volverMsg)); len(nm.(model).undo) != len(m2.undo) {
		t.Fatal("volver a una foto inexistente no debe tocar nada")
	}
}

func TestPushUndoLimit(t *testing.T) {
	a := testApp(t)
	if err := exec.Command("git", "-C", a.WorkDir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	m := newModel(a, "dark", nil, nil)
	f := filepath.Join(a.WorkDir, "a.txt")
	for i := range maxUndo + 3 {
		os.WriteFile(f, []byte(strings.Repeat("x", i+1)), 0o644)
		s, err := gitsafe.Take(a.WorkDir)
		if err != nil {
			t.Fatal(err)
		}
		m = m.pushUndo(s, 1, "edición")
	}
	ks, _ := gitsafe.List(a.WorkDir, gitsafe.KindUndo)
	if len(m.undo) != maxUndo || len(ks) != maxUndo {
		t.Fatalf("pila %d, referencias %d (máx. %d)", len(m.undo), len(ks), maxUndo)
	}
}

func TestAdjuntarSecretos(t *testing.T) {
	a := testApp(t)
	env := filepath.Join(a.WorkDir, ".env")
	os.WriteFile(env, []byte("CLAVE=x\n"), 0o600)
	m := newModel(a, "dark", nil, nil)
	nm, _ := m.runCommand("adjuntar", ".env")
	if len(nm.(model).attachments) != 0 {
		t.Fatal(".env no se adjunta sin /adjuntar!")
	}
	nm, _ = m.runCommand("adjuntar!", ".env")
	if len(nm.(model).attachments) != 1 {
		t.Fatal("con /adjuntar! sí")
	}
}
