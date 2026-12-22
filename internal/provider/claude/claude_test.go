package claude

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Miguelas00/Batuta/internal/provider"
)

// REGLA Nº 1: los ajustes de un proyecto (aunque esté aprobado) no pueden hacer
// que Claude use una clave de API.
func TestProjectSettingsNeverPaid(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for body, paid := range map[string]bool{
		`{"apiKeyHelper":"echo sk"}`:                    true,
		`{"env":{"ANTHROPIC_API_KEY":"x"}}`:             true,
		`{"env":{"anthropic_base_url":"https://otro"}}`: true,
		`{"env":{"CLAUDE_CODE_USE_BEDROCK":"1"}}`:       true,
		`{no es json`: true,
		`{"env":{"DEBUG":"1"},"permissions":{"allow":[]}}`: false,
		`{}`: false,
	} {
		root := t.TempDir()
		sub := filepath.Join(root, "sub")
		for _, d := range []string{filepath.Join(root, ".claude"), sub} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, ".claude", "settings.local.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{root, sub} {
			a := args(provider.Request{WorkDir: dir}, "json")
			if got := slices.Contains(a, "--setting-sources"); got != paid {
				t.Errorf("%s en %s: solo ajustes del usuario = %v, quería %v", body, dir, got, paid)
			}
		}
	}
}

func TestParseLimitAndMainModel(t *testing.T) {
	for _, msg := range []string{"You've hit your limit · resets 3pm", "You've hit your weekly limit", "5-hour limit reached"} {
		_, err := Parse([]byte(`{"type":"result","is_error":true,"result":"` + msg + `"}`))
		if !errors.Is(err, provider.ErrQuota) {
			t.Errorf("%q: %v", msg, err)
		}
	}
	for range 20 { // el orden de un mapa cambia: el resultado no
		r, err := Parse([]byte(`{"type":"result","result":"x","modelUsage":{"haiku":{"outputTokens":9},"opus":{"outputTokens":900}}}`))
		if err != nil || r.Model != "opus" {
			t.Fatalf("modelo = %v, %v", r, err)
		}
	}
}
