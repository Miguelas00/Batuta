package repomap

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuild(t *testing.T) {
	dir := t.TempDir()
	if Build(dir) != "" {
		t.Fatal("sin git no hay mapa")
	}
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	write(t, dir, "pkg/a.go", "package pkg\n\ntype Thing struct{}\n\nfunc (t *Thing) Do() {}\nfunc hidden() {}\nfunc Public() {}\n")
	write(t, dir, "pkg/a_test.go", "package pkg\nfunc TestX() {}\n")
	write(t, dir, "web/app.ts", "export function start() {}\nexport const VERSION = 1\n")
	write(t, dir, "svc/main.py", "class Api:\n    def inner(self): pass\ndef run():\n    pass\n")
	write(t, dir, "node_modules/x/i.js", "export function no() {}\n")
	write(t, dir, ".gitignore", "ignorado/\n")
	write(t, dir, "ignorado/b.go", "package b\nfunc No() {}\n")
	m := Build(dir)
	for _, want := range []string{"pkg/a.go: Thing, Do, Public", "web/app.ts: start, VERSION", "svc/main.py: Api, run"} {
		if !strings.Contains(m, want) {
			t.Errorf("falta %q en:\n%s", want, m)
		}
	}
	for _, no := range []string{"hidden", "a_test.go", "node_modules", "ignorado", "inner"} {
		if strings.Contains(m, no) {
			t.Errorf("sobra %q en:\n%s", no, m)
		}
	}
	if !strings.HasPrefix(Note(m), "[Mapa del proyecto") || Note("") != "" {
		t.Error("Note")
	}
}

func TestFitLimit(t *testing.T) {
	var lines []string
	for range 2000 {
		lines = append(lines, strings.Repeat("x", 40))
	}
	out, cut := fit(lines)
	if len(out) > MaxChars || !cut || !strings.Contains(out, "archivos más") {
		t.Fatalf("mapa de %d caracteres", len(out))
	}
}

func TestBuildFallsBackToPaths(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("sin git")
	}
	var b strings.Builder
	for i := range 12 {
		fmt.Fprintf(&b, "func FuncionConNombreLargoNumero%d() {}\n", i)
	}
	for i := range 300 {
		write(t, dir, fmt.Sprintf("p/f%03d.go", i), "package p\n"+b.String())
	}
	m := Build(dir)
	if strings.Contains(m, "FuncionConNombre") || !strings.Contains(m, "p/f299.go") || len(m) > MaxChars {
		t.Fatalf("si no caben las funciones, todas las rutas (%d caracteres):\n%.300s", len(m), m)
	}
}
