package config

import (
	"maps"
	"strings"
	"sync/atomic"
)

// ModelInfo: datos de un modelo. Fuente: Artificial Analysis
// (https://artificialanalysis.ai). Esta tabla se copió a mano y es la de
// respaldo: con una clave gratuita, internal/aadata descarga los datos al día
// de su API oficial y los guarda solo en tu PC (UseModelData). No se publican:
// sus condiciones no lo permiten. Ver docs/modelos.md.
type ModelInfo struct {
	Index   int     // Intelligence Index (0 = no se sabe)
	TokS    int     // velocidad de salida, tokens/s (0 = no se sabe)
	TaskMin float64 // minutos por tarea del índice (0 = no se sabe)
}

// InfoDate: cuándo se copió esta tabla.
const InfoDate = "2026-12-19"

// InfoIndexVersion: versión del Intelligence Index de esta tabla. Cada versión
// es otra escala: no se mezclan.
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

// ModelData: datos descargados. En Models solo cuentan Index y TokS (0 = no
// ha llegado).
type ModelData struct {
	Date         string // AAAA-MM-DD
	IndexVersion string
	Models       map[string]ModelInfo
	Claude       map[string][2]int
}

// downloaded: nil = solo la tabla de respaldo. Es atómico porque se cambia con
// la interfaz abierta.
var downloaded atomic.Pointer[ModelData]

// UseModelData usa los datos descargados por encima de la tabla de respaldo:
// lo que no ha llegado se queda como estaba. Si son de otra versión del índice,
// las puntuaciones de respaldo no se usan (serían de otra escala).
func UseModelData(d ModelData) {
	out := ModelData{Date: d.Date, IndexVersion: d.IndexVersion, Models: map[string]ModelInfo{}, Claude: map[string][2]int{}}
	if d.IndexVersion == InfoIndexVersion {
		maps.Copy(out.Models, modelInfo)
		maps.Copy(out.Claude, claudeRange)
	}
	for k, v := range d.Models {
		i := out.Models[k]
		if v.Index > 0 {
			i.Index = v.Index
		}
		if v.TokS > 0 {
			i.TokS = v.TokS
		}
		if i.Index > 0 { // sin puntuación no sirve para ordenar
			i.TaskMin = modelInfo[k].TaskMin
			out.Models[k] = i
		}
	}
	maps.Copy(out.Claude, d.Claude)
	downloaded.Store(&out)
}

func currentData() ModelData {
	if d := downloaded.Load(); d != nil {
		return *d
	}
	return ModelData{Date: InfoDate, IndexVersion: InfoIndexVersion, Models: modelInfo, Claude: claudeRange}
}

// DataDate: de cuándo son los datos que se están usando.
func DataDate() string { return currentData().Date }

// Info devuelve los datos conocidos de un destino.
func Info(t Target) (ModelInfo, bool) {
	if t.Provider == "claude" {
		r, ok := currentData().Claude[t.Model]
		return ModelInfo{Index: (r[0] + r[1]) / 2}, ok
	}
	i, ok := currentData().Models[ShortModel(t.Model)]
	return i, ok
}

// InfoLabel: texto corto para mostrar junto al modelo ("" si no se sabe).
// Ejemplo: "IA 57 · 121 tok/s" o, para Claude, "IA 32–55 según esfuerzo".
func InfoLabel(t Target) string {
	if t.Provider == "claude" {
		if r, ok := currentData().Claude[t.Model]; ok {
			return "IA " + itoa(r[0]) + "–" + itoa(r[1]) + " según esfuerzo"
		}
		return ""
	}
	i, ok := currentData().Models[ShortModel(t.Model)]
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
