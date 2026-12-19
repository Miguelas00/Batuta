package usage

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// RankingReport escribe el ranking en texto plano (lo usan la CLI y la TUI).
// `first` es la IA que va primero en cada regla; `style` puede ser nil.
func RankingReport(rank map[string][]RankRow, first map[string]string, title string, style func(kind, s string) string) string {
	if style == nil {
		style = func(_, s string) string { return s }
	}
	if len(rank) == 0 {
		return title + ": aún no hay uso registrado."
	}
	var b strings.Builder
	b.WriteString(style("bold", title) + "\n")
	b.WriteString(style("dim", "  «a la 1.ª» = ediciones que pasaron la verificación sin autocorrección") + "\n")
	rules := make([]string, 0, len(rank))
	for r := range rank {
		rules = append(rules, r)
	}
	sort.Strings(rules)
	for _, rule := range rules {
		label := rule
		if rule == "forzado" || rule == "(forzada)" {
			label = "elegida por ti (@ia)"
		}
		fmt.Fprintf(&b, "\n  %s\n", style("bold", label))
		for _, r := range rank[rule] {
			mark := "  "
			if first[rule] == r.Target {
				mark = style("ok", "▸ ")
			}
			prov, _, _ := strings.Cut(r.Target, ":")
			line := fmt.Sprintf("  %s%s %s · %s tokens/llamada · %s", mark, style(prov, padRight(r.Target, 30)),
				calls(r.Calls), Thousands(r.AvgTokens()), r.AvgDur().Round(time.Second))
			if r.Verified > 0 {
				line += fmt.Sprintf(" · a la 1.ª %d %% (%d/%d)", r.FirstPassRate(), r.FirstPass, r.Verified)
				if fails := r.Verified - r.Passed; fails > 0 {
					line += style("dim", fmt.Sprintf(" · %d sin arreglar", fails))
				}
			}
			if r.Failed > 0 {
				line += style("dim", fmt.Sprintf(" · %d con error", r.Failed))
			}
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("\n" + style("dim", "  ▸ = la IA que va primero en esa regla hoy") + "\n")
	sugs := Suggest(rank, first)
	if len(sugs) == 0 {
		b.WriteString(style("dim", fmt.Sprintf("  Sin sugerencias: hacen falta al menos %d ediciones verificadas de cada IA en una regla para comparar.", MinSamples)))
		return b.String()
	}
	b.WriteString(style("bold", "  Sugerencias") + style("dim", " (Batuta no cambia nada solo)") + "\n")
	for _, s := range sugs {
		fmt.Fprintf(&b, "  %s en «%s», %s %s que %s: a la 1.ª %d %% frente a %d %%, %s frente a %s tokens.\n",
			style("ok", "→"), s.Rule, s.Better.Target, s.Reason, s.Current.Target,
			s.Better.FirstPassRate(), s.Current.FirstPassRate(), Thousands(s.Better.AvgTokens()), Thousands(s.Current.AvgTokens()))
		fmt.Fprintf(&b, "    %s\n", style("dim", fmt.Sprintf("Para cambiarlo: en tu config (batuta config init), pon %s el primero en la regla %s.", s.Better.Target, s.Rule)))
	}
	return strings.TrimRight(b.String(), "\n")
}
