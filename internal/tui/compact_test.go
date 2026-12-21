package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miguelas00/Batuta/internal/gitsafe"
)

func TestHandleCompactClearsSessionsAndKeepsTarget(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.conv.AddExchange("arregla login", "hecho en auth.go", "claude:sonnet", "claude", "sess-1", 2000)
	m.lastTarget = "claude:sonnet"

	next, _ := m.handleCompact(compactMsg{
		summary: "- Login arreglado en auth.go.\n- Pendiente: test.",
		target:  "agy:gemini-helium-low",
		tokens:  350,
		before:  2,
	})
	m = next.(model)
	if len(m.conv.Turns) != 1 {
		t.Fatalf("turns = %d, quiero 1", len(m.conv.Turns))
	}
	if m.conv.SessionFor("claude") != "" {
		t.Fatalf("sesión vieja debería borrarse: %q", m.conv.SessionFor("claude"))
	}
	if m.conv.LastTarget() != "claude:sonnet" {
		t.Fatalf("debe conservar la IA previa: %q", m.conv.LastTarget())
	}
	if !strings.Contains(m.conv.ContextFor("claude"), "Login arreglado") {
		t.Fatalf("ContextFor sin resumen: %q", m.conv.ContextFor("claude"))
	}
	if m.sessionTokens != 350 {
		t.Fatalf("sessionTokens = %d, quiero 350", m.sessionTokens)
	}
}

func TestPartialUndoKeepsStack(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("v1\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("v1\n"), 0o644)
	snap, err := gitsafe.Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("v2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("v2\n"), 0o644)

	a := testApp(t)
	a.WorkDir = dir
	m := newModel(a, "dark", nil, nil)
	m.undo = []undoEntry{{snap: snap, label: "edición"}}

	msg := m.undoFilesCmd([]string{"a.go"})()
	next, _ := m.handleUndoDone(msg.(undoDoneMsg))
	m = next.(model)

	if len(m.undo) != 1 {
		t.Fatalf("deshacer parcial no debe vaciar la pila: %d", len(m.undo))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(b) != "v1\n" {
		t.Fatalf("a.go debería haberse restaurado: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b.go")); string(b) != "v2\n" {
		t.Fatalf("b.go no debería tocarse: %q", b)
	}
}
