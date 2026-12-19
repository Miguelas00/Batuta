package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/router"
)

func TestFallbackReason(t *testing.T) {
	to := config.Target{Provider: "agy", Model: "x"}
	cases := map[error]string{
		fmt.Errorf("agy: %w", provider.ErrModel): "ya no existe",
		fmt.Errorf("agy: %w", provider.ErrQuota): "sin cuota",
		fmt.Errorf("agy: %w", provider.ErrAuth):  "sin sesión",
	}
	for err, want := range cases {
		if got := FallbackReason(to, err); !strings.Contains(got, want) {
			t.Errorf("FallbackReason(%v) = %q; quiero que diga %q", err, got, want)
		}
	}
}

type fakeModels struct {
	provider.Provider
	ids   []string
	calls int
}

func (f *fakeModels) Models(context.Context) ([]provider.Model, error) {
	f.calls++
	var ms []provider.Model
	for _, id := range f.ids {
		ms = append(ms, provider.Model{ID: id})
	}
	return ms, nil
}

func TestWatchModels(t *testing.T) {
	t.Setenv("BATUTA_STATE_DIR", t.TempDir())
	agy := &fakeModels{ids: []string{"gemini-helium-low", "gemini-4-neon-high"}}
	a := &App{Providers: map[string]provider.Provider{"agy": agy}, Cfg: &config.Config{}}
	used := []config.Target{{Provider: "agy", Model: "gemini-helium-low"}, {Provider: "agy", Model: "gemini-3.8-flash-low"}}

	news := a.WatchModels(context.Background(), used, false)
	if len(news) != 1 || len(news[0].New) != 0 || len(news[0].Missing) != 1 || news[0].Missing[0] != "agy:gemini-3.8-flash-low" {
		t.Fatalf("primera vez: solo el modelo que falta: %+v", news)
	}
	// Antes de 24 h no se vuelve a preguntar a la CLI.
	a.WatchModels(context.Background(), used, false)
	if agy.calls != 1 {
		t.Fatalf("no debe llamar a la CLI más de una vez al día: %d", agy.calls)
	}
	// Forzado: aparece un modelo nuevo.
	agy.ids = append(agy.ids, "gemini-5-argon-high")
	news = a.WatchModels(context.Background(), nil, true)
	if len(news) != 1 || len(news[0].New) != 1 || news[0].New[0] != "gemini-5-argon-high" {
		t.Fatalf("modelo nuevo: %+v", news)
	}
}

type captureProv struct {
	name string
	req  provider.Request
}

func (c *captureProv) Name() string                                     { return c.name }
func (c *captureProv) Available(context.Context) error                  { return nil }
func (c *captureProv) Models(context.Context) ([]provider.Model, error) { return nil, nil }
func (c *captureProv) Run(_ context.Context, req provider.Request) (*provider.Response, error) {
	c.req = req
	if req.MCPConfig != "" {
		if _, err := os.Stat(req.MCPConfig); err != nil {
			return nil, err // el archivo debe existir mientras Claude trabaja
		}
	}
	return &provider.Response{Provider: c.name, Text: "ok"}, nil
}

func TestGeminiToolOnlyWhenEnabled(t *testing.T) {
	t.Setenv("BATUTA_STATE_DIR", t.TempDir())
	cl := &captureProv{name: "claude"}
	cfg := &config.Config{}
	a := &App{Providers: map[string]provider.Provider{"claude": cl}, Cfg: cfg, WorkDir: t.TempDir(),
		Router: &router.Router{Cfg: cfg, Installed: map[string]bool{"claude": true}}}
	d := router.Decision{Chain: []config.Target{{Provider: "claude", Model: "sonnet"}}}
	task := Task{Prompt: "x", FullPrompt: "x"}

	if _, err := a.Run(context.Background(), task, d, RunOptions{}); err != nil || cl.req.MCPConfig != "" {
		t.Fatalf("desactivado: sin servidor MCP (%v, %q)", err, cl.req.MCPConfig)
	}
	on := true
	cfg.GeminiForClaude = &on
	if _, err := a.Run(context.Background(), task, d, RunOptions{}); err != nil || cl.req.MCPConfig == "" || len(cl.req.MCPTools) != 1 {
		t.Fatalf("activado: Claude recibe la herramienta (%v, %+v)", err, cl.req)
	}
	data, _ := os.ReadFile(cl.req.MCPConfig)
	if len(data) != 0 {
		t.Fatal("el archivo de configuración MCP se borra al acabar")
	}
	light := task
	light.Light = true
	if _, _ = a.Run(context.Background(), light, d, RunOptions{}); cl.req.MCPConfig != "" {
		t.Fatal("modo ligero: sin herramientas")
	}
}

func TestGeminiForClaudeOnlyAgy(t *testing.T) {
	cfg := &config.Config{GeminiForClaudeUse: []config.Target{{Provider: "claude", Model: "opus"}}}
	if err := cfg.Validate(ProviderOrder); err == nil {
		t.Fatal("Claude no puede ser el destino de la herramienta (se llamaría a sí mismo)")
	}
}
