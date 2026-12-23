package tui

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/router"
)

func testRepartoApp(t *testing.T) *app.App {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	wd := t.TempDir()
	cfg, err := config.LoadTrusted(wd, false)
	if err != nil {
		t.Fatal(err)
	}
	inst := map[string]bool{"claude": true, "agy": true}
	return &app.App{Cfg: cfg, Router: &router.Router{Cfg: cfg, Installed: inst}, WorkDir: wd}
}

func TestRepartoCommandAndSave(t *testing.T) {
	if canonical("routing") != "reparto" {
		t.Fatal("el alias routing debe resolver a reparto")
	}

	a := testRepartoApp(t)
	m := newModel(a, "dark", nil, nil)
	m.welcomed = true
	m.width = 74

	before, err := a.Router.ForKind(router.KindPlan, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if before.Chain[0] != (config.Target{Provider: "claude", Model: "opus"}) {
		t.Fatalf("antes del cambio, planificar debía ir a claude:opus: %v", before.Chain)
	}

	// Abrir /reparto.
	m = press(m, "/reparto")
	if m.reparto == nil {
		t.Fatal("/reparto debería abrir la pantalla de reparto")
	}

	// Comprobar que no se desborda en 74 columnas.
	view := m.View()
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 74 {
			t.Errorf("línea de reparto desborda 74 columnas (%d): %q", w, line)
		}
	}

	// Bajar a planificar (índice 1) y cambiar IA con →.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, _ = next.(model).Update(tea.KeyMsg{Type: tea.KeyRight})
	m = next.(model)
	if m.reparto.idx != 1 {
		t.Fatalf("↓ debería seleccionar la fila 1, obtuve %d", m.reparto.idx)
	}
	opts := m.rankedTargets()
	cur := slices.Index(opts, config.Target{Provider: "claude", Model: "opus"})
	want := opts[(cur+1)%len(opts)]
	if got := m.reparto.draft["planificar"]; got != want {
		t.Fatalf("→ debería elegir %s, obtuve %s", want, got)
	}
	if !strings.Contains(m.View(), "tuyo") {
		t.Error("la fila modificada debería mostrar la marca «tuyo»")
	}

	// Enter guarda en reparto.yaml y actualiza el router en caliente.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if m.reparto != nil {
		t.Fatal("Enter debería cerrar la pantalla tras guardar")
	}
	after, err := a.Router.ForKind(router.KindPlan, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after.Chain[0] != want {
		t.Fatalf("el router ya debería decidir %s, obtuve %s", want, after.Chain[0])
	}
	saved, err := config.LoadReparto(config.RepartoPath())
	if err != nil || saved["planificar"] != want {
		t.Fatalf("reparto.yaml no se guardó bien: %+v, err=%v", saved, err)
	}
}

func TestRepartoEscDoesNotChange(t *testing.T) {
	a := testRepartoApp(t)
	m := newModel(a, "dark", nil, nil)
	m.welcomed = true

	m = press(m, "/reparto")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	next, _ = next.(model).Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(model)
	if m.reparto != nil {
		t.Fatal("Esc debería cerrar /reparto")
	}
	if len(a.Cfg.Reparto) != 0 {
		t.Fatalf("Esc no debe modificar Cfg.Reparto: %+v", a.Cfg.Reparto)
	}
	saved, err := config.LoadReparto(config.RepartoPath())
	if err != nil || len(saved) != 0 {
		t.Fatalf("Esc no debe escribir reparto.yaml: %+v, err=%v", saved, err)
	}
}

func TestRepartoDRestoresDefault(t *testing.T) {
	a := testRepartoApp(t)
	m := newModel(a, "dark", nil, nil)
	m.welcomed = true

	m = press(m, "/reparto")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = next.(model)
	if len(m.reparto.draft) != 1 {
		t.Fatalf("esperaba 1 cambio en draft, obtuve %+v", m.reparto.draft)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	m = next.(model)
	if len(m.reparto.draft) != 0 {
		t.Fatalf("d debería restaurar el valor de serie: %+v", m.reparto.draft)
	}
}
