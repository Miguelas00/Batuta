package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/runner"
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

func TestReviewFenceAndUTF8(t *testing.T) {
	p := reviewPrompt("+```go\n+x\n+```\n", "")
	if !strings.Contains(p, "````diff\n") || !strings.HasSuffix(strings.TrimSpace(p), "````") {
		t.Fatalf("un ``` dentro del diff no debe cerrar el bloque:\n%s", p)
	}
	one := strings.Repeat("ñ", maxReviewDiff) // una sola línea, 2 bytes por carácter
	if p := reviewPrompt(one, ""); !utf8.ValidString(p) {
		t.Fatal("el recorte no debe partir un carácter UTF-8")
	}
}

func TestReviewIsFresh(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed = true
	m.conv.AddExchange("hola", "qué tal", "agy:gemini-helium-medium", "agy", "sesion-chat", 10)
	next, _ := m.Update(reviewDiffMsg{diff: "+x\n", source: "la última edición"})
	m = next.(model)
	// La revisión termina: no debe sustituir la sesión de agy de la conversación.
	next, _ = m.Update(resultMsg{task: app.Task{Prompt: "Revisa la última edición", Fresh: true},
		res: &runner.Result{Response: &provider.Response{Text: "1. falla X", SessionID: "sesion-revision"},
			Target: config.Target{Provider: "agy", Model: "gemini-4-neon-medium"}}})
	m = next.(model)
	if got := m.conv.SessionFor("agy"); got != "sesion-chat" {
		t.Fatalf("la sesión de agy debería seguir siendo la del chat: %q", got)
	}
	if ctx := m.conv.ContextFor("agy"); !strings.Contains(ctx, "1. falla X") {
		t.Fatalf("el resultado de la revisión debe llegar como contexto: %q", ctx)
	}
}

// Si solo cambió un archivo con claves, no se llama a la IA.
func TestReviewOnlySecretNoCall(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	nm, _ := m.handleReviewDiff(reviewDiffMsg{diff: "", hidden: []string{".env"}})
	if nm.(model).busy {
		t.Fatal("no debe lanzar ninguna revisión")
	}
}

func TestCanRebuild(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "cmd", "batuta"), 0o755)
	os.WriteFile(filepath.Join(dir, "cmd", "batuta", "main.go"), []byte("package main"), 0o644)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/imitador\n"), 0o644)
	if canRebuild(dir, true) {
		t.Fatal("otro módulo con cmd/batuta no es Batuta")
	}
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/Miguelas00/Batuta\n\ngo 1.27.5\n"), 0o644)
	if canRebuild(dir, false) || !canRebuild(dir, true) {
		t.Fatal("solo Batuta y aprobado")
	}
}
