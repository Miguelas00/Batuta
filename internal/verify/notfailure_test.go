package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Que falte una herramienta o que no haya tests no es un fallo del código.
func TestRunNotAFailure(t *testing.T) {
	dir := t.TempDir()
	checks := []Check{{Label: "no-existe-xyz test", Cmd: []string{"no-existe-xyz", "test"}}}
	if _, err := exec.LookPath(pythonBin()); err == nil {
		checks = append(checks, Check{Label: "unittest", Cmd: []string{pythonBin(), "-c", "import sys; sys.exit(5)", "-m", "unittest"}})
	}
	r := Run(context.Background(), dir, checks, time.Minute)
	if !r.OK || r.Ran != 0 || len(r.Skipped) != len(checks) {
		t.Fatalf("%+v", r)
	}
}

// Un test que deja un proceso en segundo plano no falla ni lo deja vivo.
func TestRunBackgroundChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	dir := t.TempDir()
	r := Run(context.Background(), dir, []Check{{Label: "x", Cmd: []string{"sh", "-c", "sleep 60 & echo $! > pid"}}}, time.Minute)
	if !r.OK || r.Ran != 1 {
		t.Fatalf("%+v", r)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strings.TrimSpace(string(b))).Output()
	if st := strings.TrimSpace(string(out)); st != "" && !strings.HasPrefix(st, "Z") {
		t.Fatalf("el proceso hijo sigue vivo: %q", st)
	}
}

// Si la edición borró la subcarpeta donde se verifica, es un fallo, no una
// herramienta sin instalar.
func TestRunMissingDirFails(t *testing.T) {
	r := Run(context.Background(), t.TempDir(), []Check{{Label: "x", Cmd: []string{"git", "version"}, Dir: "borrada"}}, time.Minute)
	if r.OK || r.Output == "" {
		t.Fatalf("%+v", r)
	}
}
