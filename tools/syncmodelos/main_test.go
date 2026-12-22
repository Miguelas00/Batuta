package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func f64(v float64) *float64 { return &v }

func TestExtractAndUpdateFile(t *testing.T) {
	models := []apiModel{
		{Slug: "gemini-4-neon-xhigh", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(59.2)}},
		{Slug: "gemini-4-neon-high", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(57.0)}},
		{Slug: "gemini-helium-xhigh", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(55.0)}},
		{Slug: "gemini-4-hydrogen-low", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(22.0)}},
		// Opus 5.5 (viejo) y Opus 5.6 (nuevo): debe quedarse con el rango de 5.6.
		{Slug: "claude-opus-5-5-max", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(55.0)}},
		{Slug: "claude-opus-5-6-low", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(40.0)}},
		{Slug: "claude-opus-5-6-max", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(65.0)}},
		{Slug: "claude-sonnet-5-6-low", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(31.0)}},
		{Slug: "claude-sonnet-5-6-max", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(59.0)}},
		{Slug: "claude-haiku-5-5-max", Evaluations: struct {
			IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
		}{f64(34.0)}},
	}

	info, ranges, err := extract(models)
	if err != nil {
		t.Fatal(err)
	}
	if info["neon-xhigh"].Index != 59 || info["helium-xhigh"].Index != 55 {
		t.Fatalf("info inesperado: %+v", info)
	}
	if ranges["opus"] != [2]int{40, 65} {
		t.Fatalf("opus debe usar 5.6 {40, 65}, tengo %v", ranges["opus"])
	}
	if ranges["sonnet"] != [2]int{31, 59} {
		t.Fatalf("sonnet = %v, quiero {31, 59}", ranges["sonnet"])
	}

	dir := t.TempDir()
	dst := filepath.Join(dir, "modelinfo.go")
	stub := "package config\n\ntype ModelInfo struct{ Index, TokS int; TaskMin float64 }\n\n" +
		beginMarker + "\nconst InfoDate = \"old\"\n" + endMarker + "\n"
	if err := os.WriteFile(dst, []byte(stub), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := updateFile(dst, "2026-12-22", info, ranges); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	s := string(got)
	if !strings.Contains(s, `InfoDate = "2026-12-22"`) || !strings.Contains(s, `"opus":   {40, 65}`) {
		t.Fatalf("archivo generado inesperado:\n%s", s)
	}
}

func TestExtractFailsClosedOnTooFewModels(t *testing.T) {
	if _, _, err := extract(nil); err == nil {
		t.Fatal("debe fallar si la API no devolvió suficientes modelos")
	}
}
