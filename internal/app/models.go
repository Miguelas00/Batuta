package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Miguelas00/Batuta/internal/aadata"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/modelwatch"
	"github.com/Miguelas00/Batuta/internal/provider"
	"github.com/Miguelas00/Batuta/internal/usage"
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

// LoadModelData usa las puntuaciones descargadas, si hay.
func LoadModelData() {
	if d := aadata.Load(usage.DefaultDir()); d.Usable() {
		config.UseModelData(d.ForConfig())
	}
}

// RefreshModelData descarga las puntuaciones de Artificial Analysis si toca (una
// vez por semana, o siempre con force) y empieza a usarlas. Sin clave no hace
// nada, salvo con force, que da aadata.ErrNoKey.
func RefreshModelData(ctx context.Context, force bool) (updated bool, err error) {
	key, err := aadata.Key()
	if err != nil {
		if errors.Is(err, aadata.ErrNoKey) && !force {
			return false, nil
		}
		return false, err
	}
	updated, err = aadata.Refresh(ctx, usage.DefaultDir(), key, time.Now(), force)
	if updated {
		LoadModelData()
	}
	return updated, err
}
