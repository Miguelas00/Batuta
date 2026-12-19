package config

import "testing"

func TestShortModel(t *testing.T) {
	for in, want := range map[string]string{
		"gemini-helium-medium":  "helium-medium",
		"gemini-4-neon-high":    "neon-high",
		"gemini-3.8-flash-low":  "flash-low",
		"claude-sonnet-5-5-low": "claude-sonnet-5-5-low",
		"opus":                  "opus",
		"":                      "por defecto",
	} {
		if got := ShortModel(in); got != want {
			t.Errorf("ShortModel(%q) = %q; quiero %q", in, got, want)
		}
	}
}

func TestModelRank(t *testing.T) {
	order := []string{"opus", "sonnet", "haiku", "gemini-4-carbon-high", "gemini-4-neon-medium",
		"gemini-helium-high", "helium-low", "gemini-4-hydrogen-low", "desconocido"}
	for i := 1; i < len(order); i++ {
		if ModelRank(order[i-1]) >= ModelRank(order[i]) {
			t.Errorf("%s debería ir antes que %s", order[i-1], order[i])
		}
	}
}

func TestTargetsUnique(t *testing.T) {
	c, err := Parse(DefaultsYAML())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[Target]bool{}
	for _, tg := range c.Targets() {
		if seen[tg] {
			t.Errorf("repetido: %s", tg)
		}
		seen[tg] = true
	}
	if !seen[Target{Provider: "agy", Model: "gemini-helium-low"}] {
		t.Error("falta el planificador en Targets()")
	}
}

func TestReviewAfterEditDefaultOff(t *testing.T) {
	c, err := Parse(DefaultsYAML())
	if err != nil || c.ReviewAfterEditOn() {
		t.Fatalf("revisar_tras_editar debe venir desactivado: %v", err)
	}
	on := true
	if !Merge(c, &Config{ReviewAfterEdit: &on}).ReviewAfterEditOn() {
		t.Fatal("la config personal debe poder activarlo")
	}
}

func TestMissingModels(t *testing.T) {
	used := []Target{{Provider: "agy", Model: "gemini-helium-low"}, {Provider: "agy", Model: "viejo"}, {Provider: "claude", Model: "opus"}}
	if got := MissingModels("agy", []string{"gemini-helium-low"}, used); len(got) != 1 || got[0] != "agy:viejo" {
		t.Fatalf("faltan: %v", got)
	}
	if MissingModels("agy", nil, used) != nil {
		t.Fatal("sin lista no se sabe nada: no avisar")
	}
}
