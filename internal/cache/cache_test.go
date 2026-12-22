package cache

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/provider"
)

func TestCacheRoundTripAndKey(t *testing.T) {
	c, _ := Open(t.TempDir(), time.Hour)
	tg := config.Target{Provider: "agy", Model: "x"}
	f := filepath.Join(t.TempDir(), "enunciado.md")
	os.WriteFile(f, []byte("versión 1"), 0o644)
	req := provider.Request{Prompt: "resume", Files: []string{f}, Cacheable: true}
	k1 := Key(tg, req)
	c.Put(k1, &provider.Response{Text: "resumen"})
	if r, ok := c.Get(k1); !ok || r.Text != "resumen" {
		t.Fatal("debería recuperarse")
	}
	os.WriteFile(f, []byte("versión 2"), 0o644)
	if Key(tg, req) == k1 {
		t.Fatal("si cambia el contenido del adjunto, la clave debe cambiar")
	}
	if Key(config.Target{Provider: "claude", Model: "opus"}, req) == k1 {
		t.Fatal("otra IA, otra clave")
	}
	// WorkDir: en pasos no ligeros evita colisiones entre repos distintos.
	rA := provider.Request{Prompt: "analiza el repo", WorkDir: "/repo/a", Cacheable: true}
	rB := provider.Request{Prompt: "analiza el repo", WorkDir: "/repo/b", Cacheable: true}
	if Key(tg, rA) == Key(tg, rB) {
		t.Fatal("distinto WorkDir en modo no ligero debe dar distinta clave")
	}
	// En modo ligero el WorkDir suele ser una carpeta temporal distinta cada vez.
	lA := provider.Request{Prompt: "planifica", WorkDir: "/tmp/batuta-1", Light: true, Cacheable: true}
	lB := provider.Request{Prompt: "planifica", WorkDir: "/tmp/batuta-2", Light: true, Cacheable: true}
	if Key(tg, lA) != Key(tg, lB) {
		t.Fatal("en modo ligero no debe depender del WorkDir temporal")
	}
	// Normalización de WorkDir y separación respecto al modo ligero.
	if Key(tg, provider.Request{Prompt: "x", WorkDir: "/repo/a/", Cacheable: true}) !=
		Key(tg, provider.Request{Prompt: "x", WorkDir: "/repo/a", Cacheable: true}) {
		t.Fatal("WorkDir sin limpiar no debería romper el acierto de caché")
	}
	if Key(tg, provider.Request{Prompt: "x", WorkDir: "ligero", Cacheable: true}) ==
		Key(tg, provider.Request{Prompt: "x", Light: true, Cacheable: true}) {
		t.Fatal("WorkDir \"ligero\" no debe colisionar con modo ligero")
	}
	// caducidad
	c.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, ok := c.Get(k1); ok {
		t.Fatal("caducada no debe devolverse")
	}
}

func TestCacheableRules(t *testing.T) {
	if !Cacheable(provider.Request{Cacheable: true}) {
		t.Error("un paso normal se puede cachear")
	}
	for _, r := range []provider.Request{
		{Cacheable: false},
		{Cacheable: true, SessionID: "s"},
		{Cacheable: true, AllowEdits: true},
	} {
		if Cacheable(r) {
			t.Errorf("no se debe cachear: %+v", r)
		}
	}
	if c, _ := Open(t.TempDir(), 0); c != nil {
		t.Error("ttl 0 = sin caché")
	}
}

func TestPutAfterClear(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Clear()
	c.Put("k", &provider.Response{Text: "hola"})
	if r, ok := c.Get("k"); !ok || r.Text != "hola" {
		t.Fatal("tras Clear se debe poder guardar")
	}
}

func TestOpenPrunesExpired(t *testing.T) {
	dir := t.TempDir()
	c, _ := Open(dir, time.Hour)
	c.Put("vieja", &provider.Response{Text: "x"})
	c.Put("nueva", &provider.Response{Text: "y"})
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(filepath.Join(dir, "cache", "vieja.json"), old, old)
	if _, err := Open(dir, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cache", "vieja.json")); !os.IsNotExist(err) {
		t.Fatal("la caducada debía borrarse")
	}
	if _, err := os.Stat(filepath.Join(dir, "cache", "nueva.json")); err != nil {
		t.Fatal("la vigente debe seguir")
	}
}

func TestKeyUsesCachePrompt(t *testing.T) {
	tg := config.Target{Provider: "agy", Model: "x"}
	a := Key(tg, provider.Request{Prompt: "lee /tmp/batuta-adjuntos-1/0/a.txt", CachePrompt: "lee /home/x/a.txt"})
	b := Key(tg, provider.Request{Prompt: "lee /tmp/batuta-adjuntos-2/0/a.txt", CachePrompt: "lee /home/x/a.txt"})
	if a != b {
		t.Fatal("las rutas temporales no deben cambiar la clave")
	}
}

// Un paso que lee el proyecto no reutiliza la respuesta si el código cambió.
func TestKeyDependsOnProject(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		t.Skip("sin git")
	}
	key := func(content string, light bool) string {
		if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return Key(config.Target{Provider: "agy"}, provider.Request{Prompt: "x", WorkDir: dir, Light: light})
	}
	if key("1", false) == key("2", false) {
		t.Fatal("la clave debe cambiar con el proyecto")
	}
	a, b := key("1", false), key("1", false)
	if a != b || key("1", true) != key("2", true) {
		t.Fatal("la clave no debe cambiar")
	}
}
