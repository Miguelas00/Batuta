package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/safetext"
)

// repartoState guarda el estado editable de la pantalla /reparto.
type repartoState struct {
	draft map[string]config.Target // copia editable del reparto
	idx   int                      // fila seleccionada
	err   string                   // error al guardar (si lo hubo)
}

func (m model) openReparto() (tea.Model, tea.Cmd) {
	draft := make(map[string]config.Target, len(m.app.Cfg.Reparto))
	for k, v := range m.app.Cfg.Reparto {
		draft[k] = v
	}
	m.reparto = &repartoState{draft: draft}
	return m, nil
}

func (m model) repartoTarget(row config.RepartoRow) (config.Target, bool) {
	if t, ok := m.reparto.draft[row.Key]; ok {
		return t, true
	}
	return m.app.Cfg.DefaultRepartoTarget(row), false
}

func (m model) handleRepartoKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	r := m.reparto
	rows := config.RepartoRows
	switch k.String() {
	case "up", "k":
		r.idx = (r.idx - 1 + len(rows)) % len(rows)
	case "down", "j":
		r.idx = (r.idx + 1) % len(rows)
	case "left", "right", "h", "l":
		dir := 1
		if k.String() == "left" || k.String() == "h" {
			dir = -1
		}
		row := rows[r.idx]
		opts := m.rankedTargets()
		if len(opts) == 0 {
			break
		}
		curTarget, _ := m.repartoTarget(row)
		cur := slices.Index(opts, curTarget)
		if cur < 0 {
			cur = 0
			dir = 0
		}
		next := opts[(cur+dir+len(opts))%len(opts)]
		if next == m.app.Cfg.DefaultRepartoTarget(row) {
			delete(r.draft, row.Key)
		} else {
			r.draft[row.Key] = next
		}
		r.err = ""
	case "d":
		delete(r.draft, rows[r.idx].Key)
		r.err = ""
	case "enter":
		path := config.RepartoPath()
		if err := config.SaveReparto(path, r.draft); err != nil {
			r.err = errText(err)
			return m, nil
		}
		m.app.Cfg.SetReparto(r.draft)
		m.reparto = nil
		when := ". Ya se usa en el próximo mensaje."
		if m.forced != nil {
			when = ". Ahora tienes fijada " + m.forced.String() + ": se usará cuando pongas /auto."
		}
		return m, tea.Println(m.wrap(stOK.Render("  Reparto guardado en " + safetext.Clean(path) + when)))
	case "esc", "ctrl+c", "q":
		m.reparto = nil
		return m, tea.Println(stDim.Render("  Reparto cerrado sin guardar cambios."))
	}
	return m, nil
}

func (m model) repartoView(w int) string {
	r := m.reparto
	innerW := max(20, w-6) // borde (2) + relleno horizontal (2) + margen (2)
	var lines []string
	lines = append(lines, stBold.Render("Reparto de IAs"), "")

	for i, row := range config.RepartoRows {
		target, custom := m.repartoTarget(row)
		label := pad(truncate(row.Label, 28), 28)
		targetStr := target.String()
		styledTarget := providerStyle(targetStr).Render(targetStr)

		var main string
		if i == r.idx {
			main = stSugSel.Render("▸ "+label) + " " + stDim.Render("◂ ") + styledTarget + stDim.Render(" ▸")
		} else {
			main = "  " + label + "   " + styledTarget
		}

		var extras []string
		if custom {
			extras = append(extras, stUser.Render("tuyo"))
		}
		if m.app.Cfg.ProjectOverridesRow(row) {
			extras = append(extras, stWarn.Render("manda el proyecto"))
		}
		if info := config.InfoLabel(target); info != "" {
			extras = append(extras, stDim.Render(info))
		}

		if len(extras) > 0 {
			joined := strings.Join(extras, stDim.Render(" · "))
			if lipgloss.Width(main)+2+lipgloss.Width(joined) <= innerW {
				main += "  " + joined
			} else {
				lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(main))
				lines = append(lines, lipgloss.NewStyle().Width(innerW).Render("    "+joined))
				continue
			}
		}
		lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(main))
	}

	if r.err != "" {
		lines = append(lines, "", lipgloss.NewStyle().Width(innerW).Render(stErr.Render("✗ No se pudo guardar: "+r.err)))
	}

	keys := stUser.Render("↑↓") + stDim.Render(" fila · ") +
		stUser.Render("←→") + stDim.Render(" cambiar IA · ") +
		stUser.Render("d") + stDim.Render(" de serie · ") +
		stUser.Render("Enter") + stDim.Render(" guardar · ") +
		stUser.Render("Esc") + stDim.Render(" cancelar")
	note := stDim.Render("Solo cambia la IA principal; los planes B siguen. Los documentos enormes y los pasos de flujos con IA fijada no cambian.")

	lines = append(lines, "",
		lipgloss.NewStyle().Width(innerW).Render(keys),
		lipgloss.NewStyle().Width(innerW).Render(note),
	)
	return stPlan.Width(w - 2).Render(strings.Join(lines, "\n"))
}
