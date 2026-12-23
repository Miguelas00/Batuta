package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Archivos que suelen llevar claves o contraseñas. Batuta no los adjunta a una
// IA (que es otro proveedor) salvo que lo pidas expresamente: -secretos en la
// terminal o /adjuntar! en la interfaz.

var secretNames = []string{".netrc", ".npmrc", ".pypirc", ".git-credentials", ".pgpass", ".htpasswd", ".envrc", "kubeconfig"}
var secretGlobs = []string{"*.pem", "*.key", "*.p12", "*.p8", "*.pfx", "*.ppk", "*.kdbx", "*.keystore", "*.jks",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", "*credentials*.json", "*service*account*.json", "*secret*",
	"*.tfvars", "*.tfstate*"}
var secretDirs = []string{".ssh", ".aws", ".gnupg", ".kube", ".docker", ".azure"}

// secretSubpaths: carpetas con credenciales que solo cuentan con su ruta completa
// (una carpeta suelta «gh/» o «gcloud/» en un proyecto no tiene nada que ver).
var secretSubpaths = []string{"/.config/gh/", "/.config/gcloud/"}

// IsSecretFile dice si path parece un archivo con secretos (.env, claves…).
// Mira también adónde apunta si es un enlace simbólico (notas.txt → .env).
func IsSecretFile(path string) bool {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs // así cuenta la carpeta (~/.ssh/config pasado como «config»)
	}
	if looksSecret(path) {
		return true
	}
	real, err := filepath.EvalSymlinks(path)
	return err == nil && real != path && looksSecret(real)
}

// SecretPaths: de las rutas (relativas a root), las que parecen tener secretos.
func SecretPaths(root string, paths []string) []string {
	var out []string
	for _, p := range paths {
		if IsSecretFile(filepath.Join(root, p)) {
			out = append(out, p)
		}
	}
	return out
}

func looksSecret(path string) bool {
	path = strings.ToLower(path)
	base := filepath.Base(path)
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		switch base { // plantillas sin valores reales
		case ".env.example", ".env.sample", ".env.template", ".env.dist":
			return false
		}
		return true
	}
	for _, n := range secretNames {
		if base == n {
			return true
		}
	}
	for _, g := range secretGlobs {
		if ok, _ := filepath.Match(g, base); ok && !strings.HasSuffix(base, ".pub") {
			return true
		}
	}
	slashDir := filepath.ToSlash(filepath.Dir(path)) + "/"
	for _, sp := range secretSubpaths {
		if strings.Contains(slashDir, sp) {
			return true
		}
	}
	for _, part := range strings.Split(filepath.ToSlash(filepath.Dir(path)), "/") {
		for _, d := range secretDirs {
			if part == d {
				return true
			}
		}
	}
	return false
}

// CheckSecrets devuelve un error si alguno de los archivos parece tener secretos.
func CheckSecrets(files []string) error {
	var bad []string
	for _, f := range files {
		if IsSecretFile(f) {
			bad = append(bad, f)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("%s parece%s tener claves o contraseñas: no se adjunta%s a la IA. Si de verdad quieres, añade -secretos",
		strings.Join(bad, ", "), map[bool]string{true: "n", false: ""}[len(bad) > 1], map[bool]string{true: "n", false: ""}[len(bad) > 1])
}

// inside dice si path (ya resuelto) está dentro de dir.
func inside(dir, path string) bool {
	if dir == "" {
		return false
	}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	if p, err := filepath.EvalSymlinks(path); err == nil { // repo/ext -> /etc está fuera
		path = p
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// stageExposed copia a una carpeta temporal (0700) los adjuntos que están fuera
// de la carpeta de trabajo, y cambia sus rutas en el prompt y en las carpetas
// permitidas. Así adjuntar ~/notas.txt, ~/.config/algo.toml o /etc/hosts no da
// acceso (--add-dir) a toda esa carpeta. Los enlaces se resuelven antes.
func stageExposed(files, dirs []string, prompt, workDir string) ([]string, string, func(), error) {
	nothing := func() {}
	var outside []string
	for _, f := range files {
		real, err := filepath.EvalSymlinks(f)
		if err != nil {
			real = f
		}
		if !inside(workDir, real) || !inside(workDir, filepath.Dir(f)) { // un enlace de fuera también se copia
			outside = append(outside, f)
		}
	}
	if len(outside) == 0 {
		return dirs, prompt, nothing, nil
	}
	tmp, err := os.MkdirTemp("", "batuta-adjuntos-")
	if err != nil {
		return dirs, prompt, nothing, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	repl := map[string]string{}
	for i, f := range outside {
		data, err := os.ReadFile(f)
		if err != nil {
			cleanup()
			return dirs, prompt, nothing, err
		}
		sub := filepath.Join(tmp, fmt.Sprint(i)) // una subcarpeta por adjunto: nombres repetidos no se pisan
		if err := os.Mkdir(sub, 0o700); err != nil {
			cleanup()
			return dirs, prompt, nothing, err
		}
		dst := filepath.Join(sub, filepath.Base(f))
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			cleanup()
			return dirs, prompt, nothing, err
		}
		repl[f] = dst
	}
	// De la ruta más larga a la más corta: ~/a no estropea ~/a.txt.
	keys := make([]string, 0, len(repl))
	for k := range repl {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		prompt = strings.ReplaceAll(prompt, k, repl[k])
	}
	var out []string
	for _, d := range dirs {
		if inside(workDir, d) { // las de fuera ya no hacen falta: sus archivos van copiados
			out = append(out, d)
		}
	}
	return append(out, tmp), prompt, cleanup, nil
}
