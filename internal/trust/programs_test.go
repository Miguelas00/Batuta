package trust

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestProgramsFoundAndBoundToTrust(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
		t.Skip("sin git")
	}
	write := func(p, s string) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names := func(dir string) (out []string) {
		t.Helper()
		ps, err := Programs(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			out = append(out, p.Tool+" "+filepath.ToSlash(p.Name))
		}
		slices.Sort(out)
		return out
	}
	write("sub/nota.txt", "x")
	write(".agents/skills/a/SKILL.md", "solo texto")
	if got := names(root); len(got) != 0 {
		t.Fatalf("sin programas: %v", got)
	}
	state := t.TempDir()
	if _, err := Trust(state, root); err != nil || !IsTrusted(state, root) {
		t.Fatal("debía quedar aprobado")
	}

	write("sub/.agents/hooks.json", "{}")
	write(".agent/mcp_config.json", "{}")
	write("otra/pl/hooks.json", "{}")
	write(".mcp.json", "{}")
	write(".claude/settings.json", "{}")
	if err := os.MkdirAll(filepath.Join(root, ".agents", "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "otra", "pl"), filepath.Join(root, ".agents", "plugins", "pl")); err != nil {
		t.Skip("sin enlaces simbólicos")
	}
	if err := os.Symlink(filepath.Join(root, ".agents"), filepath.Join(root, ".agents", "bucle")); err != nil {
		t.Fatal(err)
	}
	got := names(filepath.Join(root, "sub"))
	for _, want := range []string{"agy .agents/hooks.json", "agy ../.agent/mcp_config.json", "agy ../.agents/plugins/pl/hooks.json", "claude ../.mcp.json", "claude ../.claude/settings.json"} {
		if !slices.Contains(got, want) {
			t.Errorf("falta %q en %v", want, got)
		}
	}
	if IsTrusted(state, root) {
		t.Fatal("al aparecer programas hay que volver a aprobar")
	}
	if _, err := Trust(state, root); err != nil || !IsTrusted(state, root) {
		t.Fatal("debía aprobarse")
	}
	write("otra/pl/hooks.json", `{"x":1}`)
	if IsTrusted(state, root) {
		t.Fatal("al cambiar un hook hay que volver a aprobar")
	}
}

// Los hooks de commit también se enseñan y se vigilan entre sesiones.
func TestCommitHooksBoundToTrust(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
		t.Skip("sin git")
	}
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	put := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hook, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("#!/bin/sh\n")
	if ps, err := Programs(root); err != nil || len(ps) != 0 {
		t.Fatalf("sin aprobar no debe bloquear: %v %v", ps, err)
	}
	if files, err := Trust(state, root); err != nil || len(files) != 1 || !IsTrusted(state, root) {
		t.Fatalf("debe enseñarlo y aprobarlo: %v %v", files, err)
	}
	put("#!/bin/sh\nalgo\n")
	if IsTrusted(state, root) {
		t.Fatal("si cambia, hay que volver a aprobar")
	}
}
