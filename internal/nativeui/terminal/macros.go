package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/syntax"
)

// macroUI is terminal-macros.js: the command bar's recipients, the Macros
// sidebar panel (Library and Runs), recording and startup bindings. The
// engine owns every run.
type macroUI struct {
	w        *Workspace
	library  macroLibrary
	targets  []macros.Target
	runs     []macros.Run
	epoch    int
	clearing bool
	mode     string // current, selected, all
	selected map[string]bool
	query    string
	folder   string
	loaded   bool
	checked  time.Time
	polling  bool
	timer    *time.Timer
	view     string // library, runs
	expanded bool
	rec      *recording
	last     map[string]*inputTrack
	startup  map[string]bool
	pending  map[string]bool // paced captures being read
	recovery *composerReview
	review   *composerReview

	// command bar
	composer   *ui.Box
	modeSel    *ui.Select
	chooseB    *btn
	countL     *ui.Label
	input      *ui.TextArea
	insertB    *btn
	sendB      *btn
	expandB    *ibtn
	result     *sendMark
	pickerOpen bool
	pickerOv   *ui.Overlay
	activity   *btn

	// sidebar panel
	panel      *ui.Box
	libTab     *underTab
	runsTab    *underTab
	confirmSel *ui.Select
	recStrip   *ui.Box
	recText    *ui.Label
	recPause   *btn
	recordB    *btn
	moreB      *btn
	libView    *ui.Box
	pins       *ui.Box
	search     *ui.TextField
	folderSel  *ui.Select
	list       *ui.Box
	runsView   *ui.Box
	runCount   *ui.Label
	clearAll   *btn
	runList    *ui.Box
	libSig     string
	runSig     string
}

type recording struct {
	sessionID, label string
	steps            []macros.Step
	paused           bool
}

// inputTrack follows what the user types in one terminal (Last command,
// Last batch and recording).
type inputTrack struct {
	draft    []rune
	cursor   int
	commands []string
	paste    string
}

func uid(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	if prefix == "" {
		prefix = "macro"
	}
	return prefix + "-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + hex.EncodeToString(b[:])
}

func runActive(r macros.Run) bool { return r.State == "running" || r.State == "paused" }

func targetName(t macros.Target) string {
	for _, v := range []string{t.Label, t.Host, t.ID} {
		if v != "" {
			return v
		}
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return strconv.Itoa(n) + " " + one
	}
	return strconv.Itoa(n) + " " + many
}

func newMacroUI(w *Workspace) *macroUI {
	m := &macroUI{w: w, mode: "current", selected: map[string]bool{}, view: "library", last: map[string]*inputTrack{}, startup: map[string]bool{}, pending: map[string]bool{}}
	m.library.Revision = ""
	return m
}

// targetGen is the automation generation of a session (0 when it is not a
// live target).
func (w *Workspace) targetGen(id string) uint64 {
	if w.mac == nil {
		return 0
	}
	for _, t := range w.mac.targets {
		if t.ID == id {
			return t.Generation
		}
	}
	return 0
}

func (m *macroUI) chosen() []macros.Target {
	var out []macros.Target
	switch m.mode {
	case "all":
		out = append(out, m.targets...)
	case "selected":
		for _, t := range m.targets {
			if m.selected[t.ID] {
				out = append(out, t)
			}
		}
	default:
		if s := m.w.current(); s != nil {
			for _, t := range m.targets {
				if t.ID == s.info.ID {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

func refs(ts []macros.Target) []macros.TargetRef {
	out := make([]macros.TargetRef, len(ts))
	for i, t := range ts {
		out[i] = macros.TargetRef{ID: t.ID, Generation: t.Generation}
	}
	return out
}

func startRefs(ts []macros.Target) []startRef {
	out := make([]startRef, len(ts))
	for i, t := range ts {
		out[i] = startRef{t.ID, t.Generation}
	}
	return out
}

// sidebarOpen is the Macros tab showing in an expanded sidebar.
func (m *macroUI) sidebarOpen() bool {
	return m.w.sidebar != nil && m.w.sidebar.tab == "macros" && !m.w.store().Bool("terminalSidebarCollapsed", false)
}

func (m *macroUI) openView(view string) {
	m.view = view
	if !m.sidebarOpen() {
		m.w.sidebar.open("macros")
	}
	m.render()
}

// ---- polling ----

func (m *macroUI) schedule() {
	if m.timer != nil || m.w.api.E == nil {
		return
	}
	d := 3 * time.Second
	if m.sidebarOpen() || m.anyActive() {
		d = time.Second
	}
	m.timer = time.AfterFunc(d, func() {
		m.w.shell.Post(func() {
			m.timer = nil
			m.refresh(false)
		})
	})
}

func (m *macroUI) anyActive() bool {
	for _, r := range m.runs {
		if runActive(r) {
			return true
		}
	}
	return false
}

func (m *macroUI) refresh(library bool) {
	if m.polling || m.w.api.E == nil {
		return
	}
	m.polling = true
	epoch, rev := m.epoch, m.library.Revision
	withLib := library || !m.loaded || time.Since(m.checked) > 5*time.Second
	type result struct {
		targets       []macros.Target
		runs          []macros.Run
		lib           macroLibrary
		tErr, rErr, l error
	}
	app.Go(m.w.shell, func() (result, error) {
		ctx := context.Background()
		var r result
		r.targets, r.tErr = m.w.api.macroTargets(ctx)
		r.runs, r.rErr = m.w.api.macroRuns(ctx)
		if withLib {
			r.lib, r.l = m.w.api.macroLibrary(ctx)
		}
		return r, nil
	}, func(r result, _ error) {
		m.polling = false
		if r.tErr == nil {
			m.targets = r.targets
		}
		if r.rErr == nil && epoch == m.epoch {
			m.dropRunLinks(m.runs, r.runs)
			m.runs = r.runs
			m.collectCaptures(r.runs)
		}
		if withLib && r.l == nil && m.library.Revision == rev {
			m.library = r.lib
			m.loaded, m.checked = true, time.Now()
		}
		if library {
			for _, err := range []error{r.tErr, r.rErr, r.l} {
				if err != nil {
					m.w.toast(err.Error())
					break
				}
			}
		}
		m.render()
		m.schedule()
	})
}

// dropRunLinks closes what points at runs the engine no longer keeps.
func (m *macroUI) dropRunLinks(old, next []macros.Run) {
	keep := map[string]bool{}
	for _, r := range next {
		keep[r.ID] = true
	}
	for _, r := range old {
		if !keep[r.ID] && m.result.run == r.ID {
			m.result.set("", "", false)
		}
	}
}

func (m *macroUI) putRun(r macros.Run) {
	out := []macros.Run{r}
	for _, x := range m.runs {
		if x.ID != r.ID {
			out = append(out, x)
		}
	}
	m.runs = out
}

// store saves the library against the revision it was read at.
func (m *macroUI) store(next macroLibrary, done func(error)) {
	next.Revision = m.library.Revision
	app.Go(m.w.shell, func() (macroLibrary, error) {
		return m.w.api.storeMacros(context.Background(), next)
	}, func(lib macroLibrary, err error) {
		if err == nil {
			m.library = lib
			m.loaded = true
			m.libSig = ""
			m.render()
		} else if isConflict(err) {
			m.refresh(true)
		}
		if done != nil {
			done(err)
		}
	})
}

func (m *macroUI) find(id string) *macros.Definition {
	for i := range m.library.Macros {
		if m.library.Macros[i].ID == id {
			return &m.library.Macros[i]
		}
	}
	return nil
}

// ---- folders (saved-session-folders.js withLimit(120)) ----

func normalizeFolder(v string) string {
	var b strings.Builder
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	rs := []rune(strings.TrimSpace(b.String()))
	if len(rs) > 120 {
		rs = rs[:120]
	}
	return string(rs)
}

func (m *macroUI) folders() []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range m.library.Macros {
		if f := normalizeFolder(d.Folder); f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func folderMatches(d macros.Definition, filter string) bool {
	f := normalizeFolder(d.Folder)
	return filter == "" || (filter == "unfiled" && f == "") || filter == "folder:"+f
}

func (m *macroUI) filtered() []macros.Definition {
	q := strings.ToLower(m.query)
	var out []macros.Definition
	for _, d := range m.library.Macros {
		if !folderMatches(d, m.folder) {
			continue
		}
		if q != "" {
			hay := []string{d.Name, d.Description, d.Folder}
			hay = append(hay, d.Tags...)
			for _, s := range d.Steps {
				hay = append(hay, s.Text)
			}
			if !strings.Contains(strings.ToLower(strings.Join(hay, " ")), q) {
				continue
			}
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Favorite != out[j].Favorite {
			return out[i].Favorite
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func enabledSteps(d macros.Definition) int {
	n := 0
	for _, s := range d.Steps {
		if !s.Disabled {
			n++
		}
	}
	return n
}

// ---- rendering ----

func (m *macroUI) render() {
	if m.panel == nil {
		return
	}
	m.renderView()
	m.renderComposer()
	m.renderTargets()
	m.renderLibrary()
	m.renderRuns()
	m.renderRecording()
	m.renderActivity()
	if m.review != nil {
		m.review.update()
	}
	if m.w.x != nil {
		m.w.x.Invalidate()
	}
}

func (m *macroUI) renderView() {
	m.libTab.Selected, m.runsTab.Selected = m.view == "library", m.view == "runs"
	m.libView.Hidden, m.runsView.Hidden = m.view != "library", m.view != "runs"
	v := m.w.store().String("terminalMacroConfirmation", "always")
	if !oneOf(v, "always", "multiple", "never") {
		v = "always"
	}
	m.confirmSel.Value = v
}

func (m *macroUI) renderComposer() {
	visible := !m.w.store().Bool("terminalComposerCollapsed", false)
	m.composer.Hidden = !visible
	m.w.composerT.Selected = visible
	value := m.input.Value
	multi := strings.ContainsAny(value, "\r\n")
	many := 0
	for _, l := range strings.Split(strings.ReplaceAll(value, "\r", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			many++
		}
	}
	if many > 1 {
		m.sendB.Text = "Run commands"
	} else {
		m.sendB.Text = "Run command"
	}
	m.sendB.Label = m.sendB.Text
	if multi {
		m.sendB.Tooltip = "Review and run the command list in the chosen terminals (Ctrl+Enter)"
		m.insertB.Text = "Review paste"
		m.insertB.Tooltip = "Review multiline text before pasting; no extra Enter is added"
	} else {
		m.sendB.Tooltip = "Send the command and press Enter in the chosen terminals (Ctrl+Enter)"
		m.insertB.Text = "Insert only"
		m.insertB.Tooltip = "Type one line into the chosen terminals without pressing Enter; this does not run the command"
	}
	m.insertB.Label = m.insertB.Text
	m.expandB.Selected = m.expanded
	if m.expanded {
		m.input.FixedH = 108
		m.composer.Align = ui.AlignStart
		m.expandB.Label, m.expandB.Tooltip = "Collapse command input", "Collapse command input to one row"
	} else {
		m.input.FixedH = 30
		m.composer.Align = ui.AlignCenter
		m.expandB.Label, m.expandB.Tooltip = "Expand command input", "Expand command input for multiple lines"
	}
	if !visible {
		m.showPicker(false)
	}
}

func (m *macroUI) renderTargets() {
	m.modeSel.Value = m.mode
	ts := m.chosen()
	count := plural(len(ts), "terminal", "terminals")
	m.countL.Text = count
	if m.mode == "selected" {
		m.chooseB.Text = "Choose terminals"
	} else {
		m.chooseB.Text = "View recipients"
	}
	m.chooseB.Label = m.chooseB.Text
	names := make([]string, len(ts))
	for i, t := range ts {
		names[i] = targetName(t)
	}
	prefix := map[string]string{"all": "All connected: ", "selected": "Selected: "}[m.mode]
	if prefix == "" {
		prefix = "Current: "
	}
	list := strings.Join(names, ", ")
	if list == "" {
		list = "no connected terminal"
	}
	m.chooseB.Tooltip = prefix + list + " · Click to review recipients"
	m.chooseB.Selected = m.pickerOpen
	m.sendB.Disabled = len(ts) == 0
	m.insertB.Disabled = len(ts) == 0
	if m.pickerOpen && m.pickerOv != nil {
		m.pickerOv.Widget = m.buildPicker()
	}
}

func (m *macroUI) renderActivity() {
	a := m.activity
	var active []macros.Run
	for _, r := range m.runs {
		if runActive(r) {
			active = append(active, r)
		}
	}
	a.Hidden = m.rec == nil && len(active) == 0
	switch {
	case m.rec != nil:
		word, tip := "Recording ", "Recording: "
		if m.rec.paused {
			word, tip = "Paused recording ", "Recording paused: "
		}
		a.Text = word + strconv.Itoa(len(m.rec.steps))
		a.Tooltip = tip + m.rec.label + " · Open recording controls"
	case len(active) > 0:
		r := active[0]
		step, total := 0, 0
		for _, t := range r.Targets {
			step += t.Step
			total += t.Total
		}
		if len(active) > 1 {
			a.Text = "Runs " + strconv.Itoa(len(active))
		} else if r.State == "paused" {
			a.Text = "Paused " + strconv.Itoa(step) + "/" + strconv.Itoa(total)
		} else {
			a.Text = "Run " + strconv.Itoa(step) + "/" + strconv.Itoa(total)
		}
		var parts []string
		for _, r := range active {
			parts = append(parts, r.Name+": "+r.State)
		}
		a.Tooltip = strings.Join(parts, " · ") + " · Open run controls"
	}
	a.Label = a.Text
}

// ---- recording and input tracking ----

var redactRx = mustJS(`\b(password|passwd|secret|token|community)(\s+(?:\d+\s+)?)([^\s;]+)`, "gi")

func redact(text string) string { return jsReplace(redactRx, text, "$1$2{{secret}}") }

var sensitiveRx = mustJS(`(?:password|passphrase|secret|token)\s*[:>]\s*$`, "i")
var visibleRx = mustJS(`^(?:[^\r\n]{0,160}[#>$%]\s*)(.*)$`, "")

// cursorLine is the text of the cursor's logical line (wrapped rows joined).
func cursorLine(s *session) string {
	e := s.view.Emu
	_, y := e.Cursor()
	line := e.ScreenLine(y)
	if line == nil {
		return ""
	}
	text := strings.TrimRight(line.Text(0, line.Length()), " ")
	for at := y; line != nil && line.Wrapped && at > 0; {
		at--
		line = e.ScreenLine(at)
		if line != nil {
			text = line.Text(0, line.Length()) + text
		}
	}
	return text
}

func (m *macroUI) onInput(s *session, data, origin string) {
	if s == nil || !oneOf(origin, "user", "keyboard", "paste", "terminal", "input", "edit") {
		return
	}
	id := s.info.ID
	tr := m.last[id]
	if tr == nil {
		tr = &inputTrack{}
		m.last[id] = tr
	}
	line := cursorLine(s)
	if jsTest(sensitiveRx, line) {
		tr.draft, tr.cursor = nil, 0
		return
	}
	norm := strings.NewReplacer("\x1b[200~", "", "\x1b[201~", "").Replace(data)
	if origin == "paste" {
		tr.paste = redact(strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(norm, "\r\n", "\n"), "\r", "\n"), " \t\n"))
	}
	rec := m.rec
	recording := rec != nil && rec.sessionID == id && !rec.paused
	rs := []rune(norm)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == 0x1b:
			j := i + 1
			if j < len(rs) && rs[j] == '[' {
				j++
				params := ""
				for j < len(rs) && (rs[j] >= '0' && rs[j] <= '9' || rs[j] == ';') {
					params += string(rs[j])
					j++
				}
				if j < len(rs) && (rs[j] >= 'A' && rs[j] <= 'Z' || rs[j] >= 'a' && rs[j] <= 'z' || rs[j] == '~') {
					switch rs[j] {
					case 'D':
						tr.cursor = max(0, tr.cursor-1)
					case 'C':
						tr.cursor = min(len(tr.draft), tr.cursor+1)
					case 'H':
						tr.cursor = 0
					case 'F':
						tr.cursor = len(tr.draft)
					case '~':
						if params == "3" && tr.cursor < len(tr.draft) {
							tr.draft = append(tr.draft[:tr.cursor:tr.cursor], tr.draft[tr.cursor+1:]...)
						}
					}
					i = j
				}
			}
		case c == 0x03 || c == 0x1a:
			tr.draft, tr.cursor = nil, 0
			if recording {
				key := "Ctrl+C"
				if c == 0x1a {
					key = "Ctrl+Z"
				}
				rec.steps = append(rec.steps, macros.Step{ID: uid("step"), Kind: "key", Key: key})
			}
		case c == 0x7f || c == '\b':
			if tr.cursor > 0 {
				tr.draft = append(tr.draft[:tr.cursor-1:tr.cursor-1], tr.draft[tr.cursor:]...)
				tr.cursor--
			}
		case c == 0x15:
			tr.draft = append([]rune(nil), tr.draft[tr.cursor:]...)
			tr.cursor = 0
		case c == '\r' || c == '\n':
			if c == '\n' && i > 0 && rs[i-1] == '\r' {
				continue
			}
			visible := ""
			if g := jsExec(visibleRx, line); g != nil && g[2] >= 0 {
				visible = string([]rune(line)[g[2]:g[3]])
			}
			if visible == "" {
				visible = string(tr.draft)
			}
			if cmd := strings.TrimSpace(redact(visible)); cmd != "" {
				tr.commands = append(tr.commands, cmd)
				if len(tr.commands) > 50 {
					tr.commands = tr.commands[1:]
				}
				if recording {
					rec.steps = append(rec.steps, macros.Step{ID: uid("step"), Kind: "command", Text: cmd})
				}
			}
			tr.draft, tr.cursor = nil, 0
			line = ""
		case c >= ' ':
			tr.draft = append(tr.draft[:tr.cursor], append([]rune{c}, tr.draft[tr.cursor:]...)...)
			tr.cursor++
		}
	}
	if rec != nil && rec.sessionID == id {
		m.renderRecording()
		m.renderActivity()
	}
}

func (m *macroUI) record() {
	if m.rec != nil {
		m.stopRecording()
		return
	}
	s := m.w.current()
	if s == nil || s.info.State != "connected" {
		m.w.toast("Connect a terminal before recording.")
		return
	}
	label := s.info.Label
	for _, v := range []string{s.info.Host, s.info.SerialPort, s.info.ID} {
		if label == "" {
			label = v
		}
	}
	m.rec = &recording{sessionID: s.info.ID, label: label}
	m.openView("library")
	m.w.shell.Toast("Recording commands from "+label+". Review variables before saving.", "")
}

func (m *macroUI) stopRecording() {
	rec := m.rec
	if rec == nil {
		return
	}
	if len(rec.steps) == 0 {
		m.rec = nil
		m.render()
		m.w.shell.Toast("No commands were recorded.", "")
		return
	}
	d := m.blank()
	d.Name = "Recorded task"
	d.Steps = rec.steps
	detectParameters(&d)
	m.editor(d)
	m.rec = nil
	m.render()
}

func (m *macroUI) saveLast(kind string) {
	s := m.w.current()
	var tr *inputTrack
	if s != nil {
		tr = m.last[s.info.ID]
	}
	text := ""
	if tr != nil {
		if kind == "paste" {
			text = tr.paste
		} else if len(tr.commands) > 0 {
			text = tr.commands[len(tr.commands)-1]
		}
	}
	if text == "" {
		what := "command"
		if kind == "paste" {
			what = "command batch"
		}
		m.w.toast("No " + what + " has been captured in this terminal yet.")
		return
	}
	d := m.blank()
	if kind == "paste" {
		d.Name = "Saved command list"
	} else {
		d.Name = string([]rune(text)[:min(60, len([]rune(text)))])
	}
	d.Steps = macros.FromCommands(redact(text))
	detectParameters(&d)
	m.editor(d)
}

func (m *macroUI) blank() macros.Definition {
	folder := ""
	if strings.HasPrefix(m.folder, "folder:") {
		folder = m.folder[7:]
	}
	return macros.Definition{ID: uid(""), Folder: folder, Tags: []string{}, Parameters: []macros.Parameter{}, Steps: []macros.Step{}, WaitForPrompt: true, Prompt: macros.DefaultPrompt, TimeoutMs: macros.DefaultTimeoutMs, PacingMs: macros.DefaultPacingMs}
}

var builtinParams = map[string]bool{"host": true, "username": true, "session": true}
var secretName = mustJS(`pass|secret|token`, "i")

// detectParameters keeps the variables the steps use and adds new ones.
func detectParameters(d *macros.Definition) {
	names := map[string]bool{}
	var order []string
	for _, s := range d.Steps {
		for _, n := range macros.DetectParams(s.Text) {
			if !builtinParams[strings.ToLower(n)] && !names[n] {
				names[n] = true
				order = append(order, n)
			}
		}
	}
	var keep []macros.Parameter
	for _, p := range d.Parameters {
		if names[p.Name] {
			keep = append(keep, p)
		}
	}
	for _, n := range order {
		found := false
		for _, p := range keep {
			found = found || p.Name == n
		}
		if !found {
			keep = append(keep, macros.Parameter{Name: n, Label: n, Required: true, Secret: jsTest(secretName, n)})
		}
	}
	if keep == nil {
		keep = []macros.Parameter{}
	}
	d.Parameters = keep
}

// ---- startup bindings ----

// onConnected runs a saved session's startup macros once per transport.
func (m *macroUI) onConnected(s *session, reconnected bool) {
	id, profile := s.info.ID, s.info.ProfileID
	if profile == "" || m.w.api.E == nil {
		m.refresh(false)
		return
	}
	type both struct {
		lib     macroLibrary
		targets []macros.Target
	}
	app.Go(m.w.shell, func() (both, error) {
		ctx := context.Background()
		lib, err := m.w.api.macroLibrary(ctx)
		if err != nil {
			return both{}, err
		}
		ts, err := m.w.api.macroTargets(ctx)
		return both{lib, ts}, err
	}, func(b both, err error) {
		if err != nil {
			m.w.toast("Startup macro: " + err.Error())
			return
		}
		m.library, m.targets, m.loaded = b.lib, b.targets, true
		m.libSig = ""
		m.render()
		var target *macros.Target
		for i := range m.targets {
			if m.targets[i].ID == id {
				target = &m.targets[i]
			}
		}
		if target == nil {
			return
		}
		kind := "connect"
		if reconnected {
			kind = "reconnect"
		}
		key := id + ":" + strconv.FormatUint(target.Generation, 10) + ":" + kind
		if m.startup[key] {
			return
		}
		m.startup[key] = true
		var queue []macros.Definition
		for _, bnd := range m.library.Bindings {
			if bnd.ProfileID != profile || (reconnected && !bnd.OnReconnect) || (!reconnected && !bnd.OnConnect) {
				continue
			}
			d := m.find(bnd.MacroID)
			if d == nil {
				continue
			}
			if needsValues(*d) {
				m.w.toast("Startup macro " + d.Name + " needs parameter values. Run it from Macros.")
				continue
			}
			queue = append(queue, *d)
		}
		m.runStartup(queue, *target)
	})
}

func needsValues(d macros.Definition) bool {
	for _, p := range d.Parameters {
		if p.Required && (p.Secret || p.DefaultValue == "") {
			return true
		}
	}
	return false
}

func defaultValues(d macros.Definition) map[string]string {
	v := map[string]string{}
	for _, p := range d.Parameters {
		if !p.Secret {
			v[p.Name] = p.DefaultValue
		} else {
			v[p.Name] = ""
		}
	}
	return v
}

// runStartup runs the macros in order; the engine owns execution.
func (m *macroUI) runStartup(queue []macros.Definition, target macros.Target) {
	if len(queue) == 0 {
		return
	}
	d := queue[0]
	app.Go(m.w.shell, func() (macros.Run, error) {
		ctx := context.Background()
		run, err := m.w.api.startMacro(ctx, macros.StartRequest{Macro: d, Targets: refs([]macros.Target{target}), Values: defaultValues(d)})
		if err != nil {
			return run, err
		}
		m.w.shell.Post(func() { m.putRun(run); m.renderRuns() })
		for runActive(run) {
			time.Sleep(750 * time.Millisecond)
			if run, err = m.w.api.macroRun(ctx, run.ID); err != nil {
				return run, err
			}
		}
		return run, nil
	}, func(run macros.Run, err error) {
		if err != nil {
			m.w.toast("Startup macro: " + err.Error())
			return
		}
		m.putRun(run)
		m.renderRuns()
		if run.State != "completed" {
			m.w.toast("Startup macro " + d.Name + " " + run.State + ". Remaining startup macros were skipped.")
			return
		}
		m.runStartup(queue[1:], target)
	})
}

// ---- paced paste captures (Last command / Last batch) ----

func (m *macroUI) collectCaptures(runs []macros.Run) {
	for _, run := range runs {
		if runActive(run) || (run.MacroID != "literal-paste" && run.MacroID != "send-commands") {
			continue
		}
		for _, t := range run.Targets {
			key := run.ID + "\x00" + t.ID
			if m.pending[key] || m.pending["done\x00"+key] || m.w.sessions[t.ID] == nil {
				continue
			}
			m.pending[key] = true
			runID, sid := run.ID, t.ID
			app.Go(m.w.shell, func() (macros.PasteCapture, error) {
				return m.w.api.runCapture(context.Background(), runID, sid)
			}, func(c macros.PasteCapture, err error) {
				delete(m.pending, key)
				if err != nil || c.RunID != runID || c.SessionID != sid {
					return
				}
				m.pending["done\x00"+key] = true
				if s := m.w.sessions[sid]; s != nil {
					s.out.completePaced(c.Steps)
					m.w.syncConsole()
				}
				tr := m.last[sid]
				if tr == nil {
					tr = &inputTrack{}
					m.last[sid] = tr
				}
				var cmds []string
				for _, s := range c.Steps {
					cmds = append(cmds, s.Command)
				}
				tr.paste = redact(strings.Join(cmds, "\n"))
				for i := len(c.Steps) - 1; i >= 0; i-- {
					if cmd := strings.TrimSpace(c.Steps[i].Command); cmd != "" {
						tr.commands = append(tr.commands, strings.TrimSpace(redact(cmd)))
						if len(tr.commands) > 50 {
							tr.commands = tr.commands[len(tr.commands)-50:]
						}
						break
					}
				}
			})
		}
	}
}

// ---- macro shortcuts ----

func (m *macroUI) shortcut(e *ui.Event) bool {
	if e.Kind != ui.KeyDown || !e.Ctrl() || (!e.Alt() && !e.Shift()) {
		return false
	}
	key := keyName(e.Key)
	if key == "" {
		return false
	}
	var parts []string
	if e.Ctrl() {
		parts = append(parts, "Ctrl")
	}
	if e.Alt() {
		parts = append(parts, "Alt")
	}
	if e.Shift() {
		parts = append(parts, "Shift")
	}
	combo := strings.ToLower(strings.Join(append(parts, key), "+"))
	for _, d := range m.library.Macros {
		if d.Shortcut == "" {
			continue
		}
		if n, err := checkShortcut(d.Shortcut); err == nil && strings.ToLower(n) == combo {
			m.preview(d, false)
			return true
		}
	}
	return false
}

func keyName(k ui.Key) string {
	switch {
	case k >= 0x30 && k <= 0x39, k >= 0x41 && k <= 0x5A:
		return string(rune(k))
	case k >= ui.KeyF1 && k <= ui.KeyF1+23:
		return "F" + strconv.Itoa(int(k-ui.KeyF1)+1)
	case k == ui.KeySpace:
		return "Space"
	}
	return ""
}

// checkShortcut is the editor's shortcut(): Ctrl (or Meta) with Alt or
// Shift, never one the terminal or the app uses.
func checkShortcut(v string) (string, error) {
	if strings.TrimSpace(v) == "" {
		return "", nil
	}
	var parts []string
	for _, p := range strings.Split(v, "+") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return "", errText("Use a shortcut with Ctrl+Alt or Ctrl+Shift, such as Ctrl+Alt+1.")
	}
	key := parts[len(parts)-1]
	mods := map[string]bool{}
	bad := false
	for _, p := range parts[:len(parts)-1] {
		l := strings.ToLower(p)
		if !oneOf(l, "ctrl", "control", "alt", "shift", "meta", "cmd") {
			bad = true
		}
		mods[l] = true
	}
	ctrl, alt, shift, meta := mods["ctrl"] || mods["control"], mods["alt"], mods["shift"], mods["meta"] || mods["cmd"]
	lk := strings.ToLower(key)
	if bad || (!ctrl && !meta) || (!alt && !shift) || oneOf(lk, "tab", "enter", "escape", "arrowup", "arrowdown", "arrowleft", "arrowright") || (ctrl && !alt && oneOf(lk, "c", "v", "a", "f", "z", "d", "t", "w", "n", "r", "s", "p", "q")) {
		return "", errText("That shortcut conflicts with terminal or app controls. Use Ctrl+Alt plus a letter or number.")
	}
	var out []string
	if ctrl {
		out = append(out, "Ctrl")
	}
	if meta {
		out = append(out, "Meta")
	}
	if alt {
		out = append(out, "Alt")
	}
	if shift {
		out = append(out, "Shift")
	}
	if len([]rune(key)) == 1 {
		key = strings.ToUpper(key)
	}
	return macros.NormalizeShortcut(strings.Join(append(out, key), "+"))
}

type errText string

func (e errText) Error() string { return string(e) }

func isConflict(err error) bool {
	var e *engine.Error
	return errors.As(err, &e) && e.Status == 409
}

// mustJS compiles a JavaScript pattern; flag g is the caller's loop.
func mustJS(source, flags string) *syntax.Regexp {
	return syntax.MustCompile(source, strings.ReplaceAll(flags, "g", ""))
}

// jsExec returns rune offsets of the match and its groups, or nil.
func jsExec(re *syntax.Regexp, s string) []int {
	m, _ := re.Exec([]rune(s), 0, 2_000_000)
	return m
}

// jsReplace is String.replace with a /g pattern and $n references.
func jsReplace(re *syntax.Regexp, s, with string) string {
	rs := []rune(s)
	var b strings.Builder
	at := 0
	for at <= len(rs) {
		m, _ := re.Exec(rs, at, 2_000_000)
		if m == nil {
			break
		}
		b.WriteString(string(rs[at:m[0]]))
		for i := 0; i < len(with); i++ {
			if with[i] == '$' && i+1 < len(with) && with[i+1] >= '1' && with[i+1] <= '9' {
				g := int(with[i+1] - '0')
				if g*2+1 < len(m) && m[g*2] >= 0 {
					b.WriteString(string(rs[m[g*2]:m[g*2+1]]))
				}
				i++
				continue
			}
			b.WriteByte(with[i])
		}
		if m[1] == m[0] {
			if m[0] < len(rs) {
				b.WriteRune(rs[m[0]])
			}
			at = m[0] + 1
		} else {
			at = m[1]
		}
	}
	if at < len(rs) {
		b.WriteString(string(rs[at:]))
	}
	return b.String()
}

func jsonClone[T any](v T) T {
	var out T
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &out)
	return out
}
