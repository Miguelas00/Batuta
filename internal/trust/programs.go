package trust

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Miguelas00/Batuta/internal/gitsafe"
)

// Program es un archivo del proyecto con el que otra herramienta ejecuta
// programas: los hooks, servidores MCP y plugins de agy y de Claude Code, y los
// filtros de git. Aprobar el proyecto los aprueba; si cambian, hay que repetirlo.
type Program struct {
	Tool string // "agy", "claude" o "git"
	Name string // ruta relativa al proyecto
	Data []byte
}

const (
	maxPrograms    = 2000
	maxProgramSize = 1 << 20
)

// Programs busca esos archivos en dir y en las carpetas de encima hasta la raíz
// del repositorio. agy (comprobado el 2026-12-22) los carga de .agents/ y
// .agent/ sin preguntar en modo --print, y no tiene opción para evitarlo.
func Programs(dir string) ([]Program, error) {
	base, err := canonicalDir(dir)
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	if h, err := canonicalDir(home); home != "" && err == nil {
		home = h
	}
	c := collector{base: base, seen: map[string]bool{}}
	for d := base; ; {
		if d != home { // en tu carpeta personal son tus propios ajustes
			for _, name := range []string{".agents", ".agent"} {
				if err := c.walk(filepath.Join(d, name)); err != nil {
					return nil, err
				}
			}
			// settings.local.json no hace falta: Batuta nunca deja que Claude lo cargue.
			for _, name := range []string{filepath.Join(".claude", "settings.json"), ".mcp.json"} {
				if err := c.add("claude", filepath.Join(d, name)); err != nil {
					return nil, err
				}
			}
		}
		_, gitErr := os.Lstat(filepath.Join(d, ".git"))
		up := filepath.Dir(d)
		if gitErr == nil || up == d {
			break
		}
		d = up
	}
	ps, err := gitsafe.Programs(base)
	if err != nil {
		return nil, fmt.Errorf("no pude revisar la configuración de git: %w", err)
	}
	if len(ps) > 0 {
		c.out = append(c.out, Program{Tool: "git", Name: ".git (programas)", Data: []byte(strings.Join(ps, "\n"))})
	}
	return c.out, nil
}

type collector struct {
	base string
	seen map[string]bool
	n    int
	out  []Program
}

// walk recoge los .json de una carpeta de agy (hooks.json, mcp_config.json,
// plugins…), siguiendo los enlaces simbólicos igual que haría agy.
func (c *collector) walk(dir string) error {
	st, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !st.IsDir()) {
		return nil
	}
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if c.seen[real] {
		return nil
	}
	c.seen[real] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if c.n++; c.n > maxPrograms {
			return fmt.Errorf("%s tiene demasiados archivos para revisarlos", SanitizeDisplay(dir))
		}
		p := filepath.Join(dir, e.Name())
		if strings.EqualFold(filepath.Ext(p), ".json") {
			if err := c.add("agy", p); err != nil {
				return err
			}
			continue
		}
		if e.IsDir() || e.Type()&fs.ModeSymlink != 0 {
			if err := c.walk(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *collector) add(tool, path string) error {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > maxProgramSize {
		return fmt.Errorf("%s no es un archivo normal o es demasiado grande para revisarlo", SanitizeDisplay(path))
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(c.base, path)
	if err != nil {
		rel = path
	}
	c.out = append(c.out, Program{Tool: tool, Name: rel, Data: b})
	return nil
}
