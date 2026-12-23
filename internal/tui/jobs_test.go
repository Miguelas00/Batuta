package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/orchestrator"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/runner"
)

// driveCapture es como drive(), pero además guarda en orden las líneas que
// imprime la TUI con tea.Println.
func driveCapture(t *testing.T, m model, first tea.Msg) (model, []string) {
	t.Helper()
	var printed []string
	var run func(tea.Cmd) []tea.Msg
	run = func(cmd tea.Cmd) []tea.Msg {
		if cmd == nil {
			return nil
		}
		msg := cmd()
		if msg == nil {
			return nil
		}
		v := reflect.ValueOf(msg)
		if v.Kind() == reflect.Slice && v.Type().Elem() == cmdType {
			var out []tea.Msg
			for i := 0; i < v.Len(); i++ {
				out = append(out, run(v.Index(i).Interface().(tea.Cmd))...)
			}
			return out
		}
		if typ := reflect.TypeOf(msg); strings.Contains(typ.PkgPath(), "charmbracelet/") {
			if typ.Name() == "printLineMessage" {
				printed = append(printed, fmt.Sprint(msg))
			}
			return nil
		}
		return []tea.Msg{msg}
	}

	queue := []tea.Msg{first}
	for n := 0; len(queue) > 0; n++ {
		if n > 300 {
			t.Fatal("demasiados mensajes: ¿bucle?")
		}
		msg := queue[0]
		queue = queue[1:]
		next, cmd := m.Update(msg)
		m = next.(model)
		queue = append(queue, run(cmd)...)
	}
	return m, printed
}

func TestJobsSummaryEditVerifyFix(t *testing.T) {
	fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "FAIL: TestSuma", Reply: "Corregido.", Write: map[string]string{"suma.go": sumaDoble}},
		{Tool: "agy", Match: "documenta la suma", Reply: "Hecho.", Write: map[string]string{"suma.go": sumaMal}},
	})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, true), helium)
	m.width = 74
	m.setInput("documenta la suma")

	var printed []string
	m, printed = driveCapture(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.jobs) != 0 {
		t.Fatalf("jobs debe vaciarse al terminar: %+v", m.jobs)
	}
	summaries := 0
	lastIdx := -1
	for i, line := range printed {
		if strings.Contains(line, "Quién hizo qué") {
			summaries++
			lastIdx = i
		}
	}
	if summaries != 1 {
		t.Fatalf("esperaba exactamente 1 resumen, obtuve %d: %v", summaries, printed)
	}
	if lastIdx != len(printed)-1 {
		t.Fatalf("el resumen debe salir al final (idx=%d de %d)", lastIdx, len(printed))
	}
	sum := printed[lastIdx]
	for _, want := range []string{"Editar", "Corregir (1)", "Total"} {
		if !strings.Contains(sum, want) {
			t.Errorf("el resumen no contiene %q:\n%s", want, sum)
		}
	}
}

func TestJobsSummarySingleReplySilent(t *testing.T) {
	fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "di hola", Reply: "Hola."},
	})
	dir := goRepo(t)
	m := editModel(openApp(t, dir, true), helium)
	m.setInput("di hola")

	var printed []string
	m, printed = driveCapture(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.jobs) != 0 {
		t.Fatalf("jobs debe vaciarse aunque no se imprima: %+v", m.jobs)
	}
	for _, line := range printed {
		if strings.Contains(line, "Quién hizo qué") {
			t.Fatalf("una sola llamada no debe imprimir el resumen:\n%s", line)
		}
	}
}

// Pedir «revisa…» en el chat y que la IA edite es «Editar», no «Revisar»; la
// revisión automática y el mensaje del commit salen en su propia línea.
func TestJobsSummaryAutoCommitAndReview(t *testing.T) {
	fakeEnv(t, []fakeRule{
		{Tool: "agy", Match: "Escribe el mensaje de commit", Reply: "Documenta la suma"},
		{Tool: "agy", Match: "Revisa este diff", Reply: "Sin problemas."},
		{Tool: "agy", Match: "revisa y corrige", Reply: "Hecho.", Write: map[string]string{"suma.go": sumaDoble}},
	})
	m := editModel(openApp(t, goRepo(t), true), helium)
	on := true
	m.app.Cfg.AutoCommit, m.app.Cfg.ReviewAfterEdit = &on, &on
	m.width = 74
	m.setInput("revisa y corrige la suma")
	m, printed := driveCapture(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	sum := printed[len(printed)-1]
	last := -1
	for _, want := range []string{"Quién hizo qué", "Editar", "Mensaje del commit", "Revisar", "Total"} {
		i := strings.Index(sum, want)
		if i <= last {
			t.Fatalf("falta %q o no está en orden:\n%s", want, strings.Join(printed, "\n"))
		}
		last = i
	}
	if n := strings.Count(strings.Join(printed, "\n"), "Quién hizo qué"); n != 1 {
		t.Errorf("%d resúmenes, quería 1", n)
	}
	if m.calls != 3 {
		t.Errorf("calls = %d, quería 3", m.calls)
	}
	t.Log("\n" + sum)
}

func TestJobsSummaryFlowWithFixAndTotals(t *testing.T) {
	a := testApp(t)
	m := newModel(a, "dark", nil, nil)
	m.welcomed = true
	m.width = 74

	step1 := &orchestrator.Step{ID: "analizar", Title: "Analizar"}
	step2 := &orchestrator.Step{ID: "implementar", Title: "Implementar"}
	p := &orchestrator.Plan{Goal: "Arreglar", Source: "flujo programar", Steps: []*orchestrator.Step{step1, step2}}
	m.flow = &flowRun{plan: p, states: make([]stepState, 2)}

	run := &orchestrator.Run{
		Dir: t.TempDir(),
		Results: []orchestrator.StepResult{
			{
				Step: step1,
				Res: &runner.Result{
					Target:   config.Target{Provider: "agy", Model: "gemini-helium-high"},
					Response: &provider.Response{Usage: provider.Usage{InputTokens: 100, OutputTokens: 20}, Duration: 2 * time.Second},
				},
			},
			{
				Step: step2,
				Res: &runner.Result{
					Target:   config.Target{Provider: "agy", Model: "gemini-helium-high"},
					Response: &provider.Response{Usage: provider.Usage{InputTokens: 500, OutputTokens: 100}, Duration: 9 * time.Second}, // 300+60 original + 200+40 del arreglo                                    // 5s original + 4s del arreglo
				},
				Fixes: []orchestrator.Fix{
					{Target: "claude:sonnet", Tokens: 240, Duration: 4 * time.Second},
				},
			},
		},
	}

	var printed []string
	m, printed = driveCapture(t, m, flowDoneMsg{fr: m.flow, run: run})
	if len(m.jobs) != 0 {
		t.Fatalf("jobs debe vaciarse tras imprimir: %+v", m.jobs)
	}
	if len(printed) == 0 {
		t.Fatal("esperaba salida del flujo y resumen")
	}
	sum := printed[len(printed)-1]
	// Total esperado: 120 + 360 + 240 = 720 (coincide con el total del plan: 120 + 600 = 720).
	for _, want := range []string{"Quién hizo qué", "Analizar", "Implementar", "  Corregir (1)", "360", "240", "720"} {
		if !strings.Contains(sum, want) {
			t.Errorf("el resumen no contiene %q:\n%s", want, sum)
		}
	}
}

func TestJobsSummaryCachedAndWidth74(t *testing.T) {
	jobs := []job{
		{what: "Planificar los pasos de un plan muy largo", target: "agy:gemini-helium-low", tokens: 12345, dur: 3500 * time.Millisecond},
		{what: "Analizar el proyecto", target: "agy:gemini-4-neon-medium", tokens: 0, dur: 0, cached: true},
		{what: "  Corregir (1)", target: "claude:sonnet", tokens: 5000, dur: 65 * time.Second},
	}
	out := jobsSummary(jobs, 74)
	if !strings.Contains(out, "caché") {
		t.Errorf("un paso cacheado debe mostrar «caché»:\n%s", out)
	}
	if !strings.Contains(out, "17.345") {
		t.Errorf("el total debe ser 17.345:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w > 74 {
			t.Errorf("línea de jobsSummary desborda 74 columnas (%d): %q", w, line)
		}
	}
}
