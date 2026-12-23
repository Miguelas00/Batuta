package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/Batuta/internal/safetext"
)

// job es una llamada a una IA dentro de la petición en curso.
type job struct {
	what   string
	target string
	tokens int
	dur    time.Duration
	cached bool
}

// addJob añade una llamada sin compartir el array subyacente entre copias de model.
func (m *model) addJob(j job) {
	next := make([]job, len(m.jobs)+1)
	copy(next, m.jobs)
	next[len(m.jobs)] = j
	m.jobs = next
}

// renameLastJob cambia la etiqueta de la última llamada si coincide con from.
func (m *model) renameLastJob(from, to string) {
	if len(m.jobs) == 0 || m.jobs[len(m.jobs)-1].what != from {
		return
	}
	next := make([]job, len(m.jobs))
	copy(next, m.jobs)
	next[len(next)-1].what = to
	m.jobs = next
}

// jobsSummary pinta la tabla «Quién hizo qué» ajustada a width columnas.
func jobsSummary(jobs []job, width int) string {
	avail := max(40, width-2) // 2 espacios de margen izquierdo

	const (
		gap    = 2
		tokW   = 9
		durW   = 7
		minCol = 10
	)
	fixed := gap*3 + tokW + durW
	flex := max(minCol*2, avail-fixed)
	whatW := min(32, flex/2)
	targetW := min(28, flex-whatW)
	// Aprovechar espacio sobrante en la etiqueta si el target no necesita tanto.
	if whatW+targetW < flex && whatW < 32 {
		whatW = min(32, flex-targetW)
	}

	var b strings.Builder
	b.WriteString("\n  " + stBold.Render("Quién hizo qué") + "\n")

	totalTok := 0
	for _, j := range jobs {
		what := safetext.Clean(j.what)
		target := safetext.Clean(j.target)
		tokStr := thousands(j.tokens)
		if j.cached {
			tokStr = "caché"
		} else {
			totalTok += j.tokens
		}

		whatCol := pad(truncate(what, whatW), whatW)
		targetRaw := pad(truncate(target, targetW), targetW)
		targetCol := providerStyle(target).Render(targetRaw)
		tokCol := stDim.Render(leftPad(tokStr, tokW))
		durCol := stDim.Render(leftPad(jobDur(j.dur), durW))

		fmt.Fprintf(&b, "  %s  %s  %s  %s\n", whatCol, targetCol, tokCol, durCol)
	}

	lineW := min(avail, whatW+targetW+fixed)
	b.WriteString("  " + stDim.Render(strings.Repeat("─", lineW)) + "\n")
	// Sin tiempo total: hay pasos que van en paralelo y la suma engañaría.
	fmt.Fprintf(&b, "  %s  %s  %s",
		stBold.Render(pad("Total", whatW)),
		strings.Repeat(" ", targetW),
		stBold.Render(leftPad(thousands(totalTok), tokW)),
	)
	return b.String()
}

func leftPad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return strings.Repeat(" ", n-w) + s
	}
	return s
}

func jobDur(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	if d < time.Minute {
		return d.Round(100 * time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}
