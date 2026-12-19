package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/mcpserver"
	"github.com/Miguelas00/FusionIA/internal/router"
)

// GeminiRule: nombre de la "regla" con la que se apuntan las consultas de
// Claude a Gemini (en /uso y batuta ranking).
const GeminiRule = "gemini-para-claude"

// geminiTimeout: lo que puede tardar una consulta de Claude a Gemini.
const geminiTimeout = 5 * time.Minute

// AskGemini responde a una consulta de Claude (herramienta preguntar_a_gemini):
// Gemini en solo lectura, sesión limpia, desde la carpeta del proyecto.
// files ya vienen comprobados (absolutos y dentro del proyecto).
func (a *App) AskGemini(ctx context.Context, question string, files []string) (string, error) {
	targets := a.Cfg.GeminiForClaudeUse
	if len(targets) == 0 {
		targets = []config.Target{{Provider: "agy", Model: "gemini-helium-high"}}
	}
	var b strings.Builder
	b.WriteString("Claude (otra IA que está trabajando en este proyecto) te hace una consulta. Responde SOLO lo que pide, ")
	b.WriteString("concreto y sin rodeos (como mucho unas 800 palabras), citando archivo y sección cuando ayude. ")
	b.WriteString("No edites nada ni ejecutes comandos: solo lee.\n\n")
	if len(files) > 0 {
		b.WriteString("Lee estos archivos o carpetas:\n")
		for _, f := range files {
			b.WriteString("- " + f + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("Consulta: " + question)

	var size int64
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			size += st.Size()
		}
	}
	d, err := a.Router.ForTargets(router.KindRead, GeminiRule, targets)
	if err != nil {
		return "", err
	}
	task := Task{Prompt: question, FullPrompt: b.String(), FileBytes: size, ReadOnly: true, Fresh: true}
	res, err := a.Run(ctx, task, d, RunOptions{Timeout: geminiTimeout})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(res.Text) == "" {
		return "", errors.New("respuesta vacía")
	}
	return res.Text, nil
}

// geminiMCPConfig escribe el archivo de configuración MCP que hace que Claude
// arranque `batuta mcp` en la carpeta del proyecto. Devuelve la ruta y una
// función para borrarlo al acabar.
func geminiMCPConfig(workDir string, max int) (string, func(), error) {
	exe, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	cfg := map[string]any{"mcpServers": map[string]any{
		mcpserver.ServerName: map[string]any{
			"command": exe,
			"args":    []string{"mcp", "-dir", workDir, "-max", itoa(max)},
		},
	}}
	data, err := json.Marshal(cfg)
	if err != nil {
		return "", nil, err
	}
	f, err := os.CreateTemp("", "batuta-mcp-*.json") // 0600
	if err != nil {
		return "", nil, err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", nil, err
	}
	f.Close()
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
