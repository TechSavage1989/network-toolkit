package terminal

// The Syntax highlighting Customize dialog (terminal-syntax-ui.js open,
// bodyHTML, universalBodyHTML, cardHTML, preview, duplicate, remove,
// importFiles, exportSet; terminal-appearance.js universalEditorHTML and
// promptCardHTML). Universal's page holds its rule switches and colours;
// a rule set's page its colour cards, words or patterns and switches.
// Changes to your own rule sets are saved 180 ms after typing stops.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/terminal/highlight"
)

// syntaxSample is the page's SAMPLE.
var syntaxSample = strings.Join([]string{
	"Connection to 192.0.2.10 refused: permission denied",
	"Login successful. Last login: Mon Nov  2 08:52 from 192.0.2.60",
	"Warning: disk space low on /var, see https://example.com/status",
	"info: starting backup at 02:00",
	"interface GigabitEthernet1/0/1",
	" description Uplink to core-1",
	" switchport access vlan 10",
	" no shutdown",
	"GigabitEthernet1/0/2 is down, line protocol is down",
	"Vlan10 is up, line protocol is up",
	"! end of configuration",
	"export PATH=$HOME/bin:$PATH   # add tools",
	`if [ -f "$(which bash)" ]; then echo ok; fi`,
	"SELECT name FROM users WHERE id = 1;",
	`my $count = shift; die "missing" unless defined $count;`,
}, "\n")

// universalSample is the page's UNIVERSAL_SAMPLE.
var universalSample = strings.Join([]string{
	"biqu@CR10SPro:~$ ping -c 3 192.0.2.1",
	"3 packets transmitted, 3 received, 0% packet loss, time 2003ms",
	"switch#show interfaces status",
	"Gi1/0/1   Uplink to core   connected   10   full  1000",
	"Gi1/0/2                    notconnect  1    auto  auto",
	"*Nov  7 10:00:01: %LINK-3-UPDOWN: Interface GigabitEthernet1/0/2, changed state to down",
	`% Invalid input detected at '^' marker.`,
	"2026-11-07 10:00:00 WARN  [main] cache nearly full",
	`2026-11-07 10:00:01 INFO  backup copied to \\fileserver\backups\core-1.cfg`,
	"Status page: https://example.com/status",
	"admin@fw01> show interface ethernet1/1",
	"  MAC address 00:1a:2b:3c:4d:5e, IP 192.0.2.10/24, MTU 1500",
}, "\n")

const universalName = "Universal (devices, servers and logs)"

// highlightCards is terminal-appearance.js HIGHLIGHTS.
var highlightCards = [][3]string{
	{"url", "URLs and network paths", `Examples: https://…, smb://…, \\server\share, 192.0.2.10:/export; no clickable link is created`},
	{"prompt", "Device prompts", "Examples: router#, switch(config)#, user@host:~$, <switch>"},
	{"address", "IP addresses and networks", "Example: 192.168.10.1/24"},
	{"mac", "MAC addresses", "Example: 00:11:22:33:44:55"},
	{"interface", "Interface names", "Examples: wan1, Gi1/0/1, 1/1/1, named interface rows"},
	{"command", "Commands and config verbs", "Examples: config, edit, set, show, commit"},
	{"field", "Setting and field names", "Examples: mode, allowaccess, mtu, source-address"},
	{"protocol", "Protocols and services", "Examples: SSH, HTTPS, TCP, BGP, OSPF"},
	{"value", "Modes and named values", "Examples: static, tunnel, enable, quoted object names"},
	{"number", "Numbers and units", "Examples: VLAN 20, MTU 1500, port 443"},
	{"comment", "Comments and descriptions", "Examples: interface descriptions, remarks, ! comments"},
	{"success", "Up and success", "Examples: up, connected, OK"},
	{"warning", "Warnings and pending", "Examples: warning, pending, filtered"},
	{"error", "Errors and down", "Examples: down, failed, connection refused"},
	{"info", "Information and notices", "Examples: INFO, NOTICE, %SYS-5-CONFIG_I, Building configuration..."},
}

var promptModes = []string{"auto", "Color it unless the device does", "always", "Always my color", "off", "No color"}

// customizer is the open dialog.
type customizer struct {
	w           *Workspace
	d           *ui.Dialog
	root        *ui.Box
	use         *ui.Button
	set         highlight.RuleSet
	universal   bool
	builtIn     bool
	deleteArmed bool
	open        map[string]bool
	col         Coloring
	preview     *codeBlock
	previewBox  *ui.Scroll
	errors      map[string]*ui.Label
	timer       *time.Timer
	gen         int
}

func (w *Workspace) samples() *[2]string {
	if w.syntaxSamples == nil {
		w.syntaxSamples = &[2]string{syntaxSample, universalSample}
	}
	return w.syntaxSamples
}

// openSyntaxCustomize is terminal-syntax-ui.js open(target).
func (w *Workspace) openSyntaxCustomize(target string) {
	if w.x == nil {
		return
	}
	p := w.syntaxPrefs()
	id := w.currentProfile()
	if target == "smart" || p.Find(target) != nil {
		id = target
	}
	if id == "none" {
		id = "smart"
	}
	c := &customizer{w: w, open: map[string]bool{}}
	c.pick(id)
	c.root = ui.VBox(10)
	c.root.Align = ui.AlignStretch
	c.use = ui.NewButton(c.useLabel(), "", ui.BtnPrimary, c.choose)
	c.d = ui.NewDialog("Syntax highlighting", c.root, ui.NewButton("Close", "", ui.BtnGhost, func() { c.d.Close() }), c.use)
	c.d.Wide = true
	c.d.OnClose = func() {
		c.flush()
		if w.custom == c {
			w.custom = nil
		}
	}
	w.custom = c
	c.render()
	c.d.Show(w.x)
}

func (c *customizer) useLabel() string {
	if c.universal {
		return "Use Universal"
	}
	return "Use this rule set"
}

// pick selects the page to show.
func (c *customizer) pick(id string) {
	c.deleteArmed = false
	c.open = map[string]bool{}
	if id == "smart" {
		c.universal, c.builtIn = true, false
		c.set = highlight.RuleSet{ID: "smart", Name: universalName}
		return
	}
	set := c.w.syntaxPrefs().Find(id)
	if set == nil {
		set = &highlight.BuiltIn[0]
	}
	c.universal = false
	c.builtIn = highlight.FindBuiltIn(set.ID) != nil
	c.set = highlight.Normalize(*set)
	c.set.ID = set.ID
}

// updatePrefs changes terminalSyntax through the parsed preferences.
func (w *Workspace) updatePrefs(fn func(p *highlight.Preferences)) {
	p := w.syntaxPrefs()
	fn(&p)
	w.setSyntax(func(m map[string]json.RawMessage) {
		put := func(k string, v any) { b, _ := json.Marshal(v); m[k] = b }
		put("active", p.Active)
		put("custom", p.Custom)
		put("colors", p.Colors)
		put("off", p.Off)
	})
	w.restyle()
	w.sync()
	if w.settings != nil {
		w.settings.refresh()
	}
}

// changed is repaint(): appearance or a preference changed elsewhere.
func (w *Workspace) customizeChanged() {
	if w.custom != nil {
		w.custom.update()
	}
}

// ---- building ----

func (c *customizer) setOptions() []ui.Option {
	o := []ui.Option{{Value: "smart", Text: universalName}}
	for _, s := range highlight.BuiltIn {
		o = append(o, ui.Option{Value: s.ID, Text: s.Name, Group: "Keyword rule sets"})
	}
	for _, s := range c.w.syntaxPrefs().Custom {
		o = append(o, ui.Option{Value: s.ID, Text: s.Name, Group: "Your rule sets"})
	}
	return o
}

func smallBtn(text string, fn func()) *btn {
	b := newBtn(text, "", kindGhost, fn)
	return b
}

func (c *customizer) toolbar() ui.Widget {
	sel := ui.NewSelect(c.setOptions(), c.set.ID, func(v string) {
		c.flush()
		c.pick(v)
		c.render()
	})
	sel.FixedW = 360
	sel.Label = "Rule set"
	kids := []ui.Widget{ui.Text("Rule set", 11, ui.WeightSemibold, ui.ToneText), sel}
	if !c.universal {
		kids = append(kids, smallBtn("Duplicate", c.duplicate))
		if !c.builtIn {
			label := "Delete"
			if c.deleteArmed {
				label = "Confirm delete"
			}
			kids = append(kids, smallBtn(label, c.remove))
		}
	}
	kids = append(kids, smallBtn("Import .msyn…", c.importFile))
	if !c.universal {
		kids = append(kids, smallBtn("Export .msyn", c.exportSet))
	}
	row := ui.HBox(10, kids...)
	row.Wrap = true
	return row
}

func editorHint(text string) *ui.Label {
	l := ui.Text(text, 11, ui.WeightNormal, ui.ToneMuted)
	l.Wrap = true
	return l
}

// ruleCard is .terminal-universal-rule: switch, name and note, colour, extras.
func ruleCard(toggle *ui.Checkbox, title ui.Widget, color ui.Widget, extras ...ui.Widget) *ui.Box {
	head := &cardRow{gap: 8}
	head.Children = []ui.Widget{toggle, title, color}
	card := ui.VBox(5, append([]ui.Widget{head}, extras...)...)
	card.Justify = ui.AlignCenter
	card.Align = ui.AlignStretch
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Border, BorderW: 1, Radius: 7, Padding: ui.Sym(6, 8)}
	}
	return card
}

func cardTitle(name, note string, dim bool) *ui.Box {
	tone := ui.ToneText
	if dim {
		tone = ui.ToneFaint
	}
	small := ui.Text(note, 10.5, ui.WeightNormal, ui.ToneMuted)
	small.Wrap, small.LineHeight = true, 1.35
	strong := ui.Text(name, 12, ui.WeightBold, tone)
	strong.Wrap = true
	t := ui.VBox(1, strong, small)
	t.Align = ui.AlignStretch
	return t
}

func (c *customizer) promptRow() ui.Widget {
	raw := map[string]json.RawMessage{}
	c.w.store().Get("terminalAppearance", &raw)
	mode := "auto"
	_ = json.Unmarshal(raw["promptHighlight"], &mode)
	sel := ui.NewSelect(opts(promptModes...), mode, func(v string) {
		c.w.editAppearance(func(m map[string]any) { m["promptHighlight"] = v })
	})
	sel.FixedW, sel.Shrink = 260, true
	sel.Label = "Device name in the prompt"
	row := ui.HBox(8, ui.Text("Device name in the prompt", 11, ui.WeightNormal, ui.ToneText), sel)
	row.Align = ui.AlignCenter
	return row
}

func (c *customizer) colorOf(kind string) func() string {
	return func() string { return c.col.Colors[kind].String() }
}

func (c *customizer) universalBody() []ui.Widget {
	w := c.w
	raw := map[string]json.RawMessage{}
	w.store().Get("terminalAppearance", &raw)
	var rules map[string]any
	_ = json.Unmarshal(raw["highlightRules"], &rules)
	under := ui.NewCheckbox("Underline highlighted text", c.col.Underlines, func(v bool) {
		w.editAppearance(func(m map[string]any) { m["highlightUnderlines"] = v })
	})
	links := ui.NewCheckbox("Underline URLs and network paths", c.col.LinkUnderlines, func(v bool) {
		w.editAppearance(func(m map[string]any) { m["highlightLinkUnderlines"] = v })
	})
	for _, cb := range []*ui.Checkbox{under, links} {
		cb.FontSize = 12
	}
	options := ui.HBox(18, under, links)
	options.Wrap = true

	grid := &fracGrid{cols: []float64{1, 1}, gapX: 10, gapY: 6}
	for _, h := range highlightCards {
		kind, name, note := h[0], h[1], h[2]
		on := true
		if b, ok := rules[kind].(bool); ok && !b {
			on = false
		}
		toggle := ui.NewCheckbox("", on, func(v bool) {
			w.editAppearance(func(m map[string]any) { subMap(m, "highlightRules")[kind] = v })
		})
		toggle.Label = name
		color := newColorButton(name, c.colorOf(kind), func() { w.editHighlightColor(kind, name) })
		var extras []ui.Widget
		if kind == "prompt" {
			extras = append(extras, c.promptRow())
		}
		grid.Children = append(grid.Children, ruleCard(toggle, cardTitle(name, note, !on), color, extras...))
	}
	actions := ui.HBox(6,
		smallBtn("Turn all rules on", func() { w.editAppearance(func(m map[string]any) { m["highlightRules"] = map[string]any{} }) }),
		smallBtn("Reset colors", func() { w.editAppearance(func(m map[string]any) { m["highlightColors"] = map[string]any{} }) }))
	return []ui.Widget{
		c.toolbar(),
		editorHint("Universal recognizes prompts, interfaces, addresses, URLs and network paths, log levels and states from network devices, servers and shells, so it needs no word lists. Choose what it colors and pick each color. Changes apply right away."),
		options, grid,
		editorHint("Turn off anything you don't want colored. When rules overlap, the first one wins: comments, URLs and paths, prompts, addresses and interfaces, states, then settings. Colors the device sends itself are kept, except for the prompt name when it is set to Always my color or No color."),
		actions,
		c.tryIt(),
	}
}

func (c *customizer) ruleSetBody() []ui.Widget {
	w := c.w
	p := w.syntaxPrefs()
	set := &c.set
	hintText := "Changes are saved as you type. Each color uses a regular expression or, with Regular expressions off, a comma-separated word list. MobaXterm patterns can be pasted as they are."
	if c.builtIn {
		hintText = "Built-in rule sets can't be changed, but you can turn each color on or off and pick its color. Duplicate one to edit its words or patterns."
	}
	name := ui.NewTextField("", func(v string) {
		set.Name = v
		c.schedule(true)
	})
	name.SetValue(set.Name)
	name.ReadOnly = c.builtIn
	name.FixedW = 360
	name.Label = "Name"
	regex := ui.NewCheckbox("Regular expressions", set.Regex, func(v bool) { set.Regex = v; c.persist(); c.update() })
	cs := ui.NewCheckbox("Case sensitive", set.CaseSensitive, func(v bool) { set.CaseSensitive = v; c.persist(); c.update() })
	for _, cb := range []*ui.Checkbox{regex, cs} {
		cb.Disabled = c.builtIn
		cb.FontSize = 11
	}
	meta := ui.HBox(10, ui.Text("Name", 11, ui.WeightSemibold, ui.ToneText), name, regex, cs)

	grid := &fracGrid{cols: []float64{1, 1}, gapX: 10, gapY: 6, span: map[int]bool{0: true}}
	// Device prompts: the rule set's own switch, the shared colour and name choice.
	promptOn := !p.IsOff(set.ID, "prompt")
	pt := ui.NewCheckbox("", promptOn, func(v bool) { c.setSlot("prompt", v) })
	pt.Label = "Device prompts"
	grid.Children = append(grid.Children, ruleCard(pt, cardTitle(highlightCards[1][1], highlightCards[1][2], !promptOn),
		newColorButton("Device prompts", c.colorOf("prompt"), func() { w.editHighlightColor("prompt", "Device prompts") }), c.promptRow()))
	c.errors = map[string]*ui.Label{}
	for _, color := range highlight.Colors {
		color := color
		if c.builtIn && set.Rules[color] == "" {
			continue
		}
		purpose := highlight.SlotLabel(set, color)
		on := !p.IsOff(set.ID, color)
		toggle := ui.NewCheckbox("", on, func(v bool) { c.setSlot(color, v) })
		toggle.Label = "Color " + purpose
		slot := highlight.ColorLabels[color] + " color in .msyn files"
		var title ui.Widget
		if c.builtIn {
			title = cardTitle(purpose, slot, !on)
		} else {
			lf := ui.NewTextField(highlight.DefaultLabels[color], func(v string) {
				if set.Labels == nil {
					set.Labels = map[string]string{}
				}
				set.Labels[color] = v
				c.schedule(true)
			})
			lf.SetValue(set.Labels[color])
			lf.Height, lf.FontSize = 28, 12
			lf.Label = "What the " + highlight.ColorLabels[color] + " color marks"
			small := ui.Text(slot, 10.5, ui.WeightNormal, ui.ToneMuted)
			tb := ui.VBox(2, lf, small)
			tb.Align = ui.AlignStretch
			title = tb
		}
		swatch := newColorButton(purpose, c.colorOf("syn-"+color), func() { c.editColor(color) })
		pattern := ui.NewTextArea("", func(v string) {
			set.Rules[color] = v
			c.schedule(true)
		})
		pattern.SetValue(set.Rules[color])
		pattern.Mono, pattern.FontSize, pattern.Rows, pattern.ReadOnly = true, 11, 2, c.builtIn
		pattern.Label = "Words or pattern for " + purpose
		var extra ui.Widget = pattern
		if c.builtIn {
			extra = c.patternToggle(color, pattern)
		}
		errText := ui.Text("", 10, ui.WeightNormal, ui.ToneBad)
		errText.Wrap = true
		c.errors[color] = errText
		grid.Children = append(grid.Children, ruleCard(toggle, title, swatch, extra, errText))
	}
	actions := ui.HBox(6, smallBtn("Turn all colors on", func() { c.setOff(nil) }), smallBtn("Reset colors", c.resetColors))
	return []ui.Widget{c.toolbar(), editorHint(hintText), meta, grid, actions, c.tryIt()}
}

// patternToggle is the built-in card's <details><summary>Pattern.
func (c *customizer) patternToggle(color string, pattern ui.Widget) ui.Widget {
	d := ui.NewDisclosure("Pattern", c.open[color], pattern)
	d.SummarySize, d.SummaryWeight, d.SummaryTone, d.SummaryPad, d.Gap = 11, 550, ui.ToneMuted, 10, 4
	d.OnToggle = func(open bool) { c.open[color] = open }
	b := boxed(ui.AxisColumn, 0, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Insets{Left: 12, Right: 12, Bottom: 0}}
	}, d)
	b.Align = ui.AlignStretch
	return b
}

// tryIt is .terminal-syntax-preview: the sample and its highlighted copy.
func (c *customizer) tryIt() ui.Widget {
	samples := c.w.samples()
	idx := 0
	if c.universal {
		idx = 1
	}
	area := ui.NewTextArea("", func(v string) {
		if len([]rune(v)) > 20000 {
			v = string([]rune(v)[:20000])
		}
		samples[idx] = v
		c.schedule(false)
	})
	area.SetValue(samples[idx])
	area.Mono, area.FontSize, area.Rows = true, 11, 8
	area.Label = "Try it with your own text"
	font := func(*ui.Ctx) ui.Font { return ui.Font{Family: c.w.look().FontFamily, Size: 11.5} }
	c.preview = &codeBlock{font: font, lineH: func(*ui.Ctx) float64 { return 17.25 }, pad: ui.Sym(8, 10), border: true, radius: 6,
		bg: func(*ui.Ctx) ui.Color { return c.w.look().colors().bg }, fg: func(*ui.Ctx) ui.Color { return c.w.look().colors().fg },
		borderC: func(x *ui.Ctx) ui.Color { return x.Theme.Border },
		lines:   func(*ui.Ctx) [][]styledRun { return c.previewLines() }}
	c.previewBox = ui.NewScroll(c.preview)
	c.sizePreview()
	g := &fracGrid{cols: []float64{1, 1.2}, gapX: 12, gapY: 8}
	g.Children = []ui.Widget{area, c.previewBox}
	b := ui.VBox(8, ui.Text("Try it with your own text", 11, ui.WeightSemibold, ui.ToneText), g)
	b.Align = ui.AlignStretch
	return b
}

func (c *customizer) sizePreview() {
	n := len(strings.Split(c.w.samples()[c.sampleIndex()], "\n"))
	if n > 200 {
		n = 200
	}
	c.previewBox.FixedH = math.Max(150, math.Min(260, 16+float64(n)*17.25+2))
}

func (c *customizer) sampleIndex() int {
	if c.universal {
		return 1
	}
	return 0
}

// previewLines highlights the sample as the terminal would (preview()).
func (c *customizer) previewLines() [][]styledRun {
	text := c.w.samples()[c.sampleIndex()]
	lines := strings.Split(text, "\n")
	if len(lines) > 200 {
		lines = lines[:200]
	}
	view := &View{look: c.w.look()}
	view.col = view.look.colors()
	view.SetColoring(c.col)
	var out [][]styledRun
	for _, l := range lines {
		hits := highlight.Analyze(l, "ssh", c.col.Rules, c.col.Ruleset, c.col.Options)
		out = append(out, styled(l, hits, view))
	}
	return out
}

// render rebuilds the page (the page's render()).
func (c *customizer) render() {
	c.update0()
	if c.universal {
		c.root.Children = c.universalBody()
	} else {
		c.root.Children = c.ruleSetBody()
	}
	c.use.Text = c.useLabel()
	c.showErrors()
	if c.w.x != nil && c.w.x.UI != nil {
		c.w.x.UI.Layout()
		c.w.x.Invalidate()
	}
}

// update0 recomputes the colours the page and its preview use.
func (c *customizer) update0() {
	w := c.w
	look := w.look()
	if c.universal {
		c.col = w.coloringWith("ssh", look, "smart")
		c.col.Ruleset = nil
	} else {
		p := w.syntaxPrefs()
		c.col = w.coloringWith("ssh", look, c.set.ID)
		c.col.Ruleset = highlight.Compile(p.WithSwitches(c.set))
		c.col.Options.NoPromptRule = p.IsOff(c.set.ID, "prompt")
	}
	c.col.On = true
}

// update refreshes colours, errors and the preview without rebuilding.
func (c *customizer) update() {
	c.update0()
	c.showErrors()
	if c.previewBox != nil {
		c.sizePreview()
	}
	if c.w.x != nil && c.w.x.UI != nil {
		c.w.x.UI.Layout()
		c.w.x.Invalidate()
	}
}

func (c *customizer) showErrors() {
	if c.universal || c.errors == nil {
		return
	}
	errs := highlight.Compile(c.set).Errors
	for color, l := range c.errors {
		l.Text = errs[color]
		l.Hidden = l.Text == ""
	}
}

func (c *customizer) schedule(store bool) {
	c.gen++
	gen := c.gen
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(180*time.Millisecond, func() {
		c.w.shell.Post(func() {
			if gen != c.gen {
				return
			}
			c.timer = nil
			if store {
				c.persist()
			}
			c.update()
		})
	})
}

// flush saves typing that is still waiting.
func (c *customizer) flush() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
		c.persist()
	}
}

func (c *customizer) persist() {
	if c.universal || c.builtIn {
		return
	}
	set := highlight.Normalize(c.set)
	set.ID = c.set.ID
	active := false
	c.w.updatePrefs(func(p *highlight.Preferences) {
		for i := range p.Custom {
			if p.Custom[i].ID == set.ID {
				p.Custom[i] = set
			}
		}
		active = p.Active == set.ID
	})
	_ = active
}

func (c *customizer) setOff(slots []string) {
	id := c.set.ID
	c.w.updatePrefs(func(p *highlight.Preferences) {
		if p.Off == nil {
			p.Off = map[string][]string{}
		}
		if len(slots) > 0 {
			p.Off[id] = slots
		} else {
			delete(p.Off, id)
		}
	})
	c.render()
}

func (c *customizer) setSlot(slot string, on bool) {
	cur := c.w.syntaxPrefs().Off[c.set.ID]
	var next []string
	seen := false
	for _, s := range cur {
		if s == slot {
			seen = true
			if on {
				continue
			}
		}
		next = append(next, s)
	}
	if !on && !seen {
		next = append(next, slot)
	}
	c.setOff(next)
}

func (c *customizer) resetColors() {
	id := c.set.ID
	if c.w.syntaxPrefs().Colors[id] == nil {
		return
	}
	c.w.updatePrefs(func(p *highlight.Preferences) { delete(p.Colors, id) })
	c.render()
}

// editColor is editColor(slot, id) for the rule set on the page.
func (c *customizer) editColor(slot string) {
	id := c.set.ID
	label := highlight.SlotLabel(&c.set, slot)
	c.w.pickColor("Choose the color for "+label+" in "+c.set.Name, c.col.Colors["syn-"+slot].String(), c.w.baseSyntaxColor(slot), func(v string) {
		c.w.updatePrefs(func(p *highlight.Preferences) {
			if p.Colors == nil {
				p.Colors = map[string]map[string]string{}
			}
			if p.Colors[id] == nil {
				p.Colors[id] = map[string]string{}
			}
			p.Colors[id][slot] = v
		})
		c.update()
	}, func() {
		c.w.updatePrefs(func(p *highlight.Preferences) {
			delete(p.Colors[id], slot)
			if len(p.Colors[id]) == 0 {
				delete(p.Colors, id)
			}
		})
		c.update()
	})
}

// choose is the footer's Use button.
func (c *customizer) choose() {
	c.flush()
	c.w.chooseProfile(c.set.ID)
	if c.w.settings != nil {
		c.w.settings.refresh()
	}
	name := c.set.Name
	if c.universal {
		name = "Universal"
	}
	c.w.shell.Toast("Using "+name+" for terminal output.", "")
}

func (c *customizer) duplicate() {
	c.flush()
	p := c.w.syntaxPrefs()
	if len(p.Custom) >= highlight.RuleLimits.Custom {
		c.w.toast("You can keep up to " + strconv.Itoa(highlight.RuleLimits.Custom) + " rule sets. Delete one first.")
		return
	}
	name := truncRunes(c.set.Name+" (copy)", highlight.RuleLimits.Name)
	id := p.NewID(name)
	src := c.set
	labels := map[string]string{}
	for _, color := range highlight.Colors {
		labels[color] = highlight.SlotLabel(&src, color)
	}
	rules := map[string]string{}
	for k, v := range src.Rules {
		rules[k] = v
	}
	src.Name, src.Labels, src.Rules = name, labels, rules
	set := highlight.Normalize(src)
	set.ID = id
	from := c.set.ID
	c.w.updatePrefs(func(p *highlight.Preferences) {
		p.Custom = append(p.Custom, set)
		if cols := p.Colors[from]; cols != nil {
			cp := map[string]string{}
			for k, v := range cols {
				cp[k] = v
			}
			p.Colors[id] = cp
		}
		if off := p.Off[from]; off != nil {
			if p.Off == nil {
				p.Off = map[string][]string{}
			}
			p.Off[id] = append([]string(nil), off...)
		}
	})
	c.pick(id)
	c.render()
}

func (c *customizer) remove() {
	if c.builtIn || c.universal {
		return
	}
	if !c.deleteArmed {
		c.deleteArmed = true
		c.render()
		return
	}
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	id := c.set.ID
	c.w.updatePrefs(func(p *highlight.Preferences) {
		if p.Active == id {
			p.Active = "smart"
		}
		var keep []highlight.RuleSet
		for _, s := range p.Custom {
			if s.ID != id {
				keep = append(keep, s)
			}
		}
		p.Custom = keep
		delete(p.Colors, id)
		delete(p.Off, id)
	})
	c.pick("standard")
	c.render()
}

var fileSafe = regexp.MustCompile(`[\\/:*?"<>|]+`)

func (c *customizer) exportSet() {
	c.flush()
	name := strings.TrimSpace(fileSafe.ReplaceAllString(c.set.Name, "_"))
	name = truncRunes(name, 70)
	if name == "" {
		name = "syntax"
	}
	data := highlight.Encode(highlight.ToMsyn(c.set))
	app.SaveFile(c.w.shell, "Export syntax rule set", name+".msyn", "MobaXterm syntax (*.msyn)", "msyn", func(path string) {
		if path == "" {
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			c.w.toast("Could not export the rule set: " + err.Error())
		}
	})
}

func (c *customizer) importFile() {
	c.flush()
	app.OpenFile(c.w.shell, "Import syntax rule set", []app.FileFilter{{Label: "MobaXterm syntax (*.msyn;*.ini;*.txt)", Pattern: "*.msyn;*.ini;*.txt"}, {Label: "All files (*.*)", Pattern: "*.*"}}, func(path string) {
		if path == "" {
			return
		}
		base := filepath.Base(path)
		id, err := c.w.importMsyn(path)
		if err != nil {
			c.w.toast("Could not import " + base + ": " + err.Error())
			return
		}
		c.pick(id)
		c.render()
		c.w.shell.Toast(`Imported 1 rule set. Choose "Use this rule set" to apply it.`, "")
	})
}

type importError string

func (e importError) Error() string { return string(e) }

var underscores = regexp.MustCompile(`_+`)
var extension = regexp.MustCompile(`\.[^.]+$`)

// importMsyn adds a rule set from a .msyn file and returns its id.
func (w *Workspace) importMsyn(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.Size() > 256*1024 {
		return "", importError("The file is larger than 256 KB.")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	set, err := highlight.ParseMsyn(data)
	if err != nil {
		return "", err
	}
	p := w.syntaxPrefs()
	if len(p.Custom) >= highlight.RuleLimits.Custom {
		return "", importError("You can keep up to " + strconv.Itoa(highlight.RuleLimits.Custom) + " rule sets.")
	}
	fileName := strings.TrimSpace(underscores.ReplaceAllString(extension.ReplaceAllString(filepath.Base(path), ""), " "))
	taken := func(name string) bool {
		for _, s := range append(append([]highlight.RuleSet{}, highlight.BuiltIn...), p.Custom...) {
			if strings.EqualFold(s.Name, name) {
				return true
			}
		}
		return false
	}
	stem := fileName
	if stem == "" {
		stem = set.Name
	}
	name := stem
	if name == "" {
		name = "Imported syntax"
	}
	for n := 2; taken(name) && n < 100; n++ {
		name = stem + " " + strconv.Itoa(n)
	}
	id := p.NewID(name)
	set.Name = truncRunes(name, highlight.RuleLimits.Name)
	set.ID = id
	w.updatePrefs(func(p *highlight.Preferences) { p.Custom = append(p.Custom, set) })
	return id, nil
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// fracGrid is a CSS grid of fractional columns; span marks children that take
// a whole row (grid-column:1/-1).
type fracGrid struct {
	ui.Node
	cols       []float64
	gapX, gapY float64
	span       map[int]bool
}

func (g *fracGrid) place(x *ui.Ctx, width float64, lay bool, top ui.Point) float64 {
	total := 0.0
	for _, f := range g.cols {
		total += f
	}
	free := width - g.gapX*float64(len(g.cols)-1)
	widths := make([]float64, len(g.cols))
	for i, f := range g.cols {
		widths[i] = free * f / total
	}
	y := 0.0
	col := 0
	var row []int
	flush := func() {
		if len(row) == 0 {
			return
		}
		h := 0.0
		for i, idx := range row {
			wd := widths[i]
			if g.span[idx] {
				wd = width
			}
			h = math.Max(h, ui.MeasureOf(x, g.Children[idx], ui.Size{W: wd, H: math.Inf(1)}).H)
		}
		if lay {
			px := top.X
			for i, idx := range row {
				wd := widths[i]
				if g.span[idx] {
					wd = width
				}
				g.Children[idx].Layout(x, ui.Rect{X: px, Y: top.Y + y, W: wd, H: h})
				px += wd + g.gapX
			}
		}
		y += h + g.gapY
		row, col = nil, 0
	}
	for i, ch := range g.Children {
		if ch.Base().Hidden {
			continue
		}
		if g.span[i] {
			flush()
			row = []int{i}
			flush()
			continue
		}
		row = append(row, i)
		col++
		if col == len(g.cols) {
			flush()
		}
	}
	flush()
	if y > 0 {
		y -= g.gapY
	}
	return y
}

func (g *fracGrid) Measure(x *ui.Ctx, s ui.Size) ui.Size {
	return ui.Size{W: s.W, H: g.place(x, s.W, false, ui.Point{})}
}
func (g *fracGrid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	g.place(x, r.W, true, ui.Point{X: r.X, Y: r.Y})
}
func (g *fracGrid) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &g.Node) }
func (g *fracGrid) Event(*ui.Ctx, *ui.Event) bool { return false }

// cardRow is grid-template-columns:auto minmax(0,1fr) auto with
// align-items:center: the middle cell wraps in the width left over.
type cardRow struct {
	ui.Node
	gap float64
}

func (r *cardRow) sizes(x *ui.Ctx, width float64) (a, b, c ui.Size) {
	a = ui.MeasureOf(x, r.Children[0], ui.Size{W: width, H: math.Inf(1)})
	c = ui.MeasureOf(x, r.Children[2], ui.Size{W: width, H: math.Inf(1)})
	mid := math.Max(0, width-a.W-c.W-2*r.gap)
	b = ui.MeasureOf(x, r.Children[1], ui.Size{W: mid, H: math.Inf(1)})
	b.W = mid
	return
}

func (r *cardRow) Measure(x *ui.Ctx, s ui.Size) ui.Size {
	a, b, c := r.sizes(x, s.W)
	return ui.Size{W: s.W, H: math.Max(a.H, math.Max(b.H, c.H))}
}

func (r *cardRow) Layout(x *ui.Ctx, rect ui.Rect) {
	r.Bounds = rect
	a, b, c := r.sizes(x, rect.W)
	px := rect.X
	for i, sz := range []ui.Size{a, b, c} {
		r.Children[i].Layout(x, ui.Rect{X: px, Y: rect.Y + (rect.H-sz.H)/2, W: sz.W, H: sz.H})
		px += sz.W + r.gap
	}
}
func (r *cardRow) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &r.Node) }
func (r *cardRow) Event(*ui.Ctx, *ui.Event) bool { return false }
