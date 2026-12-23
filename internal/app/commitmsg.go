package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/router"
	"github.com/Miguelas00/Batuta/internal/runner"
)

// CommitRule: «regla» con la que se apuntan los mensajes de commit automático.
const CommitRule = "autocommit"

// commitDiffMax: caracteres del diff que ve la IA para escribir el mensaje.
const commitDiffMax = 8000

// CommitMessage pide a una IA barata (Gemini Helium Low por defecto) una línea
// de mensaje de commit para el diff. Si falla, usa fallback y devuelve nil.
func (a *App) CommitMessage(ctx context.Context, request, diff, fallback string) (string, *runner.Result) {
	targets := a.Cfg.AutoCommitUse
	if len(targets) == 0 {
		targets = []config.Target{{Provider: "agy", Model: "gemini-helium-low"}}
	}
	if len(diff) > commitDiffMax {
		diff = cutUTF8(diff, commitDiffMax) + "\n…(recortado)"
	}
	prompt := "Escribe el mensaje de commit para este cambio: UNA sola línea, como mucho 72 caracteres, en español, " +
		"en imperativo (p.ej. «Corrige el redondeo de Suma»), sin comillas ni prefijos. Responde solo con esa línea. " +
		"No uses herramientas.\n\nPetición original: " + request + "\n\nDiff:\n" + diff
	d, err := a.Router.ForTargets(router.KindRead, CommitRule, targets)
	if err != nil {
		return fallback, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	res, err := a.Run(ctx, Task{Prompt: request, FullPrompt: prompt, ReadOnly: true, Fresh: true, Light: true}, d, RunOptions{Timeout: 2 * time.Minute})
	if err != nil {
		return fallback, nil
	}
	return CleanCommitLine(res.Text, fallback), res
}

// CleanCommitLine se queda con la primera línea útil, sin comillas ni markdown, máx. 72 caracteres.
func CleanCommitLine(s, fallback string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.Trim(strings.TrimSpace(l), "`\"'«»*# ")
		if l == "" || strings.HasPrefix(l, "```") {
			continue
		}
		if r := []rune(l); len(r) > 72 {
			l = strings.TrimSpace(string(r[:71])) + "…"
		}
		return l
	}
	return fallback
}

// cutUTF8 recorta s a como mucho n bytes sin partir un carácter.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
