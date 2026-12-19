package app

import (
	"context"
	"slices"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/modelwatch"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

// ModelNews es lo que hay que contar de los modelos de un proveedor.
type ModelNews struct {
	Provider string
	New      []string // modelos que aparecieron hace poco
	Missing  []string // destinos de tu config/flujos que ya no existen ("agy:x")
}

// WatchModels comprueba (como mucho una vez al día, o siempre con force) qué
// modelos ofrece cada CLI y devuelve las novedades. `used` son los destinos que
// usan la configuración y los flujos. Solo avisa: nunca cambia las reglas.
func (a *App) WatchModels(ctx context.Context, used []config.Target, force bool) []ModelNews {
	stateDir := usage.DefaultDir()
	now := time.Now()
	var out []ModelNews
	for _, name := range ProviderOrder {
		p, ok := a.Providers[name]
		if !ok {
			continue
		}
		st, _ := modelwatch.Load(stateDir, name)
		if force || st.Due(now) {
			models, err := p.Models(ctx)
			if err != nil || len(models) == 0 {
				continue // sin CLI o sin sesión: ya se avisa por otro lado
			}
			st = st.Update(now, ModelIDs(models))
			_ = modelwatch.Save(stateDir, name, st)
		}
		n := ModelNews{Provider: name, New: st.Fresh(now), Missing: config.MissingModels(name, st.Models, used)}
		if len(n.New) > 0 || len(n.Missing) > 0 {
			out = append(out, n)
		}
	}
	return out
}

// ModelIDs: los identificadores de una lista de modelos.
func ModelIDs(ms []provider.Model) []string {
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	return ids
}

// UsedTargets: destinos de la config y de los flujos, sin repetir ni desactivados.
func (a *App) UsedTargets(flowTargets []config.Target) []config.Target {
	ts := a.Cfg.Targets()
	for _, t := range flowTargets {
		if !slices.Contains(ts, t) {
			ts = append(ts, t)
		}
	}
	return slices.DeleteFunc(ts, a.Cfg.IsDisabled)
}

// FirstTargets: la IA que va primero en cada regla (sin contar las
// desactivadas). Es con la que el ranking compara a las demás.
func (a *App) FirstTargets() map[string]string {
	out := map[string]string{}
	first := func(ts []config.Target) string {
		for _, t := range ts {
			if !a.Cfg.IsDisabled(t) {
				return t.String()
			}
		}
		return ""
	}
	if t := first(a.Cfg.Default); t != "" {
		out["por defecto"] = t
	}
	for _, r := range a.Cfg.Rules {
		if t := first(r.Use); t != "" {
			out[r.Name] = t
		}
	}
	return out
}
