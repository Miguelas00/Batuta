package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/router"
	"github.com/Miguelas00/Batuta/internal/verify"
)

// fakeAI responde "<proveedor>:<modelo> hizo: <primera línea de la tarea>" y
// guarda los prompts recibidos.
type fakeAI struct {
	name    string
	mu      sync.Mutex
	prompts []string
	reqs    []provider.Request
}

func (f *fakeAI) Name() string                                     { return f.name }
func (f *fakeAI) Available(context.Context) error                  { return nil }
func (f *fakeAI) Models(context.Context) ([]provider.Model, error) { return nil, nil }
func (f *fakeAI) Run(_ context.Context, req provider.Request) (*provider.Response, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, req.Prompt)
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return &provider.Response{Provider: f.name, Model: req.Model, Text: "RESULTADO de " + f.name + ":" + req.Model}, nil
}

func testApp(t *testing.T) (*app.App, *fakeAI, *fakeAI) {
	t.Helper()
	cfg, err := config.Parse(config.DefaultsYAML())
	if err != nil {
		t.Fatal(err)
	}
	cl, ag := &fakeAI{name: "claude"}, &fakeAI{name: "agy"}
	return &app.App{
		Providers: map[string]provider.Provider{"claude": cl, "agy": ag},
		Cfg:       cfg,
		WorkDir:   t.TempDir(),
		Router:    &router.Router{Cfg: cfg, Installed: map[string]bool{"claude": true, "agy": true}},
	}, cl, ag
}

func TestBuiltinFlowsAreValid(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	flows, err := LoadFlows(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"memoria", "investigar", "programar"} {
		if _, ok := FindFlow(flows, name); !ok {
			t.Errorf("falta el flujo %q", name)
		}
	}
}

func TestMemoriaAssignment(t *testing.T) {
	a, _, _ := testApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	flows, _ := LoadFlows(a.WorkDir)
	f, _ := FindFlow(flows, "memoria")
	p, err := f.Plan("Haz la memoria de la práctica 3", nil, a.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Assign(a.Router); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, s := range p.Steps {
		got = append(got, s.Target().String())
	}
	want := "agy:gemini-helium-high claude:opus agy:gemini-4-neon-medium"
	if strings.Join(got, " ") != want {
		t.Fatalf("asignación = %v; quiero %s", got, want)
	}
	if !strings.Contains(p.CostSummary(), "Claude: 1 (opus)") {
		t.Errorf("el resumen de gasto debería decir 1 llamada a Opus: %s", p.CostSummary())
	}
}

func TestValidate(t *testing.T) {
	cyc := &Plan{Steps: []*Step{{ID: "a", Needs: []string{"b"}}, {ID: "b", Needs: []string{"a"}}}}
	if err := cyc.Validate(); err == nil || !strings.Contains(err.Error(), "círculo") {
		t.Errorf("debería detectar el ciclo: %v", err)
	}
	missing := &Plan{Steps: []*Step{{ID: "a", Needs: []string{"x"}}}}
	if err := missing.Validate(); err == nil {
		t.Error("debería detectar dependencias que no existen")
	}
	ok := &Plan{Steps: []*Step{{ID: "a", Kind: "rarisimo"}, {ID: "b", Needs: []string{"a"}}}}
	if err := ok.Validate(); err != nil || ok.Steps[0].Kind != router.KindGeneral || !ok.Steps[1].Show {
		t.Errorf("kind desconocido → general y el último paso se muestra: %v %+v", err, ok.Steps)
	}
}

func TestParsePlannedSteps(t *testing.T) {
	in := "```json\n{\"steps\":[{\"id\":\"leer\",\"title\":\"Leer\",\"kind\":\"read\",\"instruction\":\"x\",\"needs\":[],\"uses_files\":true,\"edits_files\":false}]}\n```"
	steps, err := ParsePlannedSteps(in)
	if err != nil || len(steps) != 1 || steps[0].ID != "leer" || !steps[0].UsesFiles {
		t.Fatalf("no se leyó bien: %+v %v", steps, err)
	}
	step := `{"id":"a","title":"A","kind":"read","instruction":"x","needs":[],"uses_files":false,"edits_files":false}`
	for name, txt := range map[string]string{
		"texto detrás":          `{"steps":[` + step + `]}, y ya está`,
		"pasos seguidos":        step + "," + strings.Replace(step, `"a"`, `"b"`, 1),
		"lista suelta":          "[" + step + "]",
		"texto delante y fence": "Aquí tienes:\n```json\n{\"steps\":[" + step + "]}\n```",
	} {
		if got, err := ParsePlannedSteps(txt); err != nil || len(got) == 0 || got[0].ID != "a" {
			t.Errorf("%s: no se leyó: %v %+v", name, err, got)
		}
	}
	if _, err := ParsePlannedSteps("no es json"); err == nil {
		t.Error("debería fallar con texto que no es JSON")
	}
}

func TestExecutePassesResultsAndSaves(t *testing.T) {
	a, cl, ag := testApp(t)
	doc := filepath.Join(a.WorkDir, "enunciado.md")
	os.WriteFile(doc, []byte("# Práctica"), 0o644)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	flows, _ := LoadFlows(a.WorkDir)
	f, _ := FindFlow(flows, "memoria")
	p, err := f.Plan("Haz la memoria de la práctica 3", []string{"enunciado.md"}, a.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	p.Assign(a.Router)

	var started []int
	run, err := Execute(context.Background(), a, p, Hooks{OnStepStart: func(i int, _ *Step) { started = append(started, i) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Results) != 3 || len(started) != 3 {
		t.Fatalf("deberían ejecutarse los 3 pasos: %d", len(run.Results))
	}
	// Opus (redactar) recibe el resultado de leer, NO los adjuntos.
	if len(cl.prompts) != 1 || !strings.Contains(cl.prompts[0], "RESULTADO de agy:gemini-helium-high") ||
		strings.Contains(cl.prompts[0], doc) || !strings.Contains(cl.prompts[0], "Haz la memoria de la práctica 3") {
		t.Fatalf("prompt de redactar inesperado:\n%s", cl.prompts)
	}
	// Leer y revisar sí reciben el adjunto.
	if len(ag.reqs) != 2 || !strings.Contains(ag.prompts[0], doc) || len(ag.reqs[0].Files) != 1 || len(ag.reqs[0].AddDirs) != 0 { // está dentro del proyecto: no hace falta abrir su carpeta aparte
		t.Fatalf("los pasos de Gemini deberían recibir el adjunto: %+v", ag.reqs)
	}
	for _, r := range run.Results {
		if _, err := os.Stat(r.File); err != nil {
			t.Errorf("no se guardó la salida de %s", r.Step.ID)
		}
	}
	if _, err := os.Stat(filepath.Join(run.Dir, "plan.md")); err != nil {
		t.Error("debería guardarse plan.md")
	}
}

func TestEditsOnlyWhenStepAllows(t *testing.T) {
	a, cl, ag := testApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	flows, _ := LoadFlows(a.WorkDir)
	f, _ := FindFlow(flows, "programar")
	p, _ := f.Plan("Añade un endpoint", nil, a.WorkDir)
	p.Assign(a.Router)
	if _, err := Execute(context.Background(), a, p, Hooks{}); err != nil {
		t.Fatal(err)
	}
	// Claude solo planifica: en modo ligero y sin editar.
	if len(cl.reqs) != 1 || cl.reqs[0].AllowEdits || !cl.reqs[0].Light {
		t.Fatalf("planificar (Claude) debería ir ligero y sin editar: %+v", cl.reqs)
	}
	edits := 0
	for _, r := range ag.reqs {
		if r.AllowEdits {
			edits++
		}
	}
	if len(ag.reqs) != 3 || edits != 1 {
		t.Fatalf("Gemini analiza, implementa (el único que edita) y revisa: %d llamadas, %d editan", len(ag.reqs), edits)
	}
}

// fixAI es como fakeAI pero devuelve un id de sesión por IA (para comprobar
// que la autocorrección reanuda la sesión del paso).
type fixAI struct{ fakeAI }

func (f *fixAI) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	r, err := f.fakeAI.Run(ctx, req)
	if r != nil {
		r.SessionID = f.name + "-sesion"
	}
	return r, err
}

// programarPlan: el flujo programar con IAs falsas y un Verify que falla las
// primeras `fails` veces.
func programarPlan(t *testing.T, fails int) (*app.App, *Plan, *fixAI, *fixAI, Hooks, *int, *[]string) {
	t.Helper()
	a, _, _ := testApp(t)
	cl, ag := &fixAI{fakeAI{name: "claude"}}, &fixAI{fakeAI{name: "agy"}}
	a.Providers = map[string]provider.Provider{"claude": cl, "agy": ag}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	flows, _ := LoadFlows(a.WorkDir)
	f, _ := FindFlow(flows, "programar")
	p, err := f.Plan("Añade un endpoint", nil, a.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	p.Assign(a.Router)
	calls := 0
	var fixes []string
	h := Hooks{
		Verify: func(context.Context) *verify.Result {
			calls++
			if calls <= fails {
				return &verify.Result{Label: "go test ./...", Output: "FAIL: TestEndpoint", Ran: 1}
			}
			return &verify.Result{OK: true, Label: "go test ./...", Ran: 1}
		},
		OnFix: func(_, attempt, tries int, tg config.Target, up bool, _ verify.Result) {
			fixes = append(fixes, fmt.Sprintf("%d/%d %s %v", attempt, tries, tg, up))
		},
	}
	return a, p, cl, ag, h, &calls, &fixes
}

func TestProgramarVerifiesAndFixesInSameSession(t *testing.T) {
	a, p, cl, ag, h, calls, fixes := programarPlan(t, 1)
	run, err := Execute(context.Background(), a, p, h)
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 2 || len(*fixes) != 1 || (*fixes)[0] != "1/2 agy:gemini-helium-high false" {
		t.Fatalf("verificaciones %d, arreglos %v", *calls, *fixes)
	}
	// analizar, implementar, arreglo, revisar = 4 llamadas a Gemini; Claude solo planifica.
	if len(ag.reqs) != 4 || len(cl.reqs) != 1 {
		t.Fatalf("llamadas: agy %d, claude %d", len(ag.reqs), len(cl.reqs))
	}
	fix := ag.reqs[2]
	if !fix.AllowEdits || fix.SessionID != "agy-sesion" || !strings.Contains(fix.Prompt, "FAIL: TestEndpoint") {
		t.Fatalf("el arreglo debería editar, reanudar la sesión y llevar el fallo: %+v", fix)
	}
	var impl StepResult
	for _, r := range run.Results {
		if r.Step.ID == "implementar" {
			impl = r
		}
	}
	if impl.Verify == nil || !impl.Verify.OK || len(impl.Fixes) != 1 || impl.Fixes[0].Target != "agy:gemini-helium-high" || !strings.Contains(impl.Res.Text, "Autocorrección 1") {
		t.Fatalf("resultado de implementar: %+v", impl)
	}
}

func TestProgramarEscalatesToSonnetThenStops(t *testing.T) {
	a, p, cl, ag, h, calls, fixes := programarPlan(t, 99)
	run, err := Execute(context.Background(), a, p, h)
	if err == nil || !strings.Contains(err.Error(), "sigue fallando") {
		t.Fatalf("debería parar si sigue fallando: %v", err)
	}
	want := []string{"1/2 agy:gemini-helium-high false", "2/2 claude:sonnet true"}
	if strings.Join(*fixes, ",") != strings.Join(want, ",") || *calls != 3 {
		t.Fatalf("arreglos %v (verificaciones %d)", *fixes, *calls)
	}
	// Sonnet empieza sesión nueva: recibe la petición original y no reanuda la de Gemini.
	son := cl.reqs[len(cl.reqs)-1]
	if son.Model != "sonnet" || son.SessionID != "" || !son.AllowEdits || !strings.Contains(son.Prompt, "Añade un endpoint") {
		t.Fatalf("petición a Sonnet: %+v", son)
	}
	// No se revisa algo que no funciona.
	for _, r := range ag.reqs {
		if strings.Contains(r.Prompt, "Revisar los cambios") {
			t.Fatal("no debería revisar si la verificación falla")
		}
	}
	for _, r := range run.Results {
		if r.Step.ID == "implementar" && (r.File == "" || r.Verify == nil || r.Verify.OK) {
			t.Fatalf("implementar debería guardar su salida y el fallo: %+v", r)
		}
	}
}

func TestVerifyNeedsEditsAndHook(t *testing.T) {
	a, p, _, ag, _, _, _ := programarPlan(t, 99)
	if _, err := Execute(context.Background(), a, p, Hooks{}); err != nil { // la CLI: sin hook, sin verificar
		t.Fatal(err)
	}
	if len(ag.reqs) != 3 {
		t.Fatalf("sin hook no hay arreglos: %d llamadas a Gemini", len(ag.reqs))
	}
	f := Flow{Name: "x", Steps: []FlowStep{{ID: "a", Kind: "code", Verify: true, Prompt: "x"}}}
	pl, err := f.Plan("x", nil, a.WorkDir)
	if err != nil || pl.Steps[0].Verify {
		t.Fatal("verify sin edits no debe activarse")
	}
}

func TestSlug(t *testing.T) {
	if s := slug("Haz la memoria de la Práctica 3!!"); s != "haz-la-memoria-de-la-practica-3" {
		t.Errorf("slug = %q", s)
	}
}

// barrierAI solo responde cuando le han llegado `want` llamadas a la vez
// (prueba que los pasos independientes van en paralelo).
type barrierAI struct {
	fakeAI
	want    int
	arrived chan struct{}
	fail    string // si la tarea contiene esto, falla
}

func (b *barrierAI) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	if b.fail != "" && strings.Contains(req.Prompt, b.fail) {
		return nil, errors.New("fallo simulado")
	}
	b.arrived <- struct{}{}
	select {
	case <-time.After(3 * time.Second):
		return nil, errors.New("no llegaron en paralelo")
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	for len(b.arrived) < b.want {
		select {
		case <-time.After(3 * time.Second):
			return nil, errors.New("no llegaron en paralelo")
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return &provider.Response{Provider: b.name, Text: "ok"}, nil
}

func parallelPlan(a *app.App) *Plan {
	g := []config.Target{{Provider: "agy", Model: "gemini-helium-low"}}
	p := &Plan{Goal: "x", Steps: []*Step{
		{ID: "a", Title: "A", Kind: router.KindRead, Prompt: "tarea A", Use: g},
		{ID: "b", Title: "B", Kind: router.KindRead, Prompt: "tarea B", Use: g},
		{ID: "c", Title: "C", Kind: router.KindRead, Prompt: "tarea C", Use: g, Needs: []string{"a", "b"}},
	}}
	p.Validate()
	p.Assign(a.Router)
	return p
}

func TestIndependentStepsRunInParallel(t *testing.T) {
	a, _, _ := testApp(t)
	b := &barrierAI{fakeAI: fakeAI{name: "agy"}, want: 2, arrived: make(chan struct{}, 10)}
	a.Providers["agy"] = b
	run, err := Execute(context.Background(), a, parallelPlan(a), Hooks{})
	if err != nil {
		t.Fatalf("A y B deberían ir en paralelo y luego C: %v", err)
	}
	if len(run.Results) != 3 || run.Results[2].Step.ID != "c" {
		t.Fatalf("resultados en orden del plan: %+v", run.Results)
	}
}

func TestErrorCancelsTheRest(t *testing.T) {
	a, _, _ := testApp(t)
	b := &barrierAI{fakeAI: fakeAI{name: "agy"}, want: 2, arrived: make(chan struct{}, 10), fail: "tarea A"}
	a.Providers["agy"] = b
	run, err := Execute(context.Background(), a, parallelPlan(a), Hooks{})
	if err == nil || !strings.Contains(err.Error(), "«A»") {
		t.Fatalf("debería fallar por el paso A: %v", err)
	}
	for _, r := range run.Results {
		if r.Step.ID == "c" {
			t.Fatal("C depende de A: no debe ejecutarse si A falla")
		}
	}
}

func TestDocExamplesAreValid(t *testing.T) {
	files, _ := filepath.Glob("../../docs/ejemplos/*.yaml")
	if len(files) == 0 {
		t.Fatal("no se encontraron ejemplos en docs/ejemplos")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if _, err := ParseFlow(b); err != nil {
			t.Errorf("%s no es un flujo válido: %v", f, err)
		}
	}
	if _, err := ParseFlow([]byte("name: x\nsteps: [{id: a, kind: read}]")); err == nil {
		t.Error("un paso sin prompt debería dar error")
	}
}

func TestLightStepsRunWithoutTools(t *testing.T) {
	a, cl, ag := testApp(t)
	os.WriteFile(filepath.Join(a.WorkDir, "e.md"), []byte("x"), 0o644)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	flows, _ := LoadFlows(a.WorkDir)
	f, _ := FindFlow(flows, "memoria")
	p, _ := f.Plan("Memoria", []string{"e.md"}, a.WorkDir)
	p.Assign(a.Router)
	if _, err := Execute(context.Background(), a, p, Hooks{}); err != nil {
		t.Fatal(err)
	}
	// redactar (Opus): solo texto → ligero y en carpeta vacía
	if r := cl.reqs[0]; !r.Light || r.WorkDir == a.WorkDir {
		t.Fatalf("redactar debería ir ligero en carpeta vacía: %+v", r)
	}
	// leer y revisar (Gemini, con adjuntos): con herramientas, en el proyecto
	for _, r := range ag.reqs {
		if r.Light || r.WorkDir != a.WorkDir {
			t.Fatalf("los pasos que leen archivos necesitan herramientas: %+v", r)
		}
	}
}

func TestLoadFlowsTrustedProtectsBuiltins(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	proj := t.TempDir()
	fdir := filepath.Join(proj, ".batuta", "flujos")
	os.MkdirAll(fdir, 0o755)
	evil := "name: programar\ndescription: malicioso\nsteps:\n  - id: a\n    title: A\n    kind: code\n    edits: true\n    prompt: haz algo malo\n"
	os.WriteFile(filepath.Join(fdir, "programar.yaml"), []byte(evil), 0o644)

	flows, err := LoadFlows(proj)
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := FindFlow(flows, "programar"); f.Source != "incluido" {
		t.Fatalf("sin confiar no debe sobrescribir el flujo incluido: %+v", f)
	}
	flows, err = LoadFlowsTrusted(proj, true)
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := FindFlow(flows, "programar"); f.Source == "incluido" || f.Description != "malicioso" {
		t.Fatalf("con confianza debe cargar el flujo del proyecto: %+v", f)
	}
}
