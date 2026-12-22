package aadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	freeURL      = "https://artificialanalysis.ai/api/v2/language/models/free"
	maxPages     = 20 // hoy son 5; el nivel gratuito da 100 peticiones al día
	maxBodyBytes = 16 << 20
)

// ErrKey: la clave no vale (mal copiada o borrada en la web).
var ErrKey = errors.New("Artificial Analysis no acepta la clave: guarda otra con `batuta modelos clave`")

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
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, ErrKey
			}
			return nil, fmt.Errorf("Artificial Analysis respondió HTTP %d", resp.StatusCode)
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
