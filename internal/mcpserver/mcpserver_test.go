package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, s *Server, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := s.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("respuesta no es JSON: %s", l)
		}
		res = append(res, m)
	}
	return res
}

func call(id int, args string) string {
	return `{"jsonrpc":"2.0","id":` + string(rune('0'+id)) + `,"method":"tools/call","params":{"name":"preguntar_a_gemini","arguments":` + args + `}}`
}

func text(m map[string]any) (string, bool) {
	r := m["result"].(map[string]any)
	c := r["content"].([]any)[0].(map[string]any)
	return c["text"].(string), r["isError"].(bool)
}

func TestHandshakeAndList(t *testing.T) {
	s := &Server{Root: t.TempDir(), Max: 3}
	res := run(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"otra/cosa"}`)
	if len(res) != 3 {
		t.Fatalf("las notificaciones no se responden: %v", res)
	}
	if v := res[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
		t.Errorf("versión: %v", v)
	}
	tools := res[1]["result"].(map[string]any)["tools"].([]any)
	if tools[0].(map[string]any)["name"] != ToolName {
		t.Errorf("herramienta: %v", tools)
	}
	if res[2]["error"] == nil {
		t.Error("un método desconocido debe dar error")
	}
}

func TestCallLimitsAndFiles(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "doc.md"), []byte("x"), 0o600)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secreto.txt"), []byte("x"), 0o600)
	os.Symlink(filepath.Join(outside, "secreto.txt"), filepath.Join(root, "enlace.txt"))

	var got []string
	s := &Server{Root: root, Max: 2, Ask: func(_ context.Context, q string, files []string) (string, error) {
		got = append(got, q+"|"+strings.Join(files, ","))
		return "respuesta de Gemini", nil
	}}
	res := run(t, s,
		call(1, `{"pregunta":"¿Qué dice?","archivos":["doc.md"]}`),
		call(2, `{"pregunta":"x","archivos":["../`+filepath.Base(outside)+`/secreto.txt"]}`),
		call(3, `{"pregunta":"x","archivos":["enlace.txt"]}`),
		call(4, `{"pregunta":"x","archivos":["/etc/passwd"]}`),
		call(5, `{"pregunta":""}`),
		call(6, `{"pregunta":"segunda"}`),
		call(7, `{"pregunta":"tercera"}`))
	if txt, isErr := text(res[0]); isErr || txt != "respuesta de Gemini" {
		t.Fatalf("primera consulta: %q %v", txt, isErr)
	}
	for i := 1; i <= 4; i++ { // fuera del proyecto, enlace hacia fuera, ruta absoluta fuera, sin pregunta
		if txt, isErr := text(res[i]); !isErr {
			t.Errorf("consulta %d debería rechazarse: %q", i+1, txt)
		}
	}
	if txt, isErr := text(res[5]); isErr {
		t.Errorf("la segunda consulta válida entra en el tope: %q", txt)
	}
	if txt, isErr := text(res[6]); !isErr || !strings.Contains(txt, "2 consultas") {
		t.Errorf("la tercera supera el tope de 2: %q", txt)
	}
	real, _ := filepath.EvalSymlinks(filepath.Join(root, "doc.md"))
	if len(got) != 2 || got[0] != "¿Qué dice?|"+real {
		t.Errorf("a Gemini solo le llegan las consultas válidas, con rutas absolutas: %v", got)
	}
}

func TestTruncateUTF8(t *testing.T) {
	s := truncate(strings.Repeat("á", 100), 51)
	if !strings.HasSuffix(s, "[respuesta recortada]") || strings.ContainsRune(s, '\uFFFD') {
		t.Fatalf("recorte: %q", s)
	}
}

func TestUnknownProtocolVersion(t *testing.T) {
	res := run(t, &Server{Root: t.TempDir(), Max: 1},
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	if v := res[0]["result"].(map[string]any)["protocolVersion"]; v != protocolVersions[0] {
		t.Fatalf("con una versión desconocida responde la suya: %v", v)
	}
}

func TestInputClosedCancelsCall(t *testing.T) {
	pr, pw := io.Pipe()
	started := make(chan struct{})
	cancelled := make(chan struct{})
	s := &Server{Root: t.TempDir(), Max: 1, Ask: func(ctx context.Context, _ string, _ []string) (string, error) {
		close(started)
		<-ctx.Done() // Gemini "tardando": debe cancelarse al cerrarse la entrada
		close(cancelled)
		return "", ctx.Err()
	}}
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.Background(), pr, io.Discard) }()
	io.WriteString(pw, call(1, `{"pregunta":"x"}`)+"\n")
	<-started
	pw.Close() // Claude terminó
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("la consulta en marcha debería cancelarse al cerrarse la entrada")
	}
	<-done
}
