package gitsafe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Con diff.external (p.ej. difftastic) el diff debe seguir siendo el normal, y
// los resultados de los planes nunca cuentan como cambios, tampoco en subcarpetas.
func TestExternalDiffAndNestedRuns(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := git(dir, botEnv, args...); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		t.Helper()
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	write("a.txt", "uno\n")
	run("add", "-A")
	run("commit", "-qm", "x")
	run("config", "diff.external", "echo EXTERNO")
	SetTrusted(true, "diff.external = echo EXTERNO")
	defer SetTrusted(false)
	s, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	write(".batuta/runs/1/plan.md", "x")
	write("sub/.batuta/runs/1/plan.md", "x")
	if cs, err := s.Changes(); err != nil || len(cs) != 0 {
		t.Fatalf("los resultados de planes no son cambios: %v %v", cs, err)
	}
	write("a.txt", "dos\n")
	write("sub/.batuta/config.yaml", "x")
	d, err := s.Diff()
	if err != nil || strings.Contains(d, "EXTERNO") || !strings.Contains(d, "+dos") || !strings.Contains(d, "config.yaml") {
		t.Fatalf("%v\n%s", err, d)
	}
}
