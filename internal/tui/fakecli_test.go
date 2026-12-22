package tui

// CLI falsa para probar Batuta de principio a fin sin gastar cuota.
//
// El propio binario de los tests hace de `claude` y de `agy`: TestMain lo copia
// a una carpeta con esos nombres, que se pone delante en el PATH. Cuando se
// ejecuta con BATUTA_FAKECLI=1 no corre los tests: lee un guion (qué contestar,
// qué archivo editar o con qué error fallar según el texto del prompt), apunta
// con qué opciones lo llamaron y responde con el mismo JSON que las CLIs de
// verdad. Funciona igual en Linux, macOS y Windows (sin sh ni jq).

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// fakeRule: si el prompt contiene Match (vacío = cualquiera), la CLI Tool responde así.
type fakeRule struct {
	Tool    string            `json:"tool"`              // "claude" o "agy"
	Match   string            `json:"match,omitempty"`   // texto que debe aparecer en el prompt
	Reply   string            `json:"reply,omitempty"`   // texto de la respuesta
	Write   map[string]string `json:"write,omitempty"`   // archivos que escribe (ruta relativa a su carpeta)
	Fail    string            `json:"fail,omitempty"`    // "quota", "auth" u "otro"
	Session string            `json:"session,omitempty"` // id de sesión que devuelve
}

// fakeCall es una llamada apuntada por la CLI falsa.
type fakeCall struct {
	Tool   string   `json:"tool"`
	Args   []string `json:"args"`
	Prompt string   `json:"prompt"`
	Dir    string   `json:"dir"`
}

var fakeBin string // carpeta con los falsos claude y agy

func TestMain(m *testing.M) {
	if os.Getenv("BATUTA_FAKECLI") == "1" {
		os.Exit(fakeMain())
	}
	dir, err := os.MkdirTemp("", "batuta-fakecli-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	self, err := os.Executable()
	if err == nil {
		for _, name := range []string{"claude", "agy"} {
			if err = copyFile(self, filepath.Join(dir, name+exeSuffix())); err != nil {
				break
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "no pude preparar la CLI falsa:", err)
		os.Exit(1)
	}
	fakeBin = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// fakeMain es lo que hace el binario cuando se llama como claude o agy.
func fakeMain() int {
	tool := strings.TrimSuffix(filepath.Base(os.Args[0]), exeSuffix())
	args := os.Args[1:]
	// Comprobaciones de arranque: suscripción y lista de modelos.
	if tool == "claude" && len(args) >= 2 && args[0] == "auth" && args[1] == "status" {
		fmt.Println(`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","subscriptionType":"pro"}`)
		return 0
	}
	if tool == "agy" && len(args) == 1 && args[0] == "models" {
		fmt.Println("gemini-helium-low\tGemini Helium Low\ngemini-4-neon-medium\tGemini Neon Medium")
		return 0
	}
	var prompt, format string
	for i, a := range args {
		switch {
		case strings.HasPrefix(a, "--print="):
			prompt = strings.TrimPrefix(a, "--print=")
		case a == "--output-format" && i+1 < len(args):
			format = args[i+1]
		}
	}
	if tool == "claude" {
		b, _ := io.ReadAll(os.Stdin)
		prompt = string(b)
	}
	wd, _ := os.Getwd()
	logCall(fakeCall{Tool: tool, Args: args, Prompt: prompt, Dir: wd})

	rule := fakeRule{Reply: "ok"}
	var rules []fakeRule
	if b, err := os.ReadFile(os.Getenv("FAKECLI_SCRIPT")); err == nil {
		_ = json.Unmarshal(b, &rules)
	}
	for _, r := range rules {
		if r.Tool == tool && strings.Contains(prompt, r.Match) {
			rule = r
			break
		}
	}
	switch rule.Fail {
	case "quota":
		fmt.Fprintln(os.Stderr, "Individual quota reached. Resets in 1h0m0s (RESOURCE_EXHAUSTED)")
		return 3
	case "auth":
		fmt.Fprintln(os.Stderr, "not logged in: please log in")
		return 1
	case "otro":
		fmt.Fprintln(os.Stderr, "fallo inesperado de la CLI")
		return 1
	case "sesion": // la sesión que se quiere reanudar ya no existe (texto real de Claude Code)
		if slices.Contains(args, "--conversation") {
			fmt.Fprintln(os.Stderr, `error: conversation "x" not found`)
			return 1
		}
		if slices.Contains(args, "--resume") {
			fmt.Fprintln(os.Stderr, "No conversation found with session ID: x")
			return 1
		}
	case "limite": // Claude sin cuota: código 1 y el motivo solo en el JSON
		fmt.Println(`{"type":"result","subtype":"success","is_error":true,"result":"You've hit your session limit · resets 3pm"}`)
		return 1
	}
	for p, content := range rule.Write {
		full := filepath.Join(wd, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if rule.Fail == "medias" { // editó algo y luego falló
		fmt.Fprintln(os.Stderr, "se cortó a mitad")
		return 1
	}
	session := rule.Session
	if session == "" {
		session = tool + "-sesion-1"
	}
	reply, _ := json.Marshal(rule.Reply)
	if tool == "claude" {
		fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"result":%s,"session_id":%q,"usage":{"input_tokens":10,"output_tokens":5}}`+"\n", reply, session)
		return 0
	}
	res := fmt.Sprintf(`{"conversation_id":%q,"status":"SUCCESS","response":%s,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`, session, reply)
	if format == "stream-json" {
		fmt.Printf(`{"event":"result","result":%s}`+"\n", res)
	} else {
		fmt.Println(res)
	}
	return 0
}

func logCall(c fakeCall) {
	f, err := os.OpenFile(os.Getenv("FAKECLI_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(c)
	_, _ = f.Write(append(b, '\n'))
}

// --- ayudantes para los tests ---

// fakeEnv deja el entorno listo para un test con la CLI falsa: PATH con los
// falsos delante, estado y config en carpetas temporales (nada de ~/.config ni
// ~/.local/state reales) y el guion. Devuelve la ruta del registro de llamadas.
func fakeEnv(t *testing.T, rules []fakeRule) string {
	t.Helper()
	if fakeBin == "" {
		t.Skip("sin CLI falsa")
	}
	tmp := t.TempDir()
	script := filepath.Join(tmp, "guion.json")
	b, _ := json.Marshal(rules)
	if err := os.WriteFile(script, b, 0o600); err != nil {
		t.Fatal(err)
	}
	// Go y git de verdad siguen haciendo falta (verificación y fotos).
	path := fakeBin
	for _, tool := range []string{"go", "git"} {
		if p, err := exec.LookPath(tool); err == nil {
			path += string(os.PathListSeparator) + filepath.Dir(p)
		}
	}
	cache, _ := os.UserCacheDir()
	if os.Getenv("GOCACHE") == "" && cache != "" {
		t.Setenv("GOCACHE", filepath.Join(cache, "go-build"))
	}
	t.Setenv("PATH", path+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BATUTA_FAKECLI", "1")
	t.Setenv("FAKECLI_SCRIPT", script)
	t.Setenv("FAKECLI_LOG", filepath.Join(tmp, "llamadas.jsonl"))
	t.Setenv("BATUTA_STATE_DIR", filepath.Join(tmp, "estado"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("AA_API_KEY", "") // los tests nunca salen a internet
	return filepath.Join(tmp, "llamadas.jsonl")
}

// calls lee las llamadas apuntadas (sin las de arranque).
func calls(t *testing.T, log string) []fakeCall {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		return nil
	}
	var out []fakeCall
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c fakeCall
		if line != "" && json.Unmarshal([]byte(line), &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

// drive envía un mensaje a la TUI y ejecuta en orden todos los comandos que
// salen de él (tareas, verificación, autocorrección…) hasta que no queda nada.
// Lo que solo pinta en pantalla (impresiones, animación) se descarta.
func drive(t *testing.T, m model, first tea.Msg) model {
	t.Helper()
	queue := []tea.Msg{first}
	for n := 0; len(queue) > 0; n++ {
		if n > 300 {
			t.Fatal("demasiados mensajes: ¿bucle?")
		}
		msg := queue[0]
		queue = queue[1:]
		next, cmd := m.Update(msg)
		m = next.(model)
		queue = append(queue, runCmd(cmd)...)
	}
	return m
}

var cmdType = reflect.TypeOf(tea.Cmd(nil))

func runCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.Slice && v.Type().Elem() == cmdType { // tea.Batch / tea.Sequence
		var out []tea.Msg
		for i := 0; i < v.Len(); i++ {
			out = append(out, runCmd(v.Index(i).Interface().(tea.Cmd))...)
		}
		return out
	}
	if pkg := reflect.TypeOf(msg).PkgPath(); strings.Contains(pkg, "charmbracelet/") {
		return nil // impresiones, ticks del spinner, salir…
	}
	return []tea.Msg{msg}
}

// typeAndSend escribe un mensaje o comando en la caja y pulsa Enter.
func typeAndSend(t *testing.T, m model, text string) model {
	t.Helper()
	m.setInput(text)
	return drive(t, m, tea.KeyMsg{Type: tea.KeyEnter})
}

// argsHave dice si los argumentos tienen la secuencia want seguida.
func argsHave(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		if reflect.DeepEqual(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}
