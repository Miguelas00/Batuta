package app

import (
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
