package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/runner"
	"github.com/Miguelas00/Batuta/internal/verify"
)

// stepTimeout: tiempo máximo por paso.
const stepTimeout = 20 * time.Minute

// maxInlineChars: hasta este tamaño, el resultado de un paso anterior va
// dentro del prompt; si es más largo se recorta y se indica el archivo.
const maxInlineChars = 24000

// Fix es un intento de autocorrección de un paso que edita.
type Fix struct {
	Target   string
	Tokens   int
	Duration time.Duration
}

// StepResult es lo que produjo un paso.
type StepResult struct {
	Step *Step
	Res  *runner.Result
	Err  error
	File string // dónde se guardó su salida
	// Verify: última verificación de un paso con Verify (nil = no se verificó).
	Verify *verify.Result
	Fixes  []Fix // intentos de autocorrección (sus tokens y tiempo se suman a Res)
}

// Run es una ejecución de un plan.
type Run struct {
	Dir     string // .batuta/runs/<fecha>-<título>
	Results []StepResult
}

// Hooks avisan del progreso (para la TUI o la CLI). Todos opcionales.
type Hooks struct {
	OnStepStart func(i int, s *Step)
	OnEvent     func(i int, t config.Target, e provider.Event)
	OnFallback  func(i int, from config.Target, err error)
	OnStepDone  func(i int, r StepResult)
	// Verify compila y pasa los tests de lo que ha cambiado (pasos con Verify).
	// nil = nada que verificar. Sin este hook los pasos no se verifican.
	Verify func(ctx context.Context) *verify.Result
	// OnFix avisa de que empieza un intento de autocorrección con t.
	OnFix func(i, attempt, tries int, t config.Target, escalated bool, failed verify.Result)
}

// MaxParallel: cuántos pasos independientes pueden ir a la vez.
const MaxParallel = 3

// Execute ejecuta el plan: los pasos cuyas dependencias ya terminaron se
// lanzan a la vez (hasta MaxParallel), y cada resultado se guarda en disco.
// Si un paso falla, se cancelan los demás y se devuelve lo hecho hasta ahí.
// Ojo: OnEvent y OnFallback pueden llegar desde varias goroutines a la vez.
func Execute(ctx context.Context, a *app.App, p *Plan, h Hooks) (*Run, error) {
	if _, err := p.order(); err != nil {
		return nil, err
	}
	dir, err := runDir(a.WorkDir, time.Now().Format("20060102-150405")+"-"+slug(p.Goal))
	if err != nil {
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(dir, "plan.md"), []byte(p.Markdown()), 0o600)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type done struct {
		i int
		r StepResult
	}
	results := make(chan done)
	run := &Run{Dir: dir}
	outputs := map[string]StepResult{} // solo se toca desde esta goroutine
	started := map[string]bool{}
	running := 0
	var firstErr error

	for len(outputs) < len(p.Steps) {
		if firstErr == nil {
			for i, s := range p.Steps {
				if running >= MaxParallel {
					break
				}
				if started[s.ID] || !ready(s, outputs) {
					continue
				}
				started[s.ID] = true
				running++
				if h.OnStepStart != nil {
					h.OnStepStart(i, s)
				}
				prompt := p.stepPrompt(i, s, outputs) // se arma aquí: los resultados previos ya están
				go func(i int, s *Step, prompt string) {
					results <- done{i, runStep(ctx, a, p, i, s, prompt, dir, h)}
				}(i, s, prompt)
			}
		}
		if running == 0 {
			break // hubo un error y no queda nada en marcha
		}
		d := <-results
		running--
		outputs[d.r.Step.ID] = d.r
		run.Results = append(run.Results, d.r)
		if h.OnStepDone != nil {
			h.OnStepDone(d.i, d.r)
		}
		if d.r.Err != nil && firstErr == nil {
			firstErr = fmt.Errorf("paso «%s»: %w", d.r.Step.Title, d.r.Err)
			cancel() // parar los que sigan en marcha
		}
	}
	sort.SliceStable(run.Results, func(x, y int) bool {
		return p.Index(run.Results[x].Step.ID) < p.Index(run.Results[y].Step.ID)
	})
	return run, firstErr
}

// ready: todas sus dependencias han terminado bien.
func ready(s *Step, outputs map[string]StepResult) bool {
	for _, n := range s.Needs {
		r, ok := outputs[n]
		if !ok || r.Err != nil {
			return false
		}
	}
	return true
}

// runStep lanza un paso y guarda su salida.
func runStep(ctx context.Context, a *app.App, p *Plan, i int, s *Step, prompt, dir string, h Hooks) StepResult {
	// Los pasos que no editan van en solo lectura (modo plan de cada CLI).
	task := app.Task{Prompt: s.Prompt, FullPrompt: prompt, AllowEdits: s.Edits, ReadOnly: !s.Edits, Light: s.Light(), Cacheable: !p.NoCache}
	if task.Light && a.Cfg.LightModeOn() {
		// Todo lo que necesita va en el prompt: carpeta vacía (sin CLAUDE.md ni
		// AGENTS.md del proyecto) y sin herramientas. Mucho más barato.
		if empty, err := os.MkdirTemp("", "batuta-paso-"); err == nil {
			defer os.RemoveAll(empty)
			task.WorkDir = empty
		}
	}
	if s.Files {
		task.Files = p.Files
		for _, f := range p.Files {
			if d := filepath.Dir(f); !contains(task.Dirs, d) {
				task.Dirs = append(task.Dirs, d)
			}
		}
	}
	res, err := a.Run(ctx, task, s.Decision, app.RunOptions{
		Timeout: stepTimeout,
		OnEvent: func(t config.Target, e provider.Event) {
			if h.OnEvent != nil {
				h.OnEvent(i, t, e)
			}
		},
		OnFallback: func(from config.Target, err error) {
			if h.OnFallback != nil {
				h.OnFallback(i, from, err)
			}
		},
	})
	r := StepResult{Step: s, Res: res, Err: err}
	if err == nil && s.Edits && s.Verify && h.Verify != nil {
		r.Verify, r.Fixes, r.Err = verifyAndFix(ctx, a, p, i, s, res, h)
	}
	if res != nil && (r.Err == nil || r.Verify != nil) {
		r.File = filepath.Join(dir, fmt.Sprintf("%02d-%s.md", i+1, slug(s.ID)))
		_ = os.WriteFile(r.File, []byte(res.Text), 0o600)
	}
	return r
}

// verifyAndFix verifica lo que editó el paso y, si falla, pide arreglarlo
// (como mucho AutoFixTries veces): la misma IA en su misma sesión y, en el
// último intento, Sonnet si la IA era Gemini. El texto y los tokens de los
// arreglos se suman a res. Error si sigue fallando: el plan se para y no se
// gasta cuota revisando algo que no funciona.
func verifyAndFix(ctx context.Context, a *app.App, p *Plan, i int, s *Step, res *runner.Result, h Hooks) (*verify.Result, []Fix, error) {
	tries := a.Cfg.AutoFixTries()
	target, session := res.Target, res.SessionID
	var fixes []Fix
	for attempt := 1; ; attempt++ {
		vr := h.Verify(ctx)
		if err := ctx.Err(); err != nil {
			return vr, fixes, err
		}
		if vr == nil || vr.OK || vr.Ran == 0 {
			return vr, fixes, nil
		}
		if attempt > tries {
			return vr, fixes, fmt.Errorf("la verificación sigue fallando (`%s`) tras %d intento(s) de arreglo", vr.Label, tries)
		}
		t, up := a.FixTarget(target, attempt, tries)
		if h.OnFix != nil {
			h.OnFix(i, attempt, tries, t, up, *vr)
		}
		prompt := verify.FixPrompt(*vr, attempt, tries)
		sess := ""
		if t == target {
			sess = session
		}
		if sess == "" { // IA nueva (Sonnet) o sin sesión: necesita saber de qué va
			prompt = fmt.Sprintf("Estás arreglando el paso «%s» de un trabajo coordinado por Batuta.\n"+
				"Petición original del usuario: «%s»\nOtra IA ya hizo los cambios en el proyecto de la carpeta actual; "+
				"mira los archivos afectados y arréglalos.\n\n%s", s.Title, p.Goal, prompt)
		}
		task := app.Task{Prompt: prompt, FullPrompt: prompt, Forced: &t, AllowEdits: true}
		d, err := a.Decide(task)
		if err != nil {
			return vr, fixes, err
		}
		fr, err := a.Run(ctx, task, d, app.RunOptions{
			Timeout: stepTimeout,
			Before: func(bt config.Target, req *provider.Request) {
				if bt == t && sess != "" {
					req.SessionID = sess
				}
			},
			OnEvent: func(et config.Target, e provider.Event) {
				if h.OnEvent != nil {
					h.OnEvent(i, et, e)
				}
			},
		})
		if err != nil {
			return vr, fixes, fmt.Errorf("autocorrección %d con %s: %w", attempt, t, err)
		}
		fixes = append(fixes, Fix{
			Target:   fr.Target.String(),
			Tokens:   fr.Usage.Total(),
			Duration: fr.Duration,
		})
		res.Text += fmt.Sprintf("\n\n---\n**Autocorrección %d (%s)** tras fallar `%s`:\n\n%s", attempt, fr.Target, vr.Label, fr.Text)
		u := &res.Usage
		u.InputTokens += fr.Usage.InputTokens
		u.OutputTokens += fr.Usage.OutputTokens
		u.CacheReadTokens += fr.Usage.CacheReadTokens
		u.CacheWriteTokens += fr.Usage.CacheWriteTokens
		u.ThinkingTokens += fr.Usage.ThinkingTokens
		res.Duration += fr.Duration
		if fr.Limits != nil {
			res.Limits = fr.Limits
		}
		target, session = fr.Target, fr.SessionID
	}
}

// stepPrompt arma el prompt de un paso: su tarea + resultados que necesita.
func (p *Plan) stepPrompt(n int, s *Step, outputs map[string]StepResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Estás haciendo el paso %d de %d («%s») de un trabajo más grande coordinado por Batuta.\n", n+1, len(p.Steps), s.Title)
	fmt.Fprintf(&b, "Petición original del usuario: «%s»\n\n", p.Goal)
	b.WriteString("Tu tarea:\n")
	b.WriteString(strings.TrimSpace(strings.ReplaceAll(s.Prompt, "{{peticion}}", p.Goal)))
	b.WriteString("\n")
	for _, id := range s.Needs {
		r, ok := outputs[id]
		if !ok || r.Res == nil {
			continue
		}
		text := r.Res.Text
		if len(text) > maxInlineChars {
			n := maxInlineChars
			for n > 0 && !utf8.RuneStart(text[n]) { // sin partir un carácter
				n--
			}
			text = text[:n] + fmt.Sprintf("\n…(recortado; el resultado completo está en %s)", r.File)
		}
		fmt.Fprintf(&b, "\n=== Resultado del paso «%s» ===\n%s\n=== Fin del paso «%s» ===\n", r.Step.Title, text, r.Step.Title)
	}
	if s.Files && len(p.Files) > 0 {
		b.WriteString("\nArchivos adjuntos (léelos tú directamente desde el disco; céntrate en ellos):\n- ")
		b.WriteString(strings.Join(p.Files, "\n- "))
		b.WriteString("\n")
	}
	return b.String()
}

// Markdown describe el plan (se guarda como plan.md en la carpeta del run).
func (p *Plan) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Plan: %s\n\n", p.Goal)
	fmt.Fprintf(&b, "- Origen: %s\n- %s\n", p.Source, p.CostSummary())
	if len(p.Files) > 0 {
		fmt.Fprintf(&b, "- Adjuntos: %s\n", strings.Join(p.Files, ", "))
	}
	b.WriteString("\n")
	for i, s := range p.Steps {
		fmt.Fprintf(&b, "## %d. %s → %s\n\n", i+1, s.Title, s.Target())
		if len(s.Needs) > 0 {
			fmt.Fprintf(&b, "Usa: %s\n\n", strings.Join(s.Needs, ", "))
		}
		b.WriteString(strings.TrimSpace(s.Prompt) + "\n\n")
	}
	return b.String()
}

// slug: "Haz la memoria de Redes" → "haz-la-memoria-de-redes" (máx. 40).
func slug(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ñ", "n", "ü", "u").Replace(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if unicode.IsLetter(r) && r < 128 || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 40 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "tarea"
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// runDir crea .batuta/runs/<nombre> (0700) sin seguir enlaces simbólicos: un
// repo podría traer .batuta o .batuta/runs apuntando fuera del proyecto.
func runDir(workDir, name string) (string, error) {
	cur := workDir
	for _, part := range []string{".batuta", "runs"} {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		switch {
		case os.IsNotExist(err):
			if err := os.Mkdir(cur, 0o700); err != nil {
				return "", err
			}
		case err != nil:
			return "", err
		case st.Mode()&os.ModeSymlink != 0 || !st.IsDir():
			return "", fmt.Errorf("%s es un enlace simbólico o no es una carpeta: no escribo ahí", cur)
		}
	}
	// El nombre lleva la hora al segundo: relanzar el mismo plan en el mismo
	// segundo no debe fallar, se añade -2, -3…
	for i := 1; i <= 100; i++ {
		dir := filepath.Join(cur, name)
		if i > 1 {
			dir = fmt.Sprintf("%s-%d", dir, i)
		}
		err := os.Mkdir(dir, 0o700)
		if !os.IsExist(err) {
			return dir, err
		}
	}
	return "", fmt.Errorf("demasiadas ejecuciones con el nombre %s", name)
}
