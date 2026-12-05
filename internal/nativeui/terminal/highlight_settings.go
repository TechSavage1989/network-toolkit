package terminal

// The Appearance tab's highlighting part (terminal-appearance.js mount and
// terminal-syntax-ui.js controlHTML): the Syntax highlighting picker, the
// live preview, the colour legend, the prompt and Universal options, the
// local shell colours, the console colour palette and Reset appearance.

import (
	"encoding/json"
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/terminal/highlight"
)

// styledRun is a piece of a code line with its highlight.
type styledRun struct {
	text   string
	color  ui.Color // zero: the block's text colour
	bg     ui.Color
	uStyle string
	uWidth float64
}

// codeBlock is a <pre> in the terminal's font: lines of styled runs.
type codeBlock struct {
	ui.Node
	lines   func(x *ui.Ctx) [][]styledRun
	font    func(x *ui.Ctx) ui.Font
	bg, fg  func(x *ui.Ctx) ui.Color
	lineH   func(x *ui.Ctx) float64
	pad     ui.Insets
	border  bool
	radius  float64
	borderC func(x *ui.Ctx) ui.Color
}

func (b *codeBlock) Measure(x *ui.Ctx, s ui.Size) ui.Size {
	n := float64(len(b.lines(x)))
	return ui.Size{W: s.W, H: math.Ceil(b.pad.Top + b.pad.Bottom + n*b.lineH(x))}
}
func (b *codeBlock) Layout(_ *ui.Ctx, r ui.Rect)   { b.Bounds = r }
func (b *codeBlock) Event(*ui.Ctx, *ui.Event) bool { return false }
func (b *codeBlock) Paint(x *ui.Ctx, c ui.Canvas) {
	r := b.Bounds
	if b.radius > 0 {
		c.FillRoundRect(r, b.radius, b.bg(x))
	} else {
		c.FillRect(r, b.bg(x))
	}
	if b.border {
		c.StrokeRoundRect(r, b.radius, 1, b.borderC(x))
	}
	c.PushClip(r)
	defer c.PopClip()
	f := b.font(x)
	lh := b.lineH(x)
	y := r.Y + b.pad.Top
	for _, line := range b.lines(x) {
		px := r.X + b.pad.Left
		ty := y + (lh-ui.LineHeight(f))/2
		for _, run := range line {
			w := x.Measure(f, run.text).W
			if run.bg.A != 0 {
				c.FillRect(ui.Rect{X: px, Y: y, W: w, H: lh}, run.bg)
			}
			col := run.color
			if col.A == 0 {
				col = b.fg(x)
			}
			c.Text(f, col, px, ty, run.text)
			if run.uStyle != "" && run.uWidth > 0 {
				paintUnderline(c, px, px+w, y+lh+run.uWidth, run.uStyle, run.uWidth, col)
			}
			px += w
		}
		y += lh
	}
}

// previewLines are the page's PREVIEW_LINES.
var previewLines = []string{"router# show interfaces", "wan1  static  192.0.2.1  up  physical", "Gi1/0/2  down  No link", "192.168.10.1/24  00:11:22:33:44:55", "set allowaccess ssh https", "set mtu 1500", `set description "Router uplink"`, "Warning: pending link check", `Nov  7 10:00:01 ERROR copy to \\nas\cfg failed`, `Copyright 2017–2026 Example Vendor. User "admin" has logged in.`, "https://support.example.invalid"}

// styled splits a line into runs by its highlights, coloured as the console does.
func styled(text string, hits []highlight.Hit, view *View) []styledRun {
	r := []rune(text)
	var out []styledRun
	last := 0
	for _, h := range hits {
		if h.Start < last {
			continue
		}
		out = append(out, styledRun{text: string(r[last:h.Start])})
		run := styledRun{text: string(r[h.Start:h.End]), color: view.Coloring.Colors[h.Kind]}
		if s, w, ok := view.underline(h.Kind); ok {
			run.uStyle, run.uWidth = s, w
		}
		out = append(out, run)
		last = h.End
	}
	return append(out, styledRun{text: string(r[last:])})
}

// syntaxProfiles are the Syntax highlighting choices in the page's order.
func (w *Workspace) syntaxProfiles() []ui.Option {
	var raw json.RawMessage
	w.store().Get("terminalSyntax", &raw)
	p := highlight.ReadPreferences(raw)
	o := []ui.Option{{Value: "none", Text: "None"}, {Value: "smart", Text: "Universal (devices, servers and logs)"}}
	for _, s := range highlight.BuiltIn {
		o = append(o, ui.Option{Value: s.ID, Text: s.Name})
	}
	for _, s := range p.Custom {
		o = append(o, ui.Option{Value: s.ID, Text: s.Name})
	}
	return o
}

func (w *Workspace) syntaxPrefs() highlight.Preferences {
	var raw json.RawMessage
	w.store().Get("terminalSyntax", &raw)
	return highlight.ReadPreferences(raw)
}

// currentProfile is the picker's value: none when highlighting is off.
func (w *Workspace) currentProfile() string {
	if !w.store().Bool("terminalHighlight", true) {
		return "none"
	}
	return w.syntaxPrefs().Active
}

// chooseProfile is terminal-syntax-ui.js choose().
func (w *Workspace) chooseProfile(value string) {
	if value == "none" {
		_ = w.store().Set("terminalHighlight", false)
	} else {
		p := w.syntaxPrefs()
		if value != "smart" && p.Find(value) == nil {
			return
		}
		w.setSyntax(func(m map[string]json.RawMessage) { b, _ := json.Marshal(value); m["active"] = b })
		_ = w.store().Set("terminalHighlight", true)
	}
	w.restyle()
	w.sync()
}

// setSyntax changes terminalSyntax and keeps members the page saved.
func (w *Workspace) setSyntax(fn func(map[string]json.RawMessage)) {
	raw := map[string]json.RawMessage{}
	w.store().Get("terminalSyntax", &raw)
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}
	fn(raw)
	_ = w.store().Set("terminalSyntax", raw)
}

// highlightStatus is #terminalHighlightStatus.
func (w *Workspace) highlightStatus() string {
	if !w.store().Bool("terminalHighlight", true) {
		return "Off"
	}
	if s := w.sessions[w.active]; s != nil && s.view != nil {
		if s.view.Emu.AltScreen() {
			return "Paused in full-screen apps"
		}
		return "On"
	}
	return "Ready"
}

// legendItem is one chip of the colour legend.
type legendItem struct {
	kind, label string
	color       ui.Color
	style       string
	width       float64
}

// legend is NTTerminalHighlight.legend for the current profile (device sessions).
func (w *Workspace) legend(c Coloring) []legendItem {
	var out []legendItem
	if c.Ruleset != nil {
		p := w.syntaxPrefs()
		set := p.Find(p.Active)
		for _, item := range highlight.RuleLegend(set) {
			li := legendItem{kind: "syn-" + item.Color, label: item.Note, color: c.Colors["syn-"+item.Color]}
			if item.Color == "underline" {
				li.style, li.width = "solid", 1
			}
			out = append(out, li)
		}
		mode := c.Options.Prompt
		if !c.Options.NoPromptRule && mode != "off" || mode == "always" {
			label := "Device prompt name"
			if !c.Options.NoPromptRule && mode != "off" {
				label = "Device prompts"
			}
			out = append(out, legendItem{kind: "prompt", label: label, color: c.Colors["prompt"]})
		}
		return out
	}
	mode := c.Options.Prompt
	for _, k := range highlight.Kinds {
		kind := k[0]
		if kind == "prompt" {
			if !(mode == "always" || mode != "off" && c.Rules.On("prompt")) {
				continue
			}
		} else if !c.Rules.On(kind) {
			continue
		}
		li := legendItem{kind: kind, label: k[1], color: c.Colors[kind]}
		lined := c.Underlines
		if kind == "url" {
			lined = c.LinkUnderlines
		}
		if lined {
			m := highlight.Marks[kind]
			li.style, li.width = m.Style, float64(m.Width)
		}
		out = append(out, li)
	}
	return out
}

// chip is a legend button: coloured text with its underline.
type chip struct {
	ui.Node
	item    legendItem
	onClick func()
}

func (c *chip) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(11.5, ui.WeightNormal) }
func (c *chip) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(12 + x.Measure(c.font(x), c.item.label).W), H: 22.3 + c.item.width}
}
func (c *chip) Layout(_ *ui.Ctx, r ui.Rect) { c.Bounds = r }
func (c *chip) Paint(x *ui.Ctx, cv ui.Canvas) {
	r := c.Bounds
	if x.Hovered(c) {
		cv.FillRoundRect(r, 4, x.Theme.Hover)
	}
	f := c.font(x)
	cv.Text(f, c.item.color, r.X+6, r.Y+2+(17.25-ui.LineHeight(f))/2, c.item.label)
	if c.item.width > 0 {
		paintUnderline(cv, r.X+2, r.Right()-2, r.Bottom(), c.item.style, c.item.width, c.item.color)
	}
	if x.Focused(c) {
		ring(cv, x, r)
	}
}
func (c *chip) Event(x *ui.Ctx, e *ui.Event) bool { return click(x, e, &c.Node, c.onClick) }

func newChip(item legendItem, fn func()) *chip {
	c := &chip{item: item, onClick: fn}
	c.Focusable, c.Cursor, c.Label, c.Tooltip = true, ui.CursorHand, item.label, "Change the "+item.label+" color"
	return c
}

// colorButton is .ntk-color-trigger: a chip of the colour and its hex code.
type colorButton struct {
	ui.Node
	value   func() string
	onClick func()
}

func (b *colorButton) Measure(x *ui.Ctx, _ ui.Size) ui.Size { return ui.Size{W: 101.4, H: 34} }
func (b *colorButton) Layout(_ *ui.Ctx, r ui.Rect)          { b.Bounds = r }
func (b *colorButton) Paint(x *ui.Ctx, cv ui.Canvas) {
	r := b.Bounds
	t := x.Theme
	bg := t.Input
	if x.Hovered(b) && !b.Disabled {
		bg = t.Hover
	}
	cv.FillRoundRect(r, 7, bg)
	cv.StrokeRoundRect(r, 7, 1, t.Border)
	v := b.value()
	col, _ := ui.ParseHex(v)
	sw := ui.Rect{X: r.X + 8, Y: r.Y + 5, W: 30, H: 24}
	cv.FillRoundRect(sw, 5, col)
	cv.StrokeRoundRect(sw, 5, 1, t.Border)
	f := ui.Font{Family: "Consolas", Size: 11}
	fg := t.Text
	if b.Disabled {
		fg = t.Faint
	}
	ui.TextCentered(cv, f, fg, sw.Right()+9, r, v)
	if x.Focused(b) {
		ring(cv, x, r)
	}
}
func (b *colorButton) Event(x *ui.Ctx, e *ui.Event) bool {
	if b.Disabled {
		return false
	}
	return click(x, e, &b.Node, b.onClick)
}

func newColorButton(label string, value func() string, fn func()) *colorButton {
	b := &colorButton{value: value, onClick: fn}
	b.Focusable, b.Cursor, b.Label = true, ui.CursorHand, "Choose "+label+" color"
	return b
}

// pickColor asks for a colour (#rrggbb). Reset, when given, removes the choice.
func (w *Workspace) pickColor(title, current string, set func(string), reset func()) {
	if w.x == nil {
		return
	}
	field := ui.NewTextField("#rrggbb", nil)
	field.Mono = true
	field.SetValue(current)
	errText := ui.Text("", 11, ui.WeightNormal, ui.ToneBad)
	swatch := &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		col, err := ui.ParseHex(strings.TrimSpace(field.Value))
		if err == nil {
			c.FillRoundRect(r, 6, col)
		}
		c.StrokeRoundRect(r, 6, 1, x.Theme.Border)
	}}
	swatch.FixedW, swatch.FixedH = 38, 38
	var d *ui.Dialog
	apply := func() {
		v := strings.ToLower(strings.TrimSpace(field.Value))
		if _, err := ui.ParseHex(v); err != nil || len(v) != 7 || !strings.HasPrefix(v, "#") {
			errText.Text = "Enter a color as #rrggbb."
			w.x.Invalidate()
			return
		}
		set(v)
		d.Close()
	}
	field.OnEnter = apply
	buttons := []ui.Widget{}
	if reset != nil {
		buttons = append(buttons, ui.NewButton("Use the default", "", ui.BtnGhost, func() { reset(); d.Close() }))
	}
	buttons = append(buttons, ui.NewButton("Cancel", "", ui.BtnDefault, func() { d.Close() }), ui.NewButton("Apply", "", ui.BtnPrimary, apply))
	row := ui.HBox(10, swatch, field)
	field.Grow = 1
	body := ui.VBox(10, row, errText)
	body.Align = ui.AlignStretch
	d = ui.NewDialog(title, body, buttons...)
	d.Show(w.x)
	w.x.Focus(field)
}

// editAppearance changes terminalAppearance (members the page saved stay).
func (w *Workspace) editAppearance(fn func(m map[string]any)) {
	m := map[string]any{}
	w.store().Get("terminalAppearance", &m)
	if m == nil {
		m = map[string]any{}
	}
	fn(m)
	_ = w.store().Set("terminalAppearance", m)
	w.restyle()
	w.sync()
	if w.settings != nil {
		w.settings.refresh()
	}
	w.customizeChanged()
}

// customTheme copies the colours in use and selects Custom colors, as
// editing any colour does on the page.
func (w *Workspace) customTheme(m map[string]any) map[string]any {
	colors := map[string]any{}
	for k, v := range themeMap(w.look().Palette) {
		colors[k] = v
	}
	m["colors"] = colors
	m["scheme"] = "custom"
	return colors
}

func subMap(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	v := map[string]any{}
	m[key] = v
	return v
}

// editHighlightColor is the page's editHighlightColor for a Universal kind.
func (w *Workspace) editHighlightColor(kind, label string) {
	c := w.coloring("ssh", w.look())
	cur := c.Colors[kind].String()
	if kind == "prompt-name" {
		kind = "prompt"
	}
	w.pickColor("Choose "+label+" color", cur, func(v string) {
		w.editAppearance(func(m map[string]any) {
			w.customTheme(m)
			subMap(m, "highlightColors")[kind] = v
		})
	}, func() {
		w.editAppearance(func(m map[string]any) { delete(subMap(m, "highlightColors"), kind) })
	})
}

// editSyntaxColor changes a rule set colour (terminal-syntax-ui.js editColor).
func (w *Workspace) editSyntaxColor(slot string) {
	p := w.syntaxPrefs()
	id := p.Active
	c := w.coloring("ssh", w.look())
	w.pickColor("Choose "+highlight.SlotLabel(p.Find(id), slot)+" color", c.Colors["syn-"+slot].String(), func(v string) {
		w.setSyntax(func(m map[string]json.RawMessage) {
			colors := map[string]map[string]string{}
			_ = json.Unmarshal(m["colors"], &colors)
			if colors == nil {
				colors = map[string]map[string]string{}
			}
			if colors[id] == nil {
				colors[id] = map[string]string{}
			}
			colors[id][slot] = v
			b, _ := json.Marshal(colors)
			m["colors"] = b
		})
		w.restyle()
		w.sync()
		if w.settings != nil {
			w.settings.refresh()
		}
	}, func() {
		w.setSyntax(func(m map[string]json.RawMessage) {
			colors := map[string]map[string]string{}
			_ = json.Unmarshal(m["colors"], &colors)
			delete(colors[id], slot)
			b, _ := json.Marshal(colors)
			m["colors"] = b
		})
		w.restyle()
		w.sync()
		if w.settings != nil {
			w.settings.refresh()
		}
	})
}

// fontSample is #terminalFontSample.
var fontSampleLines = []string{"0123456789 Il1 O0  WiMW", "┌──────────┬──────────┐", "│ IPv4     │ IPv6     │", "└──────────┴──────────┘", "Unicode: café é Δ λ 日本語 → ✓"}

// highlightSection builds the highlighting part of the Appearance tab.
func (p *settingsPanel) highlightSection() []ui.Widget {
	w := p.w
	look := w.look()
	termFont := func(*ui.Ctx) ui.Font {
		f := ui.Font{Family: look.FontFamily, Size: look.FontSize}
		if look.Bold {
			f.Weight = ui.WeightBold
		}
		return f
	}
	lineH := func(*ui.Ctx) float64 { return look.FontSize * look.LineHeight }
	sample := &codeBlock{font: termFont, lineH: lineH, pad: ui.Uniform(10), border: true, radius: 6,
		bg: func(x *ui.Ctx) ui.Color { return x.Theme.Input }, fg: func(x *ui.Ctx) ui.Color { return x.Theme.Text }, borderC: func(x *ui.Ctx) ui.Color { return x.Theme.Line },
		lines: func(*ui.Ctx) [][]styledRun {
			var out [][]styledRun
			for _, l := range fontSampleLines {
				out = append(out, []styledRun{{text: l}})
			}
			return out
		}}

	// Syntax highlighting picker.
	sel := ui.NewSelect(w.syntaxProfiles(), w.currentProfile(), func(v string) {
		w.chooseProfile(v)
		p.refresh()
	})
	sel.Small = true
	sel.FixedW = 260
	customize := newBtn("Customize", "", kindGhost, func() { w.openSyntaxCustomize(w.syntaxPrefs().Active) })
	customize.Tooltip = "Edit, import or export syntax rule sets"
	status := ui.Text(w.highlightStatus(), 13, ui.WeightNormal, ui.ToneFaint)
	pick := ui.HBox(8, ui.Text("Syntax highlighting", 11, ui.WeightNormal, ui.ToneMuted), sel, customize, status)
	pick.Align = ui.AlignCenter

	// Preview card.
	view := &View{look: look}
	view.col = look.colors()
	c := w.coloring("ssh", look)
	if !w.store().Bool("terminalHighlight", true) {
		c.On = false
	}
	view.SetColoring(c)
	cursorShape := strings.SplitN(look.Cursor, "-", 2)[0]
	pre := &codeBlock{font: termFont, lineH: lineH, pad: ui.Uniform(12),
		bg: func(*ui.Ctx) ui.Color { return view.col.bg }, fg: func(*ui.Ctx) ui.Color { return view.col.fg },
		lines: func(*ui.Ctx) [][]styledRun {
			var out [][]styledRun
			for i, l := range previewLines {
				var hits []highlight.Hit
				if c.On {
					hits = highlight.Analyze(l, "ssh", c.Rules, c.Ruleset, c.Options)
				}
				line := styled(l, hits, view)
				if i == 0 {
					cur := styledRun{text: " "}
					switch cursorShape {
					case "block":
						cur.bg = view.col.cursor
					case "underline":
						cur.uStyle, cur.uWidth, cur.color = "solid", 2, view.col.cursor
					}
					line = append(line, cur)
				}
				out = append(out, line)
			}
			out = append(out, []styledRun{{text: "Device color: "}, {text: "red slot", color: view.col.ansi[1]}, {text: "  "}, {text: "Selected text", bg: view.col.sel.Over(view.col.bg)}})
			return out
		}}
	profileName := "Universal"
	if !w.store().Bool("terminalHighlight", true) {
		profileName = "highlighting off"
	} else if c.Ruleset != nil {
		profileName = c.Ruleset.Name
	}
	title := boxed(ui.AxisRow, 4, func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(5, 10)}
	}, ui.Text("PREVIEW · "+strings.ToUpper(profileName), 10.5, 650, ui.ToneMuted))
	card := boxed(ui.AxisColumn, 0, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 6, Padding: ui.Uniform(1)}
	}, title, pre)
	card.Align = ui.AlignStretch
	sticky := boxed(ui.AxisColumn, 8, func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Insets{Top: 10, Bottom: 4}}
	}, pick, card)
	sticky.Align = ui.AlignStretch

	// Legend.
	legendBox := &ui.Box{Axis: ui.AxisRow, Gap: 8, Wrap: true}
	for _, item := range w.legend(c) {
		item := item
		legendBox.Children = append(legendBox.Children, newChip(item, func() {
			if strings.HasPrefix(item.kind, "syn-") {
				w.editSyntaxColor(item.kind[4:])
			} else {
				w.editHighlightColor(item.kind, item.label)
			}
		}))
	}
	legend := boxed(ui.AxisColumn, 6, func(*ui.Ctx) ui.Style {
		return ui.Style{Background: view.col.bg, Border: ui.Color{}, Radius: 6, Padding: ui.Sym(8, 10)}
	}, legendBox, ui.Text("Click a color to change it.", 10.5, ui.WeightNormal, ui.ToneMuted))
	legend.Align = ui.AlignStretch
	legend.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: view.col.bg, Border: x.Theme.Line, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 10)}
	}

	// Device prompt name.
	raw := map[string]json.RawMessage{}
	w.store().Get("terminalAppearance", &raw)
	promptMode := "auto"
	_ = json.Unmarshal(raw["promptHighlight"], &promptMode)
	if promptMode != "always" && promptMode != "off" {
		promptMode = "auto"
	}
	promptSel := ui.NewSelect(opts("auto", "Color it unless the device does", "always", "Always my color", "off", "No color"), promptMode, func(v string) {
		w.editAppearance(func(m map[string]any) { m["promptHighlight"] = v })
	})
	promptSel.FixedW = 230
	promptColor := newColorButton("device prompt name", func() string { return c.Colors["prompt"].String() }, func() { w.editHighlightColor("prompt", "Device prompts") })
	promptRow := ui.HBox(10, ui.Text("Device prompt name", 12, ui.WeightSemibold, ui.ToneText), promptSel, promptColor)
	promptRow.Align = ui.AlignCenter
	prompt := ui.VBox(4, promptRow, hint("The device's name in its prompt, such as user@host in user@host:~$ or switch in switch#. Works with every profile. Always my color and No color also replace a color the device gives its own name."))
	prompt.Align = ui.AlignStretch

	parts := []ui.Widget{sample, sticky, legend, prompt}

	// Universal profile options.
	if c.Ruleset == nil {
		under := newCheck("Underline highlighted text", c.Underlines, func(v bool) {
			w.editAppearance(func(m map[string]any) { m["highlightUnderlines"] = v })
		})
		links := newCheck("Underline URLs and network paths", c.LinkUnderlines, func(v bool) {
			w.editAppearance(func(m map[string]any) { m["highlightLinkUnderlines"] = v })
		})
		rules := newBtn("Rules and colors…", "", kindGhost, func() { w.openSyntaxCustomize("smart") })
		u := ui.VBox(6, ui.Text("Universal profile options", 12, ui.WeightSemibold, ui.ToneText), under, links,
			hint(`Underlines add a second cue besides color. URLs and network paths such as \\server\share have their own switch. Formatting sent by the device stays intact.`), ui.HBox(0, rules))
		u.Align = ui.AlignStretch
		parts = append(parts, u)
	}
	parts = append(parts, p.shellSection(look), p.paletteSection(look), ui.HBox(0, newBtn("Reset appearance", "", kindGhost, func() {
		_ = w.store().Set("terminalFontSize", 13)
		_ = w.store().Set("terminalAppearance", map[string]any{})
		w.restyle()
		w.sync()
		p.refresh()
	})))
	return parts
}

// shellSection is .terminal-local-shell-settings.
func (p *settingsPanel) shellSection(look Look) ui.Widget {
	w := p.w
	raw := map[string]json.RawMessage{}
	w.store().Get("terminalAppearance", &raw)
	var shells map[string]struct {
		Enabled *bool             `json:"enabled"`
		Colors  map[string]string `json:"colors"`
	}
	_ = json.Unmarshal(raw["shells"], &shells)
	col := look.colors()
	termFont := func(*ui.Ctx) ui.Font { return ui.Font{Family: look.FontFamily, Size: 12} }
	section := []ui.Widget{ui.Text("Local shell syntax colors", 12, ui.WeightSemibold, ui.ToneText),
		hint("PowerShell and Command Prompt have separate controls. Colors cover commands and recognized output headings, fields, addresses and status text. Colors sent by programs are preserved.")}
	for i, t := range [][2]string{{"powershell", "PowerShell"}, {"cmd", "Command Prompt"}} {
		typ, name := t[0], t[1]
		pref := shells[typ]
		on := pref.Enabled == nil || *pref.Enabled
		palette := highlight.ShellPalette(themeMap(look.Palette), themeMode(look.Palette) == "light", pref.Colors)
		text := `C:\> for %A in ("text") do echo %A`
		if typ == "powershell" {
			text = `PS C:\> Get-ChildItem -Path "$env:TEMP" | Select-Object -First 2 # files`
		}
		hits := highlight.ShellAnalyze(text, typ)
		pre := &codeBlock{font: termFont, lineH: func(*ui.Ctx) float64 { return 18 }, pad: ui.Uniform(8), border: true, radius: 5,
			bg: func(*ui.Ctx) ui.Color { return col.bg }, fg: func(*ui.Ctx) ui.Color { return col.fg }, borderC: func(x *ui.Ctx) ui.Color { return x.Theme.Border },
			lines: func(*ui.Ctx) [][]styledRun {
				r := []rune(text)
				var line []styledRun
				last := 0
				for _, h := range hits {
					line = append(line, styledRun{text: string(r[last:h.Start])})
					run := styledRun{text: string(r[h.Start:h.End])}
					if on {
						run.color, _ = ui.ParseHex(palette[h.Kind])
					}
					line = append(line, run)
					last = h.End
				}
				return [][]styledRun{append(line, styledRun{text: string(r[last:])})}
			}}
		enabled := newCheck("Color commands and output", on, func(v bool) {
			w.editAppearance(func(m map[string]any) {
				s := subMap(subMap(m, "shells"), typ)
				s["enabled"] = v
				if _, ok := s["colors"]; !ok {
					s["colors"] = map[string]any{}
				}
			})
		})
		head := ui.HBox(10, ui.Text(name+" colors", 12, ui.WeightBold, ui.ToneText), ui.Spacer(), enabled)
		head.Align = ui.AlignCenter
		var grid []ui.Widget
		for _, role := range highlight.ShellRoles {
			role := role
			b := newColorButton(name+" "+role[1], func() string { return palette["shell-"+role[0]] }, func() {
				w.pickColor("Choose "+name+" "+role[1]+" color", palette["shell-"+role[0]], func(v string) {
					w.editAppearance(func(m map[string]any) { subMap(subMap(subMap(m, "shells"), typ), "colors")[role[0]] = v })
				}, func() {
					w.editAppearance(func(m map[string]any) { delete(subMap(subMap(subMap(m, "shells"), typ), "colors"), role[0]) })
				})
			})
			b.Disabled = !on
			cell := ui.HBox(8, b, ui.Text(role[1], 11, ui.WeightBold, ui.ToneText))
			cell.Align = ui.AlignCenter
			grid = append(grid, cell)
		}
		reset := newBtn("Reset "+name+" syntax colors", "", kindGhost, func() {
			w.editAppearance(func(m map[string]any) {
				subMap(m, "shells")[typ] = map[string]any{"enabled": true, "colors": map[string]any{}}
			})
		})
		body := ui.VBox(8, twoColumns(grid), hint("Defaults follow the terminal palette. A custom syntax color overrides the shell color for that recognized command or output token."), ui.HBox(0, reset))
		body.Align = ui.AlignStretch
		card := ui.VBox(8, head, pre, newDisclosure("Customize "+name+" and output colors", body, p.open, "shell-"+typ))
		card.Align = ui.AlignStretch
		if i > 0 {
			card.StyleFn = func(x *ui.Ctx) ui.Style {
				return ui.Style{Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Insets{Top: 10}}
			}
		}
		section = append(section, card)
	}
	b := boxed(ui.AxisColumn, 8, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 7, Padding: ui.Uniform(9)}
	}, section...)
	b.Align = ui.AlignStretch
	return b
}

var consoleKeys = [][3]string{{"background", "Console background", "The area behind all terminal text."}, {"foreground", "Normal text", "Text without a device color or automatic highlight."}, {"cursor", "Typing cursor", "The marker showing where you are typing."}, {"selectionBackground", "Selected text background", "The background behind text you select."}}
var slotLabels = [16]string{"Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White", "Bright black", "Bright red", "Bright green", "Bright yellow", "Bright blue", "Bright magenta", "Bright cyan", "Bright white"}

// paletteSection is #terminalPaletteDetails (Customize colors).
func (p *settingsPanel) paletteSection(look Look) ui.Widget {
	w := p.w
	theme := themeMap(look.Palette)
	field := func(key, name, help string) ui.Widget {
		b := newColorButton(name, func() string { return theme[key] }, func() {
			w.pickColor("Choose "+name+" color", theme[key], func(v string) {
				w.editAppearance(func(m map[string]any) { w.customTheme(m)[key] = v })
			}, nil)
		})
		text := ui.VBox(1, ui.Text(name, 11, ui.WeightBold, ui.ToneText), hint(help))
		text.Grow, text.Shrink = 1, true
		row := ui.HBox(8, b, text)
		row.Align = ui.AlignCenter
		return row
	}
	var console, device []ui.Widget
	for _, k := range consoleKeys {
		console = append(console, field(k[0], k[1], k[2]))
	}
	for i, n := range slotNames {
		help := "Device color slot " + itoa(i) + "."
		if i >= 8 {
			help = "Device color slot " + itoa(i) + " (bright variant)."
		}
		device = append(device, field(n, slotLabels[i], help))
	}
	deviceBody := ui.VBox(8,
		hint("These 16 ANSI color slots are chosen by the connected device or application. They have no fixed meaning such as error or success. Most users can keep the preset."),
		hint("Names such as White are traditional slot names. A light theme may use dark text for that slot so it remains readable."),
		twoColumns(device))
	deviceBody.Align = ui.AlignStretch
	body := ui.VBox(8, ui.Text("Console colors", 12, ui.WeightSemibold, ui.ToneText), twoColumns(console),
		newDisclosure("Device colors (advanced)", deviceBody, p.open, "device"),
		hint("Editing a color selects Custom colors. Choosing a preset restores its colors. Fonts: suggestions use installed fonts only and nothing is downloaded; you can type any installed font name."))
	body.Align = ui.AlignStretch
	return newDisclosure("Customize colors", body, p.open, "palette")
}

func twoColumns(cells []ui.Widget) ui.Widget {
	col := ui.VBox(8)
	col.Align = ui.AlignStretch
	for i := 0; i < len(cells); i += 2 {
		a := cells[i]
		row := ui.HBox(10, a)
		row.Align = ui.AlignCenter
		setGrow(a)
		if i+1 < len(cells) {
			setGrow(cells[i+1])
			row.Children = append(row.Children, cells[i+1])
		} else {
			row.Children = append(row.Children, ui.Spacer())
		}
		col.Children = append(col.Children, row)
	}
	return col
}

func setGrow(w ui.Widget) {
	if b, ok := w.(*ui.Box); ok {
		b.Grow, b.Shrink = 1, true
		b.FixedW = 0
	}
}

// disclosure is <details><summary>: a toggle that shows its body.
type disclosure struct {
	ui.Box
	head  *btn
	body  ui.Widget
	state map[string]bool
	key   string
}

func newDisclosure(title string, body ui.Widget, state map[string]bool, key string) *disclosure {
	d := &disclosure{body: body, state: state, key: key}
	d.Axis, d.Align = ui.AxisColumn, ui.AlignStretch
	d.head = newBtn(title, "chevron-right", kindGhost, nil)
	d.head.OnClick = func() {
		d.state[d.key] = !d.state[d.key]
		d.update()
	}
	d.head.Kind = kindSummary
	d.head.H, d.head.PadH, d.head.Font, d.head.IconSize, d.head.Weight = 32, 10, 12, 14, ui.WeightSemibold
	d.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Sym(0, 0)}
	}
	d.update()
	return d
}

func (d *disclosure) update() {
	open := d.state[d.key]
	d.head.Icon = "chevron-right"
	if open {
		d.head.Icon = "chevron-down"
	}
	d.Children = []ui.Widget{d.head}
	if open {
		inner := &ui.Box{Node: ui.Node{Children: []ui.Widget{d.body}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Left: 10, Right: 10, Bottom: 10}}}
		d.Children = append(d.Children, inner)
	}
}
