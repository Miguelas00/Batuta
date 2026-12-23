package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetect(t *testing.T) {
	d := t.TempDir()
	if Detect(d) != nil {
		t.Fatal("carpeta vacía: nada que verificar")
	}
	os.WriteFile(filepath.Join(d, "go.mod"), []byte("module x\n"), 0o644)
	cs := Detect(d)
	if len(cs) != 3 || cs[2].Label != "go test ./..." {
		t.Fatalf("go: %+v", cs)
	}
	n := t.TempDir()
	os.WriteFile(filepath.Join(n, "package.json"), []byte(`{"scripts":{"test":"vitest","build":"vite build","typecheck":"tsc"}}`), 0o644)
	cs = Detect(n)
	if len(cs) != 2 || cs[0].Label != "npm run typecheck" || cs[1].Label != "npm test" {
		t.Fatalf("node: %+v", cs)
	}
	m := t.TempDir()
	os.WriteFile(filepath.Join(m, "package.json"), []byte(`{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`), 0o644)
	if Detect(m) != nil {
		t.Fatal("el test por defecto de npm no cuenta")
	}
	py := t.TempDir()
	os.WriteFile(filepath.Join(py, "pyproject.toml"), []byte("[project]\nname = \"x\"\n"), 0o644)
	if cs := Detect(py); len(cs) != 1 || cs[0].Cmd[0] != "python" {
		t.Fatalf("python sin venv: %+v", cs)
	}
	venvPy := filepath.Join(py, ".venv", "bin", "python")
	os.MkdirAll(filepath.Dir(venvPy), 0o755)
	os.WriteFile(venvPy, []byte(""), 0o755)
	if cs := Detect(py); len(cs) != 1 || cs[0].Cmd[0] != "python" {
		t.Fatalf("sin confiar no debe ejecutar .venv del repo: %+v", cs)
	}
	if cs := DetectTrusted(py, true); len(cs) != 1 || cs[0].Cmd[0] != filepath.Join(py, ".venv", "bin", "python") {
		t.Fatalf("confiando en el repo debe usar .venv: %+v", cs)
	}
}

func TestRun(t *testing.T) {
	d := t.TempDir()
	ok := Run(context.Background(), d, Parse([]string{"true", "echo hola"}), time.Second)
	if !ok.OK || ok.Ran != 2 {
		t.Fatalf("%+v", ok)
	}
	bad := Run(context.Background(), d, Parse([]string{"true", "ls /no/existe/xyz", "echo nunca"}), time.Second)
	if bad.OK || bad.Ran != 2 || bad.Label != "ls /no/existe/xyz" || bad.Output == "" {
		t.Fatalf("debe parar en el primer fallo: %+v", bad)
	}
	slow := Run(context.Background(), d, Parse([]string{"sleep 5"}), 100*time.Millisecond)
	if slow.OK || !strings.Contains(slow.Output, "tiempo") {
		t.Fatalf("timeout: %+v", slow)
	}
	missing := Run(context.Background(), d, Parse([]string{"comando-que-no-existe-xyz"}), time.Second)
	if missing.Ran != 0 || len(missing.Skipped) != 1 {
		t.Fatalf("un comando inexistente no se cuenta como verificado, ni como fallo del código: %+v", missing)
	}
}

func TestTail(t *testing.T) {
	long := strings.Repeat("linea\n", 5000)
	if got := Tail(long, 100); len(got) > 120 || !strings.HasPrefix(got, "…") {
		t.Fatalf("%d %q", len(got), got[:10])
	}
	if Tail("corto", 100) != "corto" {
		t.Fatal()
	}
}

// Monorepo al estilo de LunaWindow: nada en la raíz, subproyectos en Python y Node.
func TestDetectMonorepo(t *testing.T) {
	d := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	write("backend/pyproject.toml", "[project]\nname = \"b\"\n")
	write("web/package.json", `{"scripts":{"test":"node --test src/"}}`)
	write("docs/README.md", "hola")
	write("node_modules/x/package.json", `{"scripts":{"test":"x"}}`)
	write(".oculta/go.mod", "module x\n")
	cs := Detect(d)
	if len(cs) != 2 || cs[0].Dir != "backend" || cs[1].Dir != "web" || cs[1].Label != "web: npm test" {
		t.Fatalf("monorepo: %+v", cs)
	}
	// Solo se verifica lo que se tocó.
	if got := ForChanges(cs, []string{"web/src/a.js"}); len(got) != 1 || got[0].Dir != "web" {
		t.Fatalf("solo web: %+v", got)
	}
	if got := ForChanges(cs, []string{"docs/README.md", "webextra/x"}); len(got) != 0 {
		t.Fatalf("docs no tiene tests: %+v", got)
	}
	// Los comandos de la raíz se ejecutan siempre.
	root := []Check{{Label: "make", Cmd: []string{"make"}}}
	if got := ForChanges(root, []string{"docs/README.md"}); len(got) != 1 {
		t.Fatalf("raíz: %+v", got)
	}
	// Run ejecuta en la subcarpeta.
	res := Run(context.Background(), d, []Check{{Label: "pwd", Cmd: []string{"pwd"}, Dir: "web"}}, 5*time.Second)
	if !res.OK {
		t.Fatalf("pwd en web: %+v", res)
	}
}

func TestDetectUv(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv no instalado")
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "pyproject.toml"), []byte("[project]\nname = \"x\"\n"), 0o644)
	os.WriteFile(filepath.Join(d, "uv.lock"), []byte(""), 0o644)
	if cs := Detect(d); len(cs) != 1 || strings.Join(cs[0].Cmd, " ") != "uv run --frozen python -m unittest -q" || cs[0].Blocked == "" {
		t.Fatalf("uv sin aprobar debe quedar bloqueado: %+v", cs)
	}
	if cs := DetectTrusted(d, true); len(cs) != 1 || cs[0].Blocked != "" {
		t.Fatalf("uv aprobado: %+v", cs)
	}
}

func TestVenvNeedsTrust(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "pyproject.toml"), []byte("[project]\nname = \"x\"\n"), 0o644)
	os.MkdirAll(filepath.Join(d, ".venv"), 0o755)
	cs := Detect(d)
	if len(cs) != 1 || !strings.Contains(cs[0].Blocked, "batuta confiar") {
		t.Fatalf("con .venv y sin aprobar no debe usar python global: %+v", cs)
	}
	// En un monorepo, la explicación lleva el nombre del subproyecto.
	m := t.TempDir()
	os.MkdirAll(filepath.Join(m, "api", ".venv"), 0o755)
	os.WriteFile(filepath.Join(m, "api", "pyproject.toml"), []byte("[project]\nname = \"x\"\n"), 0o644)
	if cs := Detect(m); len(cs) != 1 || !strings.HasPrefix(cs[0].Blocked, "api: ") {
		t.Fatalf("monorepo: %+v", cs)
	}
}

func TestRunSkipsBlocked(t *testing.T) {
	checks := []Check{
		{Label: "no", Cmd: []string{"false"}, Blocked: "motivo"},
		{Label: "sí", Cmd: []string{"true"}},
	}
	res := Run(context.Background(), t.TempDir(), checks, 5*time.Second)
	if !res.OK || res.Ran != 1 || len(res.Skipped) != 1 || res.Skipped[0] != "motivo" {
		t.Fatalf("bloqueados no se ejecutan: %+v", res)
	}
}

func TestPytestOrUnittest(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "pyproject.toml"), []byte("[project]\nname = \"x\"\n"), 0o644)
	if cs := Detect(d); len(cs) != 1 || strings.Join(cs[0].Cmd[1:], " ") != "-m unittest -q" {
		t.Fatalf("sin pytest declarado → unittest: %+v", cs)
	}
	os.WriteFile(filepath.Join(d, "pyproject.toml"), []byte("[project]\nname = \"x\"\n[dependency-groups]\ndev = [\"pytest>=8\"]\n"), 0o644)
	if cs := Detect(d); len(cs) != 1 || strings.Join(cs[0].Cmd[1:], " ") != "-m pytest -q -x" {
		t.Fatalf("con pytest declarado → pytest: %+v", cs)
	}
	c := t.TempDir()
	os.WriteFile(filepath.Join(c, "setup.cfg"), []byte("[metadata]\nname = x\n"), 0o644)
	os.WriteFile(filepath.Join(c, "conftest.py"), []byte(""), 0o644)
	if cs := Detect(c); len(cs) != 1 || cs[0].Cmd[2] != "pytest" {
		t.Fatalf("conftest.py → pytest: %+v", cs)
	}
}

func TestUntrustedBlocksEverything(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	for _, c := range DetectTrusted(dir, false) {
		if c.Blocked == "" {
			t.Fatalf("sin aprobar no se ejecuta nada: %+v", c)
		}
	}
	for _, c := range DetectTrusted(dir, true) {
		if c.Blocked != "" {
			t.Fatalf("aprobado sí: %+v", c)
		}
	}
	os.WriteFile(filepath.Join(dir, "go.mod"), nil, 0o644)
	os.Remove(filepath.Join(dir, "go.mod"))
	os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\ttouch PWNED\n"), 0o644)
	if r := Run(context.Background(), dir, Detect(dir), time.Minute); r.Ran != 0 {
		t.Fatal("un Makefile de un repo sin aprobar no debe ejecutarse")
	}
	if _, err := os.Stat(filepath.Join(dir, "PWNED")); err == nil {
		t.Fatal("se ejecutó el Makefile")
	}
}

// Un package.json sin tests no tapa el pyproject.toml de al lado.
func TestPackageJSONWithoutTestsFallsThrough(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"lint":"eslint ."}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n"), 0o644)
	if cs := DetectTrusted(dir, true); len(cs) != 1 || cs[0].Label != "make" {
		t.Fatalf("debía caer en make: %+v", cs)
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{max: 5}
	b.Write([]byte("abc"))
	b.Write([]byte("defg"))
	if b.String() != "cdefg" {
		t.Fatalf("%q", b.String())
	}
	b.Write([]byte("0123456789"))
	if b.String() != "56789" {
		t.Fatalf("%q", b.String())
	}
}

func TestConfiguredUntrusted(t *testing.T) {
	if cs := Configured([]string{"make"}, false); len(cs) != 1 || cs[0].Blocked == "" {
		t.Fatalf("sin aprobar, `verificar:` también se bloquea: %+v", cs)
	}
	if cs := Configured([]string{"make"}, true); cs[0].Blocked != "" {
		t.Fatal("aprobado, se ejecuta")
	}
}
