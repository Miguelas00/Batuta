// Package trust controla qué proyectos pueden cargar su propia configuración
// (.batuta/config.yaml) y flujos (.batuta/flujos/*.yaml).
//
// Por seguridad, un repositorio clonado de terceros no puede ejecutar comandos
// (`verificar:`) ni sustituir flujos incluidos hasta que el usuario lo revise
// y lo apruebe con `batuta confiar`. Se guarda un hash SHA-256 de esos archivos:
// si cambian (p.ej. tras un `git pull`), hay que volver a aprobarlos.
package trust

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/Miguelas00/Batuta/internal/atomicfile"
	"github.com/Miguelas00/Batuta/internal/gitsafe"
)

const storeFile = "trusted.json"

// Inspect lista los archivos ejecutables o de configuración de proyecto en
// .batuta/ (config.yaml y flujos/*.yaml|*.yml), ordenados y con rutas relativas.
func Inspect(projectDir string) ([]string, error) {
	if projectDir == "" {
		return nil, nil
	}
	var rels []string
	// La propia carpeta .batuta no puede ser un enlace simbólico: os.Lstat sigue
	// los enlaces de las carpetas intermedias, así que hay que mirarla aparte.
	if st, err := os.Lstat(filepath.Join(projectDir, ".batuta")); err == nil {
		if st.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf(".batuta es un enlace simbólico: rechazado por seguridad")
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else {
		return nil, err
	}
	cfgPath := filepath.Join(projectDir, ".batuta", "config.yaml")
	if st, err := os.Lstat(cfgPath); err == nil {
		if st.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf(".batuta/config.yaml es un enlace simbólico: rechazado por seguridad")
		}
		if !st.IsDir() {
			rels = append(rels, filepath.Join(".batuta", "config.yaml"))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	flowsDir := filepath.Join(projectDir, ".batuta", "flujos")
	if st, err := os.Lstat(flowsDir); err == nil {
		if st.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf(".batuta/flujos es un enlace simbólico: rechazado por seguridad")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	entries, err := os.ReadDir(flowsDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if !(strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")) {
			continue
		}
		if e.Type()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf(".batuta/flujos/%s es un enlace simbólico: rechazado por seguridad", name)
		}
		if e.IsDir() {
			continue
		}
		rels = append(rels, filepath.Join(".batuta", "flujos", name))
	}
	sort.Strings(rels)
	return rels, nil
}

// Contents son los archivos de proyecto leídos una sola vez, con su hash.
// `batuta confiar` enseña estos mismos bytes y aprueba este mismo hash, para
// que no se pueda colar un cambio mientras el usuario lee (TOCTOU).
type Contents struct {
	Files []string // rutas relativas
	Data  [][]byte // contenido de cada archivo
	Hash  string   // SHA-256 de rutas + contenidos; EmptyHash si no hay archivos
}

// EmptyHash es lo que se guarda al aprobar un proyecto sin archivos en .batuta/
// (para que pueda usar su .venv o uv al verificar). Si más adelante aparece
// .batuta/config.yaml o algún flujo, el hash cambia y hay que volver a aprobarlo.
const EmptyHash = "sin-archivos"

// Read lee los archivos de proyecto (.batuta/config.yaml y .batuta/flujos/*.yaml|*.yml)
// y los que hacen que agy, Claude o git ejecuten programas (ver Programs).
func Read(projectDir string) (Contents, error) {
	files, err := Inspect(projectDir)
	if err != nil {
		return Contents{}, err
	}
	programs, err := Programs(projectDir)
	if err != nil {
		return Contents{}, err
	}
	// Los hooks de commit no bloquean nada sin aprobar (no se hacen commits), pero
	// aprobar el proyecto los aprueba: hay que enseñarlos y vigilarlos.
	hooks, err := gitsafe.CommitHooks(projectDir)
	if err != nil {
		return Contents{}, err
	}
	if len(hooks) > 0 {
		programs = append(programs, Program{Tool: "git", Name: ".git (hooks de commit)", Data: []byte(strings.Join(hooks, "\n"))})
	}
	if len(files) == 0 && len(programs) == 0 {
		return Contents{Hash: EmptyHash}, nil
	}
	var c Contents
	h := sha256.New()
	add := func(rel string, b []byte) {
		c.Files, c.Data = append(c.Files, rel), append(c.Data, b)
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{0})
	}
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(projectDir, rel))
		if err != nil {
			return Contents{}, err
		}
		add(rel, b)
	}
	for _, p := range programs {
		add(p.Name, p.Data)
	}
	c.Hash = hex.EncodeToString(h.Sum(nil))
	return c, nil
}

// Hash calcula el SHA-256 de los archivos de proyecto (EmptyHash si no hay ninguno).
func Hash(projectDir string) (hash string, files []string, err error) {
	c, err := Read(projectDir)
	return c.Hash, c.Files, err
}

// IsTrusted indica si el usuario aprobó projectDir y .batuta/ sigue igual que
// cuando lo aprobó (también vale para proyectos sin .batuta/).
func IsTrusted(stateDir, projectDir string) bool {
	if stateDir == "" || projectDir == "" {
		return false
	}
	key, err := canonicalDir(projectDir)
	if err != nil {
		return false
	}
	sum, _, err := Hash(key)
	if err != nil {
		return false
	}
	m, err := load(stateDir)
	if err != nil {
		return false
	}
	return m[key] == sum
}

// Trust aprueba el contenido actual de .batuta/ en projectDir.
func Trust(stateDir, projectDir string) (files []string, err error) {
	return TrustExact(stateDir, projectDir, "")
}

// TrustExact aprueba .batuta/ solo si su hash sigue siendo want (el de lo que
// se enseñó al usuario). want vacío = aprobar lo que haya ahora.
func TrustExact(stateDir, projectDir, want string) (files []string, err error) {
	key, err := canonicalDir(projectDir)
	if err != nil {
		return nil, err
	}
	sum, files, err := Hash(key)
	if err != nil {
		return nil, err
	}
	if want != "" && sum != want {
		return nil, fmt.Errorf("el proyecto ha cambiado mientras lo revisabas: vuelve a ejecutar `batuta confiar`")
	}
	m, err := load(stateDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// No sobrescribir un trusted.json ilegible: se perdería la confianza de otros proyectos.
		return nil, fmt.Errorf("no puedo leer %s: %w", storeFile, err)
	}
	if m == nil {
		m = map[string]string{}
	}
	m[key] = sum
	return files, save(stateDir, m)
}

// Untrust revoca la confianza para projectDir.
func Untrust(stateDir, projectDir string) error {
	key, err := canonicalDir(projectDir)
	if err != nil {
		return err
	}
	m, err := load(stateDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if _, ok := m[key]; !ok {
		return nil
	}
	delete(m, key)
	return save(stateDir, m)
}

// SanitizeDisplay escapa caracteres de control (incluidos ESC/ANSI y \r) para
// mostrar contenido no confiable en la terminal sin riesgo de spoofing visual.
func SanitizeDisplay(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
			b.WriteString(`\r`)
		case r == 0x1b:
			b.WriteString(`\x1b`)
		case unicode.IsControl(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case unicode.Is(unicode.Cf, r):
			// Caracteres de formato invisibles (BiDi como U+202E, de ancho cero…):
			// permiten camuflar texto ("Trojan Source").
			fmt.Fprintf(&b, `\u{%04X}`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func canonicalDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return filepath.Clean(abs), nil
}

func load(stateDir string) (map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(stateDir, storeFile))
	if err != nil {
		return nil, err
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

func save(stateDir string, m map[string]string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(stateDir, storeFile)
	return atomicfile.Write(target, b, 0o600)
}
