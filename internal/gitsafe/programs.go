package gitsafe

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
)

// Un repositorio puede llevar programas en su propia configuración (.git/config
// o .git/hooks). `git clone` no los trae, pero un .zip o una carpeta copiada sí,
// y git los ejecuta al sacar una foto o al mirar el estado.

// ErrPrograms: el repo trae programas de git y el proyecto no está aprobado.
var ErrPrograms = errors.New("la configuración de git de este repositorio ejecuta programas que no has aprobado: revísalos con `batuta confiar`")

// approval: lo que aprobó el usuario para el proyecto abierto. Se guarda la lista
// y no solo un sí: un programa que aparezca después no está aprobado.
type approval struct {
	ok       bool
	programs []string
}

var approved atomic.Pointer[approval]

// SetTrusted dice si el usuario aprobó el proyecto abierto (`batuta confiar`) y
// con qué programas (los de Programs).
func SetTrusted(ok bool, programs ...string) { approved.Store(&approval{ok, programs}) }

// TrustCurrent aprueba los programas y los hooks de commit que hay ahora en dir.
// Si alguno cambia o aparece otro, deja de valer.
func TrustCurrent(dir string) error {
	ps, err := Programs(dir)
	if err != nil {
		return err
	}
	hs, err := CommitHooks(dir)
	if err != nil {
		return err
	}
	SetTrusted(true, append(ps, hs...)...)
	return nil
}

// CommitHooks: los hooks que ejecutaría un commit, con el hash de su contenido.
func CommitHooks(dir string) ([]string, error) {
	root, err := Root(dir)
	if err != nil {
		return nil, nil
	}
	return activeHooks(root, "pre-commit", "prepare-commit-msg", "commit-msg", "post-commit", "pre-auto-gc", "post-rewrite")
}

func current() approval {
	if a := approved.Load(); a != nil && a.ok {
		return *a
	}
	return approval{}
}

// programKeys: opciones de git que son programas y que se ejecutan (o pueden
// hacerlo) al añadir, mirar el estado, hacer un commit o pedir un objeto que
// falta en un clon parcial. Comprobado con git 2.56.
var programKeys = regexp.MustCompile(`(?s)^(filter\..*\.(clean|smudge|process)|hook\..*\.command|core\.(fsmonitor|sshcommand|gitproxy|askpass)` +
	`|gc\.recentobjectshook|gpg\.(.*\.)?(program|defaultkeycommand)|credential\.(.*\.)?helper|remote\..*\.(uploadpack|vcs)|protocol\.(.*\.)?allow` +
	`|diff\.(external|.*\.(command|textconv)))$`)

// Programs lista los programas que git ejecutaría por orden del propio
// repositorio de dir o de sus submódulos (no los de tu configuración global,
// p.ej. git-lfs).
func Programs(dir string) ([]string, error) {
	root, err := Root(dir) // core.hooksPath relativo parte de la raíz
	if err != nil {
		return nil, nil
	}
	if !sameRepo(root, dir) { // core.worktree lleva a otra carpeta: se revisaría otro repo
		return nil, fmt.Errorf("la configuración de git de esta carpeta apunta a otra (core.worktree = %q)", root)
	}
	return programsIn(root, "", map[string]bool{})
}

func programsIn(root, prefix string, seen map[string]bool) ([]string, error) {
	if seen[root] {
		return nil, nil
	}
	seen[root] = true
	cmd := exec.Command("git", "config", "--show-scope", "-z", "--list")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var ps []string
	f := strings.Split(string(out), "\x00") // ámbito, clave\nvalor, ámbito…
	for i := 0; i+1 < len(f); i += 2 {
		key, val, _ := strings.Cut(f[i+1], "\n")
		if (f[i] != "local" && f[i] != "worktree") || val == "" || !programKeys.MatchString(key) { // se filtra aquí: el regexp de git depende del idioma
			continue
		}
		if key == "core.fsmonitor" && (val == "true" || val == "false") {
			continue // el monitor propio de git, no un programa del repo
		}
		ps = append(ps, prefix+key+" = "+val)
	}
	// Los hooks que saltan con solo leer el estado o guardar una foto.
	hooks, err := activeHooks(root, "post-index-change", "reference-transaction")
	if err != nil {
		return nil, err
	}
	for _, h := range hooks {
		ps = append(ps, prefix+h)
	}
	// «git add» y «git status» entran en los submódulos, que tienen su propia config.
	subs, err := submodules(root)
	if err != nil {
		return nil, err
	}
	for _, rel := range subs {
		sub := filepath.Join(root, rel)
		if _, err := os.Lstat(filepath.Join(sub, ".git")); err != nil {
			continue // sin descargar
		}
		sroot, err := Root(sub)
		if err != nil || !within(sroot, sub) || !within(sub, sroot) || !sameRepo(sroot, sub) { // tiene que ser él mismo, no otro repo
			return nil, fmt.Errorf("no pude revisar el submódulo %q", rel)
		}
		more, err := programsIn(sroot, prefix+filepath.ToSlash(rel)+": ", seen)
		if err != nil {
			return nil, err
		}
		ps = append(ps, more...)
	}
	return ps, nil
}

// submodules: rutas de los submódulos del índice y del último commit.
func submodules(root string) ([]string, error) {
	idx, err := git(root, nil, "ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	// Sin descargar lo que falte en un clon parcial: la descarga ejecuta los
	// programas del repo, que aún se están revisando.
	head, err := git(root, []string{"GIT_NO_LAZY_FETCH=1"}, "ls-tree", "-r", "-z", "HEAD")
	if err != nil {
		if _, noHead := git(root, nil, "show-ref", "--head", "--verify", "-q", "HEAD"); noHead == nil {
			return nil, err // hay commits, pero no se pueden leer
		}
		head = "" // sin commits
	}
	var out []string
	for _, l := range strings.Split(idx+head, "\x00") {
		if _, p, ok := strings.Cut(l, "\t"); ok && strings.HasPrefix(l, "160000 ") && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// sameRepo: git usa el mismo repositorio (la misma carpeta .git) desde a y desde b.
func sameRepo(a, b string) bool {
	ga, err1 := git(a, nil, "rev-parse", "--absolute-git-dir")
	gb, err2 := git(b, nil, "rev-parse", "--absolute-git-dir")
	return err1 == nil && err2 == nil && ga == gb
}

// within: path es root o está dentro (resolviendo enlaces).
func within(root, path string) bool {
	r, err1 := filepath.EvalSymlinks(root)
	p, err2 := filepath.EvalSymlinks(path)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(r, p)
	return err == nil && filepath.IsLocal(rel)
}

// activeHooks: cuáles de esos hooks tiene el repositorio.
func activeHooks(dir string, names ...string) ([]string, error) {
	cmd := exec.Command("git", "rev-parse", "--git-path", "hooks")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	base := oneLine(string(out))
	if !filepath.IsAbs(base) {
		base = dir + string(filepath.Separator) + base // sin filepath.Join: «enlace/..» no es la misma carpeta
	}
	var hs []string
	for _, n := range names {
		p := base + string(filepath.Separator) + n
		st, err := os.Stat(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err // ante la duda, no se da por revisado
		}
		if err == nil && !st.IsDir() && (runtime.GOOS == "windows" || st.Mode()&0o111 != 0) {
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			hs = append(hs, fmt.Sprintf("hook %s: %s (sha256 %x)", n, p, sha256.Sum256(b)))
		}
	}
	return hs, nil
}

// checkPrograms falla si git ejecutaría programas del repo que no están aprobados.
func checkPrograms(dir string) error {
	ps, err := Programs(dir)
	if err != nil {
		return err
	}
	return checkApproved(ps)
}

func checkApproved(ps []string) error {
	ok := current().programs
	for _, p := range ps {
		if !slices.Contains(ok, p) {
			return ErrPrograms
		}
	}
	return nil
}
