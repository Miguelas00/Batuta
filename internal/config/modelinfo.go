package config

import (
	"strings"
	"sync/atomic"
)

// ModelInfo: puntuación de un modelo, de Artificial Analysis
// (https://artificialanalysis.ai). En el código no hay ninguna: sus condiciones
// no permiten publicarlas. Con una clave gratuita, internal/aadata las descarga
// y las guarda solo en tu PC (UseModelData). Ver docs/modelos.md.
type ModelInfo struct {
	Index int // Intelligence Index (0 = no se sabe)
	TokS  int // velocidad de salida, tokens/s (0 = no se sabe)
}

// ModelData: datos descargados.
type ModelData struct {
	Date   string               // AAAA-MM-DD
	Models map[string]ModelInfo // por nombre corto ("neon-xhigh", "claude-opus-5-5-low")
	// Claude: índice de cada alias, del esfuerzo más bajo (low) al más alto (max).
	// Va aparte porque Batuta no le pasa --effort: depende de tu Claude Code.
	Claude map[string][2]int
}

// downloaded: nil = sin datos (los menús ordenan por familia y esfuerzo). Es
// atómico porque se cambia con la interfaz abierta.
var downloaded atomic.Pointer[ModelData]

// UseModelData usa los datos descargados para ordenar y etiquetar los menús.
func UseModelData(d ModelData) { downloaded.Store(&d) }

func currentData() ModelData {
	if d := downloaded.Load(); d != nil {
		return *d
	}
	return ModelData{}
}

// DataDate: de cuándo son los datos descargados ("" si no hay).
func DataDate() string { return currentData().Date }

// Info devuelve los datos conocidos de un destino.
func Info(t Target) (ModelInfo, bool) {
	if t.Provider == "claude" {
		r, ok := currentData().Claude[t.Model]
		return ModelInfo{Index: (r[0] + r[1]) / 2}, ok
	}
	i, ok := currentData().Models[ShortModel(t.Model)]
	return i, ok && i.Index > 0
}

// InfoLabel: texto corto para mostrar junto al modelo ("" si no se sabe).
// Ejemplo: "IA 60 · 100 tok/s" o, para Claude, "IA 30–60 según esfuerzo".
func InfoLabel(t Target) string {
	if t.Provider == "claude" {
		if r, ok := currentData().Claude[t.Model]; ok {
			return "IA " + itoa(r[0]) + "–" + itoa(r[1]) + " según esfuerzo"
		}
		return ""
	}
	i, ok := Info(t)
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
