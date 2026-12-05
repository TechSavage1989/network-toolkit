package editor

import (
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// guideView is .nt-find-guide: the syntax guide of the Search Mode, a short
// note and rows that insert their token at the cursor of the last field.
type guideView struct {
	ui.Node
	f      *finder
	scroll float64
	rows   []guideHit
}

type guideHit struct {
	r      ui.Rect
	insert string
	field  string
}

const guideMaxH = 170.0

func newGuideView(f *finder) *guideView {
	g := &guideView{f: f}
	g.Label = "Syntax guide"
	return g
}

// parts is what the guide shows for the mode and tab: paragraphs and row
// lists, in order.
type guidePart struct {
	text   string
	strong bool
	rows   []guideRow
	field  string
}

func (g *guideView) parts() []guidePart {
	f := g.f
	switch f.opts.mode {
	case "normal":
		return []guidePart{{text: "Normal finds the text exactly as typed. Choose Extended or Regular expression to see what their characters mean here."}}
	case "extended":
		return []guidePart{
			{text: "Extended: these stand for other characters in Find what and Replace with. Click one to insert it."},
			{rows: findGuide["extended"]},
			{text: `\0 is refused: no text in the editor can hold a NUL character.`},
		}
	}
	out := []guidePart{
		{text: "Regular expression: click one to insert it at the cursor. The same rules apply to every document."},
		{rows: findGuide["regex"], field: "find"},
	}
	if f.tab == "replace" {
		out = append(out, guidePart{text: "In Replace with", strong: true}, guidePart{rows: findGuide["replace"], field: "replace"})
	}
	return append(out, guidePart{text: notSupported})
}

const guideRowH = 34.0

func (g *guideView) content(x *ui.Ctx, w float64, paint func(kind string, r ui.Rect, p guidePart, row guideRow)) float64 {
	y := 6.0
	inner := w - 16
	f := x.Theme.SansFont(11, ui.WeightNormal)
	for _, p := range g.parts() {
		if p.rows == nil {
			lines := wrapWords(x, f, p.text, inner)
			h := float64(len(lines)) * 15
			if paint != nil {
				paint("text", ui.Rect{X: 8, Y: y + 2, W: inner, H: h}, p, guideRow{})
			}
			y += h + 7
			continue
		}
		colW := (inner - 8) / 2
		for i, row := range p.rows {
			r := ui.Rect{X: 8 + float64(i%2)*(colW+8), Y: y + float64(i/2)*(guideRowH+1), W: colW, H: guideRowH}
			if paint != nil {
				paint("row", r, p, row)
			}
		}
		y += float64((len(p.rows)+1)/2) * (guideRowH + 1)
	}
	return y + 6
}

func wrapWords(x *ui.Ctx, f ui.Font, s string, w float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		next := word
		if line != "" {
			next = line + " " + word
		}
		if line != "" && x.Measure(f, next).W > w {
			lines = append(lines, line)
			line = word
		} else {
			line = next
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func (g *guideView) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	return ui.Size{W: avail.W, H: math.Min(guideMaxH, g.content(x, avail.W, nil)+2)}
}

func (g *guideView) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	total := g.content(x, r.W, nil)
	g.scroll = math.Max(0, math.Min(g.scroll, total-r.H+2))
}

func (g *guideView) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := g.Bounds
	c.FillRoundRect(r, 7, t.Panel2)
	c.StrokeRoundRect(r, 7, 1, t.Border)
	c.PushClip(r.Inset(ui.Uniform(1)))
	defer c.PopClip()
	g.rows = g.rows[:0]
	p := x.Pointer()
	small := t.SansFont(11, ui.WeightNormal)
	tiny := t.SansFont(10, ui.WeightNormal)
	code := t.MonoFont(12, ui.WeightSemibold)
	ox, oy := r.X, r.Y-g.scroll
	g.content(x, r.W, func(kind string, b ui.Rect, part guidePart, row guideRow) {
		b.X += ox
		b.Y += oy
		if kind == "text" {
			col := t.Muted
			f := small
			if part.strong {
				col, f = t.Text, t.SansFont(11, ui.WeightSemibold)
			}
			for i, line := range wrapWords(x, f, part.text, b.W) {
				c.Text(f, col, b.X, b.Y+float64(i)*15, line)
			}
			return
		}
		g.rows = append(g.rows, guideHit{r: b, insert: row.insert, field: part.field})
		if x.Hovered(g) && b.Contains(p) {
			c.FillRoundRect(b, 5, t.Hover)
		}
		c.Text(code, t.Accent, b.X+5, b.Y+3, row.token)
		mx := b.X + 5 + 86 + 6
		mw := b.W - (mx - b.X) - 5
		c.Text(small, t.Text, mx, b.Y+3, ui.TextFits(c, small, row.meaning, mw))
		c.Text(tiny, t.Muted, mx, b.Y+18, ui.TextFits(c, tiny, row.example, mw))
	})
}

func (g *guideView) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove, ui.MouseLeave:
		x.Invalidate()
		return e.Kind == ui.MouseMove
	case ui.MouseWheel:
		g.scroll -= e.Wheel * wheelPixels
		g.Layout(x, g.Bounds)
		x.Invalidate()
		return true
	case ui.MouseDown:
		return true
	case ui.MouseUp:
		for _, h := range g.rows {
			if h.r.Contains(e.Pos) {
				g.f.insertToken(h.insert, h.field)
				return true
			}
		}
		return true
	}
	return false
}

// insertToken puts a guide row's token at the cursor of its field (or the
// field used last).
func (f *finder) insertToken(text, field string) {
	in := f.win.query.field
	if field == "replace" || field == "" && f.lastField == "replace" {
		in = f.win.replace.field
	}
	back := 0
	if i := strings.Index(text, "‸"); i >= 0 {
		back = len([]rune(text[i+len("‸"):]))
		text = strings.Replace(text, "‸", "", 1)
	}
	f.e.focusIn(in)
	in.Insert(text, back)
}
