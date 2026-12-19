package provider

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Mensaje real de agy sin cuota (2026-12-19): sale con código 3 y lo dice por stderr.
const agyQuotaStderr = `error: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 9h36m58s.
AGY_ERROR: {"short_error":"RESOURCE_EXHAUSTED (code 429): Individual quota reached. Resets in 9h36m58s.","status":"RESOURCE_EXHAUSTED","error_code":429}`

func TestQuotaFromStderr(t *testing.T) {
	err := runError(context.Background(), "agy", errors.New("exit status 3"), agyQuotaStderr, "")
	if !errors.Is(err, ErrQuota) {
		t.Fatalf("debería ser ErrQuota para pasar a la siguiente IA: %v", err)
	}
	d, ok := ResetAfter(err)
	if !ok || d != 9*time.Hour+36*time.Minute+58*time.Second {
		t.Fatalf("ResetAfter: %v %v", d, ok)
	}
	if _, ok := ResetAfter(errors.New("cuota sin fecha")); ok {
		t.Error("sin «Resets in» no hay duración")
	}
	if d, ok := ResetAfter(errors.New("Resets in 45m")); !ok || d != 45*time.Minute {
		t.Errorf("solo minutos: %v %v", d, ok)
	}
	if IsQuotaMessage("error: fichero no encontrado") {
		t.Error("un error normal no es de cuota")
	}
}
