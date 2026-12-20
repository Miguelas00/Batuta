package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/FusionIA/internal/gitsafe"
	"github.com/Miguelas00/FusionIA/internal/verify"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

// Sin IAs instaladas el mensaje sale del respaldo («Batuta: …»): no gasta cuota.
func TestAutoCommitYDeshacer(t *testing.T) {
	a := testApp(t)
	dir := a.WorkDir
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	gitOut(t, dir, "config", "user.name", "T")
	gitOut(t, dir, "config", "user.email", "t@t")
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("1\n"), 0o644)
	gitOut(t, dir, "add", ".")
	gitOut(t, dir, "commit", "-qm", "base")
	base := gitOut(t, dir, "rev-parse", "HEAD")

	m := newModel(a, "dark", nil, nil)
	m.lastPrompt = "cambia el uno por un dos"
	snap, _ := gitsafe.Take(dir)
	os.WriteFile(f, []byte("2\n"), 0o644)
	cs, _ := snap.Changes()
	after, _ := gitsafe.Take(dir)
	r := editReportMsg{snap: snap, after: after, changes: cs}
	m = m.pushUndo(snap, len(cs), m.lastPrompt)

	m, cmd := m.startAutoCommit(r)
	var msg tea.Msg
	for _, c := range cmd().(tea.BatchMsg) {
		if out, ok := c().(autoCommitMsg); ok {
			msg = out
		}
	}
	nm, _ := m.handleAutoCommit(msg.(autoCommitMsg))
	m = nm.(model)
	if got := gitOut(t, dir, "log", "-1", "--format=%s"); got != "Batuta: cambia el uno por un dos" {
		t.Fatalf("mensaje: %q", got)
	}
	if m.undo[len(m.undo)-1].commit == "" {
		t.Fatal("la pila de deshacer debe apuntar el commit")
	}
	// El commit se recuerda al reabrir Batuta, y /deshacer lo quita.
	m2 := newModel(a, "dark", nil, nil)
	if m2.undo[len(m2.undo)-1].commit == "" {
		t.Fatal("el commit no se guardó en la pila persistente")
	}
	m2 = runSaved(t, m2, "deshacer", "")
	if gitOut(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("/deshacer debería quitar el commit automático")
	}
	if st := gitOut(t, dir, "status", "--porcelain"); st != "" {
		t.Fatalf("debería quedar limpio: %q", st)
	}

	// Si el archivo ya tenía cambios tuyos, no hay commit.
	os.WriteFile(f, []byte("mío\n"), 0o644)
	snap2, _ := gitsafe.Take(dir)
	os.WriteFile(f, []byte("IA\n"), 0o644)
	cs2, _ := snap2.Changes()
	after2, _ := gitsafe.Take(dir)
	m2, cmd = m2.startAutoCommit(editReportMsg{snap: snap2, after: after2, changes: cs2})
	for _, c := range cmd().(tea.BatchMsg) {
		if out, ok := c().(autoCommitMsg); ok && len(out.dirty) != 1 {
			t.Fatalf("debería negarse por a.txt: %+v", out)
		}
	}
	if gitOut(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("no debía hacer commit")
	}

	// Si tocas el archivo mientras se verifica, tampoco.
	gitOut(t, dir, "checkout", "-q", "--", "a.txt")
	snap3, _ := gitsafe.Take(dir)
	os.WriteFile(f, []byte("IA\n"), 0o644)
	cs3, _ := snap3.Changes()
	after3, _ := gitsafe.Take(dir)
	os.WriteFile(f, []byte("IA y algo tuyo\n"), 0o644)
	m2, cmd = m2.startAutoCommit(editReportMsg{snap: snap3, after: after3, changes: cs3})
	for _, c := range cmd().(tea.BatchMsg) {
		if out, ok := c().(autoCommitMsg); ok && len(out.touched) != 1 {
			t.Fatalf("debería negarse porque a.txt cambió después: %+v", out)
		}
	}
	if gitOut(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("no debía hacer commit")
	}
}

// Si el commit no se hace, la revisión automática se lanza igual (la edición pasó los tests).
func TestReviewEvenWithoutCommit(t *testing.T) {
	a := testApp(t)
	on := true
	a.Cfg.ReviewAfterEdit = &on
	dir := a.WorkDir
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("tuyo\n"), 0o644)
	snap, _ := gitsafe.Take(dir)
	os.WriteFile(f, []byte("IA\n"), 0o644)
	cs, _ := snap.Changes()
	after, _ := gitsafe.Take(dir)
	m := newModel(a, "dark", nil, nil)
	m, cmd := m.startAutoCommit(editReportMsg{snap: snap, after: after, changes: cs, checked: true, vres: verify.Result{OK: true, Ran: 1}})
	for _, c := range cmd().(tea.BatchMsg) {
		if out, ok := c().(autoCommitMsg); ok && (!out.review || len(out.dirty) != 1) {
			t.Fatalf("sin commit (archivo sucio) pero con revisión: %+v", out)
		}
	}
}

func TestAutoSaveSkipsWhenNothingChanges(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o644)
	s, _ := gitsafe.Take(dir)
	if autoSave(s, "nada") != "" {
		t.Fatal("si ya estás en la foto, no hay nada que guardar")
	}
	os.WriteFile(filepath.Join(dir, "a"), []byte("y"), 0o644)
	n1, n2 := autoSave(s, "1"), autoSave(s, "2")
	if n1 == "" || n1 == n2 {
		t.Fatalf("dos fotos seguidas no deben pisarse: %q %q", n1, n2)
	}
}
