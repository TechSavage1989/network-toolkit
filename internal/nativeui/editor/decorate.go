package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// Difference kinds of a comparison (mapLines in editor_disk_compare.go).
const (
	diffNone    = 0
	diffRemoved = 1
	diffAdded   = 2
	diffChanged = 3
	diffMoved   = 4
)

// lineDeco is how a comparison marks one line: the gutter's .nt-compare-line
// and the text's .nt-disk-compare-color (editor-disk-compare.js paintDifferences).
type lineDeco struct {
	kind      int
	current   bool       // the caret's line and its counterpart (is-current)
	underline bool       // Underline changes
	chars     [][2]int64 // changed characters (UTF-16 columns), intraline
	title     string
}

// diffColors are the page's --bad, --good and --warn inside #pageContent:
// the diagnostic colours (applyDiagnosticColors). Moved is var(--info),
// which the page never defines, so it shows in the inherited muted colour.
type diffColors struct{ bad, good, warn, info ui.Color }

var defaultDiffColors = diffColors{bad: ui.Hex("#e23e50"), good: ui.Hex("#249a6a"), warn: ui.Hex("#e9b53e")}

// themed is the palette with Moved in the theme's muted colour.
func (k diffColors) themed(t ui.Theme) diffColors { k.info = t.Muted; return k }

func (k diffColors) of(kind int) ui.Color {
	switch kind {
	case diffRemoved:
		return k.bad
	case diffAdded:
		return k.good
	case diffMoved:
		return k.info
	}
	return k.warn
}

var diffSymbols = map[int]string{diffAdded: "+", diffRemoved: "−", diffChanged: "~", diffMoved: "↔"}

// paintDecorations paints the comparison's line colours under the text and
// numbers: the gutter cell at 16%, the row at 14% (the accent at 16% with
// a border above and below for the current line), an underline at 60% and
// the changed characters at 33% of the Modified colour.
func (v *View) paintDecorations(x *ui.Ctx, c ui.Canvas, d *Document, rows []vrow, g float64, tr ui.Rect) {
	r := v.Bounds
	lh := v.lineH()
	k := defaultDiffColors.themed(x.Theme)
	f := x.Theme.MonoFont(v.FontSize, ui.WeightBold)
	c.PushClip(ui.Rect{X: r.X, Y: tr.Y, W: r.W, H: tr.H})
	for _, row := range rows {
		dc := v.Decorate(d, row.line)
		if dc == nil || dc.kind == diffNone && !dc.current {
			continue
		}
		col := k.of(dc.kind)
		y := row.y
		if dc.kind != diffNone {
			c.FillRect(ui.Rect{X: r.X, Y: y, W: g - 1, H: lh}, ui.Mix(col, 0.16, ui.Transparent))
			if row.first {
				c.Text(f, col, r.X+3, y+(lh-ui.LineHeight(f))/2, diffSymbols[dc.kind])
			}
		}
		band := ui.Rect{X: tr.X, Y: y, W: tr.W, H: lh}
		if dc.current {
			c.FillRect(band, ui.Mix(x.Theme.Accent, 0.16, ui.Transparent))
			if row.first {
				c.FillRect(ui.Rect{X: band.X, Y: y, W: band.W, H: 1}, ui.Mix(x.Theme.Accent, 0.6, ui.Transparent))
			}
			if row.last {
				c.FillRect(ui.Rect{X: band.X, Y: y + lh - 1, W: band.W, H: 1}, ui.Mix(x.Theme.Accent, 0.6, ui.Transparent))
			}
		} else {
			c.FillRect(band, ui.Mix(col, 0.14, ui.Transparent))
		}
		if dc.underline && dc.kind != diffMoved && dc.kind != diffNone && row.last {
			c.FillRect(ui.Rect{X: band.X, Y: y + lh - 1, W: band.W, H: 1}, ui.Mix(col, 0.6, ui.Transparent))
		}
		if len(dc.chars) > 0 {
			left := tr.X + padLeft - d.ScrollX - row.start.px
			c.PushClip(tr)
			for _, ch := range dc.chars {
				a, b := max(ch[0], row.start.col), min(ch[1], row.end)
				if b <= a && !(row.last && ch[1] > row.end) {
					continue
				}
				x0, x1 := v.xIn(x, row.s, row.start, a), v.xIn(x, row.s, row.start, b)
				c.FillRect(ui.Rect{X: left + x0, Y: y, W: math.Max(0, x1-x0), H: lh}, ui.Mix(k.warn, 0.33, ui.Transparent))
			}
			c.PopClip()
		}
	}
	c.PopClip()
}

// topLine is the line at the top of the view and how far it has scrolled
// past it (0..1).
func (v *View) topLine() (int64, float64) {
	d := v.Doc
	if d == nil {
		return 0, 0
	}
	lh := v.lineH()
	if v.aligned() {
		if line, f, ok := v.alignedTop(); ok {
			return line, f
		}
	}
	if v.Wrap {
		f := math.Max(0, d.wrapPx-padTop) / lh
		return d.wrapLine, math.Min(0.999, f-math.Floor(f))
	}
	t := math.Max(0, (d.ScrollY-padTop)/lh)
	return int64(t), t - math.Floor(t)
}

// goLine puts line n (and fraction f of it) at the top of the view.
func (v *View) goLine(n int64, f float64) {
	d := v.Doc
	if d == nil {
		return
	}
	n = max(0, min(n, d.Lines()-1))
	lh := v.lineH()
	if v.aligned() {
		a := v.Align
		a.rowFor(n, v.linesInView(), func(r int64) {
			if v.Align == a && v.Doc == d {
				a.top, a.px = r, padTop+f*lh
				if r == 0 && f == 0 {
					a.px = 0
				}
				d.ScrollY = padTop + (float64(r)+f)*lh
				if r == 0 && f == 0 {
					d.ScrollY = 0
				}
				v.clampScroll()
			}
		})
	} else if v.Wrap {
		d.wrapLine, d.wrapPx = n, padTop+f*lh
	} else {
		d.ScrollY = padTop + (float64(n)+f)*lh
		if n == 0 && f == 0 {
			d.ScrollY = 0
		}
		v.clampScroll()
	}
	d.Ensure(n, v.linesInView())
}

// linesInView is how many lines fit (Math.ceil(clientHeight / lineHeight) + 6).
func (v *View) linesInView() int64 {
	return int64(math.Ceil(v.Bounds.H/v.lineH())) + 6
}
