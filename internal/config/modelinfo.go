package config

import "strings"

// ModelInfo: datos de un modelo. Fuente: Artificial Analysis
// (https://artificialanalysis.ai). La primera tabla se copió a mano; Index y
// TokS los actualiza tools/syncmodelos con su API oficial gratuita
// (/api/v2/language/models/free). TaskMin no está en el nivel gratuito: se
// mantiene a mano. Condiciones de uso y detalles: docs/modelos.md.
type ModelInfo struct {
	Index   int     // Intelligence Index (0 = no se sabe)
	TokS    int     // velocidad de salida, tokens/s (0 = no se sabe)
	TaskMin float64 // minutos por tarea del índice (0 = no se sabe)
}

// InfoDate: última vez que cambió algún dato.
const InfoDate = "2026-12-19"

// InfoIndexVersion: versión del Intelligence Index. Cada versión es otra
// escala: si la API pasa a otra, syncmodelos se para y hay que revisarlo.
const InfoIndexVersion = "5.1"

// modelInfo, por nombre corto ("neon-xhigh"). Claude va aparte: Batuta no le
// pasa --effort, así que su nivel depende de tu configuración de Claude Code.
var modelInfo = map[string]ModelInfo{
	"neon-xhigh": {59, 126, 20.9}, "neon-high": {57, 121, 14.1}, "neon-medium": {51, 122, 7.8}, "neon-low": {39, 123, 3.5},
	"carbon-high": {55, 86, 25.8}, "carbon-medium": {53, 85, 22.3}, "carbon-low": {50, 74, 20.6},
	"helium-xhigh": {55, 262, 10.6}, "helium-high": {50, 0, 0}, "helium-medium": {40, 0, 0}, "helium-low": {25, 0, 0},
	// Claude de agy: el esfuerzo va en el nombre.
	"claude-opus-5-5-high": {48, 108, 11.3}, "claude-opus-5-5-medium": {45, 108, 8.2}, "claude-opus-5-5-low": {32, 108, 3.6},
	"claude-sonnet-5-5-high": {38, 144, 8.5}, "claude-sonnet-5-5-medium": {28, 139, 4.7}, "claude-sonnet-5-5-low": {23, 133, 3.4},
	"hydrogen-xhigh": {50, 196, 14.4}, "hydrogen-high": {47, 177, 9.1}, "hydrogen-medium": {36, 179, 4.2}, "hydrogen-low": {22, 176, 1.5},
}

// claudeRange: Intelligence Index de cada alias de Claude, del esfuerzo más
// bajo (low) al más alto (max). Para ordenar se usa el punto medio.
var claudeRange = map[string][2]int{"opus": {32, 55}, "sonnet": {23, 52}, "haiku": {17, 34}}

// Info devuelve los datos conocidos de un destino.
func Info(t Target) (ModelInfo, bool) {
	if t.Provider == "claude" {
		r, ok := claudeRange[t.Model]
		return ModelInfo{Index: (r[0] + r[1]) / 2}, ok
	}
	i, ok := modelInfo[ShortModel(t.Model)]
	return i, ok
}

// InfoLabel: texto corto para mostrar junto al modelo ("" si no se sabe).
// Ejemplo: "IA 57 · 121 tok/s" o, para Claude, "IA 32–55 según esfuerzo".
func InfoLabel(t Target) string {
	if t.Provider == "claude" {
		if r, ok := claudeRange[t.Model]; ok {
			return "IA " + itoa(r[0]) + "–" + itoa(r[1]) + " según esfuerzo"
		}
		return ""
	}
	i, ok := modelInfo[ShortModel(t.Model)]
	if !ok {
		return ""
	}
	parts := []string{"IA " + itoa(i.Index)}
	if i.TokS > 0 {
		parts = append(parts, itoa(i.TokS)+" tok/s")
	}
	return strings.Join(parts, " · ")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
