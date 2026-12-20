package app

import (
	"fmt"
	"os"
	"path/filepath"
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

// exposedDir: carpetas que no se le dan enteras a una IA con --add-dir.
func exposedDir(d string) bool {
	home, _ := os.UserHomeDir()
	return d == "/" || (home != "" && filepath.Clean(d) == filepath.Clean(home))
}

// stageExposed copia a una carpeta temporal (0700) los adjuntos que están
// directamente en $HOME o en /, y cambia sus rutas en el prompt y en las
// carpetas permitidas. Así adjuntar ~/notas.txt no da acceso a todo $HOME.
func stageExposed(files, dirs []string, prompt string) ([]string, string, func(), error) {
	nothing := func() {}
	var exposed []string
	for _, f := range files {
		if exposedDir(filepath.Dir(f)) {
			exposed = append(exposed, f)
		}
	}
	if len(exposed) == 0 {
		return dirs, prompt, nothing, nil
	}
	tmp, err := os.MkdirTemp("", "batuta-adjuntos-")
	if err != nil {
		return dirs, prompt, nothing, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	for i, f := range exposed {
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
		prompt = strings.ReplaceAll(prompt, f, dst)
	}
	var out []string
	for _, d := range dirs {
		if !exposedDir(d) {
			out = append(out, d)
		}
	}
	return append(out, tmp), prompt, cleanup, nil
}
