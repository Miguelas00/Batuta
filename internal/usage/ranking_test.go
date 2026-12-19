package usage

import "testing"

func rankCalls(rule, target string, n, tokens int) []Entry {
	var es []Entry
	for range n {
		es = append(es, Entry{Rule: rule, Target: target, OK: true, Tokens: tokens, DurationMS: 30000})
	}
	return es
}

func verifs(rule, target string, first, fixed, failed int) []Entry {
	var es []Entry
	for range first {
		es = append(es, Entry{Event: EventVerify, Rule: rule, Target: target, Verified: "ok"})
	}
	for range fixed {
		es = append(es, Entry{Event: EventVerify, Rule: rule, Target: target, Verified: "ok", Fixes: 1})
	}
	for range failed {
		es = append(es, Entry{Event: EventVerify, Rule: rule, Target: target, Verified: "fallo", Fixes: 2})
	}
	return es
}

func TestRankingAndSuggest(t *testing.T) {
	const rule, helium, neon = "programar-normal", "agy:gemini-helium-high", "agy:gemini-4-neon-medium"
	var es []Entry
	es = append(es, rankCalls(rule, helium, 12, 67000)...)
	es = append(es, verifs(rule, helium, 7, 3, 2)...) // 58 % a la primera
	es = append(es, rankCalls(rule, neon, 11, 55000)...)
	es = append(es, verifs(rule, neon, 9, 1, 1)...)                          // 81 %
	es = append(es, Entry{Rule: rule, Target: neon, OK: true, Cached: true}) // la caché no cuenta
	es = append(es, Entry{Rule: rule, Target: neon, OK: false})

	rank := Ranking(es)
	rs := rank[rule]
	if len(rs) != 2 || rs[0].Target != neon {
		t.Fatalf("Neon debería ir primero: %+v", rs)
	}
	if rs[0].Calls != 11 || rs[0].Failed != 1 || rs[0].AvgTokens() != 55000 || rs[0].FirstPassRate() != 81 || rs[0].Passed != 10 {
		t.Fatalf("fila de Neon: %+v", rs[0])
	}
	sug := Suggest(rank, map[string]string{rule: helium})
	if len(sug) != 1 || sug[0].Better.Target != neon || sug[0].Reason != "aprueba más a la primera" {
		t.Fatalf("sugerencia: %+v", sug)
	}
	// Si Neon ya va primero, no hay nada que sugerir.
	if s := Suggest(rank, map[string]string{rule: neon}); len(s) != 0 {
		t.Fatalf("no debería sugerir: %+v", s)
	}
}

func TestSuggestNeedsSamples(t *testing.T) {
	const rule = "programar-normal"
	var es []Entry
	es = append(es, rankCalls(rule, "a", 5, 60000)...)
	es = append(es, verifs(rule, "a", 2, 0, 3)...)
	es = append(es, rankCalls(rule, "b", 5, 30000)...)
	es = append(es, verifs(rule, "b", 5, 0, 0)...)
	if s := Suggest(Ranking(es), map[string]string{rule: "a"}); len(s) != 0 {
		t.Fatalf("con 5 muestras no se sugiere nada: %+v", s)
	}
}

func TestSuggestCheaper(t *testing.T) {
	const rule = "simple"
	var es []Entry
	es = append(es, rankCalls(rule, "caro", 10, 100000)...)
	es = append(es, verifs(rule, "caro", 9, 1, 0)...)
	es = append(es, rankCalls(rule, "barato", 10, 50000)...)
	es = append(es, verifs(rule, "barato", 9, 0, 1)...)
	s := Suggest(Ranking(es), map[string]string{rule: "caro"})
	if len(s) != 1 || s[0].Reason != "aprueba igual y gasta menos" {
		t.Fatalf("sugerencia por gasto: %+v", s)
	}
}

func TestStatsIgnoreVerifyEvents(t *testing.T) {
	es := append(rankCalls("x", "agy:a", 2, 100), verifs("x", "agy:a", 3, 0, 0)...)
	if st := Summarize(es, es[0].Time); st.Total.Calls != 2 || st.Total.Failed != 0 {
		t.Fatalf("las verificaciones no son llamadas: %+v", st.Total)
	}
}

func TestMinimalSaved(t *testing.T) {
	es := []Entry{{Target: "claude:sonnet", OK: true, Tokens: 22000, Minimal: true}, {Target: "claude:sonnet", OK: true, Tokens: 34000}}
	if st := Summarize(es, es[0].Time); st.MinimalSaved != MinimalSaving {
		t.Fatalf("ahorro: %d", st.MinimalSaved)
	}
}
