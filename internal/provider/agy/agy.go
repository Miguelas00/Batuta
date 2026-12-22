// Package agy es el adaptador para la CLI de Google Antigravity (`agy`).
// Con la suscripción de Google da acceso a Gemini (Helium, Neon, Carbon,
// Hydrogen) y también a modelos de Claude (con la cuota de Google).
package agy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/repomap"
	"github.com/Miguelas00/Batuta/internal/safetext"
)

const bin = "agy"

type Agy struct{}

func New() *Agy { return &Agy{} }

func (a *Agy) Name() string { return "agy" }

func (a *Agy) Available(ctx context.Context) error { return provider.LookPath(bin) }

func (a *Agy) Models(ctx context.Context) ([]provider.Model, error) {
	tmp, err := os.MkdirTemp("", "batuta-check-") // fuera del proyecto y de /tmp compartido
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out, err := provider.Exec(ctx, tmp, "", bin, "models")
	if err != nil {
		return nil, err
	}
	return ParseModels(out), nil
}

func (a *Agy) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	if err := provider.CheckArgs(req); err != nil {
		return nil, err
	}
	ctx, cancel := withTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	argv, cleanup, err := argsSpill(req, "json")
	if err != nil {
		return nil, err
	}
	defer cleanup()
	out, err := provider.Exec(ctx, req.WorkDir, "", bin, argv...)
	if err != nil {
		return nil, err
	}
	resp, err := Parse(out)
	if err != nil {
		return nil, err
	}
	resp.Model = req.Model
	resp.Duration = time.Since(start)
	return resp, nil
}

// RunStream es Run pero avisando de cada trozo de respuesta según llega.
func (a *Agy) RunStream(ctx context.Context, req provider.Request, onEvent func(provider.Event)) (*provider.Response, error) {
	if err := provider.CheckArgs(req); err != nil {
		return nil, err
	}
	ctx, cancel := withTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	argv, cleanup, err := argsSpill(req, "stream-json")
	if err != nil {
		return nil, err
	}
	defer cleanup()
	var final *provider.Response
	var parseErr error
	err = provider.ExecLines(ctx, req.WorkDir, "", func(line []byte) {
		ev, resp, err := ParseStreamLine(line)
		switch {
		case err != nil:
			parseErr = err
		case resp != nil:
			final = resp
		case ev != nil:
			onEvent(*ev)
		}
	}, bin, argv...)
	if err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if final == nil {
		return nil, fmt.Errorf("agy: la respuesta terminó sin resultado")
	}
	final.Model = req.Model
	final.Duration = time.Since(start)
	return final, nil
}

// args: agy NO lee el prompt de stdin; hay que pegarlo al flag
// (--print=<prompt>). Al ir en un único argumento, un prompt que empiece por
// "-" no se confunde con otro flag.
func args(req provider.Request, format string) []string {
	return argsWith(req, format, fullPrompt(req))
}

func fullPrompt(req provider.Request) string {
	prompt := req.Prompt
	if req.AllowEdits && !req.ReadOnly {
		if req.SessionID == "" {
			prompt = repomap.Note(req.RepoMap) + prompt
		}
		prompt += provider.EditRules
	}
	return prompt
}

// maxArgPrompt: Linux no admite un argumento de más de 128 KiB
// (MAX_ARG_STRLEN); con margen, a partir de aquí el prompt va en un archivo.
// En Windows la línea de órdenes entera no puede pasar de 32 KiB.
var maxArgPrompt = map[bool]int{false: 100 << 10, true: 24 << 10}[runtime.GOOS == "windows"]

// argsSpill es args, pero si el prompt no cabe en un argumento lo escribe en
// un archivo (0600) dentro de una carpeta temporal propia (0700), que es lo
// único que se le abre a agy con --add-dir. cleanup la borra.
func argsSpill(req provider.Request, format string) ([]string, func(), error) {
	prompt := fullPrompt(req)
	if len(prompt) <= maxArgPrompt {
		return argsWith(req, format, prompt), func() {}, nil
	}
	dir, err := os.MkdirTemp("", "batuta-prompt-")
	if err != nil {
		return nil, func() {}, fmt.Errorf("agy: el mensaje es demasiado largo y no pude preparar el archivo: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	file := filepath.Join(dir, "instrucciones.md")
	if err := os.WriteFile(file, []byte(prompt), 0o600); err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("agy: el mensaje es demasiado largo y no pude preparar el archivo: %w", err)
	}
	short := "Las instrucciones de esta tarea son demasiado largas para este mensaje y están en el archivo " + file +
		". Léelo entero y síguelas como si te las hubiera escrito aquí. No respondas sobre el archivo: haz lo que pide."
	r := req
	r.AddDirs = append(append([]string(nil), req.AddDirs...), dir)
	return argsWith(r, format, short), cleanup, nil
}

func argsWith(req provider.Request, format, prompt string) []string {
	a := []string{"--print=" + prompt, "--output-format", format}
	if req.Model != "" {
		a = append(a, "--model", req.Model)
	}
	if req.SessionID != "" {
		a = append(a, "--conversation", req.SessionID)
	}
	if req.ReadOnly {
		a = append(a, "--mode", "plan")
	}
	if req.AllowEdits && !req.ReadOnly {
		a = append(a, "--mode", "accept-edits")
	}
	a = append(a, "--settings", safeSettings) // siempre: ningún comando de terminal, en ningún modo
	if req.JSONSchema != "" {
		a = append(a, "--json-schema", req.JSONSchema)
	}
	for _, d := range req.AddDirs {
		a = append(a, "--add-dir", d)
	}
	return a
}

// safeSettings (solo para esta ejecución, no se guarda): ningún comando de
// terminal. agy lee y edita con sus propias herramientas; con cat, grep o ls
// permitidos, un texto malicioso en el código (prompt injection) podía hacerle
// leer ~/.ssh o ~/.aws fuera del proyecto. Batuta compila y prueba después.
// NO es --dangerously-skip-permissions.
const safeSettings = `{"permissions":{"allow":[],"deny":["command(regex:(?s).*)"]}}`

// SafeSettingsForTest expone la política de permisos de agy para los tests.
func SafeSettingsForTest() string { return safeSettings }

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return context.WithCancel(ctx)
}

// ParseStreamLine interpreta una línea de `--output-format stream-json`.
func ParseStreamLine(line []byte) (*provider.Event, *provider.Response, error) {
	var head struct {
		Event      string          `json:"event"`
		Result     json.RawMessage `json:"result"`
		StepUpdate struct {
			State     string `json:"state"`
			StepType  string `json:"step_type"`
			TextDelta string `json:"text_delta"`
		} `json:"step_update"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, nil, nil
	}
	switch head.Event {
	case "step_update":
		su := head.StepUpdate
		if su.StepType == "agent_response" {
			if su.TextDelta != "" {
				return &provider.Event{Text: su.TextDelta}, nil, nil
			}
			return nil, nil, nil
		}
		if su.State == "ACTIVE" && su.StepType != "user_input" && su.StepType != "" {
			return &provider.Event{Activity: stepLabel(su.StepType)}, nil, nil
		}
	case "result":
		resp, err := Parse(head.Result)
		return nil, resp, err
	}
	return nil, nil, nil
}

// stepLabel traduce los pasos de agy a algo legible.
func stepLabel(step string) string {
	s := strings.ToLower(step)
	switch {
	case strings.Contains(s, "view_file"), strings.Contains(s, "read"):
		return "leyendo archivos"
	case strings.Contains(s, "search"), strings.Contains(s, "grep"), strings.Contains(s, "find"):
		return "buscando"
	case strings.Contains(s, "write"), strings.Contains(s, "replace"), strings.Contains(s, "edit"):
		return "editando archivos"
	case strings.Contains(s, "command"):
		return "ejecutando comandos"
	case strings.Contains(s, "think"), strings.Contains(s, "plan"):
		return "pensando"
	}
	return strings.ReplaceAll(s, "_", " ")
}

// result es la salida de `agy -p ... --output-format json`.
type result struct {
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status"`
	Response       string `json:"response"`
	Error          string `json:"error"`
	// DeniedActions: herramientas que agy quiso usar y no pudo (no puede pedir permiso en modo --print).
	DeniedActions []struct {
		Action      string `json:"action"`
		DisplayName string `json:"display_name"`
	} `json:"denied_actions"`
	Usage struct {
		InputTokens    int `json:"input_tokens"`
		OutputTokens   int `json:"output_tokens"`
		ThinkingTokens int `json:"thinking_tokens"`
		CacheReadTok   int `json:"cache_read_tokens"`
	} `json:"usage"`
}

// Parse convierte la salida JSON de agy en una Response.
func Parse(out []byte) (*provider.Response, error) {
	var r result
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("agy: JSON inesperado: %w", err)
	}
	if r.Status != "SUCCESS" {
		msg := strings.TrimSpace(safetext.Clean(r.Response + " " + r.Error))
		if provider.IsSessionMessage(msg) {
			return nil, fmt.Errorf("agy: %w", provider.ErrSession)
		}
		if provider.IsModelMessage(msg) {
			first, _, _ := strings.Cut(msg, "\n")
			return nil, fmt.Errorf("agy: %w: %s", provider.ErrModel, first)
		}
		low := strings.ToLower(msg + " " + r.Status)
		if provider.IsAuthMessage(msg) {
			return nil, fmt.Errorf("agy: %w (abre `agy` en una terminal e inicia sesión)", provider.ErrAuth)
		}
		// Solo el texto real de cuota: «context length limit» u otros «limit» no
		// deben dejar todo el grupo sin usar durante horas.
		if provider.IsQuotaMessage(low) || strings.Contains(low, "quota") || strings.Contains(low, "rate limit") {
			return nil, fmt.Errorf("agy: %w: %s", provider.ErrQuota, msg)
		}
		return nil, fmt.Errorf("agy: estado %q: %s", r.Status, msg)
	}
	text := strings.TrimRight(r.Response, "\n")
	if text == "" && len(r.DeniedActions) > 0 {
		// Quiso ejecutar un comando y se detuvo. Lo editado hasta ahí se conserva y Batuta lo verifica.
		text = "_agy intentó usar «" + r.DeniedActions[0].DisplayName + "», que no puede aprobar en modo no interactivo, y se detuvo sin respuesta. " +
			"Lo que haya editado se conserva; Batuta lo verifica a continuación._"
	}
	return &provider.Response{
		Provider:  "agy",
		Text:      text,
		SessionID: r.ConversationID,
		Usage: provider.Usage{
			InputTokens:     r.Usage.InputTokens,
			OutputTokens:    r.Usage.OutputTokens,
			ThinkingTokens:  r.Usage.ThinkingTokens,
			CacheReadTokens: r.Usage.CacheReadTok,
		},
	}, nil
}

// ParseModels lee la salida de `agy models` (líneas "id<TAB>nombre").
func ParseModels(out []byte) []provider.Model {
	var models []provider.Model
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		id, name, ok := strings.Cut(sc.Text(), "\t")
		if !ok || strings.TrimSpace(id) == "" {
			continue // p.ej. la línea "Fetching available models..."
		}
		models = append(models, provider.Model{ID: strings.TrimSpace(id), Name: strings.TrimSpace(name)})
	}
	return models
}

// ArgsForTest expone los argumentos de agy para los tests.
func ArgsForTest(req provider.Request) []string { return args(req, "json") }
