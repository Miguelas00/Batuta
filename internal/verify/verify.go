// Package verify comprueba que el código que acaba de editar una IA compila y
// pasa los tests. Si falla, Batuta le devuelve el error a la IA para que lo
// arregle sola (con un máximo de intentos, para no gastar cuota sin límite).
//
// Los comandos se ejecutan SIN shell (argumentos directos), con timeout.
package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/safetext"
)

// Check es un comando de verificación.
type Check struct {
	Label string
	Cmd   []string
	// Dir: subcarpeta (relativa al proyecto) donde se ejecuta; vacía = la raíz.
	// Se usa en monorepos (p.ej. backend/ en Python y web/ en Node).
	Dir string
	// Blocked: si no está vacío, este comando NO se ejecuta y se explica por qué
	// (p.ej. usaría el .venv del repo y el proyecto no está aprobado).
	Blocked string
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

// Untrusted: motivo con el que se bloquean los comandos detectados en un
// proyecto sin aprobar. make, npm test, cargo, go test o pytest ejecutan código
// del propio repositorio (Makefile, scripts de package.json, build.rs,
// conftest.py, tests…): en un repo ajeno sería ejecutar lo que él quiera.
const Untrusted = "proyecto sin aprobar"

// DetectTrusted adivina cómo verificar un proyecto. Si trusted==false los
// comandos se devuelven bloqueados (se ven, pero no se ejecutan): hay que
// aprobar el proyecto con `batuta confiar`.
//
// Si la raíz no dice nada (monorepo), mira las subcarpetas de primer nivel y
// devuelve los comandos de cada una con su Dir (ver ForChanges).
func DetectTrusted(dir string, trusted bool) []Check {
	cs := detectAll(dir, trusted)
	for i := range cs { // llevan nombres de carpetas del repo y se enseñan en la terminal
		cs[i].Label, cs[i].Blocked = safetext.Clean(cs[i].Label), safetext.Clean(cs[i].Blocked)
	}
	if !trusted {
		for i := range cs {
			if cs[i].Blocked == "" {
				cs[i].Blocked = cs[i].Label + " (" + Untrusted + ")"
			}
		}
	}
	return cs
}

// Configured son los comandos de `verificar:` de la config. En un proyecto sin
// aprobar también se bloquean: aunque vengan de tu config global, `make` o
// `npm test` ejecutarían el código del repo.
func Configured(cmds []string, trusted bool) []Check {
	cs := Parse(cmds)
	if !trusted {
		for i := range cs {
			cs[i].Blocked = cs[i].Label + " (" + Untrusted + ")"
		}
	}
	return cs
}

func detectAll(dir string, trusted bool) []Check {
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
			if c.Blocked != "" {
				c.Blocked = name + ": " + c.Blocked
			}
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
	}
	// Un package.json sin scripts de test (p.ej. solo para herramientas) no debe
	// tapar el pyproject.toml o el Makefile de al lado.
	if has("package.json") {
		if cs := nodeChecks(dir); len(cs) > 0 {
			return cs
		}
	}
	switch {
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
	// pytest si el proyecto lo usa; si no, unittest (viene con Python). Así no
	// falla un proyecto sin pytest y la IA no gasta intentos en "arreglarlo".
	tests := []string{"-m", "unittest", "-q"}
	if usesPytest(dir) {
		tests = []string{"-m", "pytest", "-q", "-x"}
	}
	// Proyecto gestionado con uv: él prepara el entorno desde uv.lock.
	// --frozen: no toca uv.lock. Sin uv instalado se sigue con python normal.
	// uv usa el .venv del repo, así que, como con .venv, hace falta aprobarlo.
	if _, err := os.Stat(filepath.Join(dir, "uv.lock")); err == nil {
		if _, err := exec.LookPath("uv"); err == nil {
			cmd := append([]string{"uv", "run", "--frozen", "python"}, tests...)
			c := Check{Label: strings.Join(cmd, " "), Cmd: cmd}
			if !trusted {
				c.Blocked = "usa uv y su .venv; apruébalo con `batuta confiar`"
			}
			return []Check{c}
		}
	}
	py := pythonBin()
	if !trusted && hasVenv(dir) {
		// Con python global faltarían las dependencias del .venv: daría un fallo
		// falso que la IA intentaría "arreglar". Mejor no verificar y decirlo.
		cmd := append([]string{py}, tests...)
		return []Check{{Label: strings.Join(cmd, " "), Cmd: cmd,
			Blocked: "usa un .venv propio; apruébalo con `batuta confiar`"}}
	}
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
	cmd := append([]string{py}, tests...)
	c := Check{Label: strings.Join(cmd, " "), Cmd: cmd}
	if strings.ContainsRune(py, filepath.Separator) { // absoluta: exec no resuelve rutas relativas contra cmd.Dir (monorepos)
		abs, err := filepath.Abs(filepath.Join(dir, py))
		if err != nil {
			abs = filepath.Join(dir, py)
		}
		c.Cmd = append([]string{abs}, tests...)
	}
	return []Check{c}
}

// pythonBin: «python» o, si no existe (Debian, macOS), «python3».
func pythonBin() string {
	if _, err := exec.LookPath("python"); err != nil {
		if _, err := exec.LookPath("python3"); err == nil {
			return "python3"
		}
	}
	return "python"
}

// usesPytest: el proyecto usa pytest (configuración propia o lo declara como dependencia).
func usesPytest(dir string) bool {
	for _, f := range []string{"pytest.ini", "conftest.py", filepath.Join("tests", "conftest.py")} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	for _, f := range []string{"pyproject.toml", "setup.cfg", "tox.ini", "requirements.txt", "requirements-dev.txt", "uv.lock"} {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil && strings.Contains(strings.ToLower(string(b)), "pytest") {
			return true
		}
	}
	return false
}

// hasVenv: el proyecto tiene un entorno virtual propio (.venv/ o venv/).
func hasVenv(dir string) bool {
	for _, d := range []string{".venv", "venv"} {
		if st, err := os.Stat(filepath.Join(dir, d)); err == nil && st.IsDir() {
			return true
		}
	}
	return false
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
	Ran      int      // comandos ejecutados
	Skipped  []string // comandos no ejecutados y por qué (Check.Blocked)
}

// Run ejecuta los checks en orden y se detiene en el primer fallo.
func Run(ctx context.Context, dir string, checks []Check, timeout time.Duration) Result {
	start := time.Now()
	res := Result{OK: true}
	for _, c := range checks {
		if c.Blocked != "" {
			res.Skipped = append(res.Skipped, c.Blocked)
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, timeout)
		cmd := exec.CommandContext(cctx, c.Cmd[0], c.Cmd[1:]...)
		provider.KillGroupOnCancel(cmd)
		cmd.Dir = filepath.Join(dir, c.Dir)
		buf := &tailBuffer{max: maxOutputTail}
		cmd.Stdout, cmd.Stderr = buf, buf
		err := provider.RunTree(cmd)
		timedOut := cctx.Err() == context.DeadlineExceeded
		cancel()
		if ctx.Err() == nil && !timedOut {
			_, dirErr := os.Stat(cmd.Dir) // si la edición borró la subcarpeta, sí es un fallo
			if why := notAFailure(c, err, buf.String()); why != "" && dirErr == nil {
				res.Skipped = append(res.Skipped, c.Label+" ("+why+")")
				continue
			}
		}
		res.Ran++
		res.Label = c.Label
		if err != nil {
			res.OK = false
			res.Output = Tail(safetext.Clean(buf.String()), 6000)
			if res.Output == "" { // no llegó ni a arrancar
				res.Output = safetext.Clean(err.Error())
			}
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

// notAFailure: el comando no pudo comprobar nada (no está instalado o no hay
// tests). No es un error del código: la IA gastaría intentos «arreglándolo».
func notAFailure(c Check, err error, out string) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return "no encuentro `" + filepath.Base(c.Cmd[0]) + "`: ¿está instalado?"
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return ""
	}
	if i := slices.Index(c.Cmd, "-m"); i >= 0 && i+1 < len(c.Cmd) {
		switch mod := c.Cmd[i+1]; {
		case (mod == "pytest" || mod == "unittest") && exit.ExitCode() == 5: // código propio de «no hay tests»
			return "el proyecto no tiene tests"
		case mod == "pytest" && strings.Contains(out, "No module named pytest"):
			return "pytest no está instalado"
		}
	}
	return ""
}

// maxOutputTail: cuánto se guarda de la salida de una comprobación. Un test en
// bucle que escribe sin parar no puede llenar la memoria.
const maxOutputTail = 1 << 20

// tailBuffer guarda solo los últimos max bytes (el error suele salir al final).
type tailBuffer struct {
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) >= t.max {
		t.b = append(t.b[:0], p[len(p)-t.max:]...)
		return n, nil
	}
	if extra := len(t.b) + len(p) - t.max; extra > 0 {
		t.b = append(t.b[:0], t.b[extra:]...)
	}
	t.b = append(t.b, p...)
	return n, nil
}

func (t *tailBuffer) String() string { return string(t.b) }

// Tail se queda con el final de la salida (donde suele estar el error).
func Tail(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	start := len(s) - max
	for start < len(s) && !utf8.RuneStart(s[start]) { // sin partir un carácter
		start++
	}
	s = s[start:]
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
