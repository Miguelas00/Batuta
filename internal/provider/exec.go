package provider

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Miguelas00/Batuta/internal/safetext"
)

// maxOutput limita lo que leemos de una CLI para no agotar memoria
// si algo se descontrola (32 MiB es de sobra para respuestas JSON).
const maxOutput = 32 << 20

// Exec ejecuta un binario SIN shell (nada de "sh -c"): los argumentos
// se pasan tal cual, así un prompt nunca puede inyectar comandos.
func Exec(ctx context.Context, dir string, stdin string, name string, args ...string) (stdout []byte, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	KillGroupOnCancel(cmd)
	cmd.Dir = dir
	cmd.Env = SafeEnv() // REGLA Nº 1: nunca pasar claves de API de pago a las CLIs
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb limitedBuffer
	out.limit, errb.limit = maxOutput, 1<<20
	cmd.Stdout, cmd.Stderr = &out, &errb

	runErr := finished(cmd, cmd.Run())
	if err := runError(ctx, name, runErr, errb.String(), out.String()); err != nil {
		return out.Bytes(), err
	}
	if out.over { // una respuesta JSON recortada no se puede leer
		return nil, fmt.Errorf("%s: la salida pasa de %d MiB", name, maxOutput>>20)
	}
	return out.Bytes(), nil
}

// ExecLines es como Exec pero entrega la salida línea a línea mientras la
// CLI trabaja (para respuestas en vivo con --output-format stream-json).
func ExecLines(ctx context.Context, dir string, stdin string, onLine func([]byte), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	KillGroupOnCancel(cmd)
	cmd.Dir = dir
	cmd.Env = SafeEnv() // REGLA Nº 1: nunca pasar claves de API de pago a las CLIs
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var errb limitedBuffer
	errb.limit = 1 << 20
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return runError(ctx, name, err, "", "")
	}
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 64*1024), maxOutput)
	var last []byte // por si falla: la última línea suele explicar el motivo
	for sc.Scan() {
		line := sc.Bytes()
		last = append(last[:0], line...)
		onLine(line)
	}
	scanErr := sc.Err()
	if scanErr != nil {
		_ = KillGroup(cmd)
	}
	runErr := finished(cmd, cmd.Wait())
	if scanErr != nil && ctx.Err() == nil { // una línea de más de 32 MiB: este es el motivo, no el «killed»
		return fmt.Errorf("%s: no pude leer la respuesta entera: %w", name, scanErr)
	}
	return runError(ctx, name, runErr, errb.String(), string(last))
}

// finished: el proceso acabó bien pero dejó un hijo en segundo plano con la
// salida abierta (exec.ErrWaitDelay). No es un fallo: se mata al hijo y se sigue.
func finished(cmd *exec.Cmd, err error) error {
	if errors.Is(err, exec.ErrWaitDelay) {
		_ = KillGroup(cmd)
		return nil
	}
	return err
}

// RunTree ejecuta cmd y, si acaba bien dejando hijos en segundo plano, los mata.
// Hay que haber llamado antes a KillGroupOnCancel.
func RunTree(cmd *exec.Cmd) error { return finished(cmd, cmd.Run()) }

// runError traduce el resultado de un proceso a los errores de Batuta.
func runError(ctx context.Context, name string, runErr error, stderr, stdout string) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", name, ctx.Err())
	}
	if runErr == nil {
		return nil
	}
	var execErr *exec.Error
	if errors.As(runErr, &execErr) {
		return fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	msg := strings.TrimSpace(safetext.Clean(stderr))
	if msg == "" {
		msg = strings.TrimSpace(safetext.Clean(stdout))
	}
	if IsModelMessage(msg) {
		return fmt.Errorf("%s: %w: %s", name, ErrModel, truncate(firstLine(msg), 300))
	}
	if IsSessionMessage(msg) {
		return fmt.Errorf("%s: %w", name, ErrSession)
	}
	if IsAuthMessage(msg) {
		return fmt.Errorf("%s: %w (abre `%s` en una terminal e inicia sesión)", name, ErrAuth, name)
	}
	if IsQuotaMessage(msg) {
		return fmt.Errorf("%s: %w: %s", name, ErrQuota, truncate(firstLine(msg), 300))
	}
	return fmt.Errorf("%s falló: %v: %s", name, runErr, truncate(msg, 500))
}

// LookPath comprueba que un binario existe.
func LookPath(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	return nil
}

// limitedBuffer guarda como mucho limit bytes. Lo que sobra se descarta (sin
// hacer fallar al proceso: un stderr ruidoso no debe romper un comando bueno) y
// se apunta en over.
type limitedBuffer struct {
	bytes.Buffer
	limit int
	over  bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); len(p) > room {
		b.over = true
		if room > 0 {
			b.Buffer.Write(p[:room])
		}
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) { // sin partir un carácter
		n--
	}
	return s[:n] + "…"
}

// IsModelMessage detecta errores de "ese modelo no existe" de las CLIs
// (verificado con agy: "invalid model selection … is not recognized as a known model").
func IsModelMessage(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{"invalid model selection", "not recognized as a known model"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

var noSession = regexp.MustCompile(`No conversation found with session ID|conversation \\?"[^"]*" not found`)

// IsSessionMessage detecta que la sesión que se quería reanudar ya no existe
// (textos reales de claude y agy, 2026-12-22).
func IsSessionMessage(s string) bool { return noSession.MatchString(s) }

// IsQuotaMessage reconoce los mensajes de cuota agotada. Texto real de agy
// (2026-12-19, sale con código 3): "Individual quota reached. Please upgrade
// your subscription to increase your limits. Resets in 9h36m58s." y
// "RESOURCE_EXHAUSTED (code 429)".
func IsQuotaMessage(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{"quota reached", "quota exceeded", "resource_exhausted", "usage limit", "rate limit", "(code 429)"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

var resetsIn = regexp.MustCompile(`(?i)resets in ((?:\d+h)?(?:\d+m)?(?:\d+s)?)`)

// ResetAfter: cuánto falta para que vuelva la cuota, si el error lo dice
// ("Resets in 9h36m58s"). ok=false si no lo dice.
func ResetAfter(err error) (time.Duration, bool) {
	if err == nil {
		return 0, false
	}
	m := resetsIn.FindStringSubmatch(err.Error())
	if m == nil || m[1] == "" {
		return 0, false
	}
	d, perr := time.ParseDuration(m[1])
	return d, perr == nil && d > 0
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// IsAuthMessage detecta mensajes de "inicia sesión" de las CLIs.
func IsAuthMessage(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{"authentication required", "please log in", "please login", "not logged in", "run /login", "oauth2/auth"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}
