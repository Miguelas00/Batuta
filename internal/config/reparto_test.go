package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestRepartoSinArchivoIdentico(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	want, err := Parse(defaultsYAML)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadTrusted(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Rules, want.Rules) {
		t.Fatalf("sin reparto.yaml, Rules debe ser idéntico:\ngot:  %+v\nwant: %+v", got.Rules, want.Rules)
	}
	if len(got.Reparto) != 0 {
		t.Fatalf("esperaba reparto vacío, obtuve %+v", got.Reparto)
	}
	if len(got.Sources) != 1 || got.Sources[0] != "(por defecto)" {
		t.Fatalf("Sources inesperado sin reparto.yaml: %v", got.Sources)
	}
}

func TestRepartoCambiaSoloSuTipo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := LoadTrusted(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	origBase := slices.Clone(c.BaseRules)
	chosen := Target{Provider: "agy", Model: "gemini-4-neon-high"}
	c.SetReparto(map[string]Target{"planificar": chosen})

	// No se modifican las reglas base originales.
	if !reflect.DeepEqual(c.BaseRules, origBase) {
		t.Fatal("SetReparto no debe modificar BaseRules")
	}

	// La primera regla que encaja con plan debe ser la del reparto.
	planRow, _ := FindRepartoRow("planificar")
	r, _, ok := matchRepartoRule(c.Rules, planRow)
	if !ok || r.Name != "planificar (tu reparto)" || r.Use[0] != chosen {
		t.Fatalf("regla de planificar inesperada: ok=%v rule=%+v", ok, r)
	}
	// El plan B se conserva sin duplicar la elegida.
	if len(r.Use) != 3 || r.Use[1] != (Target{Provider: "claude", Model: "opus"}) || r.Use[2] != (Target{Provider: "agy", Model: "gemini-helium-xhigh"}) {
		t.Fatalf("plan B inesperado para planificar: %+v", r.Use)
	}

	// Otros tipos no cambian.
	acadRow, _ := FindRepartoRow("universidad")
	ar, _, ok := matchRepartoRule(c.Rules, acadRow)
	if !ok || ar.Name != "universidad" || ar.Use[0] != (Target{Provider: "claude", Model: "opus"}) {
		t.Fatalf("universidad no debía cambiar: ok=%v rule=%+v", ok, ar)
	}
}

func TestRepartoEntradaEnormeConservaPrioridad(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := LoadTrusted(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReparto(map[string]Target{"leer": {Provider: "claude", Model: "opus"}})

	enormeIdx := slices.IndexFunc(c.Rules, func(r Rule) bool { return r.Name == "entrada-enorme" })
	leerRepIdx := slices.IndexFunc(c.Rules, func(r Rule) bool { return r.Name == "leer-resumir (tu reparto)" })
	if enormeIdx < 0 || leerRepIdx < 0 {
		t.Fatalf("faltan reglas esperadas: enorme=%d leerRep=%d", enormeIdx, leerRepIdx)
	}
	if enormeIdx >= leerRepIdx {
		t.Fatalf("entrada-enorme (%d) debe seguir delante de leer-resumir (tu reparto) (%d)", enormeIdx, leerRepIdx)
	}
}

func TestRepartoProgramarPlanesNoAfectaNiveles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := LoadTrusted(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	chosen := Target{Provider: "agy", Model: "gemini-helium-low"}
	c.SetReparto(map[string]Target{"programar-planes": chosen})

	planIdx := slices.IndexFunc(c.Rules, func(r Rule) bool { return r.Name == "programar (tu reparto)" })
	if planIdx < 0 {
		t.Fatal("no se insertó la regla programar (tu reparto)")
	}
	rp := c.Rules[planIdx]
	if !slices.Equal(rp.When.Kinds, []string{"code"}) || !slices.Equal(rp.When.Levels, []string{""}) {
		t.Fatalf("programar (tu reparto) debe fijar Levels:[\"\"], got %+v", rp.When)
	}

	// Ningún nivel de programación debe cambiar de regla principal.
	for _, key := range []string{"programar-pequeno", "programar-normal", "programar-dificil", "programar-enorme"} {
		row, _ := FindRepartoRow(key)
		got := c.DefaultRepartoTarget(row)
		var matched *Rule
		for i := range c.Rules {
			r := &c.Rules[i]
			if r.When.MinInputTokens != 0 {
				continue
			}
			if len(r.When.Kinds) > 0 && !slices.Contains(r.When.Kinds, row.Kind) {
				continue
			}
			if len(r.When.Levels) > 0 && !slices.Contains(r.When.Levels, row.Level) {
				continue
			}
			matched = r
			break
		}
		if matched == nil || matched.Use[0] != got || strings.Contains(matched.Name, "(tu reparto)") {
			t.Fatalf("%s no debía verse afectado por programar-planes: %+v", key, matched)
		}
	}
}

func TestRepartoGeneralAlFinal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := LoadTrusted(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	chosen := Target{Provider: "claude", Model: "sonnet"}
	c.SetReparto(map[string]Target{"general": chosen})

	last := c.Rules[len(c.Rules)-1]
	if last.Name != "general (tu reparto)" || last.Use[0] != chosen {
		t.Fatalf("general (tu reparto) debe ir al final: %+v", last)
	}
	if !slices.Equal(last.When.Kinds, []string{"general"}) {
		t.Fatalf("When inesperado para general: %+v", last.When)
	}
}

func TestRepartoProyectoGana(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	proj := t.TempDir()
	batutaDir := filepath.Join(proj, ".batuta")
	if err := os.MkdirAll(batutaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projYAML := `rules:
  - name: plan-proyecto
    when: {kind: [plan]}
    use: [agy:gemini-helium-low]
`
	if err := os.WriteFile(filepath.Join(batutaDir, "config.yaml"), []byte(projYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveReparto(RepartoPath(), map[string]Target{"planificar": {Provider: "agy", Model: "gemini-4-neon-high"}}); err != nil {
		t.Fatal(err)
	}

	c, err := LoadTrusted(proj, true)
	if err != nil {
		t.Fatal(err)
	}
	planRow, _ := FindRepartoRow("planificar")
	if !c.ProjectOverridesRow(planRow) {
		t.Fatal("ProjectOverridesRow debe ser true para planificar")
	}
	acadRow, _ := FindRepartoRow("universidad")
	if c.ProjectOverridesRow(acadRow) {
		t.Fatal("ProjectOverridesRow debe ser false para universidad")
	}
	if c.Rules[0].Name != "plan-proyecto" {
		t.Fatalf("la regla del proyecto debe ir primero: %+v", c.Rules[0])
	}
	if !slices.Contains(c.Sources, RepartoPath()) {
		t.Fatalf("reparto.yaml debe estar en Sources: %v", c.Sources)
	}
}

func TestSaveAndLoadReparto(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := RepartoPath()

	// No existe: devuelve mapa vacío.
	empty, err := LoadReparto(p)
	if err != nil || len(empty) != 0 {
		t.Fatalf("sin archivo esperaba mapa vacío: %v, %v", empty, err)
	}

	want := map[string]Target{
		"planificar": {Provider: "agy", Model: "gemini-4-neon-high"},
		"redactar":   {Provider: "agy", Model: "gemini-helium-medium"},
	}
	if err := SaveReparto(p, want); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Dir(p)); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("carpeta debe tener permisos 0700: err=%v perm=%o", err, st.Mode().Perm())
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("archivo debe tener permisos 0600: err=%v perm=%o", err, st.Mode().Perm())
	}

	got, err := LoadReparto(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip distinto:\ngot:  %+v\nwant: %+v", got, want)
	}

	// Clave desconocida se ignora.
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append(data, []byte("desconocida: claude:opus\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = LoadReparto(p)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("clave desconocida debía ignorarse: got=%+v err=%v", got, err)
	}
}

func TestLoadRepartoErroresConRuta(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "roto.yaml")
	if err := os.WriteFile(broken, []byte("planificar: [sin cerrar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadReparto(broken); err == nil || !strings.Contains(err.Error(), broken) {
		t.Fatalf("YAML roto debe devolver error con la ruta: %v", err)
	}

	badTarget := filepath.Join(dir, "destino.yaml")
	if err := os.WriteFile(badTarget, []byte("planificar: :modelo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadReparto(badTarget); err == nil || !strings.Contains(err.Error(), badTarget) {
		t.Fatalf("destino ilegible debe devolver error con la ruta: %v", err)
	}
}
