package provider_test

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/provider/agy"
	"github.com/Miguelas00/Batuta/internal/provider/claude"
)

// Fixtures recortados de salidas reales (2026-11-19).

func TestClaudeParse(t *testing.T) {
	out := []byte(`{"type":"result","subtype":"success","is_error":false,"result":"OK",
		"session_id":"abc","usage":{"input_tokens":2,"output_tokens":4,
		"cache_read_input_tokens":9449,"cache_creation_input_tokens":10653},
		"modelUsage":{"claude-opus-5-5":{"inputTokens":2}}}`)
	r, err := claude.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "OK" || r.SessionID != "abc" || r.Model != "claude-opus-5-5" {
		t.Fatalf("respuesta inesperada: %+v", r)
	}
	if r.Usage.Total() != 2+4+9449+10653 {
		t.Fatalf("usage total = %d", r.Usage.Total())
	}
}

func TestClaudeParseQuota(t *testing.T) {
	out := []byte(`{"type":"result","subtype":"error","is_error":true,"result":"Claude usage limit reached"}`)
	_, err := claude.Parse(out)
	if !errors.Is(err, provider.ErrQuota) {
		t.Fatalf("esperaba ErrQuota, obtuve %v", err)
	}
}

func TestAgyParse(t *testing.T) {
	out := []byte(`{"conversation_id":"cbd3","status":"SUCCESS","response":"OK\n",
		"duration_seconds":3.2,"num_turns":1,"usage":{"input_tokens":10086,
		"output_tokens":1,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":10087}}`)
	r, err := agy.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "OK" || r.SessionID != "cbd3" || r.Usage.Total() != 10087 {
		t.Fatalf("respuesta inesperada: %+v", r)
	}
}

func TestAgyParseModels(t *testing.T) {
	out := []byte("Fetching available models...\ngemini-helium-low\tGemini Helium (Low)\nclaude-sonnet-5-5-low\tClaude Sonnet 5.5 (Low)\n")
	m := agy.ParseModels(out)
	if len(m) != 2 || m[0].ID != "gemini-helium-low" || m[1].Name != "Claude Sonnet 5.5 (Low)" {
		t.Fatalf("modelos inesperados: %+v", m)
	}
}

func TestIsAuthMessage(t *testing.T) {
	if !provider.IsAuthMessage("Authentication required. Please visit the URL to log in") {
		t.Error("debería detectar el mensaje de agy")
	}
	if provider.IsAuthMessage("rate limit exceeded") {
		t.Error("no es un mensaje de sesión")
	}
}

func TestClaudeAuthStatus(t *testing.T) {
	ok := []byte(`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","subscriptionType":"pro"}`)
	if err := claude.ParseAuthStatus(ok); err != nil {
		t.Fatalf("suscripción válida rechazada: %v", err)
	}
	for _, bad := range []string{
		`{"loggedIn":true,"authMethod":"api_key","apiProvider":"firstParty"}`,
		`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"bedrock","subscriptionType":"pro"}`,
		`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}`,
	} {
		if err := claude.ParseAuthStatus([]byte(bad)); !errors.Is(err, provider.ErrPaidAPI) {
			t.Errorf("debería bloquear %s; obtuve %v", bad, err)
		}
	}
	if err := claude.ParseAuthStatus([]byte(`{"loggedIn":false}`)); !errors.Is(err, provider.ErrAuth) {
		t.Errorf("sin sesión debería ser ErrAuth: %v", err)
	}
}

func TestClaudeStream(t *testing.T) {
	lines := []string{
		`{"type":"system","subtype":"init"}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"1, 2"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use","name":"Read"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":", 3"}}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"1, 2, 3","session_id":"s1","usage":{"input_tokens":5}}`,
	}
	var text, acts string
	var final *provider.Response
	for _, l := range lines {
		ev, resp, err := claude.ParseStreamLine([]byte(l))
		if err != nil {
			t.Fatal(err)
		}
		if ev != nil {
			text += ev.Text
			acts += ev.Activity
		}
		if resp != nil {
			final = resp
		}
	}
	if text != "1, 2, 3" || acts != "leyendo archivos" || final == nil || final.SessionID != "s1" {
		t.Fatalf("stream mal interpretado: %q %q %+v", text, acts, final)
	}
}

func TestAgyStream(t *testing.T) {
	lines := []string{
		`{"event":"init","conversation_id":"c1"}`,
		`{"event":"step_update","step_update":{"step_index":0,"state":"DONE","step_type":"user_input"}}`,
		`{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"view_file"}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"1, 2"}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"agent_response","text_delta":", 3\n"}}`,
		`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"1, 2, 3\n","usage":{"input_tokens":10,"output_tokens":3}}}`,
	}
	var text, acts string
	var final *provider.Response
	for _, l := range lines {
		ev, resp, err := agy.ParseStreamLine([]byte(l))
		if err != nil {
			t.Fatal(err)
		}
		if ev != nil {
			text += ev.Text
			acts += ev.Activity
		}
		if resp != nil {
			final = resp
		}
	}
	if text != "1, 2, 3\n" || acts != "leyendo archivos" || final == nil || final.Text != "1, 2, 3" || final.SessionID != "c1" {
		t.Fatalf("stream mal interpretado: %q %q %+v", text, acts, final)
	}
}

func TestClaudeArgsNeverBare(t *testing.T) {
	for _, light := range []bool{false, true} {
		a := claude.ArgsForTest(provider.Request{Light: light, Model: "opus"}, "json")
		joined := strings.Join(a, " ")
		if strings.Contains(joined, "--bare") {
			t.Fatal("--bare usa ANTHROPIC_API_KEY (de pago): prohibido")
		}
		if light != strings.Contains(joined, "--strict-mcp-config") {
			t.Errorf("modo ligero mal aplicado (light=%v): %s", light, joined)
		}
	}
}

func TestClaudeLimits(t *testing.T) {
	line := []byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","isUsingOverage":false,"overageEnabled":false,"unifiedWindows":{"five_hour":{"utilization":0.14,"resetsAt":1795131600,"status":"allowed"},"seven_day":{"utilization":0.29,"resetsAt":1795665600,"status":"allowed"}}}}`)
	l := claude.ParseLimits(line)
	if l == nil || len(l.Windows) != 2 || l.Windows[0].Name != "five_hour" || l.Windows[0].Utilization != 0.14 || l.Windows[1].ResetsAt.Unix() != 1795665600 {
		t.Fatalf("límites mal leídos: %+v", l)
	}
	if claude.ParseLimits([]byte(`{"type":"result"}`)) != nil {
		t.Error("otra línea no son límites")
	}
}

func TestAgyDeniedActionsKeepsEdits(t *testing.T) {
	out := []byte(`{"conversation_id":"x","status":"SUCCESS","response":"","usage":{"input_tokens":5,"output_tokens":1},"denied_actions":[{"action":"command","display_name":"Bash"}]}`)
	r, err := agy.Parse(out)
	if err != nil || !strings.Contains(r.Text, "Bash") {
		t.Fatalf("debe devolver un aviso, no fallar: %v %+v", err, r)
	}
}

func TestAgySafeSettings(t *testing.T) {
	var cfg struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(agy.SafeSettingsForTest()), &cfg); err != nil {
		t.Fatalf("safeSettings JSON inválido: %v", err)
	}
	if len(cfg.Permissions.Allow) != 0 || len(cfg.Permissions.Deny) == 0 {
		t.Fatalf("ningún comando permitido y todos denegados: %+v", cfg.Permissions)
	}
	for _, rule := range cfg.Permissions.Allow {
		if strings.Contains(rule, ".*") {
			t.Errorf("allow no debe contener comodín amplio .*: %s", rule)
		}
	}
	var res []*regexp.Regexp
	for _, rule := range cfg.Permissions.Deny {
		pat := strings.TrimSuffix(strings.TrimPrefix(rule, "command(regex:"), ")")
		re, err := regexp.Compile("^(?:" + pat + ")$")
		if err != nil {
			t.Fatalf("regex deny inválida (%q): %v", pat, err)
		}
		res = append(res, re)
	}
	denied := func(s string) bool {
		for _, re := range res {
			if re.MatchString(s) {
				return true
			}
		}
		return false
	}
	for _, bad := range []string{
		"ls; id", "cat a && id", "grep x | sh", "ls $(id)", "ls `id`",
		"cat < /etc/passwd", "ls > out", "ls\nid",
		"git diff --output=/tmp/x", "git log --output /tmp/x",
		"git diff --ext-diff", "git diff --textconv",
	} {
		if !denied(bad) {
			t.Errorf("deny debería bloquear %q", bad)
		}
	}
	for _, also := range []string{"ls -la", "cat ~/.ssh/id_rsa", "grep -r KEY ~"} {
		if !denied(also) {
			t.Errorf("ningún comando: %q también se deniega", also)
		}
	}
}

// Salida real de agy (2026-12-18) con un modelo que ya no existe, recortada.
func TestAgyUnknownModel(t *testing.T) {
	out := []byte(`{"conversation_id":"","status":"ERROR","response":"","error":"invalid model selection (--model \"gemini-3.8-flash-low\" --effort \"\"): model gemini-3.8-flash-low is not recognized as a known model or custom model in settings\nAvailable models:\n  Gemini Neon (High)","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0},"finished_reason":"error"}`)
	_, err := agy.Parse(out)
	if !errors.Is(err, provider.ErrModel) {
		t.Fatalf("esperaba ErrModel, obtuve %v", err)
	}
	if strings.Contains(err.Error(), "Available models") {
		t.Errorf("el error debería quedarse en la primera línea: %v", err)
	}
	if !provider.IsModelMessage("Error: invalid model selection (--model \"x\")") || provider.IsModelMessage("usage limit reached") {
		t.Error("IsModelMessage detecta mal")
	}
}

func TestAgyQuotaInErrorField(t *testing.T) {
	out := []byte(`{"conversation_id":"","status":"ERROR","response":"","error":"quota exceeded for model gemini-4-neon-high"}`)
	_, err := agy.Parse(out)
	if !errors.Is(err, provider.ErrQuota) || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("esperaba ErrQuota con el texto del error, obtuve %v", err)
	}
}

// Modo editar de Claude: edita sin preguntar, pero sin terminal (Batuta verifica después).
func TestClaudeEditArgs(t *testing.T) {
	joined := strings.Join(claude.ArgsForTest(provider.Request{AllowEdits: true}, "stream-json"), " ")
	if !strings.Contains(joined, "--permission-mode acceptEdits") || !strings.Contains(joined, "--disallowedTools Bash") {
		t.Fatalf("modo editar: %s", joined)
	}
	if strings.Contains(joined, "--allowedTools") || strings.Contains(joined, "dangerously") {
		t.Fatalf("no se deben abrir permisos de comandos: %s", joined)
	}
	if ro := strings.Join(claude.ArgsForTest(provider.Request{AllowEdits: true, ReadOnly: true}, "json"), " "); strings.Contains(ro, "acceptEdits") {
		t.Fatalf("solo lectura gana a editar: %s", ro)
	}
}

func TestClaudeMinimalArgs(t *testing.T) {
	min := strings.Join(claude.ArgsForTest(provider.Request{Minimal: true}, "json"), " ")
	for _, want := range []string{"--strict-mcp-config", "--disable-slash-commands"} {
		if !strings.Contains(min, want) {
			t.Errorf("mínimo debería llevar %q: %s", want, min)
		}
	}
	if strings.Contains(min, "--tools") {
		t.Errorf("mínimo no quita las herramientas (eso es el modo ligero): %s", min)
	}
	if all := strings.Join(claude.ArgsForTest(provider.Request{}, "json"), " "); strings.Contains(all, "--disable-slash-commands") {
		t.Errorf("con «todo» se cargan las skills: %s", all)
	}
}

func TestAgyRepoMap(t *testing.T) {
	prompt := func(req provider.Request) string { return agy.ArgsForTest(req)[0] }
	edit := provider.Request{Prompt: "arregla", AllowEdits: true, RepoMap: "a.go: X\n"}
	if p := prompt(edit); !strings.HasPrefix(p, "--print=[Mapa del proyecto") || !strings.Contains(p, "a.go: X") {
		t.Errorf("al empezar una edición va el mapa: %.80s", p)
	}
	edit.SessionID = "s1"
	if strings.Contains(prompt(edit), "Mapa") {
		t.Error("al reanudar la sesión no se repite el mapa")
	}
	if strings.Contains(prompt(provider.Request{Prompt: "hola", RepoMap: "a.go\n"}), "Mapa") {
		t.Error("sin editar no hay mapa")
	}
}

func TestClaudeUntrusted(t *testing.T) {
	a := strings.Join(claude.ArgsForTest(provider.Request{Untrusted: true}, "json"), " ")
	if !strings.Contains(a, "--setting-sources user") || !strings.Contains(a, "--strict-mcp-config") {
		t.Fatalf("sin aprobar: solo tus ajustes y sin .mcp.json del repo: %s", a)
	}
	if a := strings.Join(claude.ArgsForTest(provider.Request{}, "json"), " "); !strings.Contains(a, "--setting-sources user,project") {
		t.Fatalf("aprobado: también los del proyecto, pero nunca settings.local.json: %s", a)
	}
}

func TestAgyLimitIsNotQuota(t *testing.T) {
	out := []byte(`{"status":"ERROR","response":"","error":"request exceeds the context length limit"}`)
	if _, err := agy.Parse(out); errors.Is(err, provider.ErrQuota) {
		t.Fatalf("«context length limit» no es cuota: %v", err)
	}
	msg := "not logged in"
	if !provider.IsAuthMessage(msg) {
		t.Fatalf("el texto de prueba debe ser uno de los de sesión reconocidos: %q", msg)
	}
	out = []byte(`{"status":"ERROR","response":"","error":"` + msg + `"}`)
	if _, err := agy.Parse(out); !errors.Is(err, provider.ErrAuth) {
		t.Fatalf("«%s» en el JSON de agy debe dar ErrAuth: %v", msg, err)
	}
}

func TestClaudeNeverBash(t *testing.T) {
	a := strings.Join(claude.ArgsForTest(provider.Request{Prompt: "hola"}, "json"), " ")
	if !strings.Contains(a, "--disallowedTools Bash") {
		t.Fatalf("sin editar ni solo lectura, Claude tampoco debe tener terminal: %s", a)
	}
}
