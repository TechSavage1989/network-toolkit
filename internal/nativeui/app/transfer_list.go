package app

import (
	"math"
	"sort"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// fileList is one browser pane's table (.rb-scroll table): Name, Size and
// Modified, sortable by its headings, with Explorer-style selection
// (click, Ctrl+click, Shift+click, Ctrl+A, arrows), double-click or Enter to
// open a folder and the keys of remote-browser.js (F2, Delete, Backspace).
type fileList struct {
	ui.Node
	pane   *rbPane
	offset float64
	hx     float64
	drag   bool
	grab   float64
	// OnOpen opens a folder (or previews a file); OnMenu shows the context
	// menu at a point; OnKey handles F2, Delete and the copy keys.
	OnOpen   func(e rbEntry)
	OnMenu   func(at ui.Rect)
	OnKey    func(k ui.Key, ctrl bool) bool
	OnSelect func()
	empty    string
	// Actions (the shared files table's Actions column): the buttons of a
	// row and what a press does. NameOpens opens a row with one click on its
	// name, as the page's name buttons do.
	Actions   func(e rbEntry) []string
	OnAction  func(e rbEntry, action string)
	NameOpens bool
	pressed   string
	// DragOut starts a drag of the selection to Windows Explorer (nil where
	// none is offered); pending is a press on a selected row (its index + 1)
	// that becomes a plain click when no drag starts.
	DragOut func(at ui.Point) *explorerOut
	out     *explorerOut
	pending int
}

const fileActionsW = 350

func (l *fileList) actionW() float64 {
	if l.Actions == nil {
		return 0
	}
	return fileActionsW
}

// actionRects lays out a row's buttons in the Actions cell.
func (l *fileList) actionRects(measure func(ui.Font, string) ui.Size, th ui.Theme, cell ui.Rect, labels []string) []ui.Rect {
	f := th.SansFont(11, ui.WeightMedium)
	out := make([]ui.Rect, len(labels))
	px := cell.X + 6
	for i, t := range labels {
		w := measure(f, t).W + 16
		out[i] = ui.Rect{X: px, Y: cell.Y + 2, W: w, H: fileRowH - 4}
		px += w + 6
	}
	return out
}

const (
	fileRowH  = 25
	fileHeadH = 27
	fileMinW  = 420
)

func (l *fileList) Measure(_ *ui.Ctx, avail ui.Size) ui.Size { return ui.Size{W: avail.W, H: 120} }
func (l *fileList) Layout(_ *ui.Ctx, r ui.Rect) {
	l.Bounds = r
	l.offset = math.Max(0, math.Min(l.offset, l.maxOffset()))
	l.hx = math.Max(0, math.Min(l.hx, l.maxHX()))
}

func (l *fileList) rows() []rbEntry { return l.pane.visible() }
func (l *fileList) contentW() float64 {
	if l.Actions != nil {
		return math.Max(330+fileActionsW, l.Bounds.W-8)
	}
	return math.Max(fileMinW, l.Bounds.W-8)
}
func (l *fileList) maxHX() float64 { return math.Max(0, l.contentW()-(l.Bounds.W-8)) }
func (l *fileList) bodyH() float64 {
	h := l.Bounds.H - fileHeadH
	if l.maxHX() > 0 {
		h -= 8
	}
	return math.Max(0, h)
}
func (l *fileList) maxOffset() float64 {
	return math.Max(0, float64(len(l.rows()))*fileRowH-l.bodyH())
}

// widths: Name takes the rest; Size 80, Modified 190 (the page's columns).
func (l *fileList) widths() [4]float64 {
	w := l.contentW()
	a := l.actionW()
	return [4]float64{math.Max(160, w-80-190-a), 80, 190, a}
}

func (l *fileList) reveal(i int) {
	top := float64(i) * fileRowH
	if top < l.offset {
		l.offset = top
	} else if top+fileRowH > l.offset+l.bodyH() {
		l.offset = top + fileRowH - l.bodyH()
	}
}

func (l *fileList) Paint(x *ui.Ctx, c ui.Canvas) {
	r := l.Bounds
	th := x.Theme
	ws := l.widths()
	c.PushClip(r)
	c.FillRect(r, th.Panel)
	// Header (thead: 11 px semibold on panel2).
	c.FillRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: fileHeadH}, th.Panel2)
	c.FillRect(ui.Rect{X: r.X, Y: r.Y + fileHeadH - 1, W: r.W, H: 1}, th.Line)
	hf := th.SansFont(12, ui.WeightSemibold)
	px := r.X - l.hx
	for i, key := range []string{"name", "size", "modified"} {
		title := map[string]string{"name": "Name", "size": "Size", "modified": "Modified"}[key]
		if l.pane.sort == key {
			if l.pane.reverse {
				title += " ↓"
			} else {
				title += " ↑"
			}
		}
		cell := ui.Rect{X: px, Y: r.Y, W: ws[i], H: fileHeadH}
		c.PushClip(cell)
		ui.TextCentered(c, hf, th.Muted, px+8, cell, title)
		c.PopClip()
		if i > 0 {
			c.FillRect(ui.Rect{X: px, Y: r.Y + 5, W: 1, H: fileHeadH - 10}, th.Line)
		}
		px += ws[i]
	}
	if ws[3] > 0 {
		c.FillRect(ui.Rect{X: px, Y: r.Y + 5, W: 1, H: fileHeadH - 10}, th.Line)
		ui.TextCentered(c, hf, th.Muted, px+8, ui.Rect{X: px, Y: r.Y, W: ws[3], H: fileHeadH}, "Actions")
	}
	body := ui.Rect{X: r.X, Y: r.Y + fileHeadH, W: r.W - 8, H: l.bodyH()}
	rows := l.rows()
	f := th.SansFont(12, ui.WeightNormal)
	if len(rows) == 0 {
		msg := l.empty
		if msg == "" {
			msg = "This folder is empty."
			if l.pane.filter != "" {
				msg = "No matching files."
			}
		}
		c.Text(f, th.Muted, body.X+10, body.Y+10, msg)
	}
	c.PushClip(body)
	first := int(l.offset / fileRowH)
	last := min(len(rows), first+int(body.H/fileRowH)+2)
	for i := first; i < last; i++ {
		e := rows[i]
		y := body.Y + float64(i)*fileRowH - l.offset
		row := ui.Rect{X: body.X, Y: y, W: body.W, H: fileRowH}
		selected := l.pane.selected[e.Path]
		hover := x.Hovered(l) && row.Contains(x.Pointer()) && x.Pointer().Y >= body.Y
		switch {
		case selected:
			c.FillRect(row, th.AccentBg)
		case hover:
			c.FillRect(row, ui.Mix(th.AccentBg, 0.5, th.Panel))
		}
		c.FillRect(ui.Rect{X: row.X, Y: row.Bottom() - 1, W: row.W, H: 1}, th.Line.WithAlpha(0.6))
		cx := body.X - l.hx
		// Name with its folder or file icon.
		cell := ui.Rect{X: cx, Y: y, W: ws[0], H: fileRowH}
		c.PushClip(cell)
		icon := "file"
		if e.Directory {
			icon = "folder"
		}
		ui.Icon(c, icon, ui.Rect{X: cx + 8, Y: y + (fileRowH-13)/2, W: 13, H: 13}, th.Muted)
		ui.TextCentered(c, f, th.Text, cx+26, cell, ellipsize(c, f, e.Name, ws[0]-34))
		c.PopClip()
		cx += ws[0]
		size := rbBytes(e.Size)
		if e.Directory {
			size = "Folder"
		}
		cell = ui.Rect{X: cx, Y: y, W: ws[1], H: fileRowH}
		c.PushClip(cell)
		sw := c.MeasureText(f, size).W
		ui.TextCentered(c, f, th.Text, cx+ws[1]-8-sw, cell, size)
		c.PopClip()
		cx += ws[1]
		cell = ui.Rect{X: cx, Y: y, W: ws[2], H: fileRowH}
		c.PushClip(cell)
		ui.TextCentered(c, f, th.Text, cx+8, cell, ellipsize(c, f, rbWhen(e.Modified), ws[2]-12))
		c.PopClip()
		cx += ws[2]
		if ws[3] > 0 {
			cell = ui.Rect{X: cx, Y: y, W: ws[3], H: fileRowH}
			labels := l.Actions(e)
			af := th.SansFont(11, ui.WeightMedium)
			c.PushClip(cell)
			for j, br := range l.actionRects(c.MeasureText, th, cell, labels) {
				hot := x.Hovered(l) && br.Contains(x.Pointer())
				bg := th.Panel
				if hot {
					bg = th.Panel2
				}
				c.FillRoundRect(br, 6, bg)
				c.StrokeRoundRect(br, 6, 1, th.Border)
				tw := c.MeasureText(af, labels[j]).W
				ui.TextCentered(c, af, th.Text, br.X+(br.W-tw)/2, br, labels[j])
			}
			c.PopClip()
		}
	}
	c.PopClip()
	if mo := l.maxOffset(); mo > 0 {
		track := body.H
		h := math.Max(24, track*track/(float64(len(rows))*fileRowH))
		ty := body.Y + (track-h)*l.offset/mo
		c.FillRoundRect(ui.Rect{X: r.Right() - 7, Y: ty, W: 6, H: h}, 3, th.Border)
	}
	if mh := l.maxHX(); mh > 0 {
		track := r.W - 8
		w := math.Max(24, track*track/l.contentW())
		tx := r.X + (track-w)*l.hx/mh
		c.FillRoundRect(ui.Rect{X: tx, Y: r.Bottom() - 7, W: w, H: 6}, 3, th.Border)
	}
	if x.FocusVisible(l) {
		c.StrokeRoundRect(r.Inset(ui.Uniform(1)), 0, 2, th.Accent)
	}
	c.PopClip()
}

func (l *fileList) rowAt(p ui.Point) int {
	if p.Y < l.Bounds.Y+fileHeadH || p.Y > l.Bounds.Y+fileHeadH+l.bodyH() {
		return -1
	}
	i := int((p.Y - l.Bounds.Y - fileHeadH + l.offset) / fileRowH)
	if i < 0 || i >= len(l.rows()) {
		return -1
	}
	return i
}

func (l *fileList) headerAt(px float64) string {
	cx := l.Bounds.X - l.hx
	ws := l.widths()
	for i, key := range []string{"name", "size", "modified"} {
		if px >= cx && px < cx+ws[i] {
			return key
		}
		cx += ws[i]
	}
	return ""
}

// selectRow is rowSelect: plain, Ctrl (toggle) or Shift (range from the anchor).
func (l *fileList) selectRow(i int, ctrl, shift bool) {
	rows := l.rows()
	if i < 0 || i >= len(rows) {
		return
	}
	p := l.pane
	switch {
	case shift && p.anchor >= 0 && p.anchor < len(rows):
		if !ctrl {
			p.selected = map[string]bool{}
		}
		a, b := min(p.anchor, i), max(p.anchor, i)
		for j := a; j <= b; j++ {
			p.selected[rows[j].Path] = true
		}
	case ctrl:
		if p.selected[rows[i].Path] {
			delete(p.selected, rows[i].Path)
		} else {
			p.selected[rows[i].Path] = true
		}
		p.anchor = i
	default:
		p.selected = map[string]bool{rows[i].Path: true}
		p.anchor = i
	}
	p.cursor = i
	l.reveal(i)
	if l.OnSelect != nil {
		l.OnSelect()
	}
}

func (l *fileList) Event(x *ui.Ctx, e *ui.Event) bool {
	rows := l.rows()
	switch e.Kind {
	case ui.MouseWheel:
		if e.Shift() {
			l.hx = math.Max(0, math.Min(l.hx-e.Wheel*40, l.maxHX()))
		} else {
			l.offset = math.Max(0, math.Min(l.offset-e.Wheel*fileRowH, l.maxOffset()))
		}
		x.Invalidate()
		return true
	case ui.MouseMove:
		if d := l.out; d != nil && x.Pressed(l) {
			d.move(e.Pos)
			if d.started {
				l.pending = 0
			}
		}
		if l.drag {
			track := l.bodyH()
			total := float64(len(rows)) * fileRowH
			h := math.Max(24, track*track/total)
			if track > h {
				l.offset = math.Max(0, math.Min((e.Pos.Y-l.Bounds.Y-fileHeadH-l.grab)/(track-h)*l.maxOffset(), l.maxOffset()))
			}
		}
		x.Invalidate()
		return true
	case ui.MouseUp:
		l.drag = false
		if d := l.out; d != nil {
			l.out = nil
			d.release()
		}
		if i := l.pending - 1; i >= 0 && i < len(rows) {
			l.selectRow(i, false, false)
			x.Invalidate()
		}
		l.pending = 0
		return true
	case ui.MouseDown:
		x.Focus(l)
		if e.Pos.Y < l.Bounds.Y+fileHeadH {
			if key := l.headerAt(e.Pos.X); key != "" && e.Button == ui.ButtonLeft {
				l.pane.setSort(key)
				x.Invalidate()
			}
			return true
		}
		if e.Pos.X >= l.Bounds.Right()-8 && l.maxOffset() > 0 {
			track := l.bodyH()
			h := math.Max(24, track*track/(float64(len(rows))*fileRowH))
			ty := l.Bounds.Y + fileHeadH + (track-h)*l.offset/l.maxOffset()
			l.grab = e.Pos.Y - ty
			if l.grab < 0 || l.grab > h {
				l.grab = h / 2
			}
			l.drag = true
			x.Capture(l)
			return true
		}
		i := l.rowAt(e.Pos)
		l.pane.owner.active = l.pane.side
		if e.Button == ui.ButtonRight {
			if i >= 0 && !l.pane.selected[rows[i].Path] {
				l.selectRow(i, false, false)
			}
			if l.OnMenu != nil {
				l.OnMenu(ui.Rect{X: e.Pos.X, Y: e.Pos.Y, W: 1, H: 1})
			}
			return true
		}
		if i < 0 {
			if !e.Ctrl() && !e.Shift() {
				l.pane.selected = map[string]bool{}
				if l.OnSelect != nil {
					l.OnSelect()
				}
			}
			return true
		}
		ws := l.widths()
		if ws[3] > 0 && e.Button == ui.ButtonLeft {
			cell := ui.Rect{X: l.Bounds.X - l.hx + ws[0] + ws[1] + ws[2], Y: l.Bounds.Y + fileHeadH + float64(i)*fileRowH - l.offset, W: ws[3], H: fileRowH}
			labels := l.Actions(rows[i])
			for j, br := range l.actionRects(x.Measure, x.Theme, cell, labels) {
				if br.Contains(e.Pos) {
					l.selectRow(i, false, false)
					if l.OnAction != nil {
						l.OnAction(rows[i], labels[j])
					}
					x.Invalidate()
					return true
				}
			}
		}
		l.pending = 0
		plain := e.Button == ui.ButtonLeft && !e.Ctrl() && !e.Shift() && !e.Alt() && e.Clicks < 2
		if plain && l.DragOut != nil && l.pane.selected[rows[i].Path] && len(l.pane.chosen()) > 1 {
			// Keep a multiple selection for a drag; a click without one
			// selects the row alone on release.
			l.pending = i + 1
			l.pane.cursor = i
		} else {
			l.selectRow(i, e.Ctrl(), e.Shift())
		}
		if plain && l.DragOut != nil {
			l.out = l.DragOut(e.Pos)
			if l.out != nil {
				x.Capture(l)
			}
		}
		if l.NameOpens && e.Button == ui.ButtonLeft && !e.Ctrl() && !e.Shift() && e.Pos.X < l.Bounds.X-l.hx+ws[0] && l.OnOpen != nil {
			l.OnOpen(rows[i])
			x.Invalidate()
			return true
		}
		if e.Clicks >= 2 && l.OnOpen != nil {
			l.OnOpen(rows[i])
		}
		x.Invalidate()
		return true
	case ui.KeyDown:
		cur := l.pane.cursor
		page := max(1, int(l.bodyH()/fileRowH)-1)
		move := func(i int) {
			if len(rows) == 0 {
				return
			}
			l.selectRow(max(0, min(len(rows)-1, i)), false, e.Shift())
			x.Invalidate()
		}
		switch {
		case e.Key == ui.KeyArrowDown:
			move(cur + 1)
		case e.Key == ui.KeyArrowUp:
			move(cur - 1)
		case e.Key == ui.KeyPageDown:
			move(cur + page)
		case e.Key == ui.KeyPageUp:
			move(cur - page)
		case e.Key == ui.KeyHome:
			move(0)
		case e.Key == ui.KeyEnd:
			move(len(rows) - 1)
		case e.Key == ui.KeyA && e.Ctrl():
			l.pane.selected = map[string]bool{}
			for _, r := range rows {
				l.pane.selected[r.Path] = true
			}
			if l.OnSelect != nil {
				l.OnSelect()
			}
			x.Invalidate()
		case e.Key == ui.KeyEnter:
			if cur >= 0 && cur < len(rows) && l.OnOpen != nil {
				l.OnOpen(rows[cur])
			}
		case e.Key == keyApps || (e.Key == ui.KeyF10 && e.Shift()):
			if l.OnMenu != nil {
				y := l.Bounds.Y + fileHeadH + float64(max(0, cur))*fileRowH - l.offset
				l.OnMenu(ui.Rect{X: l.Bounds.X + 30, Y: y, W: 1, H: fileRowH})
			}
		default:
			if l.OnKey != nil {
				return l.OnKey(e.Key, e.Ctrl())
			}
			return false
		}
		return true
	}
	return false
}

// rbEntry is one listing row (/api/transfer/local and the remote list).
type rbEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	Size      any    `json:"size"`
	Modified  any    `json:"modified"`
	Kind      string `json:"kind"`
}

func (e rbEntry) size() float64 {
	switch v := e.Size.(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	}
	return -1
}

func (e rbEntry) modified() string {
	if s, ok := e.Modified.(string); ok {
		return s
	}
	return ""
}

// sortEntries is sortedItems: folders first, then the chosen column.
func sortEntries(rows []rbEntry, key string, reverse bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Directory != b.Directory {
			return a.Directory
		}
		var less, equal bool
		switch key {
		case "size":
			less, equal = a.size() < b.size(), a.size() == b.size()
		case "modified":
			less, equal = a.modified() < b.modified(), a.modified() == b.modified()
		default:
			an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
			less, equal = naturalLess(an, bn), an == bn
		}
		if equal {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		if reverse {
			return !less
		}
		return less
	})
}

// naturalLess compares digit runs by value (Intl.Collator numeric).
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := leadingDigits(a), leadingDigits(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}
