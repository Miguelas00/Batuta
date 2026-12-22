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

// fixedModelInfo pone una tabla fija: la de verdad la actualiza syncmodelos y
// sus números no deben romper los tests.
func fixedModelInfo(t *testing.T) {
	oldInfo, oldRange := modelInfo, claudeRange
	t.Cleanup(func() { modelInfo, claudeRange = oldInfo, oldRange })
	modelInfo = map[string]ModelInfo{
		"neon-xhigh": {59, 126, 20.9}, "neon-high": {57, 121, 14.1}, "neon-medium": {51, 122, 7.8},
		"carbon-high": {55, 86, 25.8}, "helium-high": {50, 0, 0}, "helium-medium": {40, 0, 0},
		"helium-low": {25, 0, 0}, "hydrogen-low": {22, 176, 1.5},
	}
	claudeRange = map[string][2]int{"opus": {32, 55}, "sonnet": {23, 52}, "haiku": {17, 34}}
}

func TestModelRank(t *testing.T) {
	fixedModelInfo(t)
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
	fixedModelInfo(t)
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
