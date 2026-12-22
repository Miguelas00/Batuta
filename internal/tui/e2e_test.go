package tui

// Pruebas de principio a fin con la CLI falsa (ver fakecli_test.go): Batuta
// entero (router, adaptadores, verificación, deshacer, caché) contra unos
// claude y agy de mentira. No gastan cuota ni tocan tu configuración.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/orchestrator"
	"github.com/Miguelas00/Batuta/internal/provider/agy"
	"github.com/Miguelas00/Batuta/internal/router"
	"github.com/Miguelas00/Batuta/internal/trust"
	"github.com/Miguelas00/Batuta/internal/usage"
	"github.com/Miguelas00/Batuta/internal/verify"
)

const (
	sumaOK    = "package demo\n\nfunc Suma(a, b int) int { return a + b }\n"
	sumaMal   = "package demo\n\nfunc Suma(a, b int) int { return a - b }\n"
	sumaTest  = "package demo\n\nimport \"testing\"\n\nfunc TestSuma(t *testing.T) {\n\tif Suma(2, 3) != 5 {\n\t\tt.Fatal(\"mal\")\n\t}\n}\n"
	sumaDoble = "package demo\n\n// Suma devuelve a + b.\nfunc Suma(a, b int) int { return a + b }\n"
)

var helium = config.Target{Provider: "agy", Model: "gemini-helium-low"}

// goRepo crea un proyecto Go de prueba con git y su primer commit.
func goRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("sin go")
	}
	dir := t.TempDir()
	files := map[string]string{"go.mod": "module demo\n\ngo 1.21\n", "suma.go": sumaOK, "suma_test.go": sumaTest}
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "inicial"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// openApp abre Batuta en dir como lo haría `batuta` (app.New), con el
// proyecto aprobado o no.
func openApp(t *testing.T, dir string, trusted bool) *app.App {
	t.Helper()
	if trusted {
		if _, err := trust.Trust(usage.DefaultDir(), dir); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	a, err := app.New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if a.ProjectTrusted != trusted {
		t.Fatalf("proyecto aprobado = %v, quería %v", a.ProjectTrusted, trusted)
	}
	return a
}

func editModel(a *app.App, forced config.Target) model {
	m := newModel(a, "dark", nil, nil)
	m.welcomed, m.edit = true, true
	m.forced = &forced
	return m
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// a, b, c y e: la IA rompe un test, Batuta lo detecta, la IA lo corrige en la
// misma sesión, la verificación pasa y /deshacer lo deja todo como estaba.
func TestE2EEditVerifyFixUndo(t *testing.T) {
	log := fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "FAIL: TestSuma", Reply: "Corregido.", Write: map[string]string{"suma.go": sumaDoble}},
		{Tool: "agy", Match: "documenta la suma", Reply: "Hecho.", Write: map[string]string{"suma.go": sumaMal}},
	})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, true), helium)

	m = typeAndSend(t, m, "documenta la suma")

	cs := calls(t, log)
	if len(cs) != 2 {
		t.Fatalf("esperaba la edición y una corrección, hubo %d llamadas: %+v", len(cs), cs)
	}
	if !strings.Contains(cs[1].Prompt, "FAIL: TestSuma") {
		t.Fatalf("la corrección debe llevar el fallo de los tests: %q", cs[1].Prompt)
	}
	if !argsHave(cs[1].Args, "--conversation", "agy-sesion-1") {
		t.Fatalf("la corrección debe reanudar la sesión de agy: %v", cs[1].Args)
	}
	for i, c := range cs {
		if !argsHave(c.Args, "--settings", agy.SafeSettingsForTest()) || !argsHave(c.Args, "--mode", "accept-edits") {
			t.Fatalf("llamada %d: agy debe editar sin ningún comando permitido: %v", i+1, c.Args)
		}
	}
	if got := read(t, filepath.Join(dir, "suma.go")); got != sumaDoble {
		t.Fatalf("suma.go tras corregir = %q", got)
	}
	if m.fix != nil || m.busy || len(m.undo) != 1 {
		t.Fatalf("debía acabar verificado y con una entrada para deshacer: fix=%v busy=%v undo=%d", m.fix, m.busy, len(m.undo))
	}

	m = typeAndSend(t, m, "/deshacer")
	if got := read(t, filepath.Join(dir, "suma.go")); got != sumaOK {
		t.Fatalf("/deshacer no recuperó suma.go: %q", got)
	}
	if len(m.undo) != 0 {
		t.Fatalf("la pila de deshacer debía quedar vacía: %d", len(m.undo))
	}
}

// d: sin cuota, Batuta pasa a la siguiente IA y apunta la cuota agotada.
func TestE2EFallbackOnQuota(t *testing.T) {
	log := fakeEnv(t, []fakeRule{
		{Tool: "agy", Fail: "quota"},
		{Tool: "claude", Reply: "hola desde claude"},
	})
	a := openApp(t, goRepo(t), true)
	task, err := app.Prepare("di hola", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := router.Decision{Kind: router.KindSimple, Rule: "prueba", Chain: []config.Target{helium, {Provider: "claude", Model: "haiku"}}}
	res, err := a.Run(context.Background(), task, d, app.RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Target.Provider != "claude" || res.Text != "hola desde claude" {
		t.Fatalf("debía contestar Claude: %+v", res.Target)
	}
	if _, out := a.Store.ExhaustedUntil(helium); !out {
		t.Fatal("Helium debía quedar marcado sin cuota")
	}
	cs := calls(t, log)
	if len(cs) != 2 || !argsHave(cs[1].Args, "--disallowedTools", "Bash,PowerShell,Monitor") {
		t.Fatalf("Claude nunca lleva terminal: %+v", cs)
	}
}

// d: un fallo que no es de cuota para en seco (no gasta otra IA repitiéndolo).
func TestE2EOtherErrorStops(t *testing.T) {
	log := fakeEnv(t, []fakeRule{{Tool: "agy", Fail: "otro"}, {Tool: "claude", Reply: "no debería"}})
	a := openApp(t, goRepo(t), true)
	task, _ := app.Prepare("di hola", nil, nil)
	d := router.Decision{Kind: router.KindSimple, Rule: "prueba", Chain: []config.Target{helium, {Provider: "claude", Model: "haiku"}}}
	if _, err := a.Run(context.Background(), task, d, app.RunOptions{}); err == nil {
		t.Fatal("debía fallar")
	}
	for _, c := range calls(t, log) {
		if c.Tool == "claude" {
			t.Fatal("no debía probar con Claude")
		}
	}
}

// f: un plan de dos pasos; el segundo recibe el resultado del primero y, al
// relanzarlo, los dos salen de la caché sin llamar a ninguna IA.
func TestE2EPlanAndCache(t *testing.T) {
	log := fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "PASO DOS", Reply: "informe final"},
		{Tool: "agy", Match: "PASO UNO", Reply: "datos del paso uno"},
	})
	a := openApp(t, goRepo(t), true)
	newPlan := func() *orchestrator.Plan {
		p := &orchestrator.Plan{Goal: "prueba de plan", Source: "test", Steps: []*orchestrator.Step{
			{ID: "uno", Title: "Uno", Kind: router.KindSimple, Prompt: "PASO UNO", Use: []config.Target{helium}},
			{ID: "dos", Title: "Dos", Kind: router.KindSimple, Prompt: "PASO DOS", Needs: []string{"uno"}, Use: []config.Target{helium}},
		}}
		if err := p.Assign(a.Router); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := orchestrator.Execute(context.Background(), a, newPlan(), orchestrator.Hooks{}); err != nil {
		t.Fatal(err)
	}
	cs := calls(t, log)
	if len(cs) != 2 || !strings.Contains(cs[1].Prompt, "datos del paso uno") {
		t.Fatalf("el paso dos debe recibir el resultado del uno: %+v", cs)
	}
	for _, c := range cs {
		if !argsHave(c.Args, "--mode", "plan") || !argsHave(c.Args, "--settings", agy.SafeSettingsForTest()) {
			t.Fatalf("los pasos que no editan van en solo lectura y sin comandos: %v", c.Args)
		}
	}
	if _, err := orchestrator.Execute(context.Background(), a, newPlan(), orchestrator.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if n := len(calls(t, log)); n != 2 {
		t.Fatalf("al relanzar debía usar la caché: %d llamadas", n)
	}
}

// g: en un proyecto sin aprobar Batuta no ejecuta nada del repo (ni go test)
// y Claude no carga la configuración del proyecto.
func TestE2EUntrustedProject(t *testing.T) {
	log := fakeEnv(t, []fakeRule{{Tool: "claude", Reply: "Hecho.", Write: map[string]string{"suma.go": sumaMal}}})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, false), config.Target{Provider: "claude", Model: "sonnet"})

	m = typeAndSend(t, m, "documenta la suma")
	if m.confirm != nil { // aviso de tarea cara de Claude: seguir
		m = typeAndSend(t, m, "")
	}

	cs := calls(t, log)
	if len(cs) != 1 {
		t.Fatalf("sin aprobar no se verifica, así que tampoco hay corrección: %d llamadas", len(cs))
	}
	for _, want := range [][]string{{"--setting-sources", "user"}, {"--strict-mcp-config"}, {"--disallowedTools", "Bash,PowerShell,Monitor"}, {"--permission-mode", "acceptEdits"}} {
		if !argsHave(cs[0].Args, want...) {
			t.Fatalf("a Claude le falta %v: %v", want, cs[0].Args)
		}
	}
	if m.fix != nil || len(m.undo) != 1 {
		t.Fatalf("la edición se apunta para deshacer y no se corrige: fix=%v undo=%d", m.fix, len(m.undo))
	}
}

// h: flujo programar entero desde la TUI. Gemini analiza, Claude planifica (en
// modo ligero), Gemini implementa y rompe el test, Batuta lo detecta con go test
// de verdad, Gemini lo arregla en su misma sesión y luego revisa.
func TestE2EProgramarFlowVerifiesAndFixes(t *testing.T) {
	log := fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "FAIL: TestSuma", Reply: "Corregido.", Write: map[string]string{"suma.go": sumaDoble}},
		{Tool: "agy", Match: "Revisar los cambios", Reply: "Está bien."},
		{Tool: "agy", Match: "Implementar el cambio", Reply: "Hecho.", Write: map[string]string{"suma.go": sumaMal}},
		{Tool: "agy", Match: "Analizar el código", Reply: "Suma está en suma.go; test en suma_test.go."},
		{Tool: "claude", Reply: "1. Añade un comentario a Suma en suma.go."},
	})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, true), helium)
	m.forced = nil // automático: cada paso con su IA

	m = typeAndSend(t, m, "/flujo programar documenta la suma")
	if m.review == nil {
		t.Fatal("debería abrirse el plan para aprobarlo")
	}
	m = typeAndSend(t, m, "") // Enter: ejecutar
	if m.confirm != nil {     // aviso de tarea cara de Claude: seguir
		m = typeAndSend(t, m, "")
	}

	cs := calls(t, log)
	var tools []string
	for _, c := range cs {
		tools = append(tools, c.Tool)
	}
	// analizar, planificar, implementar, arreglo, revisar.
	if strings.Join(tools, ",") != "agy,claude,agy,agy,agy" {
		t.Fatalf("llamadas inesperadas: %v", tools)
	}
	plan, impl, fix := cs[1], cs[2], cs[3]
	if !strings.Contains(plan.Prompt, "Suma está en suma.go") || plan.Dir == dir {
		t.Fatalf("Claude planifica solo con el análisis y fuera del proyecto (ligero): dir=%s", plan.Dir)
	}
	if !strings.Contains(impl.Prompt, "Añade un comentario a Suma") {
		t.Fatal("Gemini debe implementar siguiendo el plan de Claude")
	}
	if !strings.Contains(fix.Prompt, "FAIL: TestSuma") || !argsHave(fix.Args, "--conversation", "agy-sesion-1") ||
		!argsHave(fix.Args, "--mode", "accept-edits") || !argsHave(fix.Args, "--settings", agy.SafeSettingsForTest()) {
		t.Fatalf("el arreglo lleva el fallo, reanuda la sesión y edita sin comandos: %v", fix.Args)
	}
	if !argsHave(cs[4].Args, "--mode", "plan") {
		t.Fatalf("la revisión va en solo lectura: %v", cs[4].Args)
	}
	if got := read(t, filepath.Join(dir, "suma.go")); got != sumaDoble {
		t.Fatalf("suma.go tras el flujo = %q", got)
	}
	if m.flow != nil || m.busy || len(m.undo) != 1 {
		t.Fatalf("debía acabar con una entrada para deshacer: flow=%v busy=%v undo=%d", m.flow, m.busy, len(m.undo))
	}
}

// i: si ni Gemini ni Sonnet lo arreglan, el flujo se para sin revisar.
func TestE2EProgramarFlowStopsWhenStillFailing(t *testing.T) {
	log := fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "Implementar el cambio", Reply: "Hecho.", Write: map[string]string{"suma.go": sumaMal}},
		{Tool: "agy", Match: "Analizar el código", Reply: "informe"},
		{Tool: "agy", Match: "FAIL: TestSuma", Reply: "Lo intento."},
		{Tool: "claude", Match: "FAIL: TestSuma", Reply: "Tampoco."},
		{Tool: "claude", Reply: "plan"},
	})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, true), helium)
	m.forced = nil // automático: cada paso con su IA
	m = typeAndSend(t, m, "/flujo programar documenta la suma")
	m = typeAndSend(t, m, "")
	for m.confirm != nil {
		m = typeAndSend(t, m, "")
	}
	cs := calls(t, log)
	var tools []string
	for _, c := range cs {
		tools = append(tools, c.Tool)
	}
	// analizar, planificar, implementar, arreglo con Gemini, arreglo con Sonnet; sin revisar.
	if strings.Join(tools, ",") != "agy,claude,agy,agy,claude" {
		t.Fatalf("llamadas inesperadas: %v", tools)
	}
	son := cs[4]
	if !argsHave(son.Args, "--model", "sonnet") && !argsHave(son.Args, "--model=sonnet") {
		t.Fatalf("el último intento debe ir a Sonnet: %v", son.Args)
	}
	if !argsHave(son.Args, "--disallowedTools", "Bash,PowerShell,Monitor") || !strings.Contains(son.Prompt, "documenta la suma") {
		t.Fatalf("Sonnet sin terminal y con la petición original: %v", son.Args)
	}
	if len(m.undo) != 1 {
		t.Fatalf("lo editado se puede deshacer aunque falle: undo=%d", len(m.undo))
	}
}

func TestStepFixNotice(t *testing.T) {
	m := model{width: 80}
	p := &orchestrator.Plan{Goal: "x", Steps: []*orchestrator.Step{{ID: "implementar", Title: "Implementar"}}}
	m.flow = &flowRun{plan: p, states: make([]stepState, 1)}
	next, cmd := m.handleStepFix(stepFixMsg{run: m.flow, i: 0, attempt: 2, tries: 2, target: "claude:sonnet", escalated: true,
		failed: verify.Result{Label: "go test ./...", Output: "FAIL: TestSuma"}})
	if cmd == nil || next.(model).flow.states[0].activity != "corrigiendo" || next.(model).flow.states[0].target != "claude:sonnet" {
		t.Fatal("debería avisar y marcar el paso como corrigiendo con la IA nueva")
	}
	// De otra ejecución: se ignora.
	if _, cmd := m.handleStepFix(stepFixMsg{run: &flowRun{}, i: 0}); cmd != nil {
		t.Fatal("un aviso de otra ejecución no debe imprimirse")
	}
}
