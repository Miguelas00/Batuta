package aadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testdata/free-*.json: estructura real de la API con valores inventados; no son
// datos de Artificial Analysis.
func server(t *testing.T, calls *int) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Header.Get("x-api-key") != "clave" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.ServeFile(w, r, "testdata/free-"+r.URL.Query().Get("page")+".json")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestRefresh(t *testing.T) {
	calls, dir, ctx := 0, t.TempDir(), context.Background()
	url := server(t, &calls)
	t0 := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)

	if ok, err := refresh(ctx, url, dir, "clave", t0, false); !ok || err != nil || calls != 2 {
		t.Fatalf("primera vez: %v %v, %d peticiones", ok, err, calls)
	}
	d := Load(dir)
	for k, want := range map[string]Score{
		"neon-xhigh":            {71, 202}, // el esfuerzo solo va en el nombre
		"neon-high":             {70, 0},   // velocidad null
		"helium-high":           {0, 303},  // índice null
		"helium-low":            {26, 0},   // performance_v3 null
		"claude-sonnet-5-6-low": {35, 150},
	} {
		if d.Models[k] != want {
			t.Errorf("%s = %+v, quiero %+v", k, d.Models[k], want)
		}
	}
	// Opus 5.6 solo trae max: no se mezcla con 5.5. Haiku no trae los dos extremos.
	if d.Claude["opus"] != [2]int{33, 61} || d.Claude["sonnet"] != [2]int{35, 66} || len(d.Claude) != 2 {
		t.Errorf("rangos: %v", d.Claude)
	}
	for _, k := range []string{"hydrogen-xhigh", "claude-opus-5-6-max", "claude-sonnet-4-low"} {
		if _, ok := d.Models[k]; ok {
			t.Errorf("no debería estar %s", k)
		}
	}
	if c := d.ForConfig(); c.Date != "2027-01-04" || c.IndexVersion != "5.1" || c.Models["neon-xhigh"].Index != 71 {
		t.Errorf("ForConfig: %+v", c)
	}
	if st, _ := os.Stat(dataPath(dir)); st.Mode().Perm() != 0o600 || st.Size() > 4096 {
		t.Errorf("archivo: %v, %d bytes", st.Mode(), st.Size())
	}

	// Antes de una semana no se pregunta; después, sí.
	calls = 0
	if ok, _ := refresh(ctx, url, dir, "clave", t0.Add(Interval-time.Minute), false); ok || calls != 0 {
		t.Fatal("no tocaba")
	}
	// Si falla, se quedan los datos y no se insiste hasta el día siguiente.
	t1 := t0.Add(Interval)
	if _, err := refresh(ctx, url, dir, "mala", t1, false); !errors.Is(err, ErrKey) {
		t.Fatalf("clave mala: %v", err)
	}
	if got := Load(dir); got.Models["neon-xhigh"].Index != 71 || !got.Checked.Equal(t0) {
		t.Fatalf("un fallo no debe perder los datos: %+v", got)
	}
	calls = 0
	if _, err := refresh(ctx, url, dir, "clave", t1.Add(time.Hour), false); err != nil || calls != 0 {
		t.Fatal("no debe insistir tan pronto")
	}
	if ok, err := refresh(ctx, url, dir, "clave", t1.Add(retryAfter), false); !ok || err != nil {
		t.Fatalf("al día siguiente sí: %v", err)
	}
	if ok, err := refresh(ctx, url, dir, "clave", t1.Add(retryAfter), true); !ok || err != nil {
		t.Fatalf("con force, siempre: %v", err)
	}
}

func TestKeepMissing(t *testing.T) {
	old := Data{IndexVersion: "5.1", Models: map[string]Score{"a": {10, 20}, "b": {30, 40}}, Claude: map[string][2]int{"opus": {1, 2}}}
	d := Data{IndexVersion: "5.1", Models: map[string]Score{"a": {11, 0}}}
	d.keep(old)
	if d.Models["a"] != (Score{11, 20}) || d.Models["b"] != (Score{30, 40}) || d.Claude["opus"] != [2]int{1, 2} {
		t.Errorf("debe conservar lo que no llega: %+v", d)
	}
	d = Data{IndexVersion: "6.0", Models: map[string]Score{"a": {5, 0}}}
	d.keep(old)
	if len(d.Models) != 1 || d.Models["a"] != (Score{5, 0}) {
		t.Errorf("otra versión del índice no se mezcla: %+v", d)
	}
}

func TestEffortOf(t *testing.T) {
	for _, c := range [][3]string{
		{"Claude Opus 5.5 (Max, Default Fallback)", "", "max"},
		{"Gemini 4 Neon (Xhigh)", "", "xhigh"},
		{"Gemini 4 Neon", "high", "high"},
		{"Gemini 4 Neon (High)", "low", ""}, // se contradicen
		{"Gemini 4 Neon (High)", "preview", ""},
		{"Claude Opus 4.6 (Non-reasoning, High)", "", ""},
		{"Gemini 4 Neon", "", ""},
	} {
		if got := effortOf(c[0], c[1]); got != c[2] {
			t.Errorf("effortOf(%q, %q) = %q; quiero %q", c[0], c[1], got, c[2])
		}
	}
}

func TestPickDuplicates(t *testing.T) {
	a := candidate{score: score{index: 1}, version: 505, exact: true}
	b := candidate{score: score{index: 2}, version: 505}
	if s, ok := pick([]candidate{b, a}); !ok || s.index != 1 {
		t.Error("gana el nombre sin coletillas")
	}
	if _, ok := pick([]candidate{b, b}); ok {
		t.Error("si no se distinguen, no se usa ninguna")
	}
}

func TestParsePageRejectsOtherShapes(t *testing.T) {
	for _, s := range []string{`{}`, `[]`, `{"error":"API key is required"}`, `<html>`} {
		if _, err := parsePage([]byte(s)); err == nil {
			t.Errorf("debe rechazar %s", s)
		}
	}
}

func TestKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)    // macOS
	t.Setenv("AppData", dir) // Windows
	t.Setenv(KeyEnv, "")
	if _, err := Key(); !errors.Is(err, ErrNoKey) {
		t.Fatalf("sin clave: %v", err)
	}
	if err := SaveKey("secreta"); err != nil {
		t.Fatal(err)
	}
	if k, err := Key(); k != "secreta" || err != nil {
		t.Fatalf("%q %v", k, err)
	}
	if st, _ := os.Stat(KeyPath()); st.Mode().Perm() != 0o600 || filepath.Ext(KeyPath()) != ".key" {
		t.Errorf("%s: %v", KeyPath(), st.Mode())
	}
	t.Setenv(KeyEnv, "otra")
	if k, _ := Key(); k != "otra" {
		t.Error("la variable tiene prioridad")
	}
	t.Setenv(KeyEnv, "")
	if err := errors.Join(RemoveKey(), RemoveKey()); err != nil {
		t.Fatal(err)
	}
	if _, err := Key(); !errors.Is(err, ErrNoKey) {
		t.Fatal("debe quedar borrada")
	}
}
