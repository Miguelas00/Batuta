package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
	"github.com/Miguelas00/Batuta/internal/gitsafe"
	"github.com/Miguelas00/Batuta/internal/safetext"
	"github.com/Miguelas00/Batuta/internal/verify"
)

// ErrRestart: /recompilar terminó bien y Batuta debe relanzarse con la versión nueva.
var ErrRestart = errors.New("reiniciar batuta")

const (
	verifyTimeout = 10 * time.Minute
	diffMaxLines  = 400
)

// undoEntry: una petición que editó archivos y se puede deshacer.
type undoEntry struct {
	snap   gitsafe.Snapshot
	label  string
	files  int
	ref    string // nombre de su referencia en git (refs/batuta/deshacer/…); "" = solo esta sesión
	commit string // commit automático hecho tras la edición ("" si no hubo)
}

// fixState: autocorrección en curso (la IA arregla un fallo de verificación).
type fixState struct {
	attempt int
	snap    *gitsafe.Snapshot // foto de ANTES de la petición original: /deshacer lo deshace todo
	target  config.Target
}

// editReportMsg: lo que cambió una edición y si el proyecto sigue funcionando.
type editReportMsg struct {
	snap    gitsafe.Snapshot
	after   gitsafe.Snapshot // estado justo después de la edición (para el commit automático)
	changes []gitsafe.Change
	checked bool
	// outside: había comandos de verificación, pero ninguno afecta a lo cambiado
	// (monorepo: p.ej. solo se tocó docs/).
	outside bool
	vres    verify.Result
	err     error
}

// checksForChanges: de los comandos de verificación, los que afectan a lo que
// cambió. Las rutas de gitsafe son relativas a la raíz del repo y las de los
// comandos a la carpeta de trabajo.
func checksForChanges(checks []verify.Check, root, workDir string, cs []gitsafe.Change) []verify.Check {
	// git da la raíz con los enlaces simbólicos resueltos y os.Getwd puede no
	// hacerlo (p.ej. ~/proyectos → /mnt/datos/proyectos): resolver los dos.
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if w, err := filepath.EvalSymlinks(workDir); err == nil {
		workDir = w
	}
	var paths []string
	for _, c := range cs {
		if rel, err := filepath.Rel(workDir, filepath.Join(root, c.Path)); err == nil {
			paths = append(paths, rel)
		}
	}
	return verify.ForChanges(checks, paths)
}

// partialEditMsg: lo que dejó a medias una edición cancelada o fallida.
type partialEditMsg struct {
	snap    gitsafe.Snapshot
	changes []gitsafe.Change
	err     error
}

// checkPartialEdits mira si una edición que no terminó llegó a tocar archivos,
// para que /deshacer también la revierta.
func (m model) checkPartialEdits(snap gitsafe.Snapshot, printed tea.Cmd) (tea.Model, tea.Cmd) {
	m = m.startBusy("comprobando cambios")
	work := func() tea.Msg {
		cs, err := snap.Changes()
		return partialEditMsg{snap: snap, changes: cs, err: err}
	}
	return m, tea.Sequence(printed, tea.Batch(work, m.spin.Tick))
}

func (m model) handlePartialEdit(r partialEditMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.err != nil {
		return m, tea.Println(m.wrap(stWarn.Render("  ⚠ no pude comprobar los cambios: " + errText(r.err))))
	}
	if len(r.changes) == 0 {
		return m, nil
	}
	m = m.pushUndo(r.snap, len(r.changes), m.lastPrompt)
	var b strings.Builder
	b.WriteString("  " + stWarn.Render("⚠ La edición quedó a medias y sin verificar.") + "\n")
	formatChanges(&b, r.changes)
	b.WriteString("  " + stDim.Render("/diff para ver el detalle · /deshacer para volver atrás"))
	return m, tea.Println(m.wrap(b.String()))
}

type verifyOnlyMsg struct {
	res  verify.Result
	none bool
}
type undoDoneMsg struct {
	files      []string
	missing    []string // archivos pedidos que no habían cambiado
	label      string
	err        error
	saved      string // foto automática del estado de antes de deshacer
	commitNote string // qué pasó con el commit automático
	partial    bool   // solo algunos archivos: no se saca la foto de la pila ni se mueve HEAD
}
type diffMsg struct {
	text, tree string
	err        error
}
type rebuildMsg struct {
	res verify.Result
}

// editLabel es la insignia de la barra de estado.
func (m model) editBadge() string {
	switch {
	case m.edit && m.inRepo:
		return stBadgeEdit.Render("✏ EDITAR")
	case m.edit:
		return stBadgeEditRisk.Render("✏ EDITAR sin git")
	}
	return stDim.Render("solo lectura")
}

// checksFor: comandos de verificación (config o detectados).
func (m model) checksFor() []verify.Check {
	if len(m.app.Cfg.Verify) > 0 {
		return verify.Configured(m.app.Cfg.Verify, m.app.ProjectTrusted)
	}
	return verify.DetectTrusted(m.app.WorkDir, m.app.ProjectTrusted)
}

// checkEdits mira qué cambió la IA y verifica el proyecto (en segundo plano).
func (m model) checkEdits(snap *gitsafe.Snapshot, printed tea.Cmd) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.started = true, cancel, time.Now()
	m.busyTarget, m.live, m.activity = "verificación", "", "comprobando cambios"
	checks, dir := m.checksFor(), m.app.WorkDir
	s := *snap
	work := func() tea.Msg {
		cs, err := s.Changes()
		rep := editReportMsg{snap: s, changes: cs, err: err}
		if err == nil && len(cs) > 0 {
			rep.after, _ = gitsafe.Take(dir)
		}
		if err == nil && len(cs) > 0 && len(checks) > 0 {
			if own := checksForChanges(checks, s.Root, dir, cs); len(own) > 0 {
				rep.checked = true
				rep.vres = verify.Run(ctx, dir, own, verifyTimeout)
			} else {
				rep.outside = true
			}
		}
		return rep
	}
	return m, tea.Sequence(printed, tea.Batch(work, m.spin.Tick))
}

func (m model) handleEditReport(r editReportMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.err != nil {
		m.fix = nil
		return m, tea.Println(m.wrap(stWarn.Render("  ⚠ no pude comprobar los cambios: " + errText(r.err))))
	}
	if len(r.changes) == 0 {
		m.fix = nil
		return m, nil // solo respondió: nada que enseñar
	}
	var b strings.Builder
	formatChanges(&b, r.changes)
	m = m.pushUndo(r.snap, len(r.changes), m.lastPrompt)

	next := tea.Cmd(nil)
	switch {
	case r.outside:
		b.WriteString("  " + stDim.Render("(sin verificar: los cambios no tocan ningún subproyecto con tests)") + "\n")
		m.fix = nil
		if m.app.Cfg.AutoCommitOn() {
			m, next = m.startAutoCommit(r)
		}
	case !r.checked:
		b.WriteString("  " + stDim.Render("(sin verificar: no sé cómo compilar/probar este proyecto; define `verificar:` en .batuta/config.yaml)") + "\n")
		m.fix = nil
		if m.app.Cfg.AutoCommitOn() {
			m, next = m.startAutoCommit(r)
		}
	case r.vres.Ran == 0:
		b.WriteString(skippedNote(r.vres))
		m.fix = nil
	case r.vres.OK:
		fmt.Fprintf(&b, "  %s %s\n", stOK.Render("✓ Verificado"), stDim.Render(fmt.Sprintf("(%s · %s)", r.vres.Label, r.vres.Duration.Round(100*time.Millisecond))))
		b.WriteString(skippedNote(r.vres))
		m.fix = nil
		if m.app.Cfg.AutoCommitOn() {
			m, next = m.startAutoCommit(r) // la revisión, si toca, va después del commit
		} else if m.app.Cfg.ReviewAfterEditOn() {
			mm, cmd := m.startReview("", "", true)
			m, next = mm.(model), cmd
		}
	default:
		fmt.Fprintf(&b, "  %s %s\n", stErr.Render("✗ Falla"), stDim.Render("`"+r.vres.Label+"`"))
		b.WriteString(indent(truncate(lastLines(r.vres.Output, 12), 1500), "    ") + "\n")
		attempt, tries := 1, m.app.Cfg.AutoFixTries()
		if m.fix != nil {
			attempt = m.fix.attempt + 1
		}
		if attempt <= tries && m.lastTarget != "" {
			m, next = m.startFix(r, attempt, tries, &b)
		} else {
			m.fix = nil
			if tries > 0 {
				b.WriteString("  " + stWarn.Render("↻ Sin más intentos automáticos.") + stDim.Render(" Pídele a otra IA que lo mire: @claude:sonnet arregla el fallo") + "\n")
			}
		}
	}
	b.WriteString("  " + stDim.Render("/diff para ver el detalle · /deshacer para volver atrás"))
	if next != nil {
		return m, tea.Sequence(tea.Println(m.wrap(b.String())), next)
	}
	return m, tea.Println(m.wrap(b.String()))
}

// startFix prepara y lanza un intento de autocorrección. Devuelve el comando de lanzamiento.
func (m model) startFix(r editReportMsg, attempt, tries int, b *strings.Builder) (model, tea.Cmd) {
	target, err := config.ParseTarget(m.lastTarget)
	if err != nil {
		m.fix = nil
		return m, nil
	}
	note := ""
	// Último intento y la IA era Gemini: subir a Sonnet (una sola llamada) si hay cuota.
	if t, up := m.app.FixTarget(target, attempt, tries); up {
		target, note = t, " (subo a Sonnet: el último intento)"
	}
	task, err := app.Prepare(verify.FixPrompt(r.vres, attempt, tries), nil, &target)
	if err != nil {
		m.fix = nil
		return m, nil
	}
	task.AllowEdits = true
	d, err := m.app.Decide(task)
	if err != nil {
		m.fix = nil
		return m, nil
	}
	snap := r.snap
	if m.fix != nil && m.fix.snap != nil {
		snap = *m.fix.snap
	}
	m.fix = &fixState{attempt: attempt, snap: &snap, target: target}
	fmt.Fprintf(b, "  %s\n", stWarn.Render(fmt.Sprintf("↻ Autocorrección %d/%d con %s%s", attempt, tries, target, note)))
	mm, cmd := m.launch(task, d, "")
	return mm.(model), cmd
}

// --- comandos ---

func (m model) editStateText() string {
	switch {
	case m.edit && m.inRepo:
		return stOK.Render("  ✏ Modo editar ACTIVADO") + stDim.Render(": la IA puede modificar archivos. Antes de cada edición guardo una foto del proyecto: /diff para ver cambios, /deshacer para volver atrás.")
	case m.edit:
		return stWarn.Render("  ✏ Modo editar ACTIVADO sin git") + stDim.Render(": esta carpeta no es un repositorio, así que NO podré deshacer. Haz `git init` si quieres red de seguridad.")
	}
	return stDim.Render("  Modo editar desactivado: la IA solo lee y propone. /editar para activarlo.")
}

func (m model) undoCmd() tea.Cmd {
	n := len(m.undo)
	e := m.undo[n-1]
	return func() tea.Msg {
		// Antes, una foto del estado actual: si después de la edición cambiaste
		// algo a mano (o vienes de otra sesión), /volver auto-… lo recupera.
		saved := autoSave(e.snap, "antes de deshacer «"+truncate(e.label, 40)+"»")
		files, err := e.snap.Restore()
		var commitNote string
		switch {
		case e.commit != "" && err != nil: // los archivos no volvieron: no mover la rama
			commitNote = "el commit " + short(e.commit) + " se queda: no pude restaurar los archivos"
		case e.commit != "":
			switch err := gitsafe.UndoCommit(e.snap.Root, e.commit); {
			case err == nil:
				commitNote = "quitado también el commit automático " + short(e.commit)
			case errors.Is(err, gitsafe.ErrHeadMoved):
				commitNote = "el commit " + short(e.commit) + " se queda: hiciste otro commit después (git revert " + short(e.commit) + " lo deshace)"
			default:
				commitNote = "no pude quitar el commit " + short(e.commit) + ": " + errText(err)
			}
		}
		return undoDoneMsg{files: files, label: e.label, err: err, saved: saved, commitNote: commitNote}
	}
}

func (m model) undoFilesCmd(rawArg string) tea.Cmd {
	e := m.undo[len(m.undo)-1]
	wd := m.app.WorkDir
	return func() tea.Msg {
		changes, err := e.snap.Changes()
		if err != nil {
			return undoDoneMsg{label: e.label, partial: true, err: err}
		}
		changed := make(map[string]bool, len(changes))
		for _, c := range changes {
			changed[filepath.ToSlash(c.Path)] = true
		}
		// Resolver enlaces simbólicos (git rev-parse los resuelve, os.Getwd no).
		root := e.snap.Root
		if r, err := filepath.EvalSymlinks(root); err == nil {
			root = r
		}
		wdReal := wd
		if w, err := filepath.EvalSymlinks(wd); err == nil {
			wdReal = w
		}
		// Resolver solo ancestros existentes (nunca la hoja: si a.txt → b.txt es un
		// enlace simbólico creado por la IA, /deshacer a.txt debe borrar el enlace,
		// no restaurar b.txt).
		evalParent := func(p string) string {
			p = filepath.Clean(p)
			dir := filepath.Dir(p)
			tail := filepath.Base(p)
			for {
				if r, err := filepath.EvalSymlinks(dir); err == nil {
					return filepath.Join(r, tail)
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					return filepath.Clean(p)
				}
				tail = filepath.Join(filepath.Base(dir), tail)
				dir = parent
			}
		}
		relToRoot := func(abs string) (string, bool) {
			abs = evalParent(abs)
			r, err := filepath.Rel(root, abs)
			if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
				return "", false
			}
			return filepath.ToSlash(r), true
		}
		norm := func(p string) string {
			if filepath.IsAbs(p) {
				if r, ok := relToRoot(p); ok {
					return r
				}
				return filepath.ToSlash(filepath.Clean(p))
			}
			// Aceptar tanto rutas relativas a WorkDir (p.ej. "a.go" desde sub/)
			// como rutas relativas a la raíz del repo tal como las enseña Batuta ("sub/a.go", "README.md").
			if r, ok := relToRoot(filepath.Join(wdReal, p)); ok && changed[r] {
				return r
			}
			clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./")
			if changed[clean] {
				return clean
			}
			if r, ok := relToRoot(filepath.Join(wdReal, p)); ok {
				return r
			}
			return clean
		}
		// Si el argumento entero (sin partir por espacios) coincide con un archivo
		// con espacios en el nombre, usarlo tal cual; si no, partir respetando comillas.
		raw := strings.TrimSpace(rawArg)
		var paths []string
		if sel, _ := gitsafe.SelectChanges(changes, []string{norm(raw)}); len(sel) > 0 {
			paths = []string{norm(raw)}
		} else {
			for _, p := range splitPaths(raw) {
				paths = append(paths, norm(p))
			}
		}
		// Comprobar antes de guardar la foto automática para no ensuciar /guardados ante un typo.
		if sel, _ := gitsafe.SelectChanges(changes, paths); len(sel) == 0 {
			return undoDoneMsg{label: e.label, partial: true, err: errors.New("ninguno de esos archivos cambió desde la foto")}
		}
		saved := autoSave(e.snap, "antes de deshacer archivos de «"+truncate(e.label, 30)+"»")
		files, missing, err := e.snap.RestoreFiles(paths)
		var commitNote string
		if err == nil && e.commit != "" {
			commitNote = "el commit automático " + short(e.commit) + " sigue en la rama (`/deshacer` sin argumentos lo quita entero)"
		}
		return undoDoneMsg{files: files, missing: missing, label: e.label, saved: saved, commitNote: commitNote, partial: true, err: err}
	}
}

// splitPaths parte una lista de rutas respetando comillas simples/dobles y \.
func splitPaths(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	esc := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func (m model) diffCmd() tea.Cmd {
	e := m.undo[len(m.undo)-1]
	return func() tea.Msg {
		d, err := e.snap.Diff()
		return diffMsg{text: d, tree: e.snap.Tree, err: err}
	}
}

func (m model) startVerify(echo string) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	m = m.startBusy("verificando")
	m.cancel = cancel
	return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(m.verifyCmd(ctx), m.spin.Tick))
}

func (m model) verifyCmd(ctx context.Context) tea.Cmd {
	checks, dir := m.checksFor(), m.app.WorkDir
	return func() tea.Msg {
		if len(checks) == 0 {
			return verifyOnlyMsg{none: true}
		}
		return verifyOnlyMsg{res: verify.Run(ctx, dir, checks, verifyTimeout)}
	}
}

func (m model) rebuildCmd() tea.Cmd {
	dir := m.app.WorkDir
	return func() tea.Msg {
		c := verify.Check{Label: "go build -o bin/batuta ./cmd/batuta", Cmd: []string{"go", "build", "-o", "bin/batuta", "./cmd/batuta"}}
		return rebuildMsg{res: verify.Run(context.Background(), dir, []verify.Check{c}, verifyTimeout)}
	}
}

// canRebuild: solo el propio Batuta (por su go.mod, no por tener un
// cmd/batuta/main.go, que cualquier repo puede imitar) y aprobado.
func canRebuild(dir string, trusted bool) bool {
	if !trusted {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "cmd", "batuta", "main.go")); err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "module" {
			return f[1] == "github.com/Miguelas00/Batuta" || f[1] == "github.com/Miguelas00/FusionIA" // nombre antiguo
		}
	}
	return false
}

// idle deja la TUI libre: sin tarea en marcha (y cancela su contexto si queda).
func (m model) idle() model {
	m.busy, m.busyTarget, m.live, m.activity = false, "", "", ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	return m
}

// fileList añade la lista de archivos (como mucho 8) a b.
func fileList(b *strings.Builder, files []string) {
	for i, f := range files {
		if i == 8 {
			b.WriteString("\n    " + stDim.Render(fmt.Sprintf("… y %d más", len(files)-8)))
			return
		}
		b.WriteString("\n    " + safetext.Clean(f))
	}
}

// startBusy marca la TUI como ocupada con una tarea que no es de una IA.
func (m model) startBusy(what string) model {
	m.busy, m.started = true, time.Now()
	m.busyTarget, m.live, m.activity = what, "", what
	return m
}

func (m model) handleUndoDone(r undoDoneMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude deshacer: " + errText(r.err))))
	}
	if !r.partial {
		if e := m.undo[len(m.undo)-1]; e.ref != "" {
			_ = gitsafe.Drop(e.snap.Root, gitsafe.KindUndo, e.ref)
		}
		m.undo = m.undo[:len(m.undo)-1]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  %s %d archivo%s restaurado%s", stOK.Render("↶ Deshecho:"), len(r.files), plural(len(r.files)), plural(len(r.files)))
	if r.label != "" {
		b.WriteString(stDim.Render("  («" + truncate(r.label, 60) + "»)"))
	}
	fileList(&b, r.files)
	if len(r.missing) > 0 {
		b.WriteString("\n  " + stWarn.Render("Sin cambios en esta edición (omitidos): "+strings.Join(r.missing, ", ")))
	}
	if r.partial {
		b.WriteString("\n  " + stDim.Render("El resto de la edición sigue ahí; `/deshacer` sin argumentos lo revierte todo."))
	} else if len(m.undo) > 0 {
		b.WriteString("\n  " + stDim.Render(fmt.Sprintf("Quedan %d cambio%s más que se pueden deshacer.", len(m.undo), plural(len(m.undo)))))
	}
	if r.commitNote != "" {
		b.WriteString("\n  " + stDim.Render(r.commitNote+"."))
	}
	if r.saved != "" && len(r.files) > 0 {
		b.WriteString("\n  " + stDim.Render("Lo de antes de deshacer queda guardado: /volver "+r.saved+" lo recupera."))
	}
	return m, tea.Println(m.wrap(b.String()))
}

func (m model) handleDiff(r diffMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ " + errText(r.err))))
	}
	if strings.TrimSpace(r.text) == "" {
		return m, tea.Println(m.wrap(stDim.Render("  Sin cambios desde la última edición.")))
	}
	lines := strings.Split(strings.TrimRight(safetext.Clean(r.text), "\n"), "\n")
	var b strings.Builder
	for i, l := range lines {
		if i == diffMaxLines {
			fmt.Fprintf(&b, "%s\n", stDim.Render(fmt.Sprintf("… %d líneas más. Complétalo con: git diff %s", len(lines)-diffMaxLines, r.tree[:min(10, len(r.tree))])))
			break
		}
		switch {
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "diff "), strings.HasPrefix(l, "index "):
			b.WriteString(stBold.Render(l))
		case strings.HasPrefix(l, "@@"):
			b.WriteString(stUser.Render(l))
		case strings.HasPrefix(l, "+"):
			b.WriteString(stOK.Render(l))
		case strings.HasPrefix(l, "-"):
			b.WriteString(stErr.Render(l))
		default:
			b.WriteString(stDim.Render(l))
		}
		b.WriteString("\n")
	}
	return m, tea.Println(strings.TrimRight(b.String(), "\n"))
}

func (m model) handleVerifyOnly(r verifyOnlyMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	switch {
	case r.none:
		return m, tea.Println(m.wrap(stWarn.Render("  No sé cómo verificar este proyecto.") + stDim.Render(" Pon en .batuta/config.yaml:  verificar: [\"make\", \"make test\"]")))
	case r.res.Ran == 0:
		return m, tea.Println(m.wrap(strings.TrimRight(skippedNote(r.res), "\n")))
	case r.res.OK:
		line := fmt.Sprintf("  %s %s", stOK.Render("✓ Todo bien"), stDim.Render(fmt.Sprintf("(%d comando%s · %s)", r.res.Ran, plural(r.res.Ran), r.res.Duration.Round(100*time.Millisecond))))
		if note := skippedNote(r.res); note != "" {
			line += "\n" + strings.TrimRight(note, "\n")
		}
		return m, tea.Println(m.wrap(line))
	}
	return m, tea.Println(m.wrap(fmt.Sprintf("  %s %s\n%s", stErr.Render("✗ Falla"), stDim.Render("`"+r.res.Label+"`"), indent(lastLines(r.res.Output, 25), "    "))))
}

func (m model) handleRebuild(r rebuildMsg) (tea.Model, tea.Cmd) {
	m = m.idle()
	if !r.res.OK {
		return m, tea.Println(m.wrap(fmt.Sprintf("  %s\n%s", stErr.Render("✗ No compila"), indent(lastLines(r.res.Output, 25), "    "))))
	}
	m.restart = true
	return m, tea.Sequence(tea.Println(m.wrap(stOK.Render("  ✓ Compilado. Reiniciando Batuta con la versión nueva…"))), tea.Quit)
}

// skippedNote explica qué comandos de verificación no se ejecutaron (o "").
func skippedNote(r verify.Result) string {
	var b strings.Builder
	var untrusted []string
	for _, s := range r.Skipped {
		if l, ok := strings.CutSuffix(s, " ("+verify.Untrusted+")"); ok {
			untrusted = append(untrusted, l)
			continue
		}
		b.WriteString("  " + stDim.Render("(sin verificar: "+s+")") + "\n")
	}
	if len(untrusted) > 0 {
		b.WriteString("  " + stWarn.Render("(sin verificar: proyecto sin aprobar)") + stDim.Render(" `batuta confiar` te enseña y aprueba estos comandos: "+strings.Join(untrusted, " · ")) + "\n")
	}
	return b.String()
}

// --- utilidades de texto ---

// errText es el texto de un error listo para la terminal: puede llevar nombres
// de archivo de un repo ajeno con secuencias de escape.
func errText(err error) string { return safetext.Clean(err.Error()) }

func formatChanges(b *strings.Builder, cs []gitsafe.Change) {
	added, deleted := gitsafe.Totals(cs)
	fmt.Fprintf(b, "  %s %d archivo%s %s\n", stBold.Render("✏ Cambios:"), len(cs), plural(len(cs)),
		stOK.Render(fmt.Sprintf("+%d", added))+" "+stErr.Render(fmt.Sprintf("−%d", deleted)))
	for i, c := range cs {
		if i == 8 {
			fmt.Fprintf(b, "    %s\n", stDim.Render(fmt.Sprintf("… y %d más", len(cs)-8)))
			break
		}
		fmt.Fprintf(b, "    %s %s %s\n", statusMark(c.Status), safetext.Clean(c.Path), stDim.Render(fmt.Sprintf("+%d −%d", c.Added, c.Deleted)))
	}
}

func statusMark(s byte) string {
	switch s {
	case 'A':
		return stOK.Render("+")
	case 'D':
		return stErr.Render("−")
	}
	return stWarn.Render("~")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func indent(s, pre string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = pre + stDim.Render(l)
	}
	return strings.Join(lines, "\n")
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{"…"}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}
