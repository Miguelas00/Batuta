package agy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miguelas00/FusionIA/internal/provider"
)

func TestArgsSpill(t *testing.T) {
	// Pequeño: va en el argumento, sin carpetas extra.
	a, cleanup, err := argsSpill(provider.Request{Prompt: "hola"}, "json")
	cleanup()
	if err != nil || a[0] != "--print=hola" || strings.Contains(strings.Join(a, " "), "--add-dir") {
		t.Fatalf("pequeño: %v %v", a, err)
	}
	// Enorme: a un archivo 0600 en una carpeta propia 0700, solo esa carpeta con --add-dir.
	big := strings.Repeat("ñ", maxArgPrompt) // 2 bytes cada una
	a, cleanup, err = argsSpill(provider.Request{Prompt: big, AddDirs: []string{"/otra"}}, "json")
	if err != nil {
		t.Fatal(err)
	}
	if len(a[0]) > 2000 {
		t.Fatalf("el argumento sigue siendo enorme: %d bytes", len(a[0]))
	}
	dir := a[len(a)-1]
	file := filepath.Join(dir, "instrucciones.md")
	if !strings.Contains(a[0], file) || a[len(a)-2] != "--add-dir" || !strings.Contains(strings.Join(a, " "), "--add-dir /otra") {
		t.Fatalf("args: %v", a[1:])
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("carpeta %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Fatalf("archivo %v", st.Mode().Perm())
	}
	if b, _ := os.ReadFile(file); string(b) != big {
		t.Fatal("el archivo debe tener el prompt entero")
	}
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("cleanup debe borrar la carpeta")
	}
}
