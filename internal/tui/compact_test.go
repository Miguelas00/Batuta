package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miguelas00/Batuta/internal/gitsafe"
	"github.com/Miguelas00/Batuta/internal/provider"
)

func TestHandleCompactClearsSessionsAndKeepsTarget(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.conv.AddExchange("arregla login", "hecho en auth.go", "claude:sonnet", "claude", "sess-1", 2000)
	m.lastTarget = "claude:sonnet"

	lim := &provider.Limits{Windows: []provider.Window{{Name: "five_hour", Utilization: 0.4}}}
	next, _ := m.handleCompact(compactMsg{
		convID:  m.conv.ID,
		summary: "- Login arreglado en auth.go.\n- Pendiente: test.",
		target:  "agy:gemini-helium-low",
		tokens:  350,
		before:  2,
		limits:  lim,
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
	if m.sessionTokens != 350 || m.calls != 1 {
		t.Fatalf("sessionTokens=%d calls=%d, quiero 350 y 1", m.sessionTokens, m.calls)
	}
	if m.convLabel() != "compactada" {
		t.Fatalf("convLabel = %q, quiero compactada", m.convLabel())
	}
	if m.claudeLimits != lim {
		t.Fatal("debe actualizar m.claudeLimits")
	}
	// Ya compactada (1 turno): startCompact no debe lanzar ninguna llamada.
	nm, _ := m.startCompact("/compactar")
	if nm.(model).busy {
		t.Fatal("no debe re-compactar una conversación ya compactada")
	}
}

func TestHandleCompactIgnoresStaleAndCanceled(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.conv.AddExchange("hola", "buenas", "agy:gemini-helium-low", "agy", "c1", 100)

	// Stale convID: se ignora sin tocar m.conv.
	next, _ := m.handleCompact(compactMsg{convID: "otra-conv", summary: "resumen ajeno", tokens: 50, before: 2})
	m = next.(model)
	if len(m.conv.Turns) != 2 || m.calls != 0 {
		t.Fatalf("compactMsg obsoleto modificó la conversación: turns=%d calls=%d", len(m.conv.Turns), m.calls)
	}
	// Cancelado: no toca m.conv.
	next, _ = m.handleCompact(compactMsg{convID: m.conv.ID, err: context.Canceled})
	m = next.(model)
	if len(m.conv.Turns) != 2 {
		t.Fatalf("cancelado no debe tocar turns: %d", len(m.conv.Turns))
	}
	// Sin lastTarget previo: usa r.target para evitar "Asistente ()".
	m.lastTarget = ""
	next, _ = m.handleCompact(compactMsg{convID: m.conv.ID, summary: "resumen", target: "agy:gemini-helium-low", tokens: 100, before: 2})
	m = next.(model)
	if m.conv.LastTarget() != "agy:gemini-helium-low" {
		t.Fatalf("LastTarget = %q, quiero agy:gemini-helium-low", m.conv.LastTarget())
	}
}

func TestPartialUndoSpacesSymlinkAndAutocommit(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	sub := filepath.Join(realDir, "sub")
	os.MkdirAll(sub, 0o755)
	if err := exec.Command("git", "-C", realDir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	os.WriteFile(filepath.Join(sub, "mi archivo.go"), []byte("v1\n"), 0o644)
	os.WriteFile(filepath.Join(sub, "b.go"), []byte("v1\n"), 0o644)
	snap, err := gitsafe.Take(realDir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(sub, "mi archivo.go"), []byte("v2\n"), 0o644)
	os.WriteFile(filepath.Join(sub, "b.go"), []byte("v2\n"), 0o644)

	linkDir := filepath.Join(base, "enlace")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skip(err)
	}
	a := testApp(t)
	a.WorkDir = filepath.Join(linkDir, "sub")
	m := newModel(a, "dark", nil, nil)
	m.undo = []undoEntry{{snap: snap, label: "edición", commit: "abcdef123456"}}

	// Typo: no debe crear foto automática.
	bad := m.undoFilesCmd("noexiste.go")().(undoDoneMsg)
	if bad.err == nil || bad.saved != "" {
		t.Fatalf("typo debía fallar sin crear autoSave: %+v", bad)
	}

	// Archivo con espacios desde subcarpeta bajo symlink + autocommit presente.
	msg := m.undoFilesCmd("mi archivo.go")().(undoDoneMsg)
	if msg.err != nil {
		t.Fatalf("deshacer parcial con espacios/symlink falló: %v", msg.err)
	}
	if !strings.Contains(msg.commitNote, "abcdef1") {
		t.Fatalf("debe avisar de que el commit sigue en la rama: %q", msg.commitNote)
	}
	next, _ := m.handleUndoDone(msg)
	m = next.(model)

	if len(m.undo) != 1 {
		t.Fatalf("deshacer parcial no debe vaciar la pila: %d", len(m.undo))
	}
	if b, _ := os.ReadFile(filepath.Join(sub, "mi archivo.go")); string(b) != "v1\n" {
		t.Fatalf("mi archivo.go debería haberse restaurado: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(sub, "b.go")); string(b) != "v2\n" {
		t.Fatalf("b.go no debería tocarse: %q", b)
	}

	// Desde subcarpeta: ruta relativa a la raíz del repo (como la enseña Batuta)
	// y ruta absoluta pasando por el symlink.
	os.WriteFile(filepath.Join(realDir, "README.md"), []byte("root1\n"), 0o644)
	snap2, _ := gitsafe.Take(realDir)
	os.WriteFile(filepath.Join(realDir, "README.md"), []byte("root2\n"), 0o644)
	os.WriteFile(filepath.Join(sub, "b.go"), []byte("v3\n"), 0o644)
	m.undo = []undoEntry{{snap: snap2, label: "edición 2"}}

	if r := m.undoFilesCmd("README.md")().(undoDoneMsg); r.err != nil {
		t.Fatalf("ruta relativa a raíz desde subcarpeta falló: %v", r.err)
	}
	if b, _ := os.ReadFile(filepath.Join(realDir, "README.md")); string(b) != "root1\n" {
		t.Fatalf("README.md = %q", b)
	}
	absViaLink := filepath.Join(linkDir, "sub", "b.go")
	if r := m.undoFilesCmd(absViaLink)().(undoDoneMsg); r.err != nil {
		t.Fatalf("ruta absoluta por symlink falló: %v", r.err)
	}
	if b, _ := os.ReadFile(filepath.Join(sub, "b.go")); string(b) != "v2\n" {
		t.Fatalf("b.go = %q", b)
	}

	// Enlace simbólico hoja (a.txt → b.go): /deshacer a.txt borra el enlace, NO restaura b.go.
	snap3, _ := gitsafe.Take(realDir)
	os.WriteFile(filepath.Join(sub, "b.go"), []byte("v4\n"), 0o644)
	if err := os.Symlink(filepath.Join(sub, "b.go"), filepath.Join(sub, "a.txt")); err != nil {
		t.Skip(err)
	}
	m.undo = []undoEntry{{snap: snap3, label: "edición 3"}}
	if r := m.undoFilesCmd("a.txt")().(undoDoneMsg); r.err != nil {
		t.Fatalf("deshacer enlace hoja falló: %v", r.err)
	}
	if _, err := os.Lstat(filepath.Join(sub, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("el enlace a.txt debía haberse borrado")
	}
	if b, _ := os.ReadFile(filepath.Join(sub, "b.go")); string(b) != "v4\n" {
		t.Fatalf("b.go no debía tocarse al deshacer el enlace a.txt: %q", b)
	}

	// Ruta absoluta con barra final cuando un archivo se convirtió en carpeta.
	snap4, _ := gitsafe.Take(realDir)
	os.Remove(filepath.Join(sub, "b.go"))
	os.MkdirAll(filepath.Join(sub, "b.go"), 0o755)
	os.WriteFile(filepath.Join(sub, "b.go", "x"), []byte("nuevo\n"), 0o644)
	m.undo = []undoEntry{{snap: snap4, label: "edición 4"}}
	if r := m.undoFilesCmd(filepath.Join(linkDir, "sub", "b.go") + string(filepath.Separator))().(undoDoneMsg); r.err != nil {
		t.Fatalf("ruta absoluta con barra final falló: %v", r.err)
	}
	if b, _ := os.ReadFile(filepath.Join(sub, "b.go")); string(b) != "v4\n" {
		t.Fatalf("b.go = %q", b)
	}
}
