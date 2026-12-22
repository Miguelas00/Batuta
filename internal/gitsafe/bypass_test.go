package gitsafe

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Maneras de esquivar la revisión de los programas del repositorio.
func TestProgramsBypass(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	defer SetTrusted(false)
	repo := func() string {
		dir := t.TempDir()
		run(t, dir, "init", "-q")
		run(t, dir, "config", "user.name", "t")
		run(t, dir, "config", "user.email", "t@t")
		write(t, filepath.Join(dir, "a.txt"), "uno\n")
		run(t, dir, "add", "-A")
		run(t, dir, "commit", "-qm", "x")
		return dir
	}
	found := func(name, dir string) {
		t.Helper()
		if ps, err := Programs(dir); err == nil && len(ps) == 0 {
			t.Errorf("%s: no se ha detectado nada", name)
		}
	}

	// Un submódulo (o el propio repo) cuyo core.worktree apunta a otro repo limpio.
	dir, clean := repo(), repo()
	run(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", repo(), "lib")
	lib := filepath.Join(dir, "lib")
	run(t, lib, "config", "filter.m.clean", "cat")
	run(t, lib, "config", "core.worktree", clean)
	found("submódulo con core.worktree", dir)
	dir = repo()
	run(t, dir, "config", "filter.m.clean", "cat")
	run(t, dir, "config", "core.worktree", clean)
	found("core.worktree", dir)

	// Lo mismo, apuntando a un repo limpio que lo contiene.
	outer := repo()
	dir = filepath.Join(outer, "dentro")
	run(t, outer, "init", "-q", dir)
	run(t, dir, "config", "filter.m.clean", "cat")
	run(t, dir, "config", "core.worktree", outer)
	found("core.worktree hacia arriba", dir)
	if ps, err := Programs(filepath.Join(outer)); err != nil || len(ps) != 0 {
		t.Errorf("repo limpio: %v %v", ps, err)
	}

	// Una carpeta de hooks cuyo nombre acaba en salto de línea.
	dir = repo()
	hooks := filepath.Join(t.TempDir(), "hooks\n")
	write(t, filepath.Join(hooks, "pre-commit"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(hooks, "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "config", "core.hooksPath", hooks)
	if hs, err := CommitHooks(dir); err == nil && len(hs) == 0 {
		t.Error("carpeta de hooks acabada en salto de línea: no se ha detectado")
	}

	// Un nombre de filtro que no es UTF-8 válido.
	dir = repo()
	t.Setenv("LC_ALL", "C.UTF-8")
	if err := exec.Command("git", "-C", dir, "config", "filter.m\xff.clean", "cat").Run(); err != nil {
		t.Fatal(err)
	}
	found("filtro con bytes no válidos", dir)

	// Un hook de commit que aparece o cambia después de aprobar.
	dir = repo()
	mark := filepath.Join(t.TempDir(), "marca")
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	put := func(s string) {
		write(t, hook, "#!/bin/sh\n"+s+"\n")
		if err := os.Chmod(hook, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("exit 0")
	if err := TrustCurrent(dir); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "a.txt"), "dos\n")
	cs := []Change{{Path: "a.txt", Status: 'M'}}
	if _, err := CommitChanges(dir, cs, "m"); err != nil {
		t.Fatalf("hook aprobado: %v", err)
	}
	put("touch " + mark)
	write(t, filepath.Join(dir, "a.txt"), "tres\n")
	_, err := CommitChanges(dir, cs, "m")
	if _, serr := os.Stat(mark); !errors.Is(err, ErrPrograms) || serr == nil {
		t.Fatalf("hook cambiado: err=%v ejecutado=%v", err, serr == nil)
	}
}
