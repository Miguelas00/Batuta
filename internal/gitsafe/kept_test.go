package gitsafe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeepListRestore(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("uno\n"), 0o644)
	s, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Keep(s, KindSaved, "antes", "antes del cambio", 1); err != nil {
		t.Fatal(err)
	}
	if Keep(s, KindSaved, "../mal", "", 0) == nil || Keep(s, KindSaved, "x.lock", "", 0) == nil {
		t.Fatal("nombres no válidos")
	}
	os.WriteFile(f, []byte("dos\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("nuevo\n"), 0o644)

	k, err := Find(dir, KindSaved, "antes")
	if err != nil || k.Label != "antes del cambio" || k.Files != 1 || k.Snap.Tree != s.Tree {
		t.Fatalf("Find: %+v %v", k, err)
	}
	if _, err := k.Snap.Restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "uno\n" {
		t.Fatalf("no volvió: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("el archivo nuevo debería borrarse")
	}
	// No crea ramas ni toca el historial.
	if out, _ := exec.Command("git", "-C", dir, "branch", "--list").Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("no debe crear ramas: %s", out)
	}
	if err := Drop(dir, KindSaved, "antes"); err != nil {
		t.Fatal(err)
	}
	if _, err := Find(dir, KindSaved, "antes"); err != ErrNoSaved {
		t.Fatalf("tras borrar: %v", err)
	}
}

func TestTrim(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o644)
	s, _ := Take(dir)
	for _, n := range []string{"auto-1", "auto-2", "auto-3", "mio"} {
		if err := Keep(s, KindSaved, n, "", 0); err != nil {
			t.Fatal(err)
		}
	}
	Trim(dir, KindSaved, "auto-", 2)
	ks, _ := List(dir, KindSaved)
	var names []string
	for _, k := range ks {
		names = append(names, k.Name)
	}
	if got := strings.Join(names, ","); got != "auto-2,auto-3,mio" {
		t.Fatalf("quedan %s", got)
	}
}

func TestAccentedPaths(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	os.WriteFile(filepath.Join(dir, "práctica.md"), []byte("uno\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "*.md"), []byte("glob\n"), 0o644)
	s, _ := Take(dir)
	os.WriteFile(filepath.Join(dir, "práctica.md"), []byte("dos\ntres\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "*.md"), []byte("cambiado\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "año nuevo.txt"), []byte("x\n"), 0o644)
	cs, err := s.Changes()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Change{}
	for _, c := range cs {
		got[c.Path] = c
	}
	if c := got["práctica.md"]; c.Status != 'M' || c.Added != 2 || c.Deleted != 1 {
		t.Fatalf("práctica.md: %+v (todas: %+v)", c, cs)
	}
	if got["año nuevo.txt"].Status != 'A' || got["*.md"].Status != 'M' {
		t.Fatalf("rutas: %+v", cs)
	}
	if _, err := s.Restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "práctica.md")); string(b) != "uno\n" {
		t.Fatalf("no se restauró: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "año nuevo.txt")); !os.IsNotExist(err) {
		t.Fatal("el archivo nuevo con ñ debería borrarse")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "*.md")); string(b) != "glob\n" {
		t.Fatalf("*.md: %q", b)
	}
	if err := Keep(s, KindSaved, "x", "dos\nlíneas\x01raras", 0); err != nil {
		t.Fatal(err)
	}
	if k, _ := Find(dir, KindSaved, "x"); k.Label != "dos líneas raras" {
		t.Fatalf("etiqueta: %q", k.Label)
	}
}
