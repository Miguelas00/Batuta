// Package claude es el adaptador para Claude Code (`claude`), usando la
// suscripción Pro/Max del usuario a través de la CLI oficial.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/safetext"
)

const bin = "claude"

type Claude struct {
	mu         sync.Mutex
	subChecked bool
	subErr     error
}

func New() *Claude { return &Claude{} }

func (c *Claude) Name() string { return "claude" }

// Available comprueba que `claude` está instalado Y que usa la suscripción.
func (c *Claude) Available(ctx context.Context) error {
	if err := provider.LookPath(bin); err != nil {
		return err
	}
	return c.checkSubscription(ctx)
}

// checkSubscription (REGLA Nº 1): solo se permite usar Claude Code si la
// sesión es la de claude.ai (suscripción Pro/Max). Si estuviera configurado
// con clave de API, Bedrock, Vertex, etc., se bloquea. Se comprueba una vez
// por ejecución.
func (c *Claude) checkSubscription(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.subChecked {
		return c.subErr
	}
	// Fuera del proyecto: un .claude/settings.json de un repo ajeno no debe
	// influir (apiKeyHelper, env…).
	// Carpeta propia (0700), no /tmp compartido: otro usuario del equipo podría
	// dejar ahí un .claude/settings.json.
	tmp, err := os.MkdirTemp("", "batuta-check-")
	if err != nil {
		return fmt.Errorf("claude: no se pudo comprobar la sesión: %w", err)
	}
	defer os.RemoveAll(tmp)
	out, err := provider.Exec(ctx, tmp, "", bin, "auth", "status")
	if err != nil {
		if ctx.Err() != nil { // cancelado (Esc, tiempo): no apuntarlo, se reintenta
			return fmt.Errorf("claude: no se pudo comprobar la sesión: %w", err)
		}
		c.subErr = fmt.Errorf("claude: no se pudo comprobar la sesión: %w", err)
	} else {
		c.subErr = ParseAuthStatus(out)
	}
	c.subChecked = true
	return c.subErr
}

// ParseAuthStatus valida la salida JSON de `claude auth status`.
func ParseAuthStatus(out []byte) error {
	var st struct {
		LoggedIn         bool   `json:"loggedIn"`
		AuthMethod       string `json:"authMethod"`
		APIProvider      string `json:"apiProvider"`
		SubscriptionType string `json:"subscriptionType"`
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return fmt.Errorf("claude: respuesta de `auth status` inesperada: %w", err)
	}
	if !st.LoggedIn {
		return fmt.Errorf("claude: %w (abre `claude` e inicia sesión con tu cuenta)", provider.ErrAuth)
	}
	if st.AuthMethod != "claude.ai" || st.APIProvider != "firstParty" || st.SubscriptionType == "" {
		return fmt.Errorf("claude: %w (método %q, proveedor %q): inicia sesión con tu suscripción usando `claude /login`",
			provider.ErrPaidAPI, st.AuthMethod, st.APIProvider)
	}
	return nil
}

// Models: Claude Code no tiene subcomando para listar modelos; acepta alias.
func (c *Claude) Models(ctx context.Context) ([]provider.Model, error) {
	return []provider.Model{
		{ID: "opus", Name: "Claude Opus (alias)"},
		{ID: "sonnet", Name: "Claude Sonnet (alias)"},
		{ID: "haiku", Name: "Claude Haiku (alias)"},
	}, nil
}

func (c *Claude) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	// Se usa siempre stream-json porque es lo único que trae la cuota
	// restante (rate_limit_event). Los trozos de texto simplemente se ignoran.
	return c.RunStream(ctx, req, func(provider.Event) {})
}

// RunStream es Run pero avisando de cada trozo de respuesta según llega.
func (c *Claude) RunStream(ctx context.Context, req provider.Request, onEvent func(provider.Event)) (*provider.Response, error) {
	if err := provider.CheckArgs(req); err != nil {
		return nil, err
	}
	if err := c.Available(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := withTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	var final *provider.Response
	var limits *provider.Limits
	var parseErr error
	prompt := req.Prompt
	if req.AllowEdits && !req.ReadOnly {
		prompt += provider.EditRules
	}
	err := provider.ExecLines(ctx, req.WorkDir, prompt, func(line []byte) {
		if l := ParseLimits(line); l != nil {
			limits = l
			return
		}
		ev, resp, err := ParseStreamLine(line)
		switch {
		case err != nil:
			parseErr = err
		case resp != nil:
			final = resp
		case ev != nil:
			onEvent(*ev)
		}
	}, bin, append(args(req, "stream-json"), "--verbose", "--include-partial-messages")...)
	if parseErr != nil && errors.Is(parseErr, provider.ErrQuota) {
		return nil, parseErr // sale con código 1, pero el motivo exacto viene en el JSON
	}
	if err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if final == nil {
		return nil, fmt.Errorf("claude: la respuesta terminó sin resultado")
	}
	final.Duration = time.Since(start)
	final.Limits = limits
	return final, nil
}

// ParseLimits lee un rate_limit_event de stream-json (nil si la línea es otra cosa).
func ParseLimits(line []byte) *provider.Limits {
	var ev struct {
		Type string `json:"type"`
		Info struct {
			IsUsingOverage bool `json:"isUsingOverage"`
			OverageEnabled bool `json:"overageEnabled"`
			Windows        map[string]struct {
				Utilization float64 `json:"utilization"`
				ResetsAt    int64   `json:"resetsAt"`
			} `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	if err := json.Unmarshal(line, &ev); err != nil || ev.Type != "rate_limit_event" {
		return nil
	}
	l := &provider.Limits{UsingOverage: ev.Info.IsUsingOverage, OverageEnabled: ev.Info.OverageEnabled, Time: time.Now()}
	for _, name := range []string{"five_hour", "seven_day"} {
		if w, ok := ev.Info.Windows[name]; ok {
			l.Windows = append(l.Windows, provider.Window{Name: name, Utilization: w.Utilization, ResetsAt: time.Unix(w.ResetsAt, 0)})
		}
	}
	return l
}

func args(req provider.Request, format string) []string {
	a := []string{"-p", "--output-format", format}
	if req.Model != "" {
		a = append(a, "--model", req.Model)
	}
	if req.SessionID != "" {
		a = append(a, "--resume", req.SessionID)
	}
	if req.ReadOnly {
		a = append(a, "--permission-mode", "plan")
	}
	if req.AllowEdits && !req.ReadOnly {
		// Edita sin preguntar, pero sin terminal: en -p no puede pedir permiso para
		// comandos y perdería turnos. Batuta verifica después (ver provider.EditRules).
		// No se usa --allowedTools "Bash(go test:*)": el prefijo admite cualquier opción
		// (p.ej. `go test -exec <programa>`), y eso ejecutaría lo que la IA quisiera.
		a = append(a, "--permission-mode", "acceptEdits")
	}
	// Nunca terminal, en ningún modo (también en `batuta "…"` sin -readonly):
	// unos permisos «allow» globales del usuario no deben dársela.
	if !req.Light { // en modo ligero ya va sin ninguna herramienta (--tools "")
		a = append(a, "--disallowedTools", "Bash,PowerShell,Monitor")
	}
	if req.JSONSchema != "" {
		a = append(a, "--json-schema", req.JSONSchema)
	}
	if req.Light {
		// Sin herramientas ni MCP. OJO: NUNCA usar --bare, que ignora la sesión
		// de suscripción y exige ANTHROPIC_API_KEY (de pago). Regla nº 1.
		a = append(a, "--tools", "", "--strict-mcp-config", "--disable-slash-commands")
	} else if req.Minimal {
		// Mismo modelo, sin cargar las descripciones de skills y conectores MCP del
		// usuario en cada llamada (~12k tokens menos).
		a = append(a, "--strict-mcp-config", "--disable-slash-commands")
	} else if req.Untrusted {
		a = append(a, "--strict-mcp-config") // sin el .mcp.json del repo
	}
	if req.Untrusted || paidProjectSettings(req.WorkDir) {
		// Un repo ajeno puede traer .claude/settings.json con hooks (comandos),
		// apiKeyHelper o variables como ANTHROPIC_BASE_URL: solo tus ajustes.
		a = append(a, "--setting-sources", "user")
	} else {
		// Sin settings.local.json: lo reescribe Claude Code cada vez que le das un
		// permiso, así que `batuta confiar` no puede vigilarlo.
		a = append(a, "--setting-sources", "user,project")
	}
	for _, d := range req.AddDirs {
		a = append(a, "--add-dir", d)
	}
	return a
}

// paidProjectSettings (REGLA Nº 1): los ajustes de Claude Code del proyecto (o de
// una carpeta de encima) traen una clave de API o un proveedor de pago
// (apiKeyHelper, ANTHROPIC_API_KEY en «env»…). checkSubscription no lo ve, porque
// mira fuera del proyecto. En ese caso Claude va solo con los ajustes del usuario.
// Un archivo que no se puede leer cuenta como de pago: ante la duda, no se carga.
func paidProjectSettings(dir string) bool {
	if dir == "" {
		dir = "."
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	home, _ := os.UserHomeDir()
	for {
		if dir != home { // ~/.claude son los ajustes del usuario, ya comprobados
			for _, name := range []string{"settings.json", "settings.local.json"} {
				b, err := os.ReadFile(filepath.Join(dir, ".claude", name))
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil || paidSettings(b) {
					return true
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func paidSettings(b []byte) bool {
	var st map[string]json.RawMessage
	if json.Unmarshal(b, &st) != nil {
		return true
	}
	for _, k := range []string{"apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "gcpAuthRefresh"} {
		if v, ok := st[k]; ok && string(v) != "null" && string(v) != `""` {
			return true
		}
	}
	var env map[string]json.RawMessage
	if raw, ok := st["env"]; ok && json.Unmarshal(raw, &env) != nil {
		return true
	}
	for k := range env {
		if provider.IsPaidEnv(k) {
			return true
		}
	}
	return false
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return context.WithCancel(ctx)
}

// ParseStreamLine interpreta una línea de `--output-format stream-json`:
// devuelve un evento (texto o actividad), la respuesta final, o nada.
func ParseStreamLine(line []byte) (*provider.Event, *provider.Response, error) {
	var head struct {
		Type  string `json:"type"`
		Event struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			ContentBlock struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"content_block"`
		} `json:"event"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, nil, nil // línea que no es JSON: se ignora
	}
	switch head.Type {
	case "stream_event":
		e := head.Event
		if e.Type == "content_block_delta" && e.Delta.Type == "text_delta" && e.Delta.Text != "" {
			return &provider.Event{Text: e.Delta.Text}, nil, nil
		}
		if e.Type == "content_block_start" && e.ContentBlock.Type == "tool_use" {
			return &provider.Event{Activity: toolLabel(e.ContentBlock.Name)}, nil, nil
		}
		if e.Type == "content_block_start" && e.ContentBlock.Type == "thinking" {
			return &provider.Event{Activity: "pensando"}, nil, nil
		}
	case "result":
		resp, err := Parse(line)
		return nil, resp, err
	}
	return nil, nil, nil
}

// toolLabel traduce las herramientas de Claude Code a algo legible.
func toolLabel(name string) string {
	switch name {
	case "Read":
		return "leyendo archivos"
	case "Grep", "Glob":
		return "buscando en archivos"
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return "editando archivos"
	case "Bash":
		return "ejecutando comandos"
	case "WebFetch", "WebSearch":
		return "buscando en internet"
	case "Task", "Agent":
		return "lanzando un subagente"
	case "TodoWrite":
		return "organizando tareas"
	}
	return "usando " + name
}

// result es el subconjunto de `claude -p --output-format json` que usamos.
type result struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	IsError   bool   `json:"is_error"`
	Result    string `json:"result"`
	SessionID string `json:"session_id"`
	Usage     struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	ModelUsage       map[string]json.RawMessage `json:"modelUsage"`
	StructuredOutput json.RawMessage            `json:"structured_output"` // con --json-schema
}

// Parse convierte la salida JSON de Claude Code en una Response.
func Parse(out []byte) (*provider.Response, error) {
	var r result
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("claude: JSON inesperado: %w", err)
	}
	if r.IsError || (r.Subtype != "" && r.Subtype != "success") {
		msg := safetext.Clean(r.Result)
		if isQuotaMessage(msg) {
			return nil, fmt.Errorf("claude: %w: %s", provider.ErrQuota, msg)
		}
		return nil, fmt.Errorf("claude: error (%s): %s", r.Subtype, msg)
	}
	// Puede haber varios (Claude Code usa Haiku para cosas pequeñas): el
	// principal es el que más escribió.
	model, most := "", -1
	for m, raw := range r.ModelUsage {
		var u struct {
			OutputTokens int `json:"outputTokens"`
		}
		_ = json.Unmarshal(raw, &u)
		if u.OutputTokens > most || (u.OutputTokens == most && m < model) {
			model, most = m, u.OutputTokens
		}
	}
	text := r.Result
	if len(r.StructuredOutput) > 0 && string(r.StructuredOutput) != "null" {
		text = string(r.StructuredOutput)
	}
	return &provider.Response{
		Provider:  "claude",
		Model:     model,
		Text:      text,
		SessionID: r.SessionID,
		Usage: provider.Usage{
			InputTokens:      r.Usage.InputTokens,
			OutputTokens:     r.Usage.OutputTokens,
			CacheReadTokens:  r.Usage.CacheReadInputTokens,
			CacheWriteTokens: r.Usage.CacheCreationInputTokens,
		},
	}, nil
}

// hitLimit: «You've hit your limit», «You've hit your session limit · resets 3pm».
var hitLimit = regexp.MustCompile(`hit your (?:[\w-]+ ){0,3}limit`)

func isQuotaMessage(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "usage limit") || strings.Contains(s, "rate limit") || strings.Contains(s, "limit reached") || hitLimit.MatchString(s)
}

// ArgsForTest expone los argumentos para los tests.
func ArgsForTest(req provider.Request, format string) []string { return args(req, format) }
