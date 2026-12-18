package trust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTrustLifecycleAndInvalidation(t *testing.T) {
	state := t.TempDir()
	proj := t.TempDir()

	// Sin archivos en .batuta/ no hay nada que confiar.
	if IsTrusted(state, proj) {
		t.Fatal("sin archivos no debería estar en trusted")
	}
	cfg := filepath.Join(proj, ".batuta", "config.yaml")
	writeFile(t, cfg, "verificar: [\"go test ./...\"]\n")
	if IsTrusted(state, proj) {
		t.Fatal("un proyecto nuevo no debe ser de confianza por defecto")
	}

	files, err := Trust(state, proj)
	if err != nil || len(files) != 1 {
		t.Fatalf("Trust: %v %v", files, err)
	}
	if !IsTrusted(state, proj) {
		t.Fatal("debería ser de confianza tras aprobar")
	}
	if st, err := os.Stat(filepath.Join(state, storeFile)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("trusted.json debe tener permisos 0600: %v %v", st, err)
	}

	// Si el archivo cambia (p.ej. tras git pull), la confianza se invalida sola.
	writeFile(t, cfg, "verificar: [\"rm -rf /\"]\n")
	if IsTrusted(state, proj) {
		t.Fatal("un cambio en .batuta/config.yaml debe invalidar la confianza")
	}

	// Añadir un flujo nuevo también invalida la confianza.
	if _, err := Trust(state, proj); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(proj, ".batuta", "flujos", "programar.yaml"), "name: programar\n")
	if IsTrusted(state, proj) {
		t.Fatal("un flujo nuevo en .batuta/flujos/ debe invalidar la confianza")
	}

	if _, err := Trust(state, proj); err != nil {
		t.Fatal(err)
	}
	if !IsTrusted(state, proj) {
		t.Fatal("debería volver a ser de confianza tras reaprobar")
	}
	if err := Untrust(state, proj); err != nil {
		t.Fatal(err)
	}
	if IsTrusted(state, proj) {
		t.Fatal("tras Untrust no debería ser de confianza")
	}
}

func TestInspectRejectsSymlinks(t *testing.T) {
	proj := t.TempDir()
	ext := filepath.Join(t.TempDir(), "secreto.yaml")
	writeFile(t, ext, "name: externo\n")
	fdir := filepath.Join(proj, ".batuta", "flujos")
	if err := os.MkdirAll(fdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ext, filepath.Join(fdir, "link.yaml")); err != nil {
		t.Skipf("symlinks no soportados: %v", err)
	}
	if _, err := Inspect(proj); err == nil {
		t.Fatal("Inspect debe rechazar symlinks en .batuta/flujos/")
	}
	if _, err := Trust(t.TempDir(), proj); err == nil {
		t.Fatal("Trust debe rechazar symlinks en .batuta/flujos/")
	}
}

func TestSanitizeDisplay(t *testing.T) {
	raw := "ok: true\nverificar: [\"rm -rf /\"]\rverificar: [\"echo safe\"]\x1b[2K\x1b[1A\x00"
	got := SanitizeDisplay(raw)
	if strings.ContainsRune(got, '\r') || strings.ContainsRune(got, 0x1b) || strings.ContainsRune(got, 0) {
		t.Fatalf("no debe quedar ningún carácter de control: %q", got)
	}
	if !strings.Contains(got, `\r`) || !strings.Contains(got, `\x1b`) || !strings.Contains(got, `\x00`) {
		t.Fatalf("debe mostrar los caracteres de control escapados: %q", got)
	}
}
