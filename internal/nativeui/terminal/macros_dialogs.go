package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

var stepKinds = []ui.Option{{Value: "command", Text: "Command + Enter"}, {Value: "text", Text: "Insert text"}, {Value: "key", Text: "Key"}, {Value: "wait", Text: "Wait for text / pattern"}, {Value: "delay", Text: "Delay"}, {Value: "pause", Text: "Pause for review"}}
var stepKeys = []string{"Enter", "Tab", "Escape", "Ctrl+C", "Ctrl+Z", "Ctrl+D", "Up", "Down", "Left", "Right", "Backspace"}

func kindText(k string) string {
	for _, o := range stepKinds {
		if o.Value == k {
			return o.Text
		}
	}
	return k
}

// errorBox is .macro-error: a red note above a dialog's form.
type errorBox struct {
	*ui.Box
	l *ui.Label
}

func newErrorBox() errorBox {
	l := ui.Text("", 12, ui.WeightNormal, ui.ToneBad)
	l.Wrap = true
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		red := ui.Hex("#e65f69")
		return ui.Style{Background: red.WithAlpha(0.12), Border: red.WithAlpha(0.25), BorderW: 1, Radius: 5, Padding: ui.Sym(9, 11)}
	}
	b.Hidden = true
	return errorBox{b, l}
}

func (e errorBox) show(msg string) { e.l.Text, e.Hidden = msg, msg == "" }

// mfield is a .macro-editor label: 12 px semibold over its control.
func mfield(name string, ctl ui.Widget) *ui.Box {
	b := ui.VBox(5, label12(name), ctl)
	b.Align, b.Grow, b.Shrink = ui.AlignStretch, 1, true
	return b
}

func mcheck(text string, on bool) *ui.Checkbox {
	c := ui.NewCheckbox(text, on, nil)
	c.FontSize = 12
	return c
}

func muted12(text string) *ui.Label {
	l := ui.Text(text, 12, ui.WeightNormal, ui.ToneMuted)
	l.Wrap, l.LineHeight = true, 1.6
	return l
}

// comboField is an <input list> converted by dropdowns.js: a field with a
// Show all choices button that lists the choices.
type comboField struct {
	ui.Node
	f       *ui.TextField
	b       *ibtn
	choices func() []string
}

func newCombo(value, placeholder string, choices func() []string) *comboField {
	c := &comboField{choices: choices}
	c.f = ui.NewTextField(placeholder, nil)
	c.f.SetValue(value)
	c.f.Trailing = 26
	c.b = newIbtn("chevron", "Show all choices", nil)
	c.b.Plain, c.b.Side, c.b.Glyph = true, 24, 13
	c.b.OnClick = func() {}
	c.Children = []ui.Widget{c.f, c.b}
	return c
}

func (c *comboField) Measure(x *ui.Ctx, a ui.Size) ui.Size { return ui.MeasureOf(x, c.f, a) }
func (c *comboField) Layout(x *ui.Ctx, r ui.Rect) {
	c.Bounds = r
	c.f.Layout(x, r)
	c.b.Layout(x, ui.Rect{X: r.Right() - 28, Y: r.Y + (r.H-24)/2, W: 24, H: 24})
	c.b.OnClick = func() {
		var items []ui.MenuItem
		for _, v := range c.choices() {
			v := v
			items = append(items, ui.MenuItem{Text: v, Checked: v == c.f.Value, Action: func() { c.f.SetValue(v) }})
		}
		if len(items) == 0 {
			items = []ui.MenuItem{{Text: "No folders yet", Disabled: true}}
		}
		ui.OpenMenu(x, c.f.Bounds, items, c.f.Bounds.W)
	}
}
func (c *comboField) Paint(x *ui.Ctx, cv ui.Canvas) { ui.PaintChildren(x, cv, &c.Node) }
func (c *comboField) Event(*ui.Ctx, *ui.Event) bool { return false }

func folderInput(value string, choices func() []string) (*comboField, *ui.Box) {
	c := newCombo(normalizeFolder(value), "Choose or create a folder", choices)
	help := ui.Text("Leave blank for Unfiled.", 12, ui.WeightNormal, ui.ToneMuted)
	b := ui.VBox(5, label12("Folder (optional)"), c, help)
	b.Align, b.Grow, b.Shrink = ui.AlignStretch, 1, true
	return c, b
}

// ---- editor ----

type macroEditor struct {
	m        *macroUI
	d        *ui.Dialog
	draft    macros.Definition
	mode     string
	bindings []macroBinding
	holder   *ui.Box
	err      errorBox

	name, tags, shortcut, desc, prompt, timeout, pacing *ui.TextField
	folder                                              *comboField
	fav, pager, wait                                    *ui.Checkbox
	commands                                            *ui.TextArea
	steps                                               []stepRow
	params                                              []paramRow
	paramBox                                            *ui.Box
	binds                                               []bindRow
	openVars, openTiming, openBind                      bool
}

type stepRow struct {
	on             *ui.Checkbox
	kind, key      *ui.Select
	text           *ui.TextArea
	delay, timeout *ui.TextField
}

type paramRow struct {
	label, def       *ui.TextField
	secret, required *ui.Checkbox
}

type bindRow struct {
	profile        string
	connect, recon *ui.Checkbox
}

func (m *macroUI) editor(def macros.Definition) {
	if m.w.x == nil {
		return
	}
	if def.ID == "" {
		def.ID = uid("")
	}
	e := &macroEditor{m: m, draft: jsonClone(def), mode: "commands", openVars: true}
	for _, s := range def.Steps {
		if s.Kind != "command" || s.Disabled {
			e.mode = "steps"
		}
	}
	e.err = newErrorBox()
	e.holder = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	e.build()
	title := "New macro"
	if def.Name != "" {
		title = "Edit macro: " + def.Name
	}
	e.d = ui.NewDialog(title, e.holder,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { e.d.Close() }),
		ui.NewButton("Save macro", "", ui.BtnPrimary, func() { e.save() }))
	e.d.Wide = true
	e.d.Show(m.w.x)
	m.w.x.Focus(e.name)
}

func (e *macroEditor) build() {
	m, d := e.m, e.draft
	e.name = ui.NewTextField("", nil)
	e.name.SetValue(d.Name)
	var folderBox *ui.Box
	e.folder, folderBox = folderInput(d.Folder, m.folders)
	e.tags = ui.NewTextField("", nil)
	e.tags.SetValue(strings.Join(d.Tags, ", "))
	e.shortcut = ui.NewTextField("Ctrl+Alt+1", nil)
	e.shortcut.SetValue(d.Shortcut)
	grid := &fracGrid{Node: ui.Node{Children: []ui.Widget{mfield("Name", e.name), folderBox, mfield("Tags, separated by commas", e.tags), mfield("Shortcut", e.shortcut)}}, cols: []float64{1, 1}, gapX: 12, gapY: 10}
	e.desc = ui.NewTextField("", nil)
	e.desc.SetValue(d.Description)
	e.fav = mcheck("Pin in Macros", d.Favorite)
	e.pager = mcheck("Automatically continue at --More-- prompts", d.AutoPager)
	pagerHint := ui.Text("Continues paged device output automatically.", 11, ui.WeightNormal, ui.ToneMuted)
	paging := ui.VBox(5, e.pager, pagerHint)
	paging.Align = ui.AlignStretch
	paging.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 6, Padding: ui.Sym(9, 10)}
	}
	cmdTab := newUnderTab("Commands", 13, 8, 14, ui.WeightNormal, func() { e.switchMode("commands") })
	stepTab := newUnderTab("Advanced steps", 13, 8, 14, ui.WeightNormal, func() { e.switchMode("steps") })
	cmdTab.Selected, stepTab.Selected = e.mode == "commands", e.mode == "steps"
	tabs := ui.HBox(4, cmdTab, stepTab)
	tabs.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	tabRow := &ui.Box{Node: ui.Node{Children: []ui.Widget{tabs}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	var stepsBody ui.Widget
	e.steps = nil
	if e.mode == "commands" {
		e.commands = ui.NewTextArea("show version\nshow interfaces", nil)
		e.commands.Mono, e.commands.Rows = true, 9
		var lines []string
		for _, s := range d.Steps {
			lines = append(lines, s.Text)
		}
		e.commands.SetValue(strings.Join(lines, "\n"))
		stepsBody = ui.VBox(12, mfield("Commands · one per line", e.commands), muted12("Each line sends Enter. Use {{host}}, {{username}}, {{session}}, or your own {{variable}}."))
	} else {
		e.commands = nil
		list := ui.VBox(10)
		list.Align = ui.AlignStretch
		for i, s := range d.Steps {
			list.Children = append(list.Children, e.stepCard(i, s))
		}
		add := newBtn("Add step", "plus", kindDefault, func() {
			e.read()
			e.draft.Steps = append(e.draft.Steps, macros.Step{ID: uid("step"), Kind: "command", Key: "Enter", DelayMs: 1000})
			e.rebuild()
		})
		stepsBody = ui.VBox(12, list, ui.HBox(0, add))
	}
	if b, ok := stepsBody.(*ui.Box); ok {
		b.Align = ui.AlignStretch
	}

	// Variables.
	e.paramBox = ui.VBox(0)
	e.paramBox.Align = ui.AlignStretch
	e.fillParams()
	detect := newBtn("Detect variables", "", kindDefault, func() {
		e.read()
		detectParameters(&e.draft)
		e.fillParams()
	})
	vars := ui.VBox(8, muted12("Built in: {{host}}, {{username}}, {{session}}. Secret values are prompted at run time and are never saved as defaults."), e.paramBox, ui.HBox(0, detect))
	vars.Align = ui.AlignStretch

	// Timing.
	e.wait = mcheck("Wait for the prompt after commands", d.WaitForPrompt)
	e.timeout = numField(int(math.Round(float64(d.TimeoutMs) / 1000)))
	e.pacing = numField(d.PacingMs)
	e.prompt = ui.NewTextField("", nil)
	e.prompt.SetValue(d.Prompt)
	tgrid := &fracGrid{Node: ui.Node{Children: []ui.Widget{e.wait, mfield("Timeout per step (seconds)", e.timeout), mfield("Delay between steps (milliseconds)", e.pacing)}}, cols: []float64{1, 1}, gapX: 12, gapY: 10}
	timing := ui.VBox(12, tgrid, mfield("Prompt pattern (regular expression)", e.prompt))
	timing.Align = ui.AlignStretch

	// Startup bindings.
	bindings := e.bindings
	if bindings == nil {
		for _, b := range m.library.Bindings {
			if b.MacroID == d.ID {
				bindings = append(bindings, b)
			}
		}
	}
	e.binds = nil
	bind := ui.VBox(0, muted12("Optional. A startup binding uses the saved parameter defaults. Macros with required secret values must be run manually."))
	bind.Align = ui.AlignStretch
	profiles := m.w.profiles()
	if len(profiles) == 0 {
		bind.Children = append(bind.Children, muted12("Create a saved session to use startup macros."))
	}
	for _, p := range profiles {
		var cur macroBinding
		for _, b := range bindings {
			if b.ProfileID == p.ID {
				cur = b
			}
		}
		r := bindRow{profile: p.ID, connect: mcheck("On connect", cur.OnConnect), recon: mcheck("On reconnect", cur.OnReconnect)}
		e.binds = append(e.binds, r)
		name := ui.Text(p.title(), 13, ui.WeightBold, ui.ToneText)
		name.Wrap, name.Grow, name.Shrink, name.MinW = true, 1, true, 130
		row := ui.HBox(12, name, r.connect, r.recon)
		row.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(8, 0)}
		}
		bind.Children = append(bind.Children, row)
	}

	section := func(title string, open *bool, body ui.Widget) ui.Widget {
		dd := ui.NewDisclosure(title, *open, body)
		dd.Gap = 9
		dd.OnToggle = func(v bool) { *open = v }
		box := &ui.Box{Node: ui.Node{Children: []ui.Widget{dd}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
		box.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Insets{Top: 10}}
		}
		return box
	}
	col := ui.VBox(12, e.err.Box, grid, mfield("Description", e.desc), e.fav, paging, tabRow, stepsBody,
		section("Variables", &e.openVars, vars),
		section("Timing and terminal behavior", &e.openTiming, timing),
		section("Run automatically for a saved session", &e.openBind, bind))
	col.Align = ui.AlignStretch
	e.holder.Children = []ui.Widget{col}
}

func (e *macroEditor) stepCard(i int, s macros.Step) ui.Widget {
	n := strconv.Itoa(i + 1)
	r := stepRow{on: mcheck("Step "+n, !s.Disabled)}
	r.kind = ui.NewSelect(stepKinds, s.Kind, func(string) { e.read(); e.rebuild() })
	r.kind.Grow, r.kind.Shrink, r.kind.MinW = 1, true, 80
	r.kind.Node.Label = "Step " + n + " type"
	up := miniIbtn("arrowUp", "Move step "+n+" up", 26, 26, 15, func() { e.moveStep(i, -1) })
	up.Disabled = i == 0
	down := miniIbtn("arrowDown", "Move step "+n+" down", 26, 26, 15, func() { e.moveStep(i, 1) })
	down.Disabled = i == len(e.draft.Steps)-1
	del := miniIbtn("trash", "Delete step "+n, 26, 26, 15, func() {
		e.read()
		e.draft.Steps = append(e.draft.Steps[:i:i], e.draft.Steps[i+1:]...)
		e.rebuild()
	})
	head := ui.HBox(6, r.on, r.kind, ui.HBox(4, up, down, del))
	card := ui.VBox(8, head)
	card.Align = ui.AlignStretch
	switch s.Kind {
	case "command", "text", "wait":
		ph := "Command or text"
		if s.Kind == "wait" {
			ph = "Text or regular expression to wait for"
		}
		r.text = ui.NewTextArea(ph, nil)
		r.text.Mono, r.text.Rows = true, 2
		r.text.SetValue(s.Text)
		card.Children = append(card.Children, r.text)
	case "key":
		var o []ui.Option
		for _, k := range stepKeys {
			o = append(o, ui.Option{Value: k, Text: k})
		}
		key := s.Key
		if key == "" {
			key = "Enter"
		}
		r.key = ui.NewSelect(o, key, nil)
		card.Children = append(card.Children, mfield("Key", r.key))
	case "delay":
		ms := s.DelayMs
		if ms == 0 {
			ms = 1000
		}
		r.delay = numField(ms)
		card.Children = append(card.Children, mfield("Delay (milliseconds)", r.delay))
	default:
		card.Children = append(card.Children, muted12("The run pauses here until you choose Resume or Step."))
	}
	if s.Kind == "command" {
		card.Children = append(card.Children, muted12("Each nonblank line becomes a separate command. Use Insert text to keep blank lines and literal text."))
	}
	if s.Kind == "wait" {
		t := s.TimeoutMs
		if t == 0 {
			t = e.draft.TimeoutMs
		}
		r.timeout = numField(t / 1000)
		card.Children = append(card.Children, mfield("Timeout (seconds)", r.timeout), muted12("Wait patterns use regular expressions. Escape punctuation to match it literally."))
	}
	e.steps = append(e.steps, r)
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 6, Padding: ui.Uniform(9)}
	}
	return card
}

func (e *macroEditor) moveStep(i, dir int) {
	e.read()
	j := i + dir
	if j >= 0 && j < len(e.draft.Steps) {
		e.draft.Steps[i], e.draft.Steps[j] = e.draft.Steps[j], e.draft.Steps[i]
	}
	e.rebuild()
}

func (e *macroEditor) fillParams() {
	e.params = nil
	ps := e.draft.Parameters
	if len(ps) == 0 {
		e.paramBox.Children = []ui.Widget{muted12("No custom variables detected.")}
		return
	}
	var rows []ui.Widget
	for i, p := range ps {
		i := i
		r := paramRow{label: ui.NewTextField("Prompt label", nil), def: ui.NewTextField("Default value", nil), secret: mcheck("Secret", p.Secret), required: mcheck("Required", p.Required)}
		lbl := p.Label
		if lbl == "" {
			lbl = p.Name
		}
		r.label.SetValue(lbl)
		r.label.Node.Label = "Label for " + p.Name
		r.def.Node.Label = "Default value for " + p.Name
		if p.Secret {
			r.def.Placeholder, r.def.Disabled = "Prompted each run", true
		} else {
			r.def.SetValue(p.DefaultValue)
		}
		r.secret.OnChange = func(v bool) {
			e.read()
			e.draft.Parameters[i].Secret = v
			if v {
				e.draft.Parameters[i].DefaultValue = ""
			}
			e.fillParams()
		}
		code := ui.Text("{{"+p.Name+"}}", 11, ui.WeightNormal, ui.ToneText)
		code.Mono, code.Wrap = true, true
		g := &fracGrid{Node: ui.Node{Children: []ui.Widget{code, r.label, r.def, r.secret, r.required}}, cols: []float64{0.65, 1, 1, 0, 0}, gapX: 7}
		rows = append(rows, &ui.Box{Node: ui.Node{Children: []ui.Widget{g}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(7, 0)}})
		e.params = append(e.params, r)
	}
	e.paramBox.Children = rows
}

func (e *macroEditor) rebuild() {
	e.build()
	if e.m.w.x != nil {
		e.m.w.x.Invalidate()
	}
}

func (e *macroEditor) switchMode(mode string) {
	e.read()
	if mode == "commands" {
		for _, s := range e.draft.Steps {
			if s.Kind != "command" || s.Disabled {
				e.err.show("This macro contains advanced steps. Keep using Advanced steps to preserve them.")
				return
			}
		}
	}
	e.mode = mode
	e.rebuild()
}

// read copies the form into the draft (readEditor).
func (e *macroEditor) read() {
	d := &e.draft
	d.Name, d.Description, d.Shortcut, d.Prompt = e.name.Value, e.desc.Value, e.shortcut.Value, e.prompt.Value
	d.Folder = e.folder.f.Value
	d.Tags = []string{}
	for _, t := range strings.Split(e.tags.Value, ",") {
		if t = strings.TrimSpace(t); t != "" {
			d.Tags = append(d.Tags, t)
		}
	}
	d.Favorite, d.WaitForPrompt, d.AutoPager = e.fav.Checked, e.wait.Checked, e.pager.Checked
	if v, err := strconv.ParseFloat(strings.TrimSpace(e.timeout.Value), 64); err == nil {
		d.TimeoutMs = int(v * 1000)
	}
	if v, err := strconv.Atoi(strings.TrimSpace(e.pacing.Value)); err == nil {
		d.PacingMs = v
	}
	if e.mode == "commands" && e.commands != nil {
		d.Steps = macros.FromCommands(e.commands.Value)
	} else {
		for i, r := range e.steps {
			if i >= len(d.Steps) {
				break
			}
			s := &d.Steps[i]
			s.Disabled = !r.on.Checked
			s.Kind = r.kind.Value
			if r.text != nil {
				s.Text = r.text.Value
			}
			if r.key != nil {
				s.Key = r.key.Value
			}
			if r.delay != nil {
				s.DelayMs, _ = strconv.Atoi(strings.TrimSpace(r.delay.Value))
			}
			if r.timeout != nil {
				if v, err := strconv.ParseFloat(strings.TrimSpace(r.timeout.Value), 64); err == nil {
					s.TimeoutMs = int(v * 1000)
				}
			}
		}
	}
	for i, r := range e.params {
		if i >= len(d.Parameters) {
			break
		}
		p := &d.Parameters[i]
		p.Label, p.Secret, p.Required = r.label.Value, r.secret.Checked, r.required.Checked
		if p.Secret {
			p.DefaultValue = ""
		} else {
			p.DefaultValue = r.def.Value
		}
	}
	e.bindings = []macroBinding{}
	for _, b := range e.binds {
		if b.connect.Checked || b.recon.Checked {
			e.bindings = append(e.bindings, macroBinding{ProfileID: b.profile, MacroID: d.ID, OnConnect: b.connect.Checked, OnReconnect: b.recon.Checked})
		}
	}
}

func (e *macroEditor) save() {
	m := e.m
	e.read()
	d := e.draft
	detectParameters(&d)
	sc, err := checkShortcut(d.Shortcut)
	if err != nil {
		e.err.show(err.Error())
		return
	}
	d.Shortcut = sc
	for _, x := range m.library.Macros {
		if x.ID != d.ID && sc != "" && strings.EqualFold(x.Shortcut, sc) {
			e.err.show("Another macro already uses that shortcut.")
			return
		}
	}
	d.Folder = normalizeFolder(d.Folder)
	clean, err := macros.Validate(d)
	if err != nil {
		e.err.show(err.Error())
		return
	}
	var bindings []macroBinding
	for _, b := range m.library.Bindings {
		if b.MacroID != d.ID {
			bindings = append(bindings, b)
		}
	}
	if len(e.bindings) > 0 {
		for _, p := range clean.Parameters {
			if p.Secret && p.Required || p.Required && p.DefaultValue == "" {
				e.err.show("Automatic runs need defaults for every required variable and cannot require a secret.")
				return
			}
		}
		bindings = append(bindings, e.bindings...)
	}
	var list []macros.Definition
	for _, x := range m.library.Macros {
		if x.ID != d.ID {
			list = append(list, x)
		}
	}
	list = append(list, clean)
	next := m.library
	next.Macros, next.Bindings = list, bindings
	m.store(next, func(err error) {
		if err != nil {
			e.err.show(err.Error())
			return
		}
		e.d.Close()
		m.w.shell.Toast("Macro saved.", "")
	})
}

// ---- preview and run ----

type macroPreview struct {
	m        *macroUI
	d        *ui.Dialog
	macro    macros.Definition
	targets  []macros.Target
	policy   string
	values   map[string]string
	err      errorBox
	fields   map[string]*ui.TextField
	pager    *ui.Checkbox
	confirm  *ui.Checkbox
	expanded *ui.Box
	running  bool
}

func (m *macroUI) preview(def macros.Definition, force bool) {
	clean, err := macros.Validate(def)
	if err != nil {
		m.w.toast(err.Error())
		return
	}
	ts := append([]macros.Target(nil), m.chosen()...)
	if len(ts) == 0 {
		m.w.toast("Choose at least one connected terminal.")
		return
	}
	policy := m.w.store().String("terminalMacroConfirmation", "always")
	p := &macroPreview{m: m, macro: clean, targets: ts, policy: policy, values: defaultValues(clean)}
	if !force && !needsValues(clean) && (policy == "never" || policy == "multiple" && len(ts) == 1) {
		p.run(false)
		return
	}
	p.show()
}

func (p *macroPreview) show() {
	m := p.m
	if m.w.x == nil {
		return
	}
	p.err = newErrorBox()
	n := plural(len(p.targets), "terminal", "terminals")
	head := ui.HBox(6, ui.Text(n, 13, ui.WeightBold, ui.ToneText), targetsChips(p.targets))
	head.Wrap = true
	p.pager = mcheck("Automatically continue at --More-- prompts", p.macro.AutoPager)
	pagerBox := ui.VBox(4, p.pager, ui.Text("Continues paged device output automatically. Applies to this run.", 11, ui.WeightNormal, ui.ToneMuted))
	pagerBox.Align = ui.AlignStretch
	pagerBox.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 5, Padding: ui.Sym(8, 10)}
	}
	p.confirm = mcheck("Show this confirmation before running", p.policy != "never")
	confirmHint := ui.Text("Applies after you choose Run. Required variable values will still be requested when this is off.", 11, ui.WeightNormal, ui.ToneMuted)
	confirmHint.Wrap = true
	kids := []ui.Widget{p.err.Box, head, muted12("These terminals are fixed for this run. Changing the active pane will not change the targets."), pagerBox, ui.VBox(2, p.confirm, confirmHint)}
	p.fields = map[string]*ui.TextField{}
	if len(p.macro.Parameters) > 0 {
		var cells []ui.Widget
		for _, prm := range p.macro.Parameters {
			name := prm.Name
			f := ui.NewTextField("", func(v string) { p.values[name] = v; p.fillExpansion() })
			f.Password = prm.Secret
			f.SetValue(p.values[name])
			label := prm.Label
			if label == "" {
				label = name
			}
			if prm.Required {
				label += " *"
			}
			p.fields[name] = f
			cells = append(cells, mfield(label, f))
		}
		cols := []float64{1, 1, 1}
		kids = append(kids, &fracGrid{Node: ui.Node{Children: cells}, cols: cols, gapX: 10, gapY: 10})
	}
	p.expanded = ui.VBox(0)
	p.expanded.Align = ui.AlignStretch
	p.fillExpansion()
	kids = append(kids, p.expanded)
	body := ui.VBox(12, kids...)
	body.Align = ui.AlignStretch
	p.d = ui.NewDialog("Run macro: "+p.macro.Name, body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { p.d.Close() }),
		ui.NewButton("Run on "+n, "", ui.BtnPrimary, func() { p.run(true) }))
	p.d.Wide = true
	p.d.Show(m.w.x)
	for _, prm := range p.macro.Parameters {
		if f := p.fields[prm.Name]; f != nil && f.Value == "" {
			m.w.x.Focus(f)
			break
		}
	}
}

func (p *macroPreview) fillExpansion() {
	var kids []ui.Widget
	for i, t := range p.targets {
		list := ui.VBox(0)
		list.Align = ui.AlignStretch
		for j, item := range expandSteps(p.macro, t, p.values) {
			num := ui.Text(strconv.Itoa(j+1)+".", 12, ui.WeightNormal, ui.ToneText)
			num.FixedW = 25
			pre := ui.Text(item[1], 12, ui.WeightNormal, ui.ToneText)
			pre.Mono, pre.Wrap = true, true
			preBox := &ui.Box{Node: ui.Node{Children: []ui.Widget{pre}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
			preBox.StyleFn = func(x *ui.Ctx) ui.Style {
				return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 4, Padding: ui.Sym(7, 9)}
			}
			col := ui.VBox(4, ui.Text(item[0], 11, ui.WeightNormal, ui.ToneMuted), preBox)
			col.Align, col.Grow, col.Shrink = ui.AlignStretch, 1, true
			row := ui.HBox(0, num, col)
			row.Align = ui.AlignStart
			row.Style.Padding = ui.Sym(6, 0)
			list.Children = append(list.Children, row)
		}
		dd := ui.NewDisclosure(targetName(t)+" · "+plural(enabledSteps(p.macro), "steps", "steps"), i == 0, list)
		box := &ui.Box{Node: ui.Node{Children: []ui.Widget{dd}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
		box.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Sym(9, 0)}
		}
		kids = append(kids, box)
	}
	p.expanded.Children = kids
	if p.m.w.x != nil {
		p.m.w.x.Invalidate()
	}
}

// expandSteps is expandedSteps: each enabled step's kind and detail, secrets masked.
func expandSteps(d macros.Definition, t macros.Target, values map[string]string) [][2]string {
	resolved := map[string]string{}
	for k, v := range values {
		resolved[k] = v
	}
	resolved["host"], resolved["username"], resolved["session"] = t.Host, t.Username, targetName(t)
	for _, p := range d.Parameters {
		if p.Secret {
			resolved[p.Name] = "••••••"
		}
	}
	var out [][2]string
	for _, s := range d.Steps {
		if s.Disabled {
			continue
		}
		detail := ""
		switch s.Kind {
		case "command", "text", "wait":
			if v, err := macros.Expand(s.Text, resolved); err == nil {
				detail = v
			} else {
				detail = s.Text
			}
		case "key":
			detail = s.Key
		case "delay":
			detail = strconv.Itoa(s.DelayMs) + " ms"
		default:
			detail = "Resume to continue"
		}
		out = append(out, [2]string{kindText(s.Kind), detail})
	}
	return out
}

func (p *macroPreview) run(fromDialog bool) {
	m := p.m
	if p.running {
		return
	}
	for _, prm := range p.macro.Parameters {
		if prm.Required && p.values[prm.Name] == "" {
			label := prm.Label
			if label == "" {
				label = prm.Name
			}
			p.fail("Enter " + label + ".")
			return
		}
	}
	nextPolicy := ""
	if fromDialog {
		if p.confirm.Checked {
			nextPolicy = "always"
			if p.policy == "multiple" {
				nextPolicy = "multiple"
			}
		} else {
			nextPolicy = "never"
		}
		p.macro.AutoPager = p.pager.Checked
	}
	for _, t := range p.targets {
		if s := m.w.sessions[t.ID]; s != nil {
			s.view.ScrollToBottom()
		}
	}
	p.running = true
	req := macros.StartRequest{Macro: p.macro, Targets: refs(p.targets), Values: p.values}
	app.Go(m.w.shell, func() (macros.Run, error) {
		return m.w.api.startMacro(context.Background(), req)
	}, func(run macros.Run, err error) {
		p.running = false
		if err != nil {
			p.fail(err.Error())
			return
		}
		if nextPolicy != "" && m.w.store().String("terminalMacroConfirmation", "always") != nextPolicy {
			_ = m.w.store().Set("terminalMacroConfirmation", nextPolicy)
		}
		p.values = map[string]string{}
		m.putRun(run)
		if p.d != nil {
			p.d.Close()
		}
		m.render()
		m.schedule()
		m.w.shell.Toast("Macro started on "+plural(len(p.targets), "terminal", "terminals")+".", "")
	})
}

func (p *macroPreview) fail(msg string) {
	if p.d != nil {
		p.err.show(msg)
		if p.m.w.x != nil {
			p.m.w.x.Invalidate()
		}
		return
	}
	p.m.w.toast(msg)
}

// ---- runs ----

func (m *macroUI) control(id, action string) {
	app.Go(m.w.shell, func() (macros.Run, error) {
		return m.w.api.controlRun(context.Background(), id, action)
	}, func(run macros.Run, err error) {
		if err != nil {
			m.w.toast(err.Error())
			return
		}
		for i := range m.runs {
			if m.runs[i].ID == id {
				m.runs[i] = run
			}
		}
		m.renderRuns()
		m.schedule()
	})
}

func (m *macroUI) clearRuns(id string) {
	if m.clearing {
		return
	}
	if id != "" {
		for _, r := range m.runs {
			if r.ID == id && runActive(r) {
				return
			}
		}
	}
	m.clearing = true
	m.renderRuns()
	app.Go(m.w.shell, func() ([]string, error) {
		return m.w.api.clearRuns(context.Background(), id)
	}, func(ids []string, err error) {
		m.clearing = false
		if err != nil {
			m.w.toast(err.Error())
			m.renderRuns()
			return
		}
		m.epoch++
		gone := map[string]bool{}
		for _, x := range ids {
			gone[x] = true
			if m.result.run == x {
				m.result.set("", "", false)
			}
		}
		var keep []macros.Run
		for _, r := range m.runs {
			if !gone[r.ID] {
				keep = append(keep, r)
			}
		}
		m.runs = keep
		switch len(ids) {
		case 0:
			m.w.shell.Toast("No finished runs to clear.", "")
		case 1:
			m.w.shell.Toast("Run cleared.", "")
		default:
			m.w.shell.Toast(strconv.Itoa(len(ids))+" runs cleared.", "")
		}
		m.renderRuns()
	})
}

func (m *macroUI) showOutput(id, sessionID string) {
	var run *macros.Run
	for i := range m.runs {
		if m.runs[i].ID == id {
			run = &m.runs[i]
		}
	}
	if run == nil || m.w.x == nil {
		return
	}
	opts := []ui.Option{{Value: "", Text: "All run terminals"}}
	for _, t := range run.Targets {
		l := t.Label
		if l == "" {
			l = t.ID
		}
		opts = append(opts, ui.Option{Value: t.ID, Text: l})
	}
	errB := newErrorBox()
	area := ui.NewTextArea("Loading complete run output…", nil)
	area.Mono, area.ReadOnly, area.FixedH = true, true, 280
	area.Node.Label = "Complete macro output"
	text := ""
	var load func(sid string)
	sel := ui.NewSelect(opts, sessionID, func(v string) { load(v) })
	load = func(sid string) {
		area.SetValue("")
		app.Go(m.w.shell, func() (string, error) {
			return m.w.api.runOutput(context.Background(), id, sid)
		}, func(v string, err error) {
			if sel.Value != sid {
				return
			}
			if err != nil {
				errB.show(err.Error())
				return
			}
			text = v
			area.SetValue(v)
			area.Select(0, 0)
		})
	}
	body := ui.VBox(12, mfield("Terminal", sel), errB.Box, area)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	d = ui.NewDialog("Macro output: "+run.Name, body,
		ui.NewButton("Select all", "", ui.BtnGhost, func() { area.Select(0, len([]rune(area.Value))); m.w.x.Focus(area) }),
		ui.NewButton("Copy", "", ui.BtnGhost, func() {
			if m.w.x.Host != nil {
				m.w.x.Host.SetClipboardText(area.Value)
				m.w.shell.Toast("Macro output copied.", "")
			}
		}),
		ui.NewButton("Export output", "", ui.BtnGhost, func() {
			app.SaveFile(m.w.shell, "Export output", "macro-output-"+id+".txt", "Text files", "txt", func(path string) {
				if path == "" {
					return
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					errB.show(err.Error())
				}
			})
		}),
		ui.NewButton("Close", "", ui.BtnGhost, func() { d.Close() }))
	d.Wide = true
	d.Show(m.w.x)
	load(sessionID)
}

// ---- library actions ----

func (m *macroUI) moveFolder(id string) {
	d := m.find(id)
	if d == nil || m.w.x == nil {
		return
	}
	rev := m.library.Revision
	errB := newErrorBox()
	combo, box := folderInput(d.Folder, m.folders)
	intro := ui.HBox(0, ui.Text("Choose a folder for ", 13, ui.WeightNormal, ui.ToneText), ui.Text(d.Name, 13, ui.WeightBold, ui.ToneText), ui.Text(".", 13, ui.WeightNormal, ui.ToneText))
	body := ui.VBox(12, errB.Box, intro, box)
	body.Align = ui.AlignStretch
	var dlg *ui.Dialog
	saving := false
	confirm := func() {
		if saving {
			return
		}
		if rev != m.library.Revision || m.find(id) == nil {
			errB.show("The macro library changed. Reopen Move to folder and try again.")
			return
		}
		folder := normalizeFolder(combo.f.Value)
		next := m.library
		next.Macros = append([]macros.Definition(nil), m.library.Macros...)
		for i := range next.Macros {
			if next.Macros[i].ID == id {
				next.Macros[i].Folder = folder
			}
		}
		saving = true
		m.store(next, func(err error) {
			saving = false
			if err != nil {
				errB.show(err.Error())
				return
			}
			dlg.Close()
			if folder != "" {
				m.w.shell.Toast("Macro moved to "+folder+".", "")
			} else {
				m.w.shell.Toast("Macro moved to Unfiled.", "")
			}
		})
	}
	combo.f.OnEnter = confirm
	dlg = ui.NewDialog("Move macro to folder", body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }),
		ui.NewButton("Move", "", ui.BtnPrimary, confirm))
	dlg.Show(m.w.x)
	m.w.x.Focus(combo.f)
}

func (m *macroUI) remove(id string, confirmed bool) {
	d := m.find(id)
	if d == nil {
		return
	}
	if !confirmed && m.w.store().Bool("terminalSessionConfirmDelete", true) && m.w.x != nil {
		var dlg *ui.Dialog
		body := ui.VBox(12, ui.HBox(0, ui.Text("Delete ", 13, ui.WeightNormal, ui.ToneText), ui.Text(d.Name, 13, ui.WeightBold, ui.ToneText), ui.Text(" from the shared macro library?", 13, ui.WeightNormal, ui.ToneText)), muted12("Existing run output will remain available."))
		dlg = ui.NewDialog("Delete macro?", body,
			ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }),
			ui.NewButton("Delete", "", ui.BtnDanger, func() { dlg.Close(); m.remove(id, true) }))
		dlg.Wide = true
		dlg.Show(m.w.x)
		return
	}
	next := m.library
	next.Macros, next.Bindings = nil, nil
	for _, x := range m.library.Macros {
		if x.ID != id {
			next.Macros = append(next.Macros, x)
		}
	}
	for _, b := range m.library.Bindings {
		if b.MacroID != id {
			next.Bindings = append(next.Bindings, b)
		}
	}
	m.store(next, func(err error) {
		if err != nil {
			m.w.toast(err.Error())
			return
		}
		m.w.shell.Toast("Macro deleted.", "")
	})
}

var exportName = regexp.MustCompile(`[^\w.-]+`)

func (m *macroUI) export(list []macros.Definition) {
	ids := map[string]bool{}
	for _, d := range list {
		ids[d.ID] = true
	}
	data := struct {
		Format   string              `json:"format"`
		Version  int                 `json:"version"`
		Macros   []macros.Definition `json:"macros"`
		Bindings []macroBinding      `json:"bindings"`
	}{"network-toolkit-macros", 1, list, []macroBinding{}}
	if data.Macros == nil {
		data.Macros = []macros.Definition{}
	}
	for _, b := range m.library.Bindings {
		if ids[b.MacroID] {
			data.Bindings = append(data.Bindings, b)
		}
	}
	raw, _ := json.MarshalIndent(data, "", "  ")
	name := "network-toolkit-macros"
	if len(list) == 1 {
		name = exportName.ReplaceAllString(list[0].Name, "-")
	}
	app.SaveFile(m.w.shell, "Export macros", name+".json", "Macro JSON", "json", func(path string) {
		if path == "" {
			return
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			m.w.toast(err.Error())
		}
	})
}

func (m *macroUI) importDialog() {
	if m.w.x == nil {
		return
	}
	errB := newErrorBox()
	path := ""
	pathL := ui.Text("No file chosen", 12, ui.WeightNormal, ui.ToneMuted)
	choose := newBtn("Choose file…", "", kindDefault, func() {
		app.OpenFile(m.w.shell, "Import macros", []app.FileFilter{{Label: "Macro JSON", Pattern: "*.json"}}, func(p string) {
			if p != "" {
				path, pathL.Text = p, p
				if m.w.x != nil {
					m.w.x.Invalidate()
				}
			}
		})
	})
	body := ui.VBox(12,
		ui.Text("Import a Network Toolkit macro JSON file. Existing macros are kept; imported macros receive new IDs.", 13, ui.WeightNormal, ui.ToneText),
		muted12("Choose shortcuts and startup bindings after importing. Imported macros run when you choose them."),
		mfield("Macro JSON file", ui.HBox(8, choose, pathL)), errB.Box)
	body.Align = ui.AlignStretch
	for _, c := range body.Children[:1] {
		c.(*ui.Label).Wrap = true
	}
	var dlg *ui.Dialog
	dlg = ui.NewDialog("Import macros", body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }),
		ui.NewButton("Import", "", ui.BtnPrimary, func() {
			list, err := readMacroFile(path)
			if err != nil {
				errB.show(err.Error())
				return
			}
			next := m.library
			next.Macros = append(append([]macros.Definition(nil), m.library.Macros...), list...)
			m.store(next, func(err error) {
				if err != nil {
					errB.show(err.Error())
					return
				}
				dlg.Close()
				m.w.shell.Toast("Imported "+plural(len(list), "macro", "macros")+".", "")
			})
		}))
	dlg.Wide = true
	dlg.Show(m.w.x)
}

// readMacroFile reads an export (or a bare list) and gives each macro a new ID.
func readMacroFile(path string) ([]macros.Definition, error) {
	if path == "" {
		return nil, errors.New("Choose a macro JSON file.")
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > 4<<20 {
		return nil, errors.New("The file is larger than the 4 MiB macro library limit.")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var items []macros.Definition
	if err := json.Unmarshal(raw, &items); err != nil {
		var wrapped struct {
			Macros []macros.Definition `json:"macros"`
		}
		if err := json.Unmarshal(raw, &wrapped); err != nil {
			return nil, err
		}
		items = wrapped.Macros
	}
	if len(items) == 0 {
		return nil, errors.New("The file does not contain any macros.")
	}
	out := make([]macros.Definition, 0, len(items))
	for _, it := range items {
		it.ID, it.Shortcut = uid(""), ""
		v, err := macros.Validate(it)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
