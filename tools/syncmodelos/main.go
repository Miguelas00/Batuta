// syncmodelos consulta la API gratuita de datos de Artificial Analysis
// (https://artificialanalysis.ai/api/v2/language/models) y actualiza el bloque
// generado de internal/config/modelinfo.go. No es una API de pago de LLMs:
// solo descarga puntuaciones públicas para ordenar y etiquetar los menús.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIURL = "https://artificialanalysis.ai/api/v2/language/models"
	beginMarker   = "// BEGIN GENERATED (tools/syncmodelos)"
	endMarker     = "// END GENERATED (tools/syncmodelos)"
	maxPages      = 20
	maxBodyBytes  = 16 << 20 // 16 MiB por página
)

type apiPage struct {
	Pagination struct {
		Page    int  `json:"page"`
		HasMore bool `json:"has_more"`
	} `json:"pagination"`
	Data []apiModel `json:"data"`
}

type apiModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	ReleaseDate string `json:"release_date"`
	Evaluations struct {
		IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
	} `json:"evaluations"`
	PerformanceV3 struct {
		MedianOutputTokensPerSecond *float64 `json:"median_output_tokens_per_second"`
		OutputTokensPerSecond       *float64 `json:"output_tokens_per_second"`
		MeanOutputTokensPerSecond   *float64 `json:"mean_output_tokens_per_second"`
	} `json:"performance_v3"`
}

type entry struct {
	Index   int
	TokS    int
	TaskMin float64
}

func main() {
	outPath := flag.String("out", "internal/config/modelinfo.go", "archivo modelinfo.go a actualizar")
	inputFile := flag.String("input", "", "leer JSON local en vez de consultar la API (para pruebas)")
	apiURL := flag.String("url", defaultAPIURL, "endpoint de la API v2 de Artificial Analysis")
	today := flag.String("date", time.Now().UTC().Format("2006-01-02"), "fecha YYYY-MM-DD")
	flag.Parse()

	var models []apiModel
	var err error
	if *inputFile != "" {
		models, err = loadFromFile(*inputFile)
	} else {
		key := strings.TrimSpace(os.Getenv("AA_API_KEY"))
		if key == "" {
			fmt.Fprintln(os.Stderr, "error: falta AA_API_KEY (clave gratuita de Artificial Analysis)")
			os.Exit(2)
		}
		models, err = fetchAll(context.Background(), *apiURL, key)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error leyendo modelos: %v\n", err)
		os.Exit(1)
	}
	info, ranges, err := extract(models)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error procesando modelos: %v\n", err)
		os.Exit(1)
	}
	if err := updateFile(*outPath, *today, info, ranges); err != nil {
		fmt.Fprintf(os.Stderr, "error actualizando %s: %v\n", *outPath, err)
		os.Exit(1)
	}
	fmt.Printf("Actualizado %s (%d modelos, %d alias de Claude)\n", *outPath, len(info), len(ranges))
}

func loadFromFile(path string) ([]apiModel, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p apiPage
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return p.Data, nil
}

func fetchAll(ctx context.Context, baseURL, apiKey string) ([]apiModel, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	var all []apiModel
	for page := 1; page <= maxPages; page++ {
		sep := "?"
		if strings.Contains(baseURL, "?") {
			sep = "&"
		}
		u := fmt.Sprintf("%s%spage=%d&page_size=200", baseURL, sep, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		resp.Body.Close()
		if rerr != nil {
			return nil, rerr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d en página %d", resp.StatusCode, page)
		}
		var p apiPage
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, fmt.Errorf("JSON inválido en página %d: %w", page, err)
		}
		all = append(all, p.Data...)
		if !p.Pagination.HasMore || len(p.Data) == 0 {
			break
		}
	}
	return all, nil
}

var (
	// Familias de Gemini en agy: gemini-4-neon-xhigh, gemini-helium-low, etc.
	geminiRe = regexp.MustCompile(`gemini(?:-[0-9]+(?:\.[0-9]+)?)?-(neon|carbon|helium|hydrogen)-(low|medium|high|xhigh)\b`)
	// Versiones de Claude: claude-opus-5-6-max, claude-sonnet-5-5-high, etc.
	claudeRe = regexp.MustCompile(`claude-(opus|sonnet|haiku)-([0-9]+)-([0-9]+)(?:-(low|medium|high|xhigh|max))?\b`)
)

// extract extrae el mapa modelInfo y los rangos claudeRange de la última
// versión de cada alias de Claude (opus, sonnet, haiku).
func extract(models []apiModel) (map[string]entry, map[string][2]int, error) {
	info := map[string]entry{}
	type claudeVer struct {
		maj, min int
		scores   []int
	}
	latestClaude := map[string]*claudeVer{}

	for _, m := range models {
		if m.Evaluations.IntelligenceIndex == nil {
			continue
		}
		idx := int(math.Round(*m.Evaluations.IntelligenceIndex))
		if idx <= 0 {
			continue
		}
		tokS := firstPositiveInt(
			m.PerformanceV3.MedianOutputTokensPerSecond,
			m.PerformanceV3.MeanOutputTokensPerSecond,
			m.PerformanceV3.OutputTokensPerSecond,
		)
		keyText := strings.ToLower(m.Slug + " " + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(m.Name, "(", "-"), ")", ""), " ", "-"))

		if sm := geminiRe.FindStringSubmatch(keyText); len(sm) == 3 {
			short := sm[1] + "-" + sm[2]
			if prev, ok := info[short]; !ok || idx > prev.Index {
				info[short] = entry{Index: idx, TokS: tokS}
			}
		}
		if sm := claudeRe.FindStringSubmatch(keyText); len(sm) >= 4 {
			family := sm[1]
			maj, _ := strconv.Atoi(sm[2])
			min, _ := strconv.Atoi(sm[3])
			effort := sm[4]
			// Claude dentro de agy (low/medium/high) también entra en modelInfo.
			if effort == "low" || effort == "medium" || effort == "high" {
				short := fmt.Sprintf("claude-%s-%d-%d-%s", family, maj, min, effort)
				if prev, ok := info[short]; !ok || idx > prev.Index {
					info[short] = entry{Index: idx, TokS: tokS}
				}
			}
			cur := latestClaude[family]
			switch {
			case cur == nil || maj > cur.maj || (maj == cur.maj && min > cur.min):
				latestClaude[family] = &claudeVer{maj: maj, min: min, scores: []int{idx}}
			case maj == cur.maj && min == cur.min:
				cur.scores = append(cur.scores, idx)
			}
		}
	}

	ranges := map[string][2]int{}
	for _, family := range []string{"opus", "sonnet", "haiku"} {
		cv := latestClaude[family]
		if cv == nil || len(cv.scores) == 0 {
			continue
		}
		lo, hi := cv.scores[0], cv.scores[0]
		for _, s := range cv.scores[1:] {
			lo = min(lo, s)
			hi = max(hi, s)
		}
		ranges[family] = [2]int{lo, hi}
	}

	// Protección: si la API cambió de formato y apenas encajó nada, no machacar modelinfo.go.
	if len(info) < 4 || len(ranges) < 2 {
		return nil, nil, fmt.Errorf("demasiados pocos modelos reconocidos (%d en modelInfo, %d alias de Claude): no sobrescribo", len(info), len(ranges))
	}
	return info, ranges, nil
}

func firstPositiveInt(vals ...*float64) int {
	for _, v := range vals {
		if v != nil && *v > 0 {
			return int(math.Round(*v))
		}
	}
	return 0
}

func updateFile(path, today string, info map[string]entry, ranges map[string][2]int) error {
	orig, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	src := string(orig)
	i := strings.Index(src, beginMarker)
	j := strings.Index(src, endMarker)
	if i < 0 || j < 0 || j <= i {
		return errors.New("no encuentro los marcadores BEGIN/END GENERATED en modelinfo.go")
	}

	var block bytes.Buffer
	block.WriteString(beginMarker + "\n")
	fmt.Fprintf(&block, "// InfoDate: cuándo se actualizaron los datos.\nconst InfoDate = %q\n\n", today)
	block.WriteString("// modelInfo, por nombre corto (\"neon-xhigh\"). Claude va aparte: Batuta no le\n")
	block.WriteString("// pasa --effort, así que su nivel depende de tu configuración de Claude Code.\n")
	block.WriteString("var modelInfo = map[string]ModelInfo{\n")
	keys := make([]string, 0, len(info))
	for k := range info {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e := info[k]
		fmt.Fprintf(&block, "\t%q: {%d, %d, %.1f},\n", k, e.Index, e.TokS, e.TaskMin)
	}
	block.WriteString("}\n\n")
	block.WriteString("// claudeRange: Intelligence Index de cada alias de Claude, del esfuerzo más\n")
	block.WriteString("// bajo (low) al más alto (max). Para ordenar se usa el punto medio.\n")
	block.WriteString("var claudeRange = map[string][2]int{\n")
	for _, fam := range []string{"opus", "sonnet", "haiku"} {
		if r, ok := ranges[fam]; ok {
			fmt.Fprintf(&block, "\t%q: {%d, %d},\n", fam, r[0], r[1])
		}
	}
	block.WriteString("}\n\n")
	block.WriteString(endMarker)

	rebuilt := src[:i] + block.String() + src[j+len(endMarker):]
	formatted, err := format.Source([]byte(rebuilt))
	if err != nil {
		return fmt.Errorf("gofmt falló: %w", err)
	}
	// Si solo cambió InfoDate (ninguna puntuación cambió), no tocar el archivo
	// para que la GitHub Action semanal no abra PRs vacías cada lunes.
	if sameIgnoringDate(src, string(formatted)) {
		return nil
	}
	return os.WriteFile(path, formatted, 0o644)
}

var infoDateRe = regexp.MustCompile(`const InfoDate = "[^"]*"`)

func sameIgnoringDate(a, b string) bool {
	return infoDateRe.ReplaceAllString(a, "") == infoDateRe.ReplaceAllString(b, "")
}
