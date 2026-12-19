package tui

import (
	"strings"
	"testing"

	"github.com/Miguelas00/FusionIA/internal/app"
)

func TestModelNewsText(t *testing.T) {
	if modelNewsText(nil) != "" {
		t.Fatal("sin novedades no se dice nada")
	}
	txt := modelNewsText([]app.ModelNews{{Provider: "agy", New: []string{"gemini-5-argon-high"}, Missing: []string{"agy:gemini-3.8-flash-low"}}})
	for _, want := range []string{"gemini-5-argon-high", "@agy:gemini-5-argon-high", "agy:gemini-3.8-flash-low", "batuta providers"} {
		if !strings.Contains(txt, want) {
			t.Errorf("falta %q en:\n%s", want, txt)
		}
	}
}
