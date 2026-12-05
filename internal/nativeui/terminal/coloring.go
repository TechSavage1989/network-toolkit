package terminal

// Output highlighting on the console (terminal-highlight.js attach): each
// visible logical line (wrapped rows joined, at most 64 rows) is analyzed by
// the highlight package; default or neutral text on the console background,
// not inverse and not hidden, takes the highlight colour, and every
// highlight may draw its underline. Cells and copied text never change.

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/term"
	"networktoolkit/internal/nativeui/terminal/highlight"
)

// Coloring is what a session's highlighting uses, from the saved settings
// (terminal-appearance.js highlightOptions and enabled).
type Coloring struct {
	On             bool
	Language       string
	Rules          highlight.Enabled
	Ruleset        *highlight.Matcher
	Options        highlight.Options
	Colors         map[string]ui.Color
	Underlines     bool
	LinkUnderlines bool
	ShellOverrides map[string]bool
}

// themeMode is the page's mode(): light when the console background is bright.
func themeMode(p Palette) string {
	c := strings.TrimPrefix(p.Background, "#")
	if len(c) != 6 {
		return "dark"
	}
	lum := 0.0
	for i, w := range []float64{0.2126, 0.7152, 0.0722} {
		n, _ := strconv.ParseUint(c[i*2:i*2+2], 16, 8)
		v := float64(n) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		lum += w * v
	}
	if lum > 0.35 {
		return "light"
	}
	return "dark"
}

var slotNames = [16]string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white", "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"}

// themeMap is the terminal theme as the page's slot names.
func themeMap(p Palette) map[string]string {
	m := map[string]string{"background": p.Background, "foreground": p.Foreground, "cursor": p.Cursor, "selectionBackground": p.Selection}
	for i, n := range slotNames {
		m[n] = p.ANSI[i]
	}
	return m
}

// coloring reads the highlighting settings for one session type.
func (w *Workspace) coloring(language string, look Look) Coloring {
	return w.coloringWith(language, look, "")
}

// coloringWith colours with the given profile ("" for the chosen one); the
// Customize dialog previews a rule set that is not in use with it.
func (w *Workspace) coloringWith(language string, look Look, profile string) Coloring {
	raw := map[string]json.RawMessage{}
	w.store().Get("terminalAppearance", &raw)
	boolOr := func(key string, def bool) bool {
		var b bool
		if json.Unmarshal(raw[key], &b) == nil && raw[key] != nil {
			return b
		}
		return def
	}
	c := Coloring{Language: language, Underlines: boolOr("highlightUnderlines", true), LinkUnderlines: boolOr("highlightLinkUnderlines", true), Rules: highlight.Enabled{}, ShellOverrides: map[string]bool{}}
	var prompt string
	_ = json.Unmarshal(raw["promptHighlight"], &prompt)
	if prompt == "always" || prompt == "off" {
		c.Options.Prompt = prompt
	}
	var rules map[string]any
	_ = json.Unmarshal(raw["highlightRules"], &rules)
	for _, k := range highlight.Kinds {
		if b, ok := rules[k[0]].(bool); ok && !b {
			c.Rules[k[0]] = false
		}
	}
	var custom map[string]string
	_ = json.Unmarshal(raw["highlightColors"], &custom)
	mode := themeMode(look.Palette)
	theme := themeMap(look.Palette)
	base := highlight.Palette(mode == "light", custom)
	colors := map[string]string{}
	for k, v := range base {
		colors[k] = v
	}
	colors["prompt-name"] = base["prompt"]
	colors["prompt-plain"] = look.Palette.Foreground

	// Shells: their own switch and colors.
	var shells map[string]struct {
		Enabled *bool             `json:"enabled"`
		Colors  map[string]string `json:"colors"`
	}
	_ = json.Unmarshal(raw["shells"], &shells)
	shellPrefs := shells[language]
	if highlight.ShellSupported(language) {
		c.On = shellPrefs.Enabled == nil || *shellPrefs.Enabled
		for k, v := range highlight.ShellPalette(theme, mode == "light", shellPrefs.Colors) {
			colors[k] = v
		}
		for _, role := range highlight.ShellRoles {
			if v := shellPrefs.Colors[role[0]]; len(v) == 7 && strings.HasPrefix(v, "#") {
				if _, err := ui.ParseHex(v); err == nil {
					c.ShellOverrides[role[0]] = true
				}
			}
		}
	} else {
		c.On = w.store().Bool("terminalHighlight", true)
		// A MobaXterm-style rule set replaces Universal when one is chosen.
		var syntaxRaw json.RawMessage
		w.store().Get("terminalSyntax", &syntaxRaw)
		prefs := highlight.ReadPreferences(syntaxRaw)
		pick := func(name string) string {
			if mode == "dark" {
				return theme["bright"+strings.ToUpper(name[:1])+name[1:]]
			}
			return theme[name]
		}
		for _, slot := range []string{"red", "green", "yellow", "blue", "magenta", "cyan"} {
			colors["syn-"+slot] = pick(slot)
		}
		colors["syn-underline"] = theme["foreground"]
		if profile != "" {
			prefs.Active = profile
		}
		if prefs.Active != "smart" {
			if set := prefs.Find(prefs.Active); set != nil {
				c.Ruleset = highlight.Compile(prefs.WithSwitches(*set))
				c.Options.NoPromptRule = prefs.IsOff(set.ID, "prompt")
				for slot, v := range prefs.Colors[set.ID] {
					colors["syn-"+slot] = v
				}
			}
		} else {
			c.Options.NoPromptRule = !c.Rules.On("prompt")
		}
	}
	c.Colors = map[string]ui.Color{}
	for k, v := range colors {
		if col, err := ui.ParseHex(v); err == nil {
			c.Colors[k] = col
		}
	}
	return c
}

// rowMark is one highlighted run of cells on a row.
type rowMark struct {
	x, w      int
	kind      string
	colorable bool
}

// rowEntry maps a logical line's characters back to one row's cells.
type rowEntry struct {
	line                            int
	start, end                      int
	starts, ends                    []int
	hidden, colorable, overrideable []bool
}

func colorNumber(s string) (uint32, bool) {
	c, err := ui.ParseHex(s)
	if err != nil || !strings.HasPrefix(s, "#") || len(s) != 7 && len(s) != 4 {
		return 0, false
	}
	return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B), true
}

// neutralForeground is the page's foregroundPolicy.
func (v *View) neutralForeground(a term.Attr) bool {
	if a.FG.IsDefault() {
		return true
	}
	normal, hasNormal := colorNumber(v.look.Palette.Foreground)
	neutral := func(rgb uint32) bool {
		if hasNormal && rgb == normal {
			return true
		}
		r, g, b := rgb>>16&255, rgb>>8&255, rgb&255
		return max(r, g, b)-min(r, g, b) <= 32
	}
	if r, g, b, ok := a.FG.RGB(); ok {
		return neutral(uint32(r)<<16 | uint32(g)<<8 | uint32(b))
	}
	i, ok := a.FG.Index()
	if !ok {
		return false
	}
	if i < 16 {
		if i != 0 && i != 7 && i != 8 && i != 15 {
			return false
		}
		rgb, ok := colorNumber(v.look.Palette.ANSI[i])
		return !ok || neutral(rgb)
	}
	if i >= 232 {
		return true
	}
	cube := i - 16
	return cube/36 == cube/6%6 && cube/6%6 == cube%6
}

// normalBackground is the page's backgroundPolicy.
func (v *View) normalBackground(a term.Attr) bool {
	if a.BG.IsDefault() {
		return true
	}
	normal, ok := colorNumber(v.look.Palette.Background)
	if !ok {
		return false
	}
	var rgb uint32
	if r, g, b, ok := a.BG.RGB(); ok {
		rgb = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	} else if i, ok := a.BG.Index(); ok {
		switch {
		case i < 16:
			n, ok := colorNumber(v.look.Palette.ANSI[i])
			if !ok {
				return false
			}
			rgb = n
		case i <= 231:
			levels := [6]uint32{0, 95, 135, 175, 215, 255}
			cube := i - 16
			rgb = levels[cube/36]<<16 | levels[cube/6%6]<<8 | levels[cube%6]
		default:
			rgb = uint32(8+10*(i-232)) * 0x010101
		}
	} else {
		return false
	}
	d := func(a, b uint32) bool { return max(a, b)-min(a, b) <= 32 }
	return d(rgb>>16&255, normal>>16&255) && d(rgb>>8&255, normal>>8&255) && d(rgb&255, normal&255)
}

// collect joins the wrapped rows around absolute line n into one logical line.
func (v *View) collect(n int) (string, []rowEntry, bool) {
	first, last, steps := n, n, 0
	for first > v.Emu.Trimmed() {
		l := v.line(first)
		if l == nil || !l.Wrapped {
			break
		}
		if steps++; steps >= highlight.Limits.WrapRows {
			return "", nil, false
		}
		first--
	}
	for {
		l := v.line(last + 1)
		if l == nil || !l.Wrapped {
			break
		}
		if steps++; steps >= highlight.Limits.WrapRows {
			return "", nil, false
		}
		last++
	}
	cols, _ := v.Emu.Size()
	if cols > highlight.Limits.Columns {
		return "", nil, false
	}
	shell := highlight.ShellSupported(v.Coloring.Language)
	var text []rune
	var rows []rowEntry
	for row := first; row <= last; row++ {
		l := v.line(row)
		if l == nil {
			return "", nil, false
		}
		e := rowEntry{line: row, start: len(text)}
		columns := min(cols, len(l.Cells))
		if row < last {
			for columns > 0 && l.Cells[columns-1].Ch == 0 {
				columns--
			}
		}
		for col := 0; col < columns; col++ {
			cell := l.Cells[col]
			if cell.Width == 0 {
				continue
			}
			chars := string(cell.Ch) + l.Combining(col)
			if cell.Ch == 0 {
				chars = " "
			}
			rs := []rune(chars)
			if len(text)+len(rs) > highlight.Limits.Text {
				return "", nil, false
			}
			hidden := cell.Attr.Flags&term.AttrInvisible != 0
			bgIndex, isIndex := cell.Attr.BG.Index()
			localBlack := shell && isIndex && bgIndex == 0
			inverse := cell.Attr.Flags&term.AttrInverse != 0
			over := (v.normalBackground(cell.Attr) || localBlack) && !inverse && !hidden
			colorable := over && v.neutralForeground(cell.Attr)
			text = append(text, rs...)
			for range rs {
				e.starts = append(e.starts, col)
				e.ends = append(e.ends, min(cols, col+int(max(cell.Width, 1))))
				e.hidden = append(e.hidden, hidden)
				e.colorable = append(e.colorable, colorable)
				e.overrideable = append(e.overrideable, over)
			}
		}
		e.end = len(text)
		rows = append(rows, e)
	}
	return string(text), rows, true
}

// coloringKey identifies settings for the cache.
func (c Coloring) key() string {
	b, _ := json.Marshal([]any{c.On, c.Language, c.Rules, c.Options, c.Ruleset != nil && c.Ruleset.Key != "", rulesetKey(c.Ruleset)})
	return string(b)
}

func rulesetKey(m *highlight.Matcher) string {
	if m == nil {
		return ""
	}
	return m.Key
}

// marks returns the highlighted runs of absolute line n.
func (v *View) marks(n int) []rowMark {
	if !v.Coloring.On || v.Emu.AltScreen() {
		return nil
	}
	text, rows, ok := v.collect(n)
	if !ok || text == "" {
		return nil
	}
	var sig strings.Builder
	sig.WriteString(text)
	for _, r := range rows {
		sig.WriteByte(1)
		for i := range r.hidden {
			b := byte('0')
			if r.hidden[i] {
				b |= 1
			}
			if r.colorable[i] {
				b |= 2
			}
			if r.overrideable[i] {
				b |= 4
			}
			sig.WriteByte(b)
		}
	}
	key := v.coloringKey + "\x02" + strconv.Itoa(n-rows[0].line) + "\x02" + sig.String()
	if m, ok := v.markCache[key]; ok {
		return m
	}
	hits := v.hitCache[text]
	if hits == nil {
		hits = highlight.Analyze(text, v.Coloring.Language, v.Coloring.Rules, v.Coloring.Ruleset, v.Coloring.Options)
		if hits == nil {
			hits = []highlight.Hit{}
		}
		if len(v.hitCache) > 4096 {
			v.hitCache = map[string][]highlight.Hit{}
		}
		v.hitCache[text] = hits
	}
	var row *rowEntry
	for i := range rows {
		if rows[i].line == n {
			row = &rows[i]
		}
	}
	var out []rowMark
	shell := highlight.ShellSupported(v.Coloring.Language)
	for _, hit := range hits {
		hidden := false
		for _, r := range rows {
			for i := max(hit.Start, r.start); i < min(hit.End, r.end); i++ {
				hidden = hidden || r.hidden[i-r.start]
			}
		}
		if hidden || row == nil {
			continue
		}
		first, last := max(hit.Start, row.start), min(hit.End, row.end)
		replaces := hit.Kind == "prompt-name" || hit.Kind == "prompt-plain"
		canColor := func(i int) bool {
			k := i - row.start
			return row.colorable[k] || replaces && row.overrideable[k] || shell && strings.HasPrefix(hit.Kind, "shell-") && v.Coloring.ShellOverrides[hit.Kind[6:]] && row.overrideable[k]
		}
		for start := first; start < last; {
			colorable := canColor(start)
			finish := start + 1
			for finish < last && canColor(finish) == colorable {
				finish++
			}
			x, end := row.starts[start-row.start], row.ends[finish-row.start-1]
			if end > x {
				out = append(out, rowMark{x: x, w: end - x, kind: hit.Kind, colorable: colorable})
			}
			start = finish
		}
	}
	if len(v.markCache) > 2048 {
		v.markCache = map[string][]rowMark{}
	}
	v.markCache[key] = out
	return out
}

// SetColoring changes the highlighting settings.
func (v *View) SetColoring(c Coloring) {
	v.Coloring = c
	v.coloringKey = c.key()
	v.markCache = map[string][]rowMark{}
	v.hitCache = map[string][]highlight.Hit{}
}

// underlined says whether a highlight draws its underline, and how.
func (v *View) underline(kind string) (style string, width float64, ok bool) {
	if strings.HasPrefix(kind, "syn-") {
		return "solid", 1, kind == "syn-underline"
	}
	if highlight.ShellSupported(v.Coloring.Language) {
		return "", 0, false
	}
	lined := v.Coloring.Underlines
	switch {
	case kind == "url":
		lined = v.Coloring.LinkUnderlines
	case kind == "prompt-plain", (kind == "prompt-name" || kind == "prompt") && v.Coloring.Ruleset != nil:
		lined = false
	}
	if !lined {
		return "", 0, false
	}
	mark := highlight.Marks[kind]
	if kind == "prompt-name" {
		mark = highlight.Marks["prompt"]
	}
	if mark.Style == "" {
		mark.Style, mark.Width = "solid", 1
	}
	return mark.Style, float64(mark.Width), true
}

// paintUnderline draws a CSS-like bottom border inside the cells.
func paintUnderline(c ui.Canvas, x0, x1, bottom float64, style string, width float64, col ui.Color) {
	line := func(a, b, y, w float64) { c.Line(ui.Point{X: a, Y: y}, ui.Point{X: b, Y: y}, w, col) }
	switch style {
	case "double":
		// CSS double: two lines of a third of the width each.
		t := math.Max(1, math.Round(width/3))
		line(x0, x1, bottom-t/2, t)
		line(x0, x1, bottom-width+t/2, t)
	case "dotted", "dashed":
		dash, gap := width, width
		if style == "dashed" {
			dash, gap = 3*width, 2*width
		}
		for a := x0; a < x1; a += dash + gap {
			line(a, math.Min(a+dash, x1), bottom-width/2, width)
		}
	default:
		line(x0, x1, bottom-width/2, width)
	}
}
