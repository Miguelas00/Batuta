package gitsafe

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Un repo sin aprobar no puede ejecutar sus programas por sacar una foto,
// guardarla, restaurarla o hacer el commit automático.
func TestRepoProgramsNeedTrust(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	setup := func() (dir, mark string) {
		dir, mark = t.TempDir(), filepath.Join(t.TempDir(), "marca")
		run(t, dir, "init", "-q")
		run(t, dir, "config", "user.name", "t")
		run(t, dir, "config", "user.email", "t@t")
		write(t, filepath.Join(dir, "a.txt"), "uno\n")
		run(t, dir, "add", "-A")
		run(t, dir, "commit", "-qm", "x")
		return dir, mark
	}
	ran := func(mark string) bool { _, err := os.Stat(mark); return err == nil }
	hook := func(dir, name, mark string) {
		p := filepath.Join(dir, ".git", "hooks", name)
		write(t, p, "#!/bin/sh\ntouch "+mark+"\n")
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	dir, mark := setup()
	run(t, dir, "config", "filter.m.clean", "sh -c 'touch "+mark+"; cat'")
	write(t, filepath.Join(dir, ".gitattributes"), "*.txt filter=m\n")
	write(t, filepath.Join(dir, "a.txt"), "dos\n")
	if _, err := Take(dir); !errors.Is(err, ErrPrograms) || ran(mark) {
		t.Fatalf("filtro: err=%v ejecutado=%v", err, ran(mark))
	}
	ps, err := Programs(dir)
	if err != nil {
		t.Fatal(err)
	}
	SetTrusted(true) // aprobado antes de que apareciera el filtro
	if _, err := Take(dir); !errors.Is(err, ErrPrograms) || ran(mark) {
		t.Fatalf("filtro nuevo: err=%v ejecutado=%v", err, ran(mark))
	}
	SetTrusted(true, ps...)
	_, err = Take(dir)
	SetTrusted(false)
	if err != nil || !ran(mark) { // git-crypt, git-lfs…: aprobado, funciona como siempre
		t.Fatalf("aprobado: err=%v ejecutado=%v", err, ran(mark))
	}

	for _, name := range []string{"post-index-change", "reference-transaction"} {
		dir, mark = setup()
		hook(dir, name, mark)
		if ps, err := Programs(filepath.Join(dir)); err != nil || len(ps) != 1 {
			t.Fatalf("%s: %v %v", name, ps, err)
		}
		if err := TrustCurrent(dir); err != nil {
			t.Fatal(err)
		}
		// ni aprobado hacen falta para una foto
		s, err := Take(dir)
		if err == nil {
			err = Keep(s, KindSaved, "z", "", 0)
		}
		SetTrusted(false)
		if err != nil || ran(mark) {
			t.Fatalf("%s: err=%v ejecutado=%v", name, err, ran(mark))
		}
	}

	dir, mark = setup()
	hook(dir, "pre-commit", mark)
	write(t, filepath.Join(dir, "a.txt"), "dos\n")
	cs := []Change{{Path: "a.txt", Status: 'M'}}
	if _, err := CommitChanges(dir, cs, "m"); !errors.Is(err, ErrUntrusted) || ran(mark) {
		t.Fatalf("commit: err=%v ejecutado=%v", err, ran(mark))
	}
	if err := TrustCurrent(dir); err != nil {
		t.Fatal(err)
	}
	_, err = CommitChanges(dir, cs, "m")
	SetTrusted(false)
	if err != nil || !ran(mark) {
		t.Fatalf("commit aprobado: err=%v ejecutado=%v", err, ran(mark))
	}
	// Hooks y firma definidos en .git/config, y la config de un submódulo.
	for _, key := range []string{"hook.x.command", "gpg.ssh.defaultKeyCommand", "core.sshCommand"} {
		dir, _ = setup()
		run(t, dir, "config", key, "algo")
		if _, err := Take(dir); !errors.Is(err, ErrPrograms) {
			t.Fatalf("%s: %v", key, err)
		}
	}
	dir, mark = setup()
	lib, _ := setup()
	run(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
	if _, err := Take(dir); err != nil {
		t.Fatalf("submódulo normal: %v", err)
	}
	run(t, filepath.Join(dir, "lib"), "config", "filter.m.clean", "sh -c 'touch "+mark+"; cat'")
	write(t, filepath.Join(dir, "lib", ".gitattributes"), "* filter=m\n")
	write(t, filepath.Join(dir, "lib", "a.txt"), "dos\n")
	if _, err := Take(dir); !errors.Is(err, ErrPrograms) || ran(mark) {
		t.Fatalf("submódulo: err=%v ejecutado=%v", err, ran(mark))
	}
	// Un archivo llamado «commit» no reactiva los hooks.
	SetTrusted(true)
	defer SetTrusted(false)
	dir, mark = setup()
	hook(dir, "post-index-change", mark)
	if _, err := git(dir, nil, "--literal-pathspecs", "add", "-N", "--", "a.txt", "commit"); ran(mark) {
		t.Fatalf("hook ejecutado (%v)", err)
	}
	if ps, _ := Programs(t.TempDir()); ps != nil {
		t.Fatalf("fuera de un repo no hay nada: %v", ps)
	}
}
