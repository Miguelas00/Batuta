package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsSecretFile(t *testing.T) {
	yes := []string{".env", "backend/.env.local", "prod.env", "certs/server.pem", "deploy.key", "id_rsa", "id_ed25519",
		"/home/x/.ssh/config", "credentials.json", "client_secret.json", ".netrc", "vault.kdbx", "prod.tfvars", "/home/x/.aws/config"}
	no := []string{".env.example", "README.md", "main.go", "id_rsa.pub", "keyboard.go", "docs/environment.md", "informe.pdf"}
	for _, p := range yes {
		if !IsSecretFile(p) {
			t.Errorf("%s debería contar como secreto", p)
		}
	}
	for _, p := range no {
		if IsSecretFile(p) {
			t.Errorf("%s no es un secreto", p)
		}
	}
	if CheckSecrets([]string{"a.md", ".env"}) == nil || CheckSecrets([]string{"a.md"}) != nil {
		t.Fatal("CheckSecrets")
	}
}

func TestIsSecretFileSymlink(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	os.WriteFile(env, []byte("X=1\n"), 0o600)
	link := filepath.Join(dir, "notas.txt")
	if err := os.Symlink(env, link); err != nil {
		t.Skip(err)
	}
	if !IsSecretFile(link) {
		t.Fatal("un enlace a .env también es un secreto")
	}
}
