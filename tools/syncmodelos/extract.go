package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// score: lo que se saca de un modelo de la API (0 = no lo trae).
type score struct {
	index, tokS int
	slug        string // de dónde sale, para poder revisarlo
}

type scores struct {
	models map[string]score    // clave de modelInfo: "neon-xhigh", "claude-opus-5-5-low"
	claude map[string][2]score // alias: esfuerzos low y max de la misma versión
}

const effortAlt = `low|medium|high|xhigh|max`

var (
	geminiRe = regexp.MustCompile(`^gemini-(?:(\d{1,2})(?:-(\d{1,2}))?-)?(neon|carbon|helium|hydrogen)(?:-(.+))?$`)
	claudeRe = regexp.MustCompile(`^claude-(opus|sonnet|haiku)-(\d{1,2})(?:-(\d{1,2}))?(?:-(.+))?$`)
	effortRe = regexp.MustCompile(`\b(?:` + effortAlt + `)\b`)
	parenRe  = regexp.MustCompile(`\(([^)]*)\)`)
)

// effortOf saca el esfuerzo. La API no tiene un campo para él: va en el nombre
// («Claude Opus 5.5 (Max, Default Fallback)») y el slug puede no llevarlo
// («claude-opus-5-5»). Si no está claro, "" (y el modelo no se usa).
func effortOf(name, slugRest string) string {
	if slugRest != "" && effortRe.FindString(slugRest) != slugRest {
		return "" // otra variante: "-preview", "-non-reasoning"…
	}
	found := slugRest
	for _, p := range parenRe.FindAllStringSubmatch(strings.ToLower(name), -1) {
		if strings.Contains(p[1], "non-reasoning") {
			return ""
		}
		for _, e := range effortRe.FindAllString(p[1], -1) {
			if found != "" && found != e {
				return ""
			}
			found = e
		}
	}
	return found
}

type candidate struct {
	score
	version int
	exact   bool // el paréntesis del nombre es solo el esfuerzo, sin coletillas
}

// extract traduce los modelos de la API a las claves de modelinfo.go. También
// devuelve los que son de familias conocidas pero no se pueden usar.
func extract(models []apiModel) (scores, []string) {
	var skipped []string
	skip := func(m apiModel, why string) {
		skipped = append(skipped, fmt.Sprintf("%s (%q): %s", m.Slug, m.Name, why))
	}
	found := map[string][]candidate{}
	versions := map[string][]int{} // versiones vistas de cada alias de Claude

	for _, m := range models {
		var family, major, minor, rest string
		claude := false
		if s := geminiRe.FindStringSubmatch(m.Slug); s != nil {
			major, minor, family, rest = s[1], s[2], s[3], s[4]
		} else if s := claudeRe.FindStringSubmatch(m.Slug); s != nil {
			family, major, minor, rest = s[1], s[2], s[3], s[4]
			claude = true
		} else {
			continue
		}
		effort := effortOf(m.Name, rest)
		if effort == "" {
			skip(m, "no está claro el esfuerzo")
			continue
		}
		c := candidate{
			score:   score{index: positive(m.Evaluations.Index), slug: m.Slug},
			version: number(major)*100 + number(minor),
			exact:   strings.Contains(strings.ToLower(m.Name), "("+effort+")"),
		}
		if m.Performance != nil {
			c.tokS = positive(m.Performance.TokS)
		}
		if c.index == 0 && c.tokS == 0 {
			skip(m, "sin datos")
			continue
		}
		key := family + "-" + effort
		if claude {
			key = claudeKey(family, c.version, effort)
			if !slices.Contains(versions[family], c.version) {
				versions[family] = append(versions[family], c.version)
			}
		}
		found[key] = append(found[key], c)
	}

	all := map[string]score{}
	for key, cs := range found {
		if s, ok := pick(cs); ok {
			all[key] = s
		} else {
			skipped = append(skipped, key+": varias entradas y no se sabe cuál es la buena")
		}
	}
	out := scores{models: map[string]score{}, claude: map[string][2]score{}}
	for key, s := range all {
		// xhigh y max de Claude no existen en agy: solo sirven para el rango.
		if strings.HasPrefix(key, "claude-") && (strings.HasSuffix(key, "-xhigh") || strings.HasSuffix(key, "-max")) {
			continue
		}
		out.models[key] = s
	}
	for family, vs := range versions {
		// La versión más nueva que tenga los dos extremos: con uno solo se
		// mezclarían dos versiones en el mismo rango.
		slices.Sort(vs)
		for _, v := range slices.Backward(vs) {
			lo, hi := all[claudeKey(family, v, "low")], all[claudeKey(family, v, "max")]
			if lo.index > 0 && hi.index >= lo.index {
				out.claude[family] = [2]score{lo, hi}
				break
			}
		}
	}
	slices.Sort(skipped)
	return out, skipped
}

// pick elige entre varias entradas de la misma clave: la versión más nueva y,
// a igualdad, la que no lleva coletillas en el nombre.
func pick(cs []candidate) (score, bool) {
	newest := 0
	for _, c := range cs {
		newest = max(newest, c.version)
	}
	cs = slices.DeleteFunc(cs, func(c candidate) bool { return c.version != newest })
	if len(cs) > 1 {
		cs = slices.DeleteFunc(cs, func(c candidate) bool { return !c.exact })
	}
	if len(cs) != 1 {
		return score{}, false
	}
	return cs[0].score, true
}

func claudeKey(family string, version int, effort string) string {
	v := strconv.Itoa(version / 100)
	if version%100 > 0 {
		v += "-" + strconv.Itoa(version%100)
	}
	return "claude-" + family + "-" + v + "-" + effort
}

func number(s string) int { n, _ := strconv.Atoi(s); return n }

func positive(v *float64) int {
	if v == nil || *v <= 0 {
		return 0
	}
	return int(math.Round(*v))
}
