package gitsafe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCommitChanges(t *testing.T) {
	SetTrusted(true)
	defer SetTrusted(false)
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	gitT(t, dir, "config", "user.name", "T")
	gitT(t, dir, "config", "user.email", "t@t")
	w := func(n, s string) { os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644) }
	w("ia.txt", "1\n")
	w("mio.txt", "1\n")
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-qm", "base")
	base := gitT(t, dir, "rev-parse", "HEAD")

	// Tú tienes algo en el índice antes de la edición.
	w("mio.txt", "2\n")
	gitT(t, dir, "add", "mio.txt")
	snap, _ := Take(dir)
	// La IA edita ia.txt y crea nuevo.txt.
	w("ia.txt", "2\n")
	w("nuevo.txt", "x\n")
	cs, _ := snap.Changes()
	if d, _ := snap.DirtyBefore(cs); len(d) != 0 {
		t.Fatalf("los archivos de la IA estaban limpios: %v", d)
	}
	h, err := CommitChanges(dir, cs, "cambio de la IA")
	if err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, dir, "show", "--name-only", "--format=", h); got != "ia.txt\nnuevo.txt" {
		t.Fatalf("el commit lleva: %q", got)
	}
	if st := gitT(t, dir, "status", "--porcelain"); st != "M  mio.txt" {
		t.Fatalf("lo tuyo debe seguir en el índice, sin más: %q", st)
	}

	// Deshacer: la rama vuelve atrás y lo tuyo sigue en el índice.
	if err := UndoCommit(dir, h); err != nil {
		t.Fatal(err)
	}
	if gitT(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("la rama no volvió atrás")
	}
	if _, err := snap.Restore(); err != nil {
		t.Fatal(err)
	}
	if st := gitT(t, dir, "status", "--porcelain"); st != "M  mio.txt" {
		t.Fatalf("tras deshacer: %q", st)
	}
	if UndoCommit(dir, h) != ErrHeadMoved {
		t.Fatal("si el último commit no es el de Batuta, no se toca")
	}

	// Un archivo que ya tenía cambios tuyos se detecta.
	w("ia.txt", "tuyo\n")
	snap2, _ := Take(dir)
	w("ia.txt", "de la IA\n")
	cs2, _ := snap2.Changes()
	if d, _ := snap2.DirtyBefore(cs2); len(d) != 1 || d[0] != "ia.txt" {
		t.Fatalf("debería detectar ia.txt: %v", d)
	}
}

// Si el commit falla en un repo sin ningún commit, los archivos nuevos no se
// quedan en el índice como «intent-to-add».
func TestCommitFailsWithoutHEAD(t *testing.T) {
	SetTrusted(true)
	defer SetTrusted(false)
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, filepath.Join(dir, ".git", "hooks", "pre-commit"), "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(dir, ".git", "hooks", "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := TrustCurrent(dir); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "nuevo.txt"), "x\n")
	if _, err := CommitChanges(dir, []Change{{Path: "nuevo.txt", Status: 'A'}}, "msg"); err == nil {
		t.Fatal("el commit debía fallar")
	}
	out, _ := exec.Command("git", "-C", dir, "ls-files").Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("quedó en el índice: %q", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "nuevo.txt")); err != nil {
		t.Fatal("el archivo del disco no debe tocarse")
	}
}

func TestDiffPathsOnlyThose(t *testing.T) {
	dir := repo(t)
	snap, _ := Take(dir)
	write(t, filepath.Join(dir, "a.txt"), "cambiado\n")
	write(t, filepath.Join(dir, ".env"), "CLAVE=secreta\n")
	after, _ := Take(dir)
	d, err := snap.DiffPaths(after, []Change{{Path: "a.txt", Status: 'M'}})
	if err != nil || !strings.Contains(d, "cambiado") || strings.Contains(d, "secreta") {
		t.Fatalf("diff: %v\n%s", err, d)
	}
}
