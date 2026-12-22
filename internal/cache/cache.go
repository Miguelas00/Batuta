// Package cache guarda respuestas de pasos de planes para no volver a pagar
// por el mismo trabajo: si un plan se relanza (p.ej. tras fallar a mitad), los
// pasos idénticos se reutilizan gratis.
//
// Solo se usa en planes/flujos y el planificador, nunca en el chat (repetir
// una pregunta suele significar "dame otra respuesta"). Nunca se cachean pasos
// que editan archivos ni los que continúan una sesión.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/gitsafe"
	"github.com/Miguelas00/Batuta/internal/provider"
)

// Cache guarda respuestas en <estado>/cache/<clave>.json.
type Cache struct {
	dir string
	ttl time.Duration
	now func() time.Time
}

// Open abre la caché. ttl <= 0 la desactiva (devuelve nil).
func Open(stateDir string, ttl time.Duration) (*Cache, error) {
	if ttl <= 0 {
		return nil, nil
	}
	dir := filepath.Join(stateDir, "cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c := &Cache{dir: dir, ttl: ttl, now: time.Now}
	c.prune()
	return c, nil
}

// prune borra del disco las entradas caducadas y temporales viejos (antes se
// quedaban para siempre). Se mira la fecha del archivo: es la de escritura.
func (c *Cache) prune() {
	es, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range es {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".tmp")) {
			continue
		}
		if info, err := e.Info(); err == nil && c.now().Sub(info.ModTime()) > c.ttl {
			_ = os.Remove(filepath.Join(c.dir, name))
		}
	}
}

// Cacheable dice si una petición se puede cachear.
func Cacheable(req provider.Request) bool {
	return req.Cacheable && req.SessionID == "" && !req.AllowEdits
}

// Key identifica una petición: IA, modelo, modo, prompt y el CONTENIDO de los
// archivos adjuntos (si cambian, la clave cambia).
func Key(t config.Target, req provider.Request) string {
	h := sha256.New()
	write := func(s string) { h.Write([]byte(s)); h.Write([]byte{0}) }
	write(t.String())
	write(req.Model)
	write(req.JSONSchema)
	if req.Light {
		write("ligero")
	} else {
		write("normal")
		if req.WorkDir != "" {
			write(filepath.Clean(req.WorkDir))
			// El paso puede leer el proyecto: si el código cambió, no vale lo de antes.
			if s, err := gitsafe.Take(req.WorkDir); err == nil {
				write(s.Tree)
			}
		} else {
			write("")
		}
	}
	if req.CachePrompt != "" {
		write(req.CachePrompt)
	} else {
		write(req.Prompt)
	}
	for _, f := range req.Files {
		write(f)
		if fh, err := os.Open(f); err == nil {
			_, _ = io.Copy(h, fh)
			fh.Close()
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

type entry struct {
	Time     time.Time          `json:"time"`
	Response *provider.Response `json:"response"`
}

// Get devuelve la respuesta guardada si existe y no ha caducado.
func (c *Cache) Get(key string) (*provider.Response, bool) {
	if c == nil {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(c.dir, key+".json"))
	if err != nil {
		return nil, false
	}
	var e entry
	if json.Unmarshal(b, &e) != nil || e.Response == nil || c.now().Sub(e.Time) > c.ttl {
		return nil, false
	}
	return e.Response, true
}

// Drop borra una entrada (p.ej. una respuesta que resultó no servir).
func (c *Cache) Drop(key string) {
	if c == nil || key == "" {
		return
	}
	_ = os.Remove(filepath.Join(c.dir, key+".json"))
}

// Put guarda una respuesta.
func (c *Cache) Put(key string, resp *provider.Response) {
	if c == nil || resp == nil {
		return
	}
	b, err := json.Marshal(entry{Time: c.now(), Response: resp})
	if err != nil {
		return
	}
	if os.MkdirAll(c.dir, 0o700) != nil { // por si se borró con Clear
		return
	}
	f, err := os.CreateTemp(c.dir, key+"-*.tmp") // único: dos escrituras a la vez no se pisan
	if err != nil {
		return
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr != nil || cerr != nil {
		_ = os.Remove(f.Name())
		return
	}
	if os.Rename(f.Name(), filepath.Join(c.dir, key+".json")) != nil {
		_ = os.Remove(f.Name())
	}
}

// Clear borra toda la caché.
func (c *Cache) Clear() error {
	if c == nil {
		return nil
	}
	return os.RemoveAll(c.dir)
}
