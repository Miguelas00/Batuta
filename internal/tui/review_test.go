package tui

import (
	"strings"
	"testing"
)

func TestReviewPrompt(t *testing.T) {
	p := reviewPrompt("+a := 1\n", "la concurrencia")
	if !strings.Contains(p, "```diff\n+a := 1\n```") || !strings.Contains(p, "Fíjate especialmente en: la concurrencia") ||
		!strings.Contains(p, "NO edites") {
		t.Fatalf("prompt: %s", p)
	}
	big := strings.Repeat("+línea de prueba\n", maxReviewDiff/10)
	p = reviewPrompt(big, "")
	if len(p) > maxReviewDiff+2000 || !strings.Contains(p, "Diff recortado") {
		t.Fatalf("un diff enorme debe recortarse: %d bytes", len(p))
	}
}

func TestReviewNeedsRepo(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed, m.inRepo = true, false
	m = press(m, "/revisar")
	if m.busy {
		t.Fatal("sin git no debe ponerse a revisar")
	}
}

func TestReviewGoesToReviewRule(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed = true
	next, _ := m.Update(reviewDiffMsg{diff: "+x := 1\n", source: "la última edición"})
	m = next.(model)
	if !m.busy || m.busyTarget != "agy:gemini-4-neon-medium" {
		t.Fatalf("debería revisar con la regla revisar (neon-medium): busy=%v %q", m.busy, m.busyTarget)
	}
	// Sin cambios no se gasta nada.
	m2 := newModel(testApp(t), "dark", nil, nil)
	m2.welcomed = true
	next, _ = m2.Update(reviewDiffMsg{diff: "  \n", source: "los cambios sin commit"})
	if next.(model).busy {
		t.Fatal("un diff vacío no debe lanzar ninguna IA")
	}
}
