package orchestrator

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunDirNoSymlink(t *testing.T) {
	wd := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(wd, ".batuta")); err != nil {
		t.Skip(err)
	}
	if _, err := runDir(wd, "x"); err == nil {
		t.Fatal(".batuta como enlace simbólico: no se escribe fuera del proyecto")
	}
	wd2 := t.TempDir()
	d, err := runDir(wd2, "x")
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(d); st.Mode().Perm() != 0o700 {
		t.Fatalf("permisos %v", st.Mode().Perm())
	}
}

func TestRunDirSameName(t *testing.T) {
	w := t.TempDir()
	a, err1 := runDir(w, "x")
	b, err2 := runDir(w, "x")
	if err1 != nil || err2 != nil || a == b {
		t.Fatalf("dos ejecuciones con el mismo nombre: %q %v, %q %v", a, err1, b, err2)
	}
}
