// Package aadata descarga las puntuaciones de los modelos de la API gratuita de
// datos de Artificial Analysis y las guarda en el estado de Batuta, solo en este
// PC. No es una API de pago ni llama a ninguna IA.
//
// Los datos nunca van al repositorio: las condiciones del nivel gratuito son de
// uso interno (ver docs/modelos.md).
package aadata

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Miguelas00/Batuta/internal/atomicfile"
	"github.com/Miguelas00/Batuta/internal/config"
)

const (
	// Interval: cada cuánto se actualizan los datos.
	Interval = 7 * 24 * time.Hour
	// retryAfter: si falla (sin internet…), cuánto se espera para reintentar.
	retryAfter = 24 * time.Hour
	// KeyEnv: variable con la clave; tiene prioridad sobre el archivo. A las CLIs
	// de IA no les llega (provider.SafeEnv quita todas las *_API_KEY).
	KeyEnv = "AA_API_KEY"
)

// ErrNoKey: no hay clave guardada.
var ErrNoKey = errors.New("falta la clave gratuita de Artificial Analysis: guárdala con `batuta modelos clave`")

// Data es lo que se guarda: solo los modelos que conoce Batuta.
type Data struct {
	Checked      time.Time         `json:"checked"` // última descarga buena
	Tried        time.Time         `json:"tried"`   // último intento
	IndexVersion string            `json:"index_version"`
	Models       map[string]Score  `json:"models"`
	Claude       map[string][2]int `json:"claude"` // alias: esfuerzo low y max
}

// Score: puntuación de un modelo (0 = la API no la da).
type Score struct {
	Index int `json:"index,omitempty"`
	TokS  int `json:"tok_s,omitempty"`
}

// Usable dice si hay datos descargados.
func (d Data) Usable() bool { return len(d.Models) > 0 && d.IndexVersion != "" }

// due dice si toca descargar.
func (d Data) due(now time.Time) bool {
	return now.Sub(d.Checked) >= Interval && now.Sub(d.Tried) >= retryAfter
}

// ForConfig pasa los datos al formato de config.
func (d Data) ForConfig() config.ModelData {
	out := config.ModelData{Date: d.Checked.Format("2006-01-02"), IndexVersion: d.IndexVersion,
		Models: map[string]config.ModelInfo{}, Claude: d.Claude}
	for k, s := range d.Models {
		out.Models[k] = config.ModelInfo{Index: s.Index, TokS: s.TokS}
	}
	return out
}

func dataPath(stateDir string) string { return filepath.Join(stateDir, "puntuaciones.json") }

// Load lee los datos guardados (vacío si no hay o están dañados).
func Load(stateDir string) Data {
	b, err := os.ReadFile(dataPath(stateDir))
	if err != nil {
		return Data{}
	}
	var d Data
	if json.Unmarshal(b, &d) != nil {
		return Data{}
	}
	return d
}

func save(stateDir string, d Data) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return atomicfile.Write(dataPath(stateDir), b, 0o600)
}

// Refresh descarga los datos si toca (o siempre con force) y los guarda.
func Refresh(ctx context.Context, stateDir, key string, now time.Time, force bool) (bool, error) {
	return refresh(ctx, freeURL, stateDir, key, now, force)
}

func refresh(ctx context.Context, url, stateDir, key string, now time.Time, force bool) (bool, error) {
	d := Load(stateDir)
	if !force && !d.due(now) {
		return false, nil
	}
	next, err := download(ctx, url, key)
	if err != nil {
		d.Tried = now // los datos de antes se quedan
		return false, errors.Join(err, save(stateDir, d))
	}
	next.Checked, next.Tried = now, now
	next.keep(d)
	return true, save(stateDir, next)
}

// keep conserva de old lo que no ha llegado esta vez, si es de la misma escala.
func (d *Data) keep(old Data) {
	if old.IndexVersion != d.IndexVersion {
		return
	}
	for k, o := range old.Models {
		s := d.Models[k]
		if s.Index == 0 {
			s.Index = o.Index
		}
		if s.TokS == 0 {
			s.TokS = o.TokS
		}
		d.Models[k] = s
	}
	claude := maps.Clone(old.Claude)
	if claude == nil {
		claude = map[string][2]int{}
	}
	maps.Copy(claude, d.Claude)
	d.Claude = claude
}

func download(ctx context.Context, url, key string) (Data, error) {
	pages, err := fetchAll(ctx, url, key)
	if err != nil {
		return Data{}, err
	}
	version, models, err := join(pages)
	if err != nil {
		return Data{}, err
	}
	sc := extract(models)
	if len(sc.models) == 0 {
		return Data{}, errors.New("no reconozco ningún modelo en la respuesta de Artificial Analysis: ¿ha cambiado el formato?")
	}
	d := Data{IndexVersion: version, Models: map[string]Score{}, Claude: map[string][2]int{}}
	for k, s := range sc.models {
		d.Models[k] = Score{Index: s.index, TokS: s.tokS}
	}
	for k, r := range sc.claude {
		d.Claude[k] = [2]int{r[0].index, r[1].index}
	}
	return d, nil
}

// --- clave ---

// KeyPath: archivo con la clave ("" si no hay carpeta de configuración). Acaba
// en .key para que Batuta no deje adjuntarlo (app.IsSecretFile).
func KeyPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "batuta", "artificialanalysis.key")
}

// Key devuelve la clave (variable o archivo) o ErrNoKey.
func Key() (string, error) {
	if k := strings.TrimSpace(os.Getenv(KeyEnv)); k != "" {
		return k, nil
	}
	b, err := os.ReadFile(KeyPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if k := strings.TrimSpace(string(b)); k != "" {
		return k, nil
	}
	return "", ErrNoKey
}

// SaveKey guarda la clave en un archivo que solo puede leer el usuario.
func SaveKey(key string) error {
	p := KeyPath()
	if p == "" {
		return errors.New("no encuentro tu carpeta de configuración")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(p, []byte(key+"\n"), 0o600)
}

// RemoveKey borra la clave guardada.
func RemoveKey() error {
	if err := os.Remove(KeyPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
