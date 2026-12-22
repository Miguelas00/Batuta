package gitsafe

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Miguelas00/Batuta/internal/safetext"
)

// Las fotos que se guardan (con /guardar y la pila de /deshacer) se apuntan
// con referencias propias de Batuta (refs/batuta/<tipo>/<nombre>), que no son
// ramas ni etiquetas: no salen en `git branch` ni se suben con `git push`, y
// gracias a ellas git no borra las fotos al limpiar. Cada una es un commit
// suelto (sin padre) con el árbol de la foto; tu historial no cambia.

const refBase = "refs/batuta/"

// Tipos de fotos guardadas.
const (
	KindSaved = "guardados" // /guardar
	KindUndo  = "deshacer"  // pila de /deshacer (sobrevive al cerrar Batuta)
)

// ErrNoSaved: no hay ninguna foto guardada con ese nombre.
var ErrNoSaved = errors.New("no hay ninguna foto guardada con ese nombre")

// botEnv: autor de los commits de las fotos (no depende de tu git config).
var botEnv = []string{"GIT_AUTHOR_NAME=Batuta", "GIT_AUTHOR_EMAIL=batuta@localhost",
	"GIT_COMMITTER_NAME=Batuta", "GIT_COMMITTER_EMAIL=batuta@localhost"}

// Kept es una foto guardada.
type Kept struct {
	Name  string
	Label string
	Files int
	// Commit: commit automático hecho tras esta edición ("" si no hubo).
	Commit string
	Time   time.Time
	Snap   Snapshot
}

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,59}$`)

// ValidName dice si name sirve como nombre de una foto guardada.
func ValidName(name string) bool {
	return validName.MatchString(name) && !strings.Contains(name, "..") && !strings.HasSuffix(name, ".lock")
}

// Keep guarda la foto s con un nombre (sobrescribe la que tuviera ese nombre).
func Keep(s Snapshot, kind, name, label string, files int) error {
	return KeepCommit(s, kind, name, label, files, "")
}

// KeepCommit es Keep apuntando además el commit automático de la edición.
func KeepCommit(s Snapshot, kind, name, label string, files int, commit string) error {
	if !ValidName(name) {
		return fmt.Errorf("nombre no válido: %q (usa letras, números, «-», «_» o «.»)", name)
	}
	// Una sola línea y sin los separadores que usa List.
	label = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == 0 || r == 1 {
			return ' '
		}
		return r
	}, label)
	if label = strings.TrimSpace(label); label == "" {
		label = name
	}
	msg := fmt.Sprintf("%s\n\narchivos: %d\n", label, files)
	if commit != "" {
		msg += "commit: " + commit + "\n"
	}
	commit, err := git(s.Root, botEnv, "commit-tree", s.Tree, "-m", msg)
	if err != nil {
		return err
	}
	_, err = git(s.Root, nil, "update-ref", refBase+kind+"/"+name, strings.TrimSpace(commit))
	return err
}

// List devuelve las fotos guardadas de un tipo, de la más antigua a la más nueva.
func List(dir, kind string) ([]Kept, error) {
	root, err := Root(dir)
	if err != nil {
		return nil, err
	}
	out, err := git(root, nil, "for-each-ref", "--format=%(refname:lstrip=3)%00%(committerdate:unix)%00%(tree)%00%(contents)%01",
		refBase+kind+"/")
	if err != nil {
		return nil, err
	}
	var ks []Kept
	for _, rec := range strings.Split(out, "\x01") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x00", 4)
		if len(f) < 4 || f[0] == "" {
			continue
		}
		unix, _ := strconv.ParseInt(f[1], 10, 64)
		subject, body, _ := strings.Cut(strings.TrimSpace(f[3]), "\n")
		k := Kept{Name: f[0], Label: safetext.Clean(subject), Time: time.Unix(unix, 0), Snap: Snapshot{Root: root, Tree: f[2]}}
		for _, l := range strings.Split(body, "\n") {
			l = strings.TrimSpace(l)
			if v, ok := strings.CutPrefix(l, "archivos: "); ok {
				k.Files, _ = strconv.Atoi(v)
			} else if v, ok := strings.CutPrefix(l, "commit: "); ok {
				k.Commit = v
			}
		}
		ks = append(ks, k)
	}
	sort.SliceStable(ks, func(i, j int) bool {
		if !ks[i].Time.Equal(ks[j].Time) {
			return ks[i].Time.Before(ks[j].Time)
		}
		return ks[i].Name < ks[j].Name
	})
	return ks, nil
}

// Find busca una foto guardada por su nombre.
func Find(dir, kind, name string) (Kept, error) {
	ks, err := List(dir, kind)
	if err != nil {
		return Kept{}, err
	}
	for _, k := range ks {
		if k.Name == name {
			return k, nil
		}
	}
	return Kept{}, ErrNoSaved
}

// Drop borra una foto guardada (la referencia; git limpiará la foto más tarde).
func Drop(dir, kind, name string) error {
	if !ValidName(name) {
		return ErrNoSaved
	}
	root, err := Root(dir)
	if err != nil {
		return err
	}
	_, err = git(root, nil, "update-ref", "-d", refBase+kind+"/"+name)
	return err
}

// Trim deja solo las max fotos más nuevas de un tipo cuyo nombre empiece por prefix.
func Trim(dir, kind, prefix string, max int) {
	ks, err := List(dir, kind)
	if err != nil {
		return
	}
	var match []Kept
	for _, k := range ks {
		if strings.HasPrefix(k.Name, prefix) {
			match = append(match, k)
		}
	}
	for i := 0; i < len(match)-max; i++ {
		_ = Drop(dir, kind, match[i].Name)
	}
}
