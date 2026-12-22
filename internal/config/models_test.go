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
	// Por Intelligence Index (Artificial Analysis v5.1); Claude por el punto medio de su rango.
	order := []string{"gemini-4-neon-xhigh", "gemini-4-neon-high", "gemini-4-carbon-high", "gemini-4-neon-medium",
		"gemini-helium-high", "opus", "gemini-helium-medium", "sonnet", "haiku", "gemini-4-hydrogen-low",
		"gemini-4-argon-high", "desconocido"}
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

func TestInfoLabel(t *testing.T) {
	cases := map[Target]string{
		{Provider: "agy", Model: "gemini-4-neon-high"}:   "IA 57 · 121 tok/s",
		{Provider: "agy", Model: "gemini-helium-low"}:    "IA 25",
		{Provider: "claude", Model: "opus"}:              "IA 32–55 según esfuerzo",
		{Provider: "agy", Model: "gemini-5-desconocido"}: "",
	}
	for tg, want := range cases {
		if got := InfoLabel(tg); got != want {
			t.Errorf("%s: %q, quería %q", tg, got, want)
		}
	}
}

func TestClaudeExtras(t *testing.T) {
	c, _ := Parse(DefaultsYAML())
	if !c.ClaudeMinimal() {
		t.Fatal("por defecto, Claude en mínimo")
	}
	todo := Merge(c, &Config{ClaudeExtras: "todo"})
	if todo.ClaudeMinimal() {
		t.Fatal("un proyecto puede pedir «todo»")
	}
	if err := (&Config{ClaudeExtras: "mucho"}).Validate([]string{"claude", "agy"}); err == nil {
		t.Fatal("un valor desconocido debe dar error")
	}
}

func TestAutoCommitMessage(t *testing.T) {
	c, _ := Parse(DefaultsYAML())
	if c.AutoCommitOn() || !c.AutoCommitAIMessage() {
		t.Fatal("por defecto: sin autocommit y mensaje de IA")
	}
	if Merge(c, &Config{AutoCommitMsg: "simple"}).AutoCommitAIMessage() {
		t.Fatal("simple: sin IA")
	}
	if err := (&Config{AutoCommitMsg: "otro"}).Validate([]string{"claude", "agy"}); err == nil {
		t.Fatal("valor desconocido")
	}
}

func TestUseModelData(t *testing.T) {
	t.Cleanup(func() { downloaded.Store(nil) })
	UseModelData(ModelData{Date: "2027-01-01", IndexVersion: InfoIndexVersion,
		Models: map[string]ModelInfo{"neon-high": {Index: 70}, "helium-low": {TokS: 215}, "raro": {TokS: 9}},
		Claude: map[string][2]int{"opus": {80, 90}}})
	neon, _ := Info(Target{Provider: "agy", Model: "gemini-4-neon-high"})
	if want := (ModelInfo{70, modelInfo["neon-high"].TokS, modelInfo["neon-high"].TaskMin}); neon != want {
		t.Errorf("lo que no llega se conserva: %+v, quiero %+v", neon, want)
	}
	if got := InfoLabel(Target{Provider: "agy", Model: "gemini-helium-low"}); got != "IA 25 · 215 tok/s" {
		t.Errorf("helium-low: %q", got)
	}
	if _, ok := Info(Target{Provider: "agy", Model: "gemini-4-carbon-high"}); !ok {
		t.Error("un modelo que no llega debe seguir en la tabla")
	}
	if _, ok := Info(Target{Provider: "agy", Model: "raro"}); ok {
		t.Error("sin puntuación no se añade")
	}
	if ModelRank("opus") >= ModelRank("gemini-4-neon-xhigh") || DataDate() != "2027-01-01" {
		t.Error("debe ordenar con los datos descargados")
	}

	// Otra versión del índice: no se mezclan las dos escalas.
	UseModelData(ModelData{IndexVersion: "6.0", Models: map[string]ModelInfo{"neon-high": {Index: 30}}})
	if _, ok := Info(Target{Provider: "agy", Model: "gemini-4-carbon-high"}); ok {
		t.Error("con otra versión no se usan las puntuaciones viejas")
	}
}
