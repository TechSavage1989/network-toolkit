package terminal

import (
	"encoding/json"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// setMember changes one member of a stored settings object and keeps the
// members the page saved that the native page does not know.
func (w *Workspace) setMember(key, member string, v any) {
	raw := map[string]json.RawMessage{}
	w.store().Get(key, &raw)
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}
	b, _ := json.Marshal(v)
	raw[member] = b
	_ = w.store().Set(key, raw)
	w.restyle()
	w.sync()
}

// settingsPanel is #terminalSessionPanel: Terminal settings with the tabs
// Appearance, Features and Mouse & keyboard, opened by the Settings toggle.
type settingsPanel struct {
	ui.Box
	w     *Workspace
	tabs  *ui.Tabs
	pages map[string]*ui.Box
	body  *ui.Scroll
	ov    *ui.Overlay
	inner *ui.Box
	tab   string
	// open remembers which disclosures are open across refreshes.
	open map[string]bool
}

// refresh rebuilds the shown page after a change (scroll position kept).
func (p *settingsPanel) refresh() {
	if p == nil || p.ov == nil {
		return
	}
	p.pages["appearance"] = p.appearance()
	if p.tab == "appearance" {
		p.inner.Children = []ui.Widget{p.pages["appearance"]}
	}
	if p.w.x != nil {
		p.w.x.UI.Layout()
		p.w.x.Invalidate()
	}
}

func (w *Workspace) toggleSettings() {
	if w.x == nil {
		return
	}
	if w.settings != nil && w.settings.ov != nil {
		w.x.UI.CloseOverlay(w.settings.ov)
		w.settings.ov = nil
		w.settingsT.Selected = false
		return
	}
	p := newSettingsPanel(w)
	w.settings = p
	p.ov = &ui.Overlay{Widget: p, Dismiss: func() {
		w.x.UI.CloseOverlay(p.ov)
		p.ov = nil
		w.settingsT.Selected = false
	}}
	p.ov.Place = func(x *ui.Ctx, win ui.Rect) ui.Rect {
		r := w.panel.Bounds
		width := 570.0
		if width > r.W-16 {
			width = r.W - 16
		}
		top := w.settingsT.Bounds.Bottom() + 5
		return ui.Rect{X: r.Right() - 8 - width, Y: top, W: width, H: r.Bottom() - 1 - top}
	}
	w.settingsT.Selected = true
	w.x.UI.Open(p.ov)
}

func newSettingsPanel(w *Workspace) *settingsPanel {
	p := &settingsPanel{w: w, pages: map[string]*ui.Box{}, open: map[string]bool{}}
	p.Axis, p.Align = ui.AxisColumn, ui.AlignStretch
	p.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 9, Padding: ui.Uniform(1)}
	}
	head := boxed(ui.AxisRow, 8, func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(10, 12)}
	}, ui.Text("Terminal settings", 13, ui.WeightHeavy, ui.ToneText), ui.Spacer())
	p.pages["appearance"] = p.appearance()
	p.pages["behavior"] = p.behavior()
	p.pages["input"] = p.input()
	inner := &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(12)}}
	p.inner = inner
	p.body = ui.NewScroll(inner)
	p.body.Grow, p.body.Shrink = 1, true
	tab := "appearance"
	p.tab = tab
	show := func(id string) { p.tab = id; inner.Children = []ui.Widget{p.pages[id]} }
	p.tabs = ui.NewTabs([]ui.Tab{{ID: "appearance", Text: "Appearance"}, {ID: "behavior", Text: "Features"}, {ID: "input", Text: "Mouse & keyboard"}}, tab, show)
	show(tab)
	tabsRow := &ui.Box{Node: ui.Node{Children: []ui.Widget{p.tabs}}, Axis: ui.AxisRow, Style: ui.Style{Padding: ui.Sym(0, 12)}}
	tabsRow.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(0, 12)}
	}
	p.Children = []ui.Widget{head, tabsRow, p.body}
	return p
}

func opts(pairs ...string) []ui.Option {
	var o []ui.Option
	for i := 0; i+1 < len(pairs); i += 2 {
		o = append(o, ui.Option{Value: pairs[i], Text: pairs[i+1]})
	}
	return o
}

func (p *settingsPanel) appearance() *ui.Box {
	w := p.w
	l := w.look()
	font := ui.NewTextField("Consolas", nil)
	font.SetValue(l.FontFamily)
	font.OnChange = func(v string) {
		if v = strings.TrimSpace(v); v != "" && len([]rune(v)) <= 80 {
			w.setMember("terminalAppearance", "fontFamily", v)
		}
	}
	size := ui.NewTextField("", nil)
	size.SetValue(strconv.Itoa(int(l.FontSize)))
	size.OnChange = func(v string) {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 8 && n <= 36 {
			w.setFontSize(n)
		}
	}
	weight := "normal"
	if l.Bold {
		weight = "bold"
	}
	wsel := ui.NewSelect(opts("normal", "Regular", "bold", "Bold"), weight, func(v string) { w.setMember("terminalAppearance", "fontWeight", v) })
	lh := ui.NewTextField("", nil)
	lh.SetValue(strconv.FormatFloat(l.LineHeight, 'f', -1, 64))
	lh.OnChange = func(v string) {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f >= 1 && f <= 2 {
			w.setMember("terminalAppearance", "lineHeight", float64(int(f*100+0.5))/100)
		}
	}
	cur := ui.NewSelect(opts("block", "Block", "underline", "Underline", "bar", "Line", "block-blink", "Blinking block", "underline-blink", "Blinking underline", "bar-blink", "Blinking line"), l.Cursor, func(v string) { w.setMember("terminalAppearance", "cursor", v) })
	schemes := opts("app", "Follow app theme")
	for _, pr := range Presets {
		schemes = append(schemes, ui.Option{Value: pr.Key, Text: pr.Name})
	}
	scheme := ""
	raw := map[string]json.RawMessage{}
	if w.store().Get("terminalAppearance", &raw) {
		_ = json.Unmarshal(raw["scheme"], &scheme)
	}
	if scheme == "" {
		scheme = "app"
	}
	ssel := ui.NewSelect(schemes, scheme, func(v string) { w.setMember("terminalAppearance", "scheme", v) })
	bright := ui.NewCheckbox("Show bold text in brighter colors", l.BoldBright, func(v bool) { w.setMember("terminalAppearance", "boldBright", v) })
	px := ui.HBox(6, size, ui.Text("px", 11, ui.WeightNormal, ui.ToneMuted))
	size.Grow = 1
	parts := append([]ui.Widget{grid(field("Font", font), field("Font size", px), field("Font weight", wsel), field("Line spacing", lh), field("Cursor", cur), field("Color scheme", ssel)), bright}, p.highlightSection()...)
	b := ui.VBox(12, parts...)
	b.Align = ui.AlignStretch
	return b
}

func (p *settingsPanel) behavior() *ui.Box {
	w := p.w
	bh := w.behavior()
	sb := ui.NewTextField("", nil)
	sb.SetValue(strconv.Itoa(bh.Scrollback))
	sb.OnChange = func(v string) {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 500 && n <= 10000 {
			w.setMember("terminalBehavior", "scrollback", n)
		}
	}
	bell := ui.NewSelect(opts("none", "None", "visual", "Flash the terminal", "sound", "Play a sound"), bh.Bell, func(v string) { w.setMember("terminalBehavior", "bell", v) })
	words := ui.NewTextField("", nil)
	words.SetValue(bh.WordSeparators)
	words.OnChange = func(v string) { w.setMember("terminalBehavior", "wordSeparators", v) }
	cb := func(text, member string, on bool) *ui.Checkbox {
		return ui.NewCheckbox(text, on, func(v bool) { w.setMember("terminalBehavior", member, v) })
	}
	confirm := func(text, key string) *ui.Checkbox {
		return ui.NewCheckbox(text, w.store().Bool(key, true), func(v bool) { _ = w.store().Set(key, v) })
	}
	b := ui.VBox(12,
		grid(field("Scrollback lines", sb, hint("500 to 10,000 lines kept above the screen. Export includes them.")), field("Bell", bell)),
		field("Word delimiters for double-click selection", words, hint("Characters that end a word. Letters and digits are never delimiters.")),
		cb("Show scrollbar", "scrollbar", bh.Scrollbar),
		cb("Bracketed paste (programs that ask for it can tell pasted text from typing)", "bracketedPaste", bh.BracketedPaste),
		ui.Text("Advanced", 12, ui.WeightBold, ui.ToneText),
		cb("Implicit CR in every LF", "lfImpliesCr", bh.LfImpliesCr),
		cb("Implicit LF in every CR", "crImpliesLf", bh.CrImpliesLf),
		hint("Turn these on only for devices whose lines overlap or step down the screen."),
		ui.Text("Session confirmations", 12, ui.WeightBold, ui.ToneText),
		confirm("Confirm before closing an active terminal", "terminalConfirmClose"),
		confirm("Confirm before Reconnect all", "terminalConfirmReconnectAll"),
		confirm("Confirm before Disconnect all", "terminalConfirmDisconnectAll"),
		confirm("Confirm before Close all tabs", "terminalConfirmCloseAll"),
	)
	b.Align = ui.AlignStretch
	return b
}

func (p *settingsPanel) input() *ui.Box {
	w := p.w
	in := w.interaction()
	cb := func(text string, on bool, set func(*Interaction, bool)) *ui.Checkbox {
		return ui.NewCheckbox(text, on, func(v bool) { w.setInteraction(func(p *Interaction) { set(p, v) }) })
	}
	right := ui.NewSelect(opts("paste", "Paste (copy when text is selected)", "menu", "Show the menu"), in.RightClick, func(v string) { w.setInteraction(func(p *Interaction) { p.RightClick = v }) })
	ctrlc := ui.NewSelect(opts("copy-selection", "Copy when text is selected", "send", "Always send Ctrl+C"), in.CtrlC, func(v string) { w.setInteraction(func(p *Interaction) { p.CtrlC = v }) })
	pager := ui.NewSelect(opts("auto", "Auto", "space", "Space", "enter", "Enter"), in.PagerKey, func(v string) { w.setInteraction(func(p *Interaction) { p.PagerKey = v }) })
	b := ui.VBox(12,
		hint("Auto pager, Auto scroll, Review paste and Include commands are also on the console bar."),
		cb("Copy selected text automatically", in.CopyOnSelect, func(p *Interaction, v bool) { p.CopyOnSelect = v }),
		cb("Click highlighted values to copy", in.CopyOnClick, func(p *Interaction, v bool) { p.CopyOnClick = v }),
		cb("Review multiline pastes before sending", in.PasteReview, func(p *Interaction, v bool) { p.PasteReview = v }),
		cb("End multiline pastes with Enter", in.PasteAddEnter, func(p *Interaction, v bool) { p.PasteAddEnter = v }),
		grid(field("Right-click in the console", right, hint("Shift + right-click temporarily does the opposite.")), field("Ctrl+C behavior", ctrlc)),
		cb("Automatically advance known More/pager prompts", in.AutoPager, func(p *Interaction, v bool) { p.AutoPager = v }),
		field("Pager key", pager),
		hint("Ctrl+Shift+C copies, Ctrl+V and Shift+Insert paste, Ctrl+Shift+F finds, Ctrl+mouse wheel, Ctrl+= and Ctrl+- change the text size and Ctrl+0 resets it."),
	)
	b.Align = ui.AlignStretch
	return b
}
