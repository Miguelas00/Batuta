// syncmodelos actualiza las puntuaciones de internal/config/modelinfo.go con la
// API gratuita de datos de Artificial Analysis (/api/v2/language/models/free).
// No es una API de pago ni llama a ninguna IA: solo descarga puntuaciones.
//
// Cambia únicamente los números que llegan de la API; lo demás (TaskMin, los
// modelos que la API no devuelve, los comentarios) se queda como estaba.
//
//	AA_API_KEY=… go run ./tools/syncmodelos -n     # enseña los cambios, no escribe
//	go run ./tools/syncmodelos -n pag1.json …      # lo mismo con respuestas guardadas
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	freeURL      = "https://artificialanalysis.ai/api/v2/language/models/free"
	maxPages     = 20 // el nivel gratuito da 100 peticiones al día
	maxBodyBytes = 16 << 20
)

// apiPage: solo los campos de la respuesta que se usan. Los que pueden venir a
// null según el esquema oficial son punteros.
type apiPage struct {
	IndexVersion json.Number `json:"intelligence_index_version"`
	Pagination   *struct {
		HasMore bool `json:"has_more"`
	} `json:"pagination"`
	Data []apiModel `json:"data"`
}

type apiModel struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Evaluations struct {
		Index *float64 `json:"artificial_analysis_intelligence_index"`
	} `json:"evaluations"`
	// "performance" (sin v3) está retirado: siempre llega a null.
	Performance *struct {
		TokS *float64 `json:"mean_output_tokens_per_second"`
	} `json:"performance_v3"`
}

func main() {
	out := flag.String("out", "internal/config/modelinfo.go", "archivo que se actualiza")
	dry := flag.Bool("n", false, "enseñar los cambios sin escribir")
	flag.Parse()
	if err := run(*out, *dry, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(out string, dry bool, files []string) error {
	var pages []apiPage
	var err error
	if len(files) > 0 {
		pages, err = readFiles(files)
	} else {
		key := strings.TrimSpace(os.Getenv("AA_API_KEY"))
		if key == "" {
			return errors.New("falta AA_API_KEY (clave gratuita de Artificial Analysis)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		pages, err = fetchAll(ctx, freeURL, key)
	}
	if err != nil {
		return err
	}
	src, err := os.ReadFile(out)
	if err != nil {
		return err
	}
	version, models, err := join(pages)
	if err != nil {
		return err
	}
	sc, skipped := extract(models)
	for _, s := range skipped {
		fmt.Fprintln(os.Stderr, "sin usar:", s)
	}
	if len(sc.models) == 0 {
		return errors.New("no reconozco ningún modelo de Batuta en la respuesta: ¿ha cambiado el formato?")
	}
	updated, changes, err := update(src, sc, version, time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		fmt.Println("Sin cambios.")
		return nil
	}
	for _, c := range changes {
		fmt.Println("-", c)
	}
	if dry {
		return nil
	}
	return os.WriteFile(out, updated, 0o644)
}

func readFiles(files []string) ([]apiPage, error) {
	var pages []apiPage
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		p, err := parsePage(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		pages = append(pages, p)
	}
	return pages, nil
}

func parsePage(b []byte) (apiPage, error) {
	var p apiPage
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("JSON no válido: %w", err)
	}
	if p.IndexVersion == "" || p.Pagination == nil || len(p.Data) == 0 {
		return p, errors.New("faltan intelligence_index_version, pagination o data: ¿ha cambiado el formato?")
	}
	return p, nil
}

func fetchAll(ctx context.Context, url, key string) ([]apiPage, error) {
	client := &http.Client{
		Timeout: 30 * time.Second,
		// Go reenvía x-api-key al seguir una redirección: mejor no seguirlas.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var pages []apiPage
	for n := 1; n <= maxPages; n++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s?page=%d", url, n), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", key)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("página %d: HTTP %d", n, resp.StatusCode)
		}
		p, err := parsePage(body)
		if err != nil {
			return nil, fmt.Errorf("página %d: %w", n, err)
		}
		pages = append(pages, p)
		if !p.Pagination.HasMore {
			return pages, nil
		}
	}
	return nil, fmt.Errorf("más de %d páginas: algo va mal", maxPages)
}

// join une las páginas; todas deben ser de la misma versión del índice.
func join(pages []apiPage) (string, []apiModel, error) {
	var models []apiModel
	version := pages[0].IndexVersion.String()
	for _, p := range pages {
		if v := p.IndexVersion.String(); v != version {
			return "", nil, fmt.Errorf("páginas de versiones distintas del índice (%s y %s)", version, v)
		}
		models = append(models, p.Data...)
	}
	return version, models, nil
}
