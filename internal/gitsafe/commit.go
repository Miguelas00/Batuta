package gitsafe

import (
	"errors"
	"strings"
)

// Commit automático (autocommit): solo los archivos que cambió la IA, en la
// rama actual, sin tocar lo que tengas en el índice. Nunca hace push.

// ErrHeadMoved: el último commit ya no es el de Batuta (hiciste otro después).
var ErrHeadMoved = errors.New("el último commit ya no es el de Batuta")

// ErrUntrusted: en un proyecto sin aprobar no se hacen commits automáticos.
var ErrUntrusted = errors.New("el proyecto no está aprobado (`batuta confiar`) y un commit ejecutaría sus hooks de git")

func paths(cs []Change) []string {
	ps := make([]string, 0, len(cs))
	for _, c := range cs {
		ps = append(ps, c.Path)
	}
	return ps
}

// headTree: árbol del último commit (o el vacío si aún no hay commits).
func headTree(root string) string {
	t, err := git(root, nil, "rev-parse", "--verify", "-q", "HEAD^{tree}")
	if err != nil || strings.TrimSpace(t) == "" {
		return emptyTree
	}
	return strings.TrimSpace(t)
}

// DirtyBefore: de los archivos cs, los que en la foto s ya tenían cambios sin
// commitear (tuyos, de antes de la edición). Un commit automático los mezclaría.
func (s Snapshot) DirtyBefore(cs []Change) ([]string, error) {
	return namesBetween(s.Root, headTree(s.Root), s.Tree, cs)
}

// ChangedSince: de los archivos cs, los que ahora son distintos de la foto
// after (p.ej. los tocaste a mano mientras se verificaba la edición).
func (s Snapshot) ChangedSince(after Snapshot, cs []Change) ([]string, error) {
	return namesBetween(s.Root, after.Tree, s.Tree, cs)
}

func namesBetween(root, a, b string, cs []Change) ([]string, error) {
	if len(cs) == 0 {
		return nil, nil
	}
	s := Snapshot{Root: root}
	args := append([]string{"--literal-pathspecs", "diff", "--name-only", "--no-renames", "-z", a, b, "--"}, paths(cs)...)
	out, err := git(s.Root, nil, args...)
	if err != nil {
		return nil, err
	}
	var dirty []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			dirty = append(dirty, p)
		}
	}
	return dirty, nil
}

// CommitChanges hace un commit con solo los archivos cs tal como están ahora
// (git commit --only: lo demás que tengas en el índice no entra). Usa tu
// identidad y tus hooks de git. Devuelve el hash del commit.
func CommitChanges(root string, cs []Change, msg string) (string, error) {
	if len(cs) == 0 {
		return "", errors.New("no hay cambios")
	}
	// Un commit ejecuta los hooks y la firma que diga el repo.
	if !current().ok {
		return "", ErrUntrusted
	}
	if err := checkPrograms(root); err != nil {
		return "", err
	}
	hs, err := commitHooks(root)
	if err != nil {
		return "", err
	}
	if err := checkApproved(hs); err != nil {
		return "", err
	}
	var added []string
	for _, c := range cs {
		if c.Status == 'A' {
			added = append(added, c.Path)
		}
	}
	if len(added) > 0 { // git commit --only no acepta archivos que git aún no conoce
		if _, err := git(root, nil, append([]string{"--literal-pathspecs", "add", "-N", "--"}, added...)...); err != nil {
			return "", err
		}
	}
	args := append([]string{"--literal-pathspecs", "commit", "-q", "--only", "-m", msg, "--"}, paths(cs)...)
	if _, err := git(root, nil, args...); err != nil {
		if len(added) > 0 { // deja el índice como estaba
			if _, rerr := git(root, nil, append([]string{"--literal-pathspecs", "reset", "-q", "--"}, added...)...); rerr != nil {
				// Sin ningún commit no hay HEAD al que volver: sacarlos del índice
				// (el archivo del disco no se toca).
				_, _ = git(root, nil, append([]string{"--literal-pathspecs", "rm", "-q", "--cached", "--"}, added...)...)
			}
		}
		return "", err
	}
	h, err := git(root, nil, "rev-parse", "HEAD")
	if h = strings.TrimSpace(h); err == nil && h == "" {
		err = errors.New("commit hecho, pero no pude leer su hash")
	}
	return h, err
}

// UndoCommit quita el commit automático si sigue siendo el último: la rama
// vuelve al commit anterior y el índice de esos archivos también. Los archivos
// del disco no cambian (eso lo hace Restore).
func UndoCommit(root, commit string) error {
	head, err := git(root, nil, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(head) != commit {
		return ErrHeadMoved
	}
	parent, err := git(root, nil, "rev-parse", "--verify", "-q", commit+"^")
	if err != nil {
		return errors.New("es el primer commit del repositorio: quítalo a mano")
	}
	if _, err := git(root, nil, "update-ref", "-m", "batuta: deshacer commit automático", "HEAD", strings.TrimSpace(parent), commit); err != nil {
		return err
	}
	out, err := git(root, nil, "diff", "--name-only", "--no-renames", "-z", strings.TrimSpace(parent), commit)
	if err != nil {
		return err
	}
	var ps []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		return nil
	}
	_, err = git(root, nil, append([]string{"--literal-pathspecs", "reset", "-q", "--"}, ps...)...)
	return err
}
