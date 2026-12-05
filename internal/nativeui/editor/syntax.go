package editor

import (
	"regexp"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/syntax"
)

// codeColors are the editor palette's --nt-code-* colours.
type codeColors struct {
	bg, fg, comment, str, keyword, number, property ui.Color
}

// editorColorDefaults are the Custom palette's starting colours.
var editorColorDefaults = map[string]string{"bg": "#202535", "fg": "#e5eaf4", "comment": "#97c8aa", "string": "#edcb98", "keyword": "#a8bbff", "number": "#ddb8f2", "property": "#99dbe7"}

var palettes = map[string]map[string]string{
	"dark":         {"bg": "#18202e", "fg": "#dee8f5", "comment": "#87b5a0", "string": "#eed093", "keyword": "#98bdff", "number": "#d0a9f4", "property": "#90d8dd"},
	"light":        {"bg": "#fbfdff", "fg": "#233145", "comment": "#49816b", "string": "#a06318", "keyword": "#315ca9", "number": "#7445aa", "property": "#147c95"},
	"pastel":       {"bg": "#2d293d", "fg": "#eee8f6", "comment": "#9bc9a6", "string": "#ecd5ac", "keyword": "#b4cfff", "number": "#e2bcf4", "property": "#b1e4e0"},
	"forest":       {"bg": "#1f322b", "fg": "#e9f3e7", "comment": "#83bc9d", "string": "#f0d4a0", "keyword": "#a5cde2", "number": "#d0b3e6", "property": "#9fdbbf"},
	"highContrast": {"bg": "#000000", "fg": "#ffffff", "comment": "#72ed90", "string": "#ffdd62", "keyword": "#7bd7ff", "number": "#ff9cf1", "property": "#86eff3"},
}

var goodColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// colors resolves the palette as file-editor.css does: Follow app takes the
// app's input and text colours with its own token colours per theme.
func (e *Editor) colors(t ui.Theme) codeColors {
	var m map[string]string
	switch e.paletteName {
	case "custom":
		m = map[string]string{}
		for k, v := range editorColorDefaults {
			m[k] = v
		}
		for k, v := range e.customColors {
			if goodColor.MatchString(v) {
				m[k] = v
			}
		}
	default:
		m = palettes[e.paletteName]
	}
	if m == nil { // auto
		c := codeColors{bg: t.Input, fg: t.Text, comment: ui.Hex("#83b69d"), str: ui.Hex("#e3b978"), keyword: ui.Hex("#91b7ff"), number: ui.Hex("#b69ce8"), property: ui.Hex("#78d7dc")}
		if t.Name == "light" {
			c.comment, c.str, c.keyword, c.number, c.property = ui.Hex("#49816b"), ui.Hex("#a06318"), ui.Hex("#315ca9"), ui.Hex("#7445aa"), ui.Hex("#147c95")
		}
		return c
	}
	return codeColors{bg: ui.Hex(m["bg"]), fg: ui.Hex(m["fg"]), comment: ui.Hex(m["comment"]), str: ui.Hex(m["string"]), keyword: ui.Hex(m["keyword"]), number: ui.Hex(m["number"]), property: ui.Hex(m["property"])}
}

// kind is the colour of an nt-ed-<kind> run.
func (c codeColors) kind(k string) ui.Color {
	switch k {
	case "comment":
		return c.comment
	case "string":
		return c.str
	case "keyword", "function":
		return c.keyword
	case "number":
		return c.number
	case "property", "variable", "type":
		return c.property
	}
	return c.fg
}

// languageOf is the page's languageOf / the disk view's syntaxLanguage: the
// language chosen for the document, else the one recognized in its page.
func (e *Editor) languageOf(d *Document) string {
	if d.Language != "" {
		return d.Language
	}
	if d.syntaxLang != "" {
		return d.syntaxLang
	}
	if d.detectedSeq != d.seq+1 || d.detectedFirst != d.first || d.detectedLines != len(d.lines) {
		text := strings.Join(d.lines, "\n")
		name := syntax.NameOf(d.Path)
		candidate := syntax.Detect(name, text)
		if strings.HasPrefix(candidate, "network-") {
			d.syntaxLang = candidate
		} else if fortiName.MatchString(name) {
			d.syntaxLang = "network-fortios"
		}
		d.detected = candidate
		if d.syntaxLang != "" {
			d.detected = d.syntaxLang
		}
		d.detectedSeq, d.detectedFirst, d.detectedLines = d.seq+1, d.first, len(d.lines)
	}
	if d.detected == "" {
		return "text"
	}
	return d.detected
}

var fortiName = regexp.MustCompile(`(?i)forti(?:gate|net|os).*\.(?:cfg|conf)$`)

// syntaxWindow is the coloured part of a document: lines [first, end) as
// they were at seq in language lang.
type syntaxWindow struct {
	doc         *Document
	seq         uint64
	lang        string
	first, end  int64
	lines       [][]syntax.Span
	pending     bool
	pFrom, pTo  int64
	cancelTimer func()
	ticket      int
}

const syntaxPause = 140 * time.Millisecond

// syntaxSpans returns the colours of lines first..last of d, scheduling a
// new window (8 lines above, 12 below, as the disk view's paintSyntax) when
// the one held does not cover them. Lines without colours get nil.
func (e *Editor) syntaxSpans(x *ui.Ctx, d *Document, first, last int64) func(n int64) []syntax.Span {
	if !e.highlight || d.Binary {
		return nil
	}
	lang := e.languageOf(d)
	if lang == "" || lang == "text" {
		return nil
	}
	w := &e.syntaxWin
	if e.split && e.panes[1].view.Doc == d && e.panes[0].view.Doc != d {
		w = &e.syntaxWin2 // the right pane keeps its own window
	}
	valid := w.doc == d && w.seq == d.seq && w.lang == lang
	lookup := func(n int64) []syntax.Span {
		if !valid || n < w.first || n >= w.end {
			return nil
		}
		return w.lines[n-w.first]
	}
	if valid && w.first <= first && w.end > last {
		return lookup
	}
	// A new window, unless the same one is already on its way.
	from, to := max(0, first-8), min(d.Lines(), last+1+12)
	if w.pending && w.pFrom == from && w.pTo == to && (!valid || w.doc == d) {
		return lookup
	}
	if !d.HasLine(from) || !d.HasLine(to-1) {
		return lookup // the page is still on its way; asked again when it arrives
	}
	if w.cancelTimer != nil {
		w.cancelTimer()
	}
	w.ticket++
	ticket, seq := w.ticket, d.seq
	var text []string
	for n := from; n < to; n++ {
		s, _ := d.Line(n)
		text = append(text, s)
	}
	if !valid {
		*w = syntaxWindow{ticket: ticket}
	}
	w.pending, w.pFrom, w.pTo = true, from, to
	pendingFrom, pendingTo := from, to
	w.cancelTimer = x.Host.After(syntaxPause, func() {
		w.cancelTimer = nil
		joined := strings.Join(text, "\n")
		go func() {
			spans, reason, err := syntax.Paint(joined, lang)
			e.post(func() {
				if w.ticket != ticket || d.seq != seq {
					return
				}
				w.pending = false
				if err != nil || reason != "" {
					return
				}
				*w = syntaxWindow{doc: d, seq: seq, lang: lang, first: pendingFrom, end: pendingTo, lines: splitSpans(text, spans), ticket: ticket}
				e.invalidate()
			})
		}()
	})
	return lookup
}

// splitSpans cuts spans of the joined lines into each line's own columns.
func splitSpans(lines []string, spans []syntax.Span) [][]syntax.Span {
	out := make([][]syntax.Span, len(lines))
	starts := make([]int, len(lines)+1)
	for n, l := range lines {
		starts[n+1] = starts[n] + int(u16len(l)) + 1
	}
	n := 0
	for _, sp := range spans {
		for n+1 < len(lines) && starts[n+1] <= sp.From {
			n++
		}
		for m := n; m < len(lines) && starts[m] < sp.To; m++ {
			end := starts[m+1] - 1
			from, to := max(sp.From, starts[m]), min(sp.To, end)
			if to > from {
				out[m] = append(out[m], syntax.Span{From: from - starts[m], To: to - starts[m], Kind: sp.Kind})
			}
		}
	}
	return out
}
