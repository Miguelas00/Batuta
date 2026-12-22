package gitsafe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func repo(t *testing.T) string {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "a.txt"), "uno\ndos\n")
	write(t, filepath.Join(dir, "b.txt"), "borrame\n")
	write(t, filepath.Join(dir, ".gitignore"), "ignorado.log\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "inicial")
	return dir
}

func TestNotRepo(t *testing.T) {
	if IsRepo(t.TempDir()) {
		t.Fatal("una carpeta vacía no es un repo")
	}
	if _, err := Take(t.TempDir()); err != ErrNotRepo {
		t.Fatalf("err = %v", err)
	}
}

func TestSnapshotChangesRestore(t *testing.T) {
	dir := repo(t)
	// trabajo previo sin commitear: debe conservarse al deshacer
	write(t, filepath.Join(dir, "previo.txt"), "mío\n")
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cs, _ := snap.Changes(); len(cs) != 0 {
		t.Fatalf("sin cambios, got %v", cs)
	}

	// la "IA" edita: modifica, borra, crea (y algo ignorado)
	write(t, filepath.Join(dir, "a.txt"), "uno\nDOS\ntres\n")
	os.Remove(filepath.Join(dir, "b.txt"))
	write(t, filepath.Join(dir, "sub", "nuevo.go"), "package x\n")
	write(t, filepath.Join(dir, "ignorado.log"), "no cuenta\n")

	cs, err := snap.Changes()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]byte{}
	for _, c := range cs {
		got[c.Path] = c.Status
	}
	want := map[string]byte{"a.txt": 'M', "b.txt": 'D', "sub/nuevo.go": 'A'}
	if len(got) != len(want) {
		t.Fatalf("cambios = %v", cs)
	}
	for p, s := range want {
		if got[p] != s {
			t.Errorf("%s: %c, quería %c", p, got[p], s)
		}
	}
	if a, d := Totals(cs); a < 3 || d < 1 {
		t.Errorf("totales raros: +%d -%d", a, d)
	}
	if d, _ := snap.Diff(); d == "" {
		t.Error("diff vacío")
	}

	if _, err := snap.Restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "uno\ndos\n" {
		t.Errorf("a.txt no restaurado: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err != nil {
		t.Error("b.txt no recuperado")
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); !os.IsNotExist(err) {
		t.Error("la carpeta nueva debía desaparecer")
	}
	if _, err := os.Stat(filepath.Join(dir, "previo.txt")); err != nil {
		t.Error("el trabajo previo se perdió")
	}
	if cs, _ := snap.Changes(); len(cs) != 0 {
		t.Errorf("tras deshacer quedan cambios: %v", cs)
	}
}

func TestRepoWithoutCommits(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "x.txt"), "x\n")
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "y.txt"), "y\n")
	cs, _ := snap.Changes()
	if len(cs) != 1 || cs[0].Status != 'A' {
		t.Fatalf("cambios = %v", cs)
	}
}

func TestIgnoresBatutaRuns(t *testing.T) {
	dir := repo(t)
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	runFile := filepath.Join(dir, ".batuta", "runs", "20261218-demo", "plan.md")
	write(t, runFile, "# Plan\n")
	if cs, err := snap.Changes(); err != nil || len(cs) != 0 {
		t.Fatalf(".batuta/runs no debe aparecer como cambio: %v %v", cs, err)
	}
	write(t, filepath.Join(dir, "code.go"), "package main\n")
	cs, err := snap.Changes()
	if err != nil || len(cs) != 1 || cs[0].Path != "code.go" {
		t.Fatalf("solo debe aparecer code.go: %v %v", cs, err)
	}
	if _, err := snap.Restore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(runFile); err != nil {
		t.Fatal("/deshacer no debe borrar .batuta/runs")
	}
}

func TestHeadSnapshotDiff(t *testing.T) {
	dir := repo(t)
	write(t, filepath.Join(dir, "a.txt"), "uno\nDOS\n")
	write(t, filepath.Join(dir, "nuevo.txt"), "hola\n")
	s, err := HeadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Diff()
	if err != nil || !strings.Contains(d, "+DOS") || !strings.Contains(d, "nuevo.txt") {
		t.Fatalf("debe incluir lo modificado y lo nuevo: %v\n%s", err, d)
	}
	// Repo sin commits: todo lo que hay es "nuevo".
	empty := t.TempDir()
	run(t, empty, "init", "-q")
	write(t, filepath.Join(empty, "x.txt"), "x\n")
	s, err = HeadSnapshot(empty)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := s.Diff(); err != nil || !strings.Contains(d, "x.txt") {
		t.Fatalf("sin commits: %v\n%s", err, d)
	}
}

// La IA convirtió un archivo en carpeta (a.txt → a.txt/x): /deshacer lo recupera.
func TestRestoreFileBecameDir(t *testing.T) {
	dir := repo(t)
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "a.txt"))
	write(t, filepath.Join(dir, "a.txt", "x"), "nuevo\n")
	if _, err := snap.Restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "uno\ndos\n" {
		t.Fatalf("a.txt = %q", b)
	}
}

func TestRestoreFiles(t *testing.T) {
	dir := repo(t)
	write(t, filepath.Join(dir, "con espacio.txt"), "orig\n")
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "a.txt"), "cambiado\n")
	os.Remove(filepath.Join(dir, "b.txt")) // borrado ('D')
	write(t, filepath.Join(dir, "con espacio.txt"), "editado\n")
	write(t, filepath.Join(dir, "nuevo.txt"), "hola\n")

	touched, missing, err := snap.RestoreFiles([]string{"a.txt", "b.txt", "con espacio.txt", "nuevo.txt", "typo.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(touched) != 4 {
		t.Fatalf("touched = %v", touched)
	}
	if len(missing) != 1 || missing[0] != "typo.txt" {
		t.Fatalf("missing = %v, quiero [typo.txt]", missing)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "uno\ndos\n" {
		t.Fatalf("a.txt no restaurado: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err != nil {
		t.Fatal("b.txt borrado debería recuperarse")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "con espacio.txt")); string(b) != "orig\n" {
		t.Fatalf("con espacio.txt no restaurado: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "nuevo.txt")); !os.IsNotExist(err) {
		t.Fatal("nuevo.txt debía borrarse")
	}
	if _, _, err := snap.RestoreFiles([]string{"noexiste.txt"}); err == nil {
		t.Fatal("debería fallar si ninguno de los archivos cambió")
	}
}

func TestRestoreFilesFileBecameDir(t *testing.T) {
	dir := repo(t)
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "a.txt"))
	write(t, filepath.Join(dir, "a.txt", "x"), "nuevo\n")
	write(t, filepath.Join(dir, "b.txt"), "se queda\n")
	if _, _, err := snap.RestoreFiles([]string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "uno\ndos\n" {
		t.Fatalf("a.txt = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(b) != "se queda\n" {
		t.Fatalf("b.txt no debía tocarse: %q", b)
	}
}

func TestRestoreFilesDirBecameFile(t *testing.T) {
	dir := repo(t)
	write(t, filepath.Join(dir, "sub", "x.txt"), "dentro\n")
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(dir, "sub"))
	write(t, filepath.Join(dir, "sub"), "ahora archivo\n")
	if _, _, err := snap.RestoreFiles([]string{"sub/x.txt"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "sub", "x.txt")); string(b) != "dentro\n" {
		t.Fatalf("sub/x.txt = %q", b)
	}
}
