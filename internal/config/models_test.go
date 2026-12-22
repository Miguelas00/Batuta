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

// useTestData: puntuaciones inventadas (no son de Artificial Analysis).
func useTestData(t *testing.T) {
	t.Cleanup(func() { downloaded.Store(nil) })
	UseModelData(ModelData{Date: "2027-01-01",
		Models: map[string]ModelInfo{"helium-low": {90, 100}, "neon-high": {80, 0}, "carbon-high": {0, 50}},
		Claude: map[string][2]int{"haiku": {80, 90}, "opus": {10, 20}}})
}

func checkOrder(t *testing.T, order ...string) {
	t.Helper()
	for i := 1; i < len(order); i++ {
		if ModelRank(order[i-1]) >= ModelRank(order[i]) {
			t.Errorf("%s debería ir antes que %s", order[i-1], order[i])
		}
	}
}

func TestModelRank(t *testing.T) {
	// Sin datos descargados: por familia y esfuerzo.
	checkOrder(t, "opus", "claude-opus-5-5-high", "claude-opus-5-5-low", "sonnet", "claude-sonnet-5-5-medium", "haiku",
		"gemini-4-neon-xhigh", "gemini-4-neon-high", "gemini-4-carbon-high", "gemini-helium-high", "gemini-helium-low",
		"gemini-4-hydrogen-low", "gemini-4-argon-high", "desconocido")
	// Con datos mandan las puntuaciones; lo que no tiene va detrás.
	useTestData(t)
	checkOrder(t, "gemini-helium-low", "haiku", "gemini-4-neon-high", "opus", "sonnet", "gemini-4-carbon-high", "desconocido")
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
	opus, helium := Target{Provider: "claude", Model: "opus"}, Target{Provider: "agy", Model: "gemini-helium-low"}
	if InfoLabel(opus) != "" || InfoLabel(helium) != "" || DataDate() != "" {
		t.Error("sin datos descargados no hay etiqueta")
	}
	useTestData(t)
	for tg, want := range map[Target]string{
		helium: "IA 90 · 100 tok/s",
		opus:   "IA 10–20 según esfuerzo",
		{Provider: "agy", Model: "gemini-4-neon-high"}:   "IA 80",
		{Provider: "agy", Model: "gemini-4-carbon-high"}: "", // velocidad sin índice
		{Provider: "agy", Model: "gemini-5-desconocido"}: "",
	} {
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
