// Package gitsafe es la red de seguridad de las ediciones: antes de dejar que
// una IA toque tu código se guarda una "foto" del proyecto (un árbol de git,
// incluyendo archivos nuevos sin añadir), y después se puede ver qué cambió
// (/diff) y volver atrás (/deshacer).
//
// No toca tu índice, ni tus ramas, ni tu historial: la foto usa un índice
// temporal y solo deja objetos sueltos en .git (que git limpia solo).
package gitsafe

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// ErrNotRepo: la carpeta no está dentro de un repositorio git.
var ErrNotRepo = errors.New("la carpeta no es un repositorio git")

// Change es un archivo que cambió entre la foto y ahora.
type Change struct {
	Status  byte // 'A' nuevo, 'M' modificado, 'D' borrado
	Path    string
	Added   int
	Deleted int
}

// Snapshot es la foto del proyecto antes de una edición.
type Snapshot struct {
	Root string // raíz del repositorio
	Tree string // hash del árbol
}

// subcommand: el primer argumento que no es una opción (un archivo puede
// llamarse «commit», así que no vale con buscarlo entre los argumentos).
func subcommand(args []string) string {
	if i := slices.IndexFunc(args, func(a string) bool { return !strings.HasPrefix(a, "-") }); i >= 0 {
		return args[i]
	}
	return ""
}

func git(dir string, env []string, args ...string) (string, error) {
	// Sin fsmonitor: es un programa que elige la configuración del repositorio.
	// Ni entrar en repos anidados al hacer un diff: usaría la configuración de ellos.
	base := []string{"-c", "core.fsmonitor=false", "-c", "diff.submodule=short"}
	if !current().ok || subcommand(args) != "commit" { // tus hooks solo hacen falta al hacer un commit
		base = append(base, "-c", "core.hooksPath="+os.DevNull)
	}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Dir = dir
	// Nunca descargar lo que falte en un clon parcial: usaría los programas del repo.
	cmd.Env = append(append(os.Environ(), "GIT_NO_LAZY_FETCH=1"), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Root devuelve la raíz del repositorio que contiene dir.
func Root(dir string) (string, error) {
	out, err := git(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", ErrNotRepo
	}
	return oneLine(out), nil
}

// oneLine quita solo el salto de línea que añade git: una ruta puede acabar en
// espacio, y recortar de más llevaría a revisar otra carpeta.
func oneLine(s string) string {
	s = strings.TrimSuffix(s, "\n")
	if runtime.GOOS == "windows" {
		s = strings.TrimSuffix(s, "\r")
	}
	return s
}

// IsRepo dice si dir está dentro de un repositorio git.
func IsRepo(dir string) bool {
	_, err := Root(dir)
	return err == nil
}

// Take saca una foto del proyecto tal como está ahora (respeta .gitignore).
func Take(dir string) (Snapshot, error) {
	root, err := Root(dir)
	if err != nil {
		return Snapshot{}, err
	}
	if err := checkPrograms(root); err != nil { // «git add» ejecuta los filtros del repo
		return Snapshot{}, err
	}
	tmp, err := os.MkdirTemp("", "batuta-idx-")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	_, _ = git(root, env, "read-tree", "HEAD") // sin commits todavía: se ignora el error
	if _, err := git(root, env, "add", "-A", "--", ".", ":(exclude,glob)**/.batuta/runs/**"); err != nil {
		return Snapshot{}, err
	}
	tree, err := git(root, env, "write-tree")
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Root: root, Tree: strings.TrimSpace(tree)}, nil
}

// emptyTree es el árbol vacío de git (para repos sin commits).
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// HeadSnapshot es una "foto" del último commit: con Diff() da todo lo que no
// está commiteado (incluidos archivos nuevos), p.ej. para revisar cambios propios.
func HeadSnapshot(dir string) (Snapshot, error) {
	root, err := Root(dir)
	if err != nil {
		return Snapshot{}, err
	}
	tree, err := git(root, nil, "rev-parse", "--verify", "-q", "HEAD^{tree}")
	if err != nil || strings.TrimSpace(tree) == "" {
		return Snapshot{Root: root, Tree: emptyTree}, nil
	}
	return Snapshot{Root: root, Tree: strings.TrimSpace(tree)}, nil
}

// Changes lista lo que cambió desde la foto.
func (s Snapshot) Changes() ([]Change, error) {
	now, err := Take(s.Root)
	if err != nil {
		return nil, err
	}
	return s.ChangesTo(now)
}

// ChangesTo es Changes contra una foto concreta (para que la lista de cambios
// y el diff salgan del mismo momento).
func (s Snapshot) ChangesTo(now Snapshot) ([]Change, error) {
	if now.Tree == s.Tree {
		return nil, nil
	}
	// -z: rutas tal cual, sin comillas ni escapes octales (práctica.md, "a b").
	names, err := git(s.Root, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--name-status", "-z", s.Tree, now.Tree)
	if err != nil {
		return nil, err
	}
	var out []Change
	idx := map[string]int{}
	f := strings.Split(names, "\x00")
	for i := 0; i+1 < len(f); i += 2 { // estado, ruta, estado, ruta…
		st, p := f[i], f[i+1]
		if st == "" {
			continue
		}
		idx[p] = len(out)
		out = append(out, Change{Status: st[0], Path: p})
	}
	nums, err := git(s.Root, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--numstat", "-z", s.Tree, now.Tree)
	if err == nil {
		for _, l := range strings.Split(nums, "\x00") {
			f := strings.SplitN(strings.TrimLeft(l, "\n"), "\t", 3)
			if len(f) != 3 {
				continue
			}
			if i, ok := idx[f[2]]; ok {
				out[i].Added, _ = strconv.Atoi(f[0]) // "-" en binarios → 0
				out[i].Deleted, _ = strconv.Atoi(f[1])
			}
		}
	}
	return out, nil
}

// DiffWithout es Diff sin los archivos exclude (p.ej. los que tienen claves).
func (s Snapshot) DiffWithout(exclude []string) (string, error) {
	if len(exclude) == 0 {
		return s.Diff()
	}
	now, err := Take(s.Root)
	if err != nil {
		return "", err
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--color=never", s.Tree, now.Tree, "--", "."}
	for _, p := range exclude {
		args = append(args, ":(exclude,literal)"+p)
	}
	return git(s.Root, nil, args...)
}

// Diff devuelve el diff completo (unificado) desde la foto hasta ahora.
func (s Snapshot) Diff() (string, error) {
	now, err := Take(s.Root)
	if err != nil {
		return "", err
	}
	return git(s.Root, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--color=never", s.Tree, now.Tree)
}

// DiffPaths es el diff entre la foto y to, solo de las rutas de cs (lo que
// tocó la IA). Nada de lo demás del árbol (p.ej. un .env que creó un test).
func (s Snapshot) DiffPaths(to Snapshot, cs []Change) (string, error) {
	if len(cs) == 0 {
		return "", nil
	}
	args := append([]string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--color=never", s.Tree, to.Tree, "--"}, paths(cs)...)
	return git(s.Root, nil, args...)
}

// Restore devuelve el proyecto al estado de la foto: borra lo nuevo y
// recupera lo modificado o borrado. Devuelve las rutas tocadas.
func (s Snapshot) Restore() ([]string, error) {
	changes, err := s.Changes()
	if err != nil {
		return nil, err
	}
	return restoreChanges(s.Root, s.Tree, changes)
}

// RestoreFiles devuelve solo los archivos indicados (rutas relativas a la raíz
// del repo) al estado de la foto, dejando el resto del proyecto como está.
// Devuelve las rutas restauradas y las que no habían cambiado (missing).
func (s Snapshot) RestoreFiles(only []string) (restored, missing []string, err error) {
	changes, err := s.Changes()
	if err != nil {
		return nil, nil, err
	}
	selected, missing := SelectChanges(changes, only)
	if len(selected) == 0 {
		return nil, missing, fmt.Errorf("ninguno de esos archivos cambió desde la foto")
	}
	restored, err = restoreChanges(s.Root, s.Tree, selected)
	return restored, missing, err
}

// SelectChanges filtra changes por las rutas pedidas (normalizadas a slash) y
// devuelve los cambios que encajan y las rutas que no estaban en changes.
// Si un archivo pedido se convirtió en carpeta (a → a/x), incluye también los
// archivos nuevos dentro de esa carpeta para que `git restore` pueda recuperarlo.
func SelectChanges(changes []Change, only []string) (selected []Change, missing []string) {
	byPath := make(map[string]Change, len(changes))
	for _, c := range changes {
		byPath[filepath.ToSlash(c.Path)] = c
	}
	seen := map[string]bool{}
	var needPaths []string
	for _, raw := range only {
		p := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(raw)), "./")
		if p == "" || p == "." {
			continue
		}
		if c, ok := byPath[p]; ok {
			if !seen[p] {
				seen[p] = true
				selected = append(selected, c)
				if c.Status != 'A' {
					needPaths = append(needPaths, p)
				}
			}
		} else {
			missing = append(missing, raw)
		}
	}
	if len(needPaths) > 0 {
		for _, c := range changes {
			if c.Status != 'A' {
				continue
			}
			cp := filepath.ToSlash(c.Path)
			if seen[cp] {
				continue
			}
			for _, p := range needPaths {
				// archivo → carpeta (p/x) o carpeta → archivo (cp es padre de p).
				if strings.HasPrefix(cp, p+"/") || strings.HasPrefix(p, cp+"/") {
					seen[cp] = true
					selected = append(selected, c)
					break
				}
			}
		}
	}
	return selected, missing
}

func restoreChanges(root, tree string, changes []Change) ([]string, error) {
	var touched []string
	// Dos pasadas: primero se borra lo nuevo y luego se recupera lo demás. Así,
	// si la IA convirtió un archivo en carpeta (a → a/b), «a» se puede restaurar.
	for _, c := range changes {
		if c.Status != 'A' {
			continue
		}
		full := filepath.Join(root, c.Path)
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return touched, err
		}
		removeEmptyParents(root, filepath.Dir(full))
		touched = append(touched, c.Path)
	}
	for _, c := range changes {
		if c.Status == 'A' {
			continue
		}
		if _, err := git(root, nil, "--literal-pathspecs", "restore", "--source="+tree, "--worktree", "--", c.Path); err != nil {
			return touched, err
		}
		touched = append(touched, c.Path)
	}
	return touched, nil
}

// removeEmptyParents borra carpetas que se quedaron vacías (sin salir de root).
func removeEmptyParents(root, dir string) {
	for dir != root && strings.HasPrefix(dir, root) {
		if err := os.Remove(dir); err != nil { // falla si no está vacía
			return
		}
		dir = filepath.Dir(dir)
	}
}

// Totals suma líneas añadidas y borradas.
func Totals(cs []Change) (added, deleted int) {
	for _, c := range cs {
		added += c.Added
		deleted += c.Deleted
	}
	return
}
