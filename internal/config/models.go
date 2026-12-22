package config

import (
	"regexp"
	"slices"
	"strings"
)

// geminiPrefix: "gemini-" seguido opcionalmente de la versión ("4-", "3.8-").
var geminiPrefix = regexp.MustCompile(`^gemini-(?:\d+(?:\.\d+)?-)?`)

// ShortModel acorta un modelo para mostrarlo:
// "gemini-helium-medium" → "helium-medium", "gemini-4-neon-high" → "neon-high".
func ShortModel(m string) string {
	if m == "" {
		return "por defecto"
	}
	return geminiPrefix.ReplaceAllString(m, "")
}

// Familias y esfuerzos, de más a menos potente (para lo que no está en la tabla).
var (
	modelFamilies = []string{"opus", "sonnet", "haiku", "neon", "carbon", "helium", "hydrogen", "argon", "flash"}
	modelEfforts  = []string{"xhigh", "high", "medium", "low"}
)

// ModelRank ordena de más a menos inteligente (menor = mejor). Acepta el nombre
// completo o el corto de un modelo de agy. Usa el Intelligence Index de la
// tabla (modelinfo.go) y, si no está, la familia y el esfuerzo. Lo desconocido
// va al final.
func ModelRank(m string) int {
	short := ShortModel(m)
	if i, ok := currentData().Models[short]; ok {
		return 100 - i.Index
	}
	if r, ok := currentData().Claude[short]; ok {
		return 100 - (r[0]+r[1])/2
	}
	family, effort, _ := strings.Cut(short, "-")
	f := slices.Index(modelFamilies, family)
	if f < 0 {
		return 999
	}
	e := slices.Index(modelEfforts, effort)
	if e < 0 {
		e = 0
	}
	return 200 + f*10 + e
}

// Targets devuelve, sin repetir, todos los destinos que usa la configuración
// (default, planificador y reglas), en orden de aparición.
func (c *Config) Targets() []Target {
	var out []Target
	add := func(ts []Target) {
		for _, t := range ts {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	add(c.Default)
	add(c.Planner)
	for _, r := range c.Rules {
		add(r.Use)
	}
	return out
}

// MissingModels: destinos de `used` de ese proveedor cuyo modelo no está en
// `available`. Con `available` vacío no se sabe nada y no se avisa (p.ej. sin sesión).
func MissingModels(provider string, available []string, used []Target) []string {
	if len(available) == 0 {
		return nil
	}
	var out []string
	for _, t := range used {
		if t.Provider == provider && t.Model != "" && !slices.Contains(available, t.Model) {
			out = append(out, t.String())
		}
	}
	return out
}
