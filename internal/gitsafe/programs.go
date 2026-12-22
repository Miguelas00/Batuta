package gitsafe

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
)

// Un repositorio puede llevar programas en su propia configuración (.git/config
// o .git/hooks). `git clone` no los trae, pero un .zip o una carpeta copiada sí,
// y git los ejecuta al sacar una foto o al mirar el estado.

// ErrPrograms: el repo trae programas de git y el proyecto no está aprobado.
var ErrPrograms = errors.New("la configuración de git de este repositorio ejecuta programas y el proyecto no está aprobado: revísalo con `batuta confiar`")

var trusted atomic.Bool

// SetTrusted dice si el usuario aprobó el proyecto abierto (`batuta confiar`).
func SetTrusted(ok bool) { trusted.Store(ok) }

// Programs lista los programas que git ejecutaría por orden del propio
// repositorio de dir (no los de tu configuración global, p.ej. git-lfs).
func Programs(dir string) ([]string, error) {
	dir, err := Root(dir) // core.hooksPath relativo parte de la raíz
	if err != nil {
		return nil, nil
	}
	cmd := exec.Command("git", "config", "--show-scope", "-z", "--get-regexp",
		`^(filter\..*\.(clean|smudge|process)|core\.fsmonitor|gpg\.(.*\.)?program)$`)
	cmd.Dir = dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1 = no hay ninguna
		return nil, err
	}
	var ps []string
	f := strings.Split(string(out), "\x00") // ámbito, clave\nvalor, ámbito…
	for i := 0; i+1 < len(f); i += 2 {
		key, val, _ := strings.Cut(f[i+1], "\n")
		if (f[i] != "local" && f[i] != "worktree") || val == "" {
			continue
		}
		if key == "core.fsmonitor" && (val == "true" || val == "false") {
			continue // el monitor propio de git, no un programa del repo
		}
		ps = append(ps, key+" = "+val)
	}
	// Los hooks que saltan con solo leer el estado o guardar una foto.
	hooks, err := activeHooks(dir, "post-index-change", "reference-transaction")
	return append(ps, hooks...), err
}

// activeHooks: cuáles de esos hooks tiene el repositorio.
func activeHooks(dir string, names ...string) ([]string, error) {
	cmd := exec.Command("git", "rev-parse", "--git-path", "hooks")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(string(out), "\r\n")
	if !filepath.IsAbs(base) {
		base = filepath.Join(dir, base)
	}
	var hs []string
	for _, n := range names {
		st, err := os.Stat(filepath.Join(base, n))
		if err == nil && !st.IsDir() && (runtime.GOOS == "windows" || st.Mode()&0o111 != 0) {
			hs = append(hs, "hook "+n)
		}
	}
	return hs, nil
}

// checkPrograms falla si git ejecutaría programas de un repo sin aprobar.
func checkPrograms(dir string) error {
	if trusted.Load() {
		return nil
	}
	ps, err := Programs(dir)
	if err == nil && len(ps) > 0 {
		err = ErrPrograms
	}
	return err
}
