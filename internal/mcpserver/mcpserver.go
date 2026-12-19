// Package mcpserver es el servidor MCP de Batuta (`batuta mcp`): le da a Claude
// Code la herramienta «preguntar_a_gemini» para que, a mitad de su tarea, le
// pida a Gemini que lea archivos o carpetas grandes y le resuma lo importante.
//
// Habla JSON-RPC 2.0 por stdin/stdout, un mensaje por línea (transporte stdio
// de MCP). Claude Code lo arranca con cada tarea (`--mcp-config`), así que el
// tope de consultas es por tarea.
package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ToolName: nombre de la herramienta. Claude Code la ve como
// mcp__batuta__preguntar_a_gemini (ServerName + ToolName).
const (
	ServerName = "batuta"
	ToolName   = "preguntar_a_gemini"
	// AllowedTool: lo que hay que pasar a `claude --allowedTools`.
	AllowedTool = "mcp__" + ServerName + "__" + ToolName
	maxFiles    = 20
	maxAnswer   = 20000 // caracteres que se devuelven a Claude como mucho
	maxQuestion = 8000
)

// Asker hace la consulta de verdad (Gemini en solo lectura). files son rutas
// absolutas ya comprobadas, dentro del proyecto.
type Asker func(ctx context.Context, question string, files []string) (string, error)

// Server atiende las peticiones de un cliente MCP.
type Server struct {
	Root  string // carpeta del proyecto: los archivos tienen que estar dentro
	Max   int    // consultas permitidas (por proceso = por tarea de Claude)
	Ask   Asker
	calls int
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Serve lee peticiones de r y escribe respuestas en w hasta que r se cierra.
// Las peticiones se atienden de una en una (no hay concurrencia). Si r se cierra
// (Claude terminó o se canceló) mientras se atiende una, se cancela su contexto:
// así no se queda agy trabajando para nadie.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	lines := make(chan string, 16)
	var readErr error
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 4<<20)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
		readErr = sc.Err()
		cancel() // entrada cerrada: cancelar lo que esté en marcha
	}()
	enc := json.NewEncoder(w)
	for line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var req request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "JSON no válido"}})
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notificación (p.ej. notifications/initialized): no se responde
		}
		res, rerr := s.handle(ctx, req)
		if err := enc.Encode(response{JSONRPC: "2.0", ID: req.ID, Result: res, Error: rerr}); err != nil {
			return err
		}
	}
	return readErr
}

// protocolVersions: versiones de MCP que entiende (de la más nueva a la más
// antigua). Solo usamos herramientas, que no cambian entre ellas.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

func (s *Server) handle(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if !slices.Contains(protocolVersions, p.ProtocolVersion) {
			p.ProtocolVersion = protocolVersions[0] // la nuestra; el cliente decide si le vale
		}
		return map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": ServerName, "version": "1"},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": []any{toolSpec(s.Max)}}, nil
	case "tools/call":
		var p struct {
			Name      string `json:"name"`
			Arguments struct {
				Pregunta string   `json:"pregunta"`
				Archivos []string `json:"archivos"`
			} `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "parámetros no válidos"}
		}
		if p.Name != ToolName {
			return nil, &rpcError{-32602, "herramienta desconocida: " + p.Name}
		}
		text, err := s.call(ctx, p.Arguments.Pregunta, p.Arguments.Archivos)
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(text, false), nil
	}
	return nil, &rpcError{-32601, "método no soportado: " + req.Method}
}

func toolSpec(max int) map[string]any {
	return map[string]any{
		"name": ToolName,
		"description": fmt.Sprintf("Pregunta a Gemini (otra IA, con contexto enorme y cuota aparte) para que lea archivos "+
			"o carpetas GRANDES del proyecto (documentación, logs, muchos archivos) y te responda solo lo que necesitas. "+
			"Úsala cuando leerlo tú gastaría mucho; no para archivos pequeños. Gemini no edita nada. "+
			"Como mucho %d consultas en esta tarea: pide en una sola pregunta todo lo que necesites.", max),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pregunta": map[string]any{"type": "string", "description": "Qué quieres saber, concreto (p.ej. «¿qué funciones de la API cambian entre v2 y v3?»)."},
				"archivos": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
					"description": fmt.Sprintf("Archivos o carpetas del proyecto que tiene que leer (rutas relativas al proyecto; máx. %d).", maxFiles)},
			},
			"required": []string{"pregunta"},
		},
	}
}

func toolResult(text string, isErr bool) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isErr}
}

func (s *Server) call(ctx context.Context, question string, files []string) (string, error) {
	question = strings.TrimSpace(question)
	switch {
	case question == "":
		return "", errors.New("falta la pregunta")
	case len(question) > maxQuestion:
		return "", fmt.Errorf("pregunta demasiado larga (máx. %d caracteres): pásale los archivos en vez de copiarlos", maxQuestion)
	case len(files) > maxFiles:
		return "", fmt.Errorf("demasiados archivos (máx. %d): pásale la carpeta", maxFiles)
	}
	if s.calls >= s.Max {
		return "", fmt.Errorf("ya has hecho las %d consultas a Gemini permitidas en esta tarea: sigue con lo que tienes", s.Max)
	}
	abs, err := s.checkFiles(files)
	if err != nil {
		return "", err
	}
	s.calls++
	answer, err := s.Ask(ctx, question, abs)
	if err != nil {
		return "", fmt.Errorf("Gemini no pudo responder: %v", err)
	}
	return truncate(answer, maxAnswer), nil
}

// checkFiles: rutas absolutas, que existen y están dentro del proyecto (también
// tras resolver enlaces simbólicos).
func (s *Server) checkFiles(files []string) ([]string, error) {
	root, err := filepath.EvalSymlinks(s.Root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		p := f
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return nil, fmt.Errorf("no existe: %s", f)
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return nil, fmt.Errorf("fuera del proyecto: %s", f)
		}
		out = append(out, real)
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n\n[respuesta recortada]"
}
