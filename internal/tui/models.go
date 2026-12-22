package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/Batuta/internal/aadata"
	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
)

// modelNewsMsg: novedades de modelos (comprobación en segundo plano al abrir).
type modelNewsMsg struct{ news []app.ModelNews }

// watchModelsCmd pregunta a las CLIs por sus modelos (como mucho una vez al día).
func (m model) watchModelsCmd() tea.Cmd {
	a := m.app
	if a == nil || a.Providers == nil {
		return nil
	}
	var flowTargets []config.Target
	for _, f := range m.flows {
		for _, s := range f.Steps {
			flowTargets = append(flowTargets, s.Use...)
		}
	}
	used := a.UsedTargets(flowTargets)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return modelNewsMsg{news: a.WatchModels(ctx, used, false)}
	}
}

func (m model) handleModelNews(msg modelNewsMsg) (tea.Model, tea.Cmd) {
	if text := modelNewsText(msg.news); text != "" {
		return m, tea.Println(m.wrap(text))
	}
	return m, nil
}

// modelNewsText: el aviso para el usuario ("" si no hay nada que contar).
func modelNewsText(news []app.ModelNews) string {
	var b strings.Builder
	for _, n := range news {
		if len(n.New) > 0 {
			fmt.Fprintf(&b, "  %s %s\n", stOK.Render("🆕 "+n.Provider+" tiene modelos nuevos:"), strings.Join(n.New, ", "))
			b.WriteString("    " + stDim.Render(fmt.Sprintf("Pruébalos con @%s:%s … (no se usan solos hasta que cambies tus reglas)", n.Provider, n.New[0])) + "\n")
		}
		if len(n.Missing) > 0 {
			fmt.Fprintf(&b, "  %s %s\n", stWarn.Render("⚠ Tu configuración usa modelos que "+n.Provider+" ya no ofrece (se saltan):"), strings.Join(n.Missing, ", "))
			b.WriteString("    " + stDim.Render("Cámbialos en tus reglas (batuta config) — lista completa: batuta providers") + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// modelDataMsg: resultado de la descarga semanal de puntuaciones.
type modelDataMsg struct {
	updated bool
	err     error
}

// refreshModelDataCmd actualiza las puntuaciones en segundo plano (una vez por
// semana y solo si hay clave).
func refreshModelDataCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		updated, err := app.RefreshModelData(ctx, false)
		return modelDataMsg{updated: updated, err: err}
	}
}

func (m model) handleModelData(msg modelDataMsg) (tea.Model, tea.Cmd) {
	switch {
	case errors.Is(msg.err, aadata.ErrKey):
		return m, tea.Println(m.wrap(stWarn.Render("  ⚠ " + errText(msg.err))))
	case msg.updated:
		return m, tea.Println(stDim.Render("  Puntuaciones de los modelos al día (Artificial Analysis)."))
	}
	return m, nil // sin internet o sin clave: se siguen usando los datos de antes
}
