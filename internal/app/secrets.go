package app

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Archivos que suelen llevar claves o contraseñas. Batuta no los adjunta a una
// IA (que es otro proveedor) salvo que lo pidas expresamente: -secretos en la
// terminal o /adjuntar! en la interfaz.

var secretNames = []string{".netrc", ".npmrc", ".pypirc", ".git-credentials", ".pgpass", ".htpasswd"}
var secretGlobs = []string{"*.pem", "*.key", "*.p12", "*.pfx", "*.kdbx", "*.keystore", "*.jks",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", "credentials*.json", "*secret*", "*.tfvars"}
var secretDirs = []string{".ssh", ".aws", ".gnupg", ".kube", ".docker"}

// IsSecretFile dice si path parece un archivo con secretos (.env, claves…).
// Mira también adónde apunta si es un enlace simbólico (notas.txt → .env).
func IsSecretFile(path string) bool {
	if looksSecret(path) {
		return true
	}
	real, err := filepath.EvalSymlinks(path)
	return err == nil && real != path && looksSecret(real)
}

func looksSecret(path string) bool {
	base := strings.ToLower(filepath.Base(path))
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
