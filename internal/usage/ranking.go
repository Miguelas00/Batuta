package usage

import (
	"sort"
	"time"
)

// MinSamples: tareas verificadas que necesita cada modelo antes de sugerir nada
// (con menos, la diferencia puede ser casualidad).
const MinSamples = 10

// RankRow: cómo le va a un destino (proveedor:modelo) en una regla.
type RankRow struct {
	Rule   string
	Target string
	Calls  int // llamadas que respondieron (sin contar caché)
	Failed int // llamadas con error
	Tokens int // suma de tokens de Calls
	Dur    time.Duration
	// Verificaciones de ediciones hechas por este destino.
	Verified  int // ediciones verificadas (con resultado final)
	FirstPass int // pasaron a la primera, sin autocorrección
	Passed    int // acabaron pasando (con o sin autocorrección)
}

// AvgTokens: tokens medios por llamada.
func (r RankRow) AvgTokens() int {
	if r.Calls == 0 {
		return 0
	}
	return r.Tokens / r.Calls
}

// AvgDur: tiempo medio por llamada.
func (r RankRow) AvgDur() time.Duration {
	if r.Calls == 0 {
		return 0
	}
	return r.Dur / time.Duration(r.Calls)
}

// FirstPassRate: % de ediciones que pasaron la verificación a la primera (-1 sin datos).
func (r RankRow) FirstPassRate() int {
	if r.Verified == 0 {
		return -1
	}
	return r.FirstPass * 100 / r.Verified
}

// Ranking agrupa el uso por regla y destino. Las filas de cada regla van
// ordenadas: primero las que más aprueban a la primera, luego las que menos gastan.
func Ranking(entries []Entry) map[string][]RankRow {
	type key struct{ rule, target string }
	rows := map[key]*RankRow{}
	get := func(e Entry) *RankRow {
		rule := e.Rule
		if rule == "" {
			rule = "(forzada)" // @ia: no la eligió ninguna regla
		}
		k := key{rule, e.Target}
		if rows[k] == nil {
			rows[k] = &RankRow{Rule: rule, Target: e.Target}
		}
		return rows[k]
	}
	for _, e := range entries {
		if e.Target == "" {
			continue
		}
		switch e.Event {
		case "":
			if e.Cached {
				continue // no dice nada del modelo
			}
			r := get(e)
			if !e.OK {
				r.Failed++
				continue
			}
			r.Calls++
			r.Tokens += e.Tokens
			r.Dur += time.Duration(e.DurationMS) * time.Millisecond
		case EventVerify:
			r := get(e)
			r.Verified++
			if e.Verified == "ok" {
				r.Passed++
				if e.Fixes == 0 {
					r.FirstPass++
				}
			}
		}
	}
	out := map[string][]RankRow{}
	for _, r := range rows {
		out[r.Rule] = append(out[r.Rule], *r)
	}
	for _, rs := range out {
		sort.Slice(rs, func(i, j int) bool {
			if a, b := rs[i].FirstPassRate(), rs[j].FirstPassRate(); a != b {
				return a > b
			}
			if a, b := rs[i].AvgTokens(), rs[j].AvgTokens(); a != b {
				return a < b
			}
			return rs[i].Target < rs[j].Target
		})
	}
	return out
}

// Suggestion: un cambio de reglas que los datos apoyan (solo se sugiere).
type Suggestion struct {
	Rule    string
	Current RankRow // la primera IA de la regla hoy
	Better  RankRow
	Reason  string
}

// Suggest compara, en cada regla, la IA que va primero (`first[regla]`) con las
// demás que se han usado en ella. Solo sugiere con al menos MinSamples
// verificaciones de cada una, y si la otra aprueba claramente más a la primera
// (≥10 puntos) o igual (±5) gastando claramente menos (≤80 % de tokens).
func Suggest(rank map[string][]RankRow, first map[string]string) []Suggestion {
	var out []Suggestion
	rules := make([]string, 0, len(rank))
	for r := range rank {
		rules = append(rules, r)
	}
	sort.Strings(rules)
	for _, rule := range rules {
		cur, ok := find(rank[rule], first[rule])
		if !ok || cur.Verified < MinSamples || cur.Calls == 0 {
			continue
		}
		for _, other := range rank[rule] {
			if other.Target == cur.Target || other.Verified < MinSamples || other.Calls == 0 {
				continue
			}
			a, b := other.FirstPassRate(), cur.FirstPassRate()
			switch {
			case a >= b+10:
				out = append(out, Suggestion{Rule: rule, Current: cur, Better: other, Reason: "aprueba más a la primera"})
			case a >= b-5 && other.AvgTokens()*5 <= cur.AvgTokens()*4:
				out = append(out, Suggestion{Rule: rule, Current: cur, Better: other, Reason: "aprueba igual y gasta menos"})
			default:
				continue
			}
			break // una sugerencia por regla: la mejor (las filas ya van ordenadas)
		}
	}
	return out
}

func find(rs []RankRow, target string) (RankRow, bool) {
	for _, r := range rs {
		if r.Target == target {
			return r, true
		}
	}
	return RankRow{}, false
}
