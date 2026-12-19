package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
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
