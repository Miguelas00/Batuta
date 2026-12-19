// Package modelwatch vigila los modelos que ofrece cada CLI (p.ej. `agy models`)
// para avisar de modelos nuevos y de los que desaparecen.
//
// Nunca cambia las reglas solo: un modelo nuevo sin probar podría ser peor o no
// tener cuota. Solo avisa; el usuario decide.
package modelwatch

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Interval: como mucho una comprobación al día por proveedor.
const Interval = 24 * time.Hour

// NewFor: durante cuánto tiempo se sigue avisando de un modelo nuevo.
const NewFor = 7 * 24 * time.Hour

// New es un modelo que apareció en una comprobación.
type New struct {
	ID    string    `json:"id"`
	Since time.Time `json:"since"`
}

// State es lo que se guarda de un proveedor.
type State struct {
	Checked time.Time `json:"checked"`
	Models  []string  `json:"models"`
	New     []New     `json:"new,omitempty"`
}

// Due dice si toca volver a preguntar a la CLI.
func (s State) Due(now time.Time) bool { return now.Sub(s.Checked) >= Interval }

// Fresh: modelos nuevos de los que aún hay que avisar.
func (s State) Fresh(now time.Time) []string {
	var out []string
	for _, n := range s.New {
		if now.Sub(n.Since) < NewFor && slices.Contains(s.Models, n.ID) {
			out = append(out, n.ID)
		}
	}
	return out
}

// Update incorpora una lista recién obtenida. La primera vez (sin lista previa)
// no se marca nada como nuevo: todo es "lo de siempre".
func (s State) Update(now time.Time, current []string) State {
	next := State{Checked: now, Models: slices.Clone(current)}
	slices.Sort(next.Models)
	for _, n := range s.New { // conservar los avisos vigentes
		if now.Sub(n.Since) < NewFor && slices.Contains(next.Models, n.ID) {
			next.New = append(next.New, n)
		}
	}
	if len(s.Models) > 0 {
		for _, id := range next.Models {
			known := slices.Contains(s.Models, id) || slices.ContainsFunc(next.New, func(n New) bool { return n.ID == id })
			if !known {
				next.New = append(next.New, New{ID: id, Since: now})
			}
		}
	}
	return next
}

func path(stateDir, provider string) string {
	return filepath.Join(stateDir, "modelos-"+provider+".json")
}

// Load lee el estado guardado (vacío si no hay).
func Load(stateDir, provider string) (State, error) {
	b, err := os.ReadFile(path(stateDir, provider))
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}, nil // dañado: empezar de cero (solo son avisos)
	}
	return s, nil
}

// Save guarda el estado.
func Save(stateDir, provider string, s State) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path(stateDir, provider) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path(stateDir, provider))
}
