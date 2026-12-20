package app

import (
	"os"
	"path/filepath"
	"strings"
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

func TestSecretPathsAndRelative(t *testing.T) {
	home := t.TempDir()
	ssh := filepath.Join(home, ".SSH")
	os.MkdirAll(ssh, 0o700)
	os.WriteFile(filepath.Join(ssh, "config"), []byte("x"), 0o600)
	t.Chdir(ssh)
	if !IsSecretFile("config") {
		t.Fatal("una ruta relativa dentro de .ssh (en mayúsculas) también cuenta")
	}
	got := SecretPaths("/repo", []string{"main.go", ".envrc", "infra/prod.tfstate.backup", "docs/a.md"})
	if len(got) != 2 {
		t.Fatalf("secretos: %v", got)
	}
}

func TestStageExposed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	note := filepath.Join(home, "notas.txt")
	os.WriteFile(note, []byte("hola"), 0o644)
	proj := filepath.Join(home, "proyecto")
	dirs, prompt, cleanup, err := stageExposed([]string{note}, []string{home, proj}, "lee "+note)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, d := range dirs {
		if d == home {
			t.Fatal("no se da acceso a todo $HOME")
		}
	}
	if len(dirs) != 2 || dirs[0] != proj || strings.Contains(prompt, note) {
		t.Fatalf("dirs %v, prompt %q", dirs, prompt)
	}
	if b, _ := os.ReadFile(filepath.Join(dirs[1], "0", "notas.txt")); string(b) != "hola" {
		t.Fatal("la copia debe existir mientras trabaja la IA")
	}
}

func TestStageExposedFailsClosed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	gone := filepath.Join(home, "borrado.txt")
	if _, _, _, err := stageExposed([]string{gone}, []string{home}, "x"); err == nil {
		t.Fatal("si no se puede copiar, error (no seguir con todo $HOME)")
	}
}

func TestGhFolderNotSecret(t *testing.T) {
	for _, p := range []string{"/repo/internal/gh/client.go", "/home/x/gh/proyecto/main.go", "/repo/gcloud/deploy.go"} {
		if IsSecretFile(p) {
			t.Errorf("%s no es un secreto", p)
		}
	}
	for _, p := range []string{"/home/x/.config/gh/hosts.yml", "/home/x/.config/gcloud/credentials.db"} {
		if !IsSecretFile(p) {
			t.Errorf("%s sí", p)
		}
	}
}
