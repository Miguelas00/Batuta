package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// testdata/free-*.json: estructura del esquema oficial (FreeModelData) con
// valores inventados; no son datos de Artificial Analysis.
var fixtures = []string{"testdata/free-1.json", "testdata/free-2.json"}

const stub = `package config

// Comentario que no se toca.
const InfoDate = "2026-01-01"

const InfoIndexVersion = "5.1"

var modelInfo = map[string]ModelInfo{
	"neon-xhigh": {59, 126, 20.9}, "neon-high": {57, 121, 14.1},
	"carbon-high": {55, 86, 25.8}, // no llega de la API
	"helium-high": {50, 0, 0}, "helium-low": {25, 99, 0},
	"claude-opus-5-5-low": {32, 108, 3.6},
}

var claudeRange = map[string][2]int{"opus": {32, 55}, "sonnet": {23, 52}, "haiku": {17, 34}}
`

// squeeze quita la alineación de gofmt.
func squeeze(s string) string { return regexp.MustCompile(` +`).ReplaceAllString(s, " ") }

func fixtureScores(t *testing.T) (scores, []string) {
	t.Helper()
	pages, err := readFiles(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	_, models, err := join(pages)
	if err != nil {
		t.Fatal(err)
	}
	return extract(models)
}

func TestUpdateMerges(t *testing.T) {
	sc, _ := fixtureScores(t)
	out, changes, err := update([]byte(stub), sc, "5.1", "2026-02-02")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"neon-xhigh": {71, 202, 20.9}`,         // el esfuerzo solo va en el nombre; TaskMin se queda
		`"neon-high": {70, 121, 14.1}`,          // velocidad null: se queda la que había
		`"carbon-high": {55, 86, 25.8}, // no`,  // no llega: igual, con su comentario
		`"helium-high": {50, 303, 0}`,           // índice null
		`"helium-low": {26, 99, 0}`,             // performance_v3 null
		`"claude-opus-5-5-low": {33, 91, 3.6}`,  //
		`"claude-sonnet-5-6-low": {35, 150, 0}`, // nuevo
		`"opus": {33, 61}`,                      // 5.6 solo trae max: no se mezcla con 5.5
		`"sonnet": {35, 66}`, `"haiku": {17, 34}`,
		`const InfoDate = "2026-02-02"`, "// Comentario que no se toca.",
	} {
		if !strings.Contains(squeeze(string(out)), want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
	if len(changes) == 0 {
		t.Error("debe contar los cambios")
	}

	// Segunda vez con los mismos datos, otro día: ni un byte distinto.
	again, changes, err := update(out, sc, "5.1", "2026-03-03")
	if err != nil || len(changes) != 0 || string(again) != string(out) {
		t.Fatalf("sin valores nuevos no debe cambiar nada: %v %v", changes, err)
	}
}

func TestExtractSkipsUnclear(t *testing.T) {
	sc, skipped := fixtureScores(t)
	all := strings.Join(skipped, "\n")
	for _, slug := range []string{"gemini-4-hydrogen ", "claude-haiku-5-5-non-reasoning"} {
		if !strings.Contains(all, slug) {
			t.Errorf("%s debe avisarse como no usado:\n%s", slug, all)
		}
	}
	for k := range sc.models {
		if strings.HasPrefix(k, "hydrogen") || strings.HasSuffix(k, "-max") || strings.Contains(k, "sonnet-4") {
			t.Errorf("clave inesperada: %s", k)
		}
	}
}

func TestEffortOf(t *testing.T) {
	for _, c := range [][3]string{
		{"Claude Opus 5.5 (Max, Default Fallback)", "", "max"},
		{"Gemini 4 Neon (xhigh)", "", "xhigh"},
		{"Gemini 4 Neon", "high", "high"},
		{"Gemini 4 Neon (High)", "low", ""}, // se contradicen
		{"Gemini 4 Neon (High)", "preview", ""},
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

func TestUpdateOtherIndexVersion(t *testing.T) {
	sc, _ := fixtureScores(t)
	if _, _, err := update([]byte(stub), sc, "6.0", "2026-02-02"); err == nil {
		t.Fatal("otra versión del índice debe parar")
	}
}

func TestParsePageRejectsOtherShapes(t *testing.T) {
	for _, s := range []string{`{}`, `[]`, `{"error":"API key is required"}`, `<html>`} {
		if _, err := parsePage([]byte(s)); err == nil {
			t.Errorf("debe rechazar %s", s)
		}
	}
}

func TestFetchAll(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "clave" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		asked = append(asked, r.URL.RawQuery)
		http.ServeFile(w, r, "testdata/free-"+r.URL.Query().Get("page")+".json")
	}))
	defer srv.Close()
	pages, err := fetchAll(context.Background(), srv.URL, "clave")
	if err != nil || len(pages) != 2 || !slices.Equal(asked, []string{"page=1", "page=2"}) {
		t.Fatalf("%d páginas, %v, %v", len(pages), asked, err)
	}
	if _, err := fetchAll(context.Background(), srv.URL, "mala"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("con otra clave: %v", err)
	}
}

// El modelinfo.go de verdad: -n no escribe y sin -n el resultado es el esperado.
func TestRunOnRealFile(t *testing.T) {
	src, err := os.ReadFile("../../internal/config/modelinfo.go")
	if err != nil {
		t.Fatal(err)
	}
	// Que el test no dependa de la versión del índice que toque ahora.
	src = regexp.MustCompile(`InfoIndexVersion = ".*"`).ReplaceAll(src, []byte(`InfoIndexVersion = "5.1"`))
	dst := filepath.Join(t.TempDir(), "modelinfo.go")
	if err := os.WriteFile(dst, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(dst, true, fixtures); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != string(src) {
		t.Fatal("-n no debe escribir")
	}
	if err := run(dst, false, fixtures); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); !strings.Contains(squeeze(string(got)), `"neon-xhigh": {71, 202, `) {
		t.Fatalf("no se actualizó:\n%s", got)
	}
}
