// Package app junta todas las piezas de Batuta (proveedores, config, router,
// cuotas y ejecutor) para que la CLI y la TUI usen exactamente lo mismo.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/cache"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/mcpserver"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/provider/agy"
	"github.com/Miguelas00/FusionIA/internal/provider/claude"
	"github.com/Miguelas00/FusionIA/internal/repomap"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/runner"
	"github.com/Miguelas00/FusionIA/internal/trust"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

// Version de Batuta.
// Se sobrescribe al compilar una release (-ldflags "-X .../internal/app.Version=...").
var Version = "0.2.0-dev"

// ProviderOrder: orden estable para listar proveedores.
var ProviderOrder = []string{"claude", "agy"}

// App es Batuta listo para usar.
type App struct {
	Providers      map[string]provider.Provider
	Cfg            *config.Config
	Store          *usage.Store
	Router         *router.Router
	WorkDir        string
	Cache          *cache.Cache // nil = sin caché
	ProjectTrusted bool         // true si el usuario aprobó .batuta/ de este proyecto
	UntrustedFiles []string     // archivos de .batuta/ ignorados por no ser de confianza
}

// Registry crea los adaptadores. Con BATUTA_SIMULATE_QUOTA="claude,agy:x"
// esos destinos responden "sin cuota" sin llamar a la IA (demos y pruebas).
func Registry() map[string]provider.Provider {
	m := map[string]provider.Provider{"claude": claude.New(), "agy": agy.New()}
	if sim := os.Getenv("BATUTA_SIMULATE_QUOTA"); sim != "" {
		keys := strings.Split(sim, ",")
		for name, p := range m {
			m[name] = &simulatedQuota{Provider: p, keys: keys}
		}
	}
	return m
}

// New carga config y estado y comprueba qué CLIs están disponibles.
func New(ctx context.Context) (*App, error) {
	wd, _ := os.Getwd()
	stateDir := usage.DefaultDir()
	untrusted, inspectErr := trust.Inspect(wd)
	trusted := false
	if inspectErr != nil {
		untrusted = []string{inspectErr.Error()}
	} else {
		// También sin .batuta/: aprobar el proyecto deja usar su .venv / uv al verificar.
		trusted = trust.IsTrusted(stateDir, wd)
		if trusted {
			untrusted = nil
		}
	}
	cfg, err := config.LoadTrusted(wd, trusted)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(ProviderOrder); err != nil {
		return nil, err
	}
	store, err := usage.Open(stateDir)
	if err != nil {
		return nil, err
	}
	if cfg.StopAt > 0 {
		store.StopAt = cfg.StopAt / 100
	}
	cc, err := cache.Open(stateDir, cfg.CacheTTL())
	if err != nil {
		return nil, err
	}
	ps := Registry()
	installed := map[string]bool{}
	for name, p := range ps {
		installed[name] = p.Available(ctx) == nil // incluye el bloqueo de APIs de pago
	}
	return &App{
		Providers: ps, Cfg: cfg, Store: store, WorkDir: wd, Cache: cc,
		ProjectTrusted: trusted, UntrustedFiles: untrusted,
		Router: &router.Router{Cfg: cfg, Quota: store, Installed: installed},
	}, nil
}

// Task es una petición del usuario ya preparada.
type Task struct {
	Prompt     string         // sin el @destino
	FullPrompt string         // con la lista de adjuntos
	Forced     *config.Target // destino forzado (nil = automático)
	FileBytes  int64
	Files      []string // rutas absolutas de los adjuntos
	Dirs       []string // carpetas de los adjuntos
	ReadOnly   bool
	Prefer     *config.Target // IA de la conversación en curso (para seguimientos)
	AllowEdits bool           // la IA puede editar archivos sin preguntar (pasos aprobados)
	JSONSchema string         // la respuesta debe cumplir este esquema
	WorkDir    string         // carpeta de trabajo (vacío = la del proyecto)
	Light      bool           // modo ligero: solo texto, sin herramientas (ver provider.Request.Light)
	Cacheable  bool           // se puede reutilizar una respuesta idéntica (pasos de planes)
	// Fresh: sesión limpia, sin reanudar la de la conversación ni pasarle contexto
	// (p.ej. /revisar: si no, cada revisión arrastraría los diffs anteriores).
	Fresh bool
}

// Prepare interpreta @destino y adjuntos. `forced` (de flags o de la TUI)
// tiene prioridad sobre el @destino escrito en el prompt.
func Prepare(prompt string, files []string, forced *config.Target) (Task, error) {
	inline, rest := router.ParseOverride(prompt)
	if forced == nil {
		forced = inline
	}
	t := Task{Prompt: strings.TrimSpace(rest), Forced: forced}
	if t.Prompt == "" {
		return t, fmt.Errorf("el prompt está vacío")
	}
	var abs []string
	for _, f := range files {
		p, err := filepath.Abs(f)
		if err != nil {
			return t, err
		}
		st, err := os.Stat(p)
		if err != nil {
			return t, fmt.Errorf("no se puede leer el adjunto: %w", err)
		}
		if st.IsDir() {
			return t, fmt.Errorf("%s es una carpeta: adjunta archivos", f)
		}
		t.FileBytes += st.Size()
		abs = append(abs, p)
		if d := filepath.Dir(p); !slices.Contains(t.Dirs, d) {
			t.Dirs = append(t.Dirs, d)
		}
	}
	t.Files = abs
	t.FullPrompt = t.Prompt
	if len(abs) > 0 {
		t.FullPrompt += "\n\nArchivos adjuntos (léelos tú directamente desde el disco):\n- " + strings.Join(abs, "\n- ")
	}
	return t, nil
}

// Decide pregunta al router (no gasta cuota).
func (a *App) Decide(t Task) (router.Decision, error) {
	return a.Router.Route(router.Input{Prompt: t.Prompt, FileBytes: t.FileBytes, Forced: t.Forced, Prefer: t.Prefer})
}

// Run ejecuta la tarea con fallback.
func (a *App) Run(ctx context.Context, t Task, d router.Decision, opts RunOptions) (*runner.Result, error) {
	r := &runner.Runner{Providers: a.Providers, Store: a.Store, Cooldown: a.Cfg.QuotaCooldown,
		OnFallback: opts.OnFallback, Before: opts.Before, OnEvent: opts.OnEvent, Cache: a.Cache}
	wd := a.WorkDir
	if t.WorkDir != "" {
		wd = t.WorkDir
	}
	req := provider.Request{
		Prompt: t.FullPrompt, WorkDir: wd, AddDirs: t.Dirs, ReadOnly: t.ReadOnly,
		AllowEdits: t.AllowEdits, JSONSchema: t.JSONSchema, Timeout: opts.Timeout,
		Light:     t.Light && a.Cfg.LightModeOn(),
		Cacheable: t.Cacheable, Files: t.Files,
		Minimal: a.Cfg.ClaudeMinimal(),
	}
	// Mapa del proyecto para agy al editar (solo si agy está en la cadena).
	if a.Cfg.RepoMapOn() && t.AllowEdits && !t.ReadOnly && slices.ContainsFunc(d.Chain, func(c config.Target) bool { return c.Provider == "agy" }) {
		req.RepoMap = repomap.Build(wd)
	}
	// «Pregúntale a Gemini»: Claude recibe la herramienta (las demás IAs lo ignoran).
	// No en modo ligero (sin herramientas) ni con salida JSON estricta.
	if a.Cfg.GeminiForClaudeOn() && !req.Light && t.JSONSchema == "" && slices.ContainsFunc(d.Chain, func(c config.Target) bool { return c.Provider == "claude" }) {
		if path, cleanup, err := geminiMCPConfig(wd, a.Cfg.GeminiForClaudeLimit()); err == nil {
			defer cleanup()
			req.MCPConfig, req.MCPTools = path, []string{mcpserver.AllowedTool}
		}
	}
	return r.Run(ctx, d, req)
}

// RunOptions son ajustes de una ejecución.
type RunOptions struct {
	Timeout    time.Duration // por intento; 0 = sin límite propio
	OnFallback func(from config.Target, err error)
	Before     func(t config.Target, req *provider.Request) // ajustes por destino (sesión, contexto)
	OnEvent    func(t config.Target, e provider.Event)      // respuesta en vivo
}

// FallbackReason explica en español por qué se descartó un destino.
func FallbackReason(from config.Target, err error) string {
	switch {
	case errors.Is(err, provider.ErrAuth):
		return "sin sesión iniciada (abre `" + from.Provider + "` e inicia sesión)"
	case errors.Is(err, provider.ErrNotInstalled):
		return "no instalado"
	case errors.Is(err, provider.ErrModel):
		return "modelo que ya no existe (revisa `batuta providers`)"
	case errors.Is(err, provider.ErrPaidAPI):
		return "BLOQUEADO: no está usando tu suscripción (nunca se usan APIs de pago)"
	default:
		return "sin cuota"
	}
}

// simulatedQuota devuelve ErrQuota para los destinos de BATUTA_SIMULATE_QUOTA.
type simulatedQuota struct {
	provider.Provider
	keys []string
}

func (s *simulatedQuota) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	t := config.Target{Provider: s.Name(), Model: req.Model}
	key := usage.QuotaKey(t)
	for _, k := range s.keys {
		if k = strings.TrimSpace(k); k == key || k == t.String() {
			return nil, fmt.Errorf("%s: %w (simulado)", key, provider.ErrQuota)
		}
	}
	return s.Provider.Run(ctx, req)
}

func (s *simulatedQuota) RunStream(ctx context.Context, req provider.Request, onEvent func(provider.Event)) (*provider.Response, error) {
	t := config.Target{Provider: s.Name(), Model: req.Model}
	key := usage.QuotaKey(t)
	for _, k := range s.keys {
		if k = strings.TrimSpace(k); k == key || k == t.String() {
			return nil, fmt.Errorf("%s: %w (simulado)", key, provider.ErrQuota)
		}
	}
	if sp, ok := s.Provider.(provider.Streamer); ok {
		return sp.RunStream(ctx, req, onEvent)
	}
	return s.Provider.Run(ctx, req)
}

// Targets devuelve los destinos que se pueden usar (instalados y no
// desactivados), en el orden en que aparecen en la config.
func (a *App) Targets() []config.Target {
	var out []config.Target
	seen := map[string]bool{}
	add := func(t config.Target) {
		if seen[t.String()] || !a.Router.Installed[t.Provider] ||
			slices.Contains(a.Cfg.Disabled, t.String()) || slices.Contains(a.Cfg.Disabled, t.Provider) {
			return
		}
		seen[t.String()] = true
		out = append(out, t)
	}
	for _, r := range a.Cfg.Rules {
		for _, t := range r.Use {
			add(t)
		}
	}
	for _, t := range a.Cfg.Default {
		add(t)
	}
	// Por proveedor y, dentro de cada uno, de más a menos inteligente
	// (Intelligence Index de Artificial Analysis; ver docs/modelos.md).
	slices.SortStableFunc(out, func(x, y config.Target) int {
		if c := slices.Index(ProviderOrder, x.Provider) - slices.Index(ProviderOrder, y.Provider); c != 0 {
			return c
		}
		if c := config.ModelRank(x.Model) - config.ModelRank(y.Model); c != 0 {
			return c
		}
		return strings.Compare(x.String(), y.String())
	})
	return out
}

// LightForChat: un mensaje del chat va en modo ligero si es claramente solo
// texto (traducir, formatear, redactar un email…) y no lleva adjuntos.
// Si hay dudas, NO: mejor gastar un poco más que responder sin poder mirar
// los archivos del proyecto.
func LightForChat(d router.Decision, t Task) bool {
	if len(t.Files) > 0 || t.AllowEdits || len(d.Keywords) == 0 {
		return false
	}
	return d.Kind == router.KindSimple || d.Kind == router.KindWrite
}
