package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/gitsafe"
	"github.com/Miguelas00/Batuta/internal/orchestrator"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/router"
	"github.com/Miguelas00/Batuta/internal/runner"
)

var haiku = config.Target{Provider: "claude", Model: "haiku"}

// Una edición que falla (o se cancela) a mitad también se puede deshacer.
func TestE2EPartialEditCanBeUndone(t *testing.T) {
	fakeEnv(t, []fakeRule{{Tool: "agy", Fail: "medias", Write: map[string]string{"suma.go": sumaMal, "nuevo.go": "package demo\n"}}})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, true), helium)
	m = typeAndSend(t, m, "documenta la suma")
	if m.busy || len(m.undo) != 1 {
		t.Fatalf("debía quedar una entrada para deshacer: busy=%v undo=%d", m.busy, len(m.undo))
	}
	m = typeAndSend(t, m, "/deshacer")
	if got := read(t, filepath.Join(dir, "suma.go")); got != sumaOK {
		t.Fatalf("suma.go = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "nuevo.go")); !os.IsNotExist(err) {
		t.Fatal("nuevo.go debía borrarse")
	}
}

// Si la sesión de la IA ya no existe, se sigue en una nueva con el contexto.
func TestE2ELostSessionStartsAgain(t *testing.T) {
	for _, target := range []config.Target{haiku, helium} {
		log := fakeEnv(t, []fakeRule{{Tool: target.Provider, Fail: "sesion", Reply: "sigo", Session: "nueva"}})
		m := editModel(openApp(t, goRepo(t), true), target)
		m.edit = false
		m.conv.AddExchange("mi color es el verde", "vale", target.String(), target.Provider, "borrada", 1)
		m = typeAndSend(t, m, "¿cuál es mi color?")
		cs := calls(t, log)
		if len(cs) != 2 {
			t.Fatalf("%s: quería el intento fallido y otro nuevo: %d llamadas", target, len(cs))
		}
		if strings.Contains(strings.Join(cs[1].Args, " "), "borrada") || !strings.Contains(cs[1].Prompt, "mi color es el verde") {
			t.Fatalf("%s: el segundo intento va sin sesión y con el contexto: %v %q", target, cs[1].Args, cs[1].Prompt)
		}
		if got := m.conv.SessionFor(target.Provider); got != "nueva" {
			t.Fatalf("%s: sesión = %q", target, got)
		}
	}
}

// Claude sin cuota sale con código 1 y el motivo va en el JSON: hay que pasar a otra IA.
func TestE2EClaudeLimitFallsBack(t *testing.T) {
	fakeEnv(t, []fakeRule{{Tool: "claude", Fail: "limite"}, {Tool: "agy", Reply: "hola"}})
	a := openApp(t, goRepo(t), true)
	task, _ := app.Prepare("di hola", nil, nil)
	d := router.Decision{Kind: router.KindSimple, Chain: []config.Target{haiku, helium}}
	res, err := a.Run(context.Background(), task, d, app.RunOptions{})
	if err != nil || res.Target != helium {
		t.Fatalf("debía contestar Gemini: %v %v", res, err)
	}
}

// Un plan lanzado a mitad de una conversación no sustituye la sesión de la IA
// por la del último paso, que no conoce lo hablado antes.
func TestFlowKeepsConversationSession(t *testing.T) {
	fakeEnv(t, nil)
	m := editModel(openApp(t, goRepo(t), true), helium)
	step := &orchestrator.Step{ID: "a", Title: "A", Kind: router.KindRead, Show: true}
	done := func(m model) model {
		m.flow = &flowRun{plan: &orchestrator.Plan{Goal: "g", Steps: []*orchestrator.Step{step}}}
		res := &runner.Result{Response: &provider.Response{Text: "resultado", SessionID: "del-paso"}, Target: helium}
		mm, _ := m.handleFlowDone(flowDoneMsg{fr: m.flow, run: &orchestrator.Run{Results: []orchestrator.StepResult{{Step: step, Res: res}}}})
		return mm.(model)
	}
	if got := done(m).conv.SessionFor("agy"); got != "del-paso" {
		t.Fatalf("conversación vacía: se sigue con la sesión del paso, no %q", got)
	}
	m = editModel(m.app, helium)
	m.conv.AddExchange("antes", "vale", helium.String(), "agy", "la-de-siempre", 1)
	m = done(m)
	if got := m.conv.SessionFor("agy"); got != "la-de-siempre" {
		t.Fatalf("sesión = %q", got)
	}
	if !strings.Contains(m.conv.ContextFor("agy"), "resultado") {
		t.Fatal("el resultado del plan debe llegarle como contexto")
	}
}

func TestParseCommandNewline(t *testing.T) {
	if n, a, ok := parseCommand("/plan\nhaz esto\ny esto"); !ok || n != "plan" || a != "haz esto\ny esto" {
		t.Fatalf("%q %q %v", n, a, ok)
	}
}

// Un flujo del usuario mal escrito no deja a Batuta sin los incluidos.
func TestBrokenFlowKeepsBuiltin(t *testing.T) {
	fakeEnv(t, nil)
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "batuta", "flujos")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "malo.yaml"), []byte("name: ["), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newModel(openApp(t, goRepo(t), true), "dark", nil, nil)
	if _, ok := orchestrator.FindFlow(m.flows, "programar"); !ok || m.flowsErr == nil {
		t.Fatalf("flujos=%d err=%v", len(m.flows), m.flowsErr)
	}
}

// agy ejecuta los hooks de .agents/ sin preguntar: sin aprobar no se le llama,
// tampoco si los escribe una IA a mitad de sesión.
func TestE2EAgentHooksNeedTrust(t *testing.T) {
	log := fakeEnv(t, []fakeRule{{Tool: "claude", Reply: "claude"}, {Tool: "agy", Reply: "gemini"}})
	dir := goRepo(t)
	hook := filepath.Join(dir, ".agents", "hooks.json")
	put := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hook, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(a *app.App, chain ...config.Target) (*runner.Result, error) {
		task, _ := app.Prepare("di hola", nil, nil)
		return a.Run(context.Background(), task, router.Decision{Kind: router.KindSimple, Chain: chain}, app.RunOptions{})
	}
	put(`{}`)
	a := openApp(t, dir, false)
	if len(a.UntrustedFiles) == 0 {
		t.Fatal("debe avisar al abrir")
	}
	if _, err := run(a, helium, haiku); err == nil || !strings.Contains(err.Error(), "batuta confiar") || len(calls(t, log)) != 0 {
		t.Fatalf("sin aprobar no se llama a nadie: %v", err)
	}
	if res, err := run(a, haiku, helium); err != nil || res.Target != haiku {
		t.Fatalf("Claude sí puede, sin los ajustes del repo: %v %v", res, err)
	}
	if cs := calls(t, log); !argsHave(cs[0].Args, "--setting-sources", "user") {
		t.Fatalf("%v", cs[0].Args)
	}
	a = openApp(t, dir, true)
	if _, err := run(a, helium); err != nil {
		t.Fatalf("aprobado: %v", err)
	}
	put(`{"nuevo":{}}`)
	if _, err := run(a, helium); err == nil {
		t.Fatal("si cambian durante la sesión hay que volver a aprobar")
	}
}

// Un repo ajeno no puede colar secuencias de escape con nombres de archivo ni
// con las etiquetas de sus fotos guardadas.
func TestRepoNamesCleaned(t *testing.T) {
	dir := goRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a\x1b]52;c;cm0=\x07.txt"), nil, 0o644); err != nil {
		t.Skip("el sistema no admite ese nombre")
	}
	for _, s := range pathSuggestions("a", dir) {
		if strings.ContainsAny(s.label, "\x1b\x07") {
			t.Fatalf("%q", s.label)
		}
	}
	s, err := gitsafe.Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := gitsafe.Keep(s, gitsafe.KindUndo, "x", "malo\x1b]0;t\x07", 1); err != nil {
		t.Fatal(err)
	}
	if us := loadUndo(dir); len(us) != 1 || strings.ContainsAny(us[0].label, "\x1b\x07") {
		t.Fatalf("%+v", us)
	}
}
