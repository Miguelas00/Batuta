// Package verify comprueba que el código que acaba de editar una IA compila y
// pasa los tests. Si falla, Batuta le devuelve el error a la IA para que lo
// arregle sola (con un máximo de intentos, para no gastar cuota sin límite).
//
// Los comandos se ejecutan SIN shell (argumentos directos), con timeout.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Check es un comando de verificación.
type Check struct {
	Label string
	Cmd   []string
	// Dir: subcarpeta (relativa al proyecto) donde se ejecuta; vacía = la raíz.
	// Se usa en monorepos (p.ej. backend/ en Python y web/ en Node).
	Dir string
}

// Parse convierte los comandos de la config ("go test ./...") en Checks.
func Parse(cmds []string) []Check {
	var out []Check
	for _, c := range cmds {
		if f := strings.Fields(c); len(f) > 0 {
			out = append(out, Check{Label: strings.TrimSpace(c), Cmd: f})
		}
	}
	return out
}

// Detect adivina cómo verificar un proyecto mirando sus archivos. Por
// seguridad, no ejecuta binarios locales del propio repositorio (p.ej. .venv);
// usa DetectTrusted si el usuario aprobó el proyecto con `batuta confiar`.
func Detect(dir string) []Check {
	return DetectTrusted(dir, false)
}

// DetectTrusted adivina cómo verificar un proyecto. Solo si trusted==true usa
// un entorno virtual local (.venv/ o venv/) del propio repositorio.
//
// Si la raíz no dice nada (monorepo), mira las subcarpetas de primer nivel y
// devuelve los comandos de cada una con su Dir (ver ForChanges).
func DetectTrusted(dir string, trusted bool) []Check {
	if cs := detectOne(dir, trusted); len(cs) > 0 {
		return cs
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Check
	for _, e := range entries { // ReadDir ya viene ordenado por nombre
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || skipDirs[name] {
			continue
		}
		for _, c := range detectOne(filepath.Join(dir, name), trusted) {
			c.Dir = name
			c.Label = name + ": " + c.Label
			out = append(out, c)
		}
	}
	return out
}

// skipDirs: carpetas que nunca son un subproyecto propio.
var skipDirs = map[string]bool{"node_modules": true, "vendor": true, "build": true, "dist": true, "target": true, "venv": true}

// ForChanges se queda con los comandos que afectan a los archivos cambiados
// (rutas relativas al proyecto): los de la raíz siempre, y los de un
// subproyecto solo si se tocó algo dentro de él.
func ForChanges(checks []Check, changed []string) []Check {
	var out []Check
	for _, c := range checks {
		if c.Dir == "" {
			out = append(out, c)
			continue
		}
		prefix := filepath.ToSlash(c.Dir) + "/"
		for _, p := range changed {
			if strings.HasPrefix(filepath.ToSlash(p), prefix) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// detectOne mira solo los archivos de una carpeta.
func detectOne(dir string, trusted bool) []Check {
	has := func(names ...string) bool {
		for _, n := range names {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				return true
			}
		}
		return false
	}
	switch {
	case has("go.mod"):
		return Parse([]string{"go build ./...", "go vet ./...", "go test ./..."})
	case has("Cargo.toml"):
		return Parse([]string{"cargo check", "cargo test"})
	case has("package.json"):
		return nodeChecks(dir)
	case has("pyproject.toml", "pytest.ini", "setup.cfg", "tox.ini"):
		return pythonChecks(dir, trusted)
	case has("CMakeLists.txt"):
		return nil // demasiado variable: que lo defina el usuario en `verificar`
	case has("Makefile"):
		return Parse([]string{"make"})
	}
	return nil
}

func pythonChecks(dir string, trusted bool) []Check {
	// Proyecto gestionado con uv: él prepara el entorno desde uv.lock.
	// --frozen: no toca uv.lock. Sin uv instalado se sigue con python normal.
	if _, err := os.Stat(filepath.Join(dir, "uv.lock")); err == nil {
		if _, err := exec.LookPath("uv"); err == nil {
			return []Check{{Label: "uv run --frozen pytest -q -x", Cmd: []string{"uv", "run", "--frozen", "pytest", "-q", "-x"}}}
		}
	}
	py := "python"
	if trusted {
		cands := []string{filepath.Join(".venv", "bin", "python"), filepath.Join("venv", "bin", "python")}
		if runtime.GOOS == "windows" {
			cands = []string{filepath.Join(".venv", "Scripts", "python.exe"), filepath.Join("venv", "Scripts", "python.exe")}
		}
		for _, cand := range cands {
			st, err := os.Stat(filepath.Join(dir, cand))
			if err != nil || st.IsDir() {
				continue
			}
			if runtime.GOOS != "windows" && st.Mode().Perm()&0o111 == 0 {
				continue
			}
			py = cand
			break
		}
	}
	return []Check{{Label: py + " -m pytest -q -x", Cmd: []string{py, "-m", "pytest", "-q", "-x"}}}
}

func nodeChecks(dir string) []Check {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return nil
	}
	var cmds []string
	// Solo lo rápido y barato por defecto (lint/build los define el usuario en `verificar`).
	for _, s := range []string{"typecheck", "test"} {
		v, ok := pkg.Scripts[s]
		if !ok || strings.Contains(v, "no test specified") {
			continue
		}
		if s == "test" {
			cmds = append(cmds, "npm test")
		} else {
			cmds = append(cmds, "npm run "+s)
		}
	}
	return Parse(cmds)
}

// Result es el resultado de verificar.
type Result struct {
	OK       bool
	Label    string // el comando que falló (o el último que pasó)
	Output   string // salida (recortada) del que falló
	Duration time.Duration
	Ran      int // comandos ejecutados
}

// Run ejecuta los checks en orden y se detiene en el primer fallo.
func Run(ctx context.Context, dir string, checks []Check, timeout time.Duration) Result {
	start := time.Now()
	res := Result{OK: true}
	for _, c := range checks {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		cmd := exec.CommandContext(cctx, c.Cmd[0], c.Cmd[1:]...)
		cmd.Dir = filepath.Join(dir, c.Dir)
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		err := cmd.Run()
		timedOut := cctx.Err() == context.DeadlineExceeded
		cancel()
		res.Ran++
		res.Label = c.Label
		if err != nil {
			res.OK = false
			res.Output = Tail(buf.String(), 6000)
			if timedOut {
				res.Output = fmt.Sprintf("(se agotó el tiempo: %s)\n%s", timeout, res.Output)
			} else if ctx.Err() != nil {
				res.Output = "(cancelado)"
			}
			break
		}
	}
	res.Duration = time.Since(start)
	return res
}

// Tail se queda con el final de la salida (donde suele estar el error).
func Tail(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	s = s[len(s)-max:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return "…\n" + s
}

// FixPrompt es lo que se le dice a la IA cuando la verificación falla.
func FixPrompt(r Result, attempt, max int) string {
	return fmt.Sprintf("Acabo de ejecutar `%s` tras tus cambios y FALLA (intento de arreglo %d de %d). "+
		"Arregla el problema editando los archivos; no cambies lo que ya funciona ni borres tests para que pasen. "+
		"Salida:\n\n%s", r.Label, attempt, max, r.Output)
}
