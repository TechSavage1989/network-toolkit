package terminal

// The sidebar divider (#terminalSidebarDivider, resizeSidebar,
// layoutSidebarSize): drag to resize, double-click, Enter or Space to hide
// or show, arrow keys resize (Shift for larger steps), Home resets, End is
// the largest width.

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// safeSidebarWidth is the saved width the page accepts.
func safeSidebarWidth(v int) int {
	if v >= 260 && v <= 480 {
		return v
	}
	return 300
}

type sideDivider struct {
	ui.Node
	w        *Workspace
	dragging bool
	startX   float64
	initial  int
}

func newSideDivider(w *Workspace) *sideDivider {
	d := &sideDivider{w: w}
	d.FixedW = 6
	d.Focusable = true
	d.Label = "Resize or hide terminal sidebar"
	return d
}

// limits are sidebarWidthLimits: at most half the columns.
func (d *sideDivider) limits() (minimum, maximum int) {
	avail := d.w.Bounds.W
	if avail <= 0 {
		avail = 1280
	}
	maximum = max(44, min(480, int(math.Floor(avail/2))-12))
	return min(260, maximum), maximum
}

// width is the sidebar's expanded width now.
func (d *sideDivider) width() int {
	lo, hi := d.limits()
	return max(lo, min(hi, safeSidebarWidth(d.w.store().Int("terminalSidebarWidth", 300))))
}

func (d *sideDivider) collapsed() bool { return d.w.store().Bool("terminalSidebarCollapsed", false) }

func (d *sideDivider) setWidth(v int) {
	lo, hi := d.limits()
	v = max(260, min(480, max(lo, min(hi, v))))
	_ = d.w.store().Set("terminalSidebarWidth", v)
	d.w.sidebar.sync()
}

func (d *sideDivider) setCollapsed(on bool) {
	if d.collapsed() == on {
		return
	}
	_ = d.w.store().Set("terminalSidebarCollapsed", on)
	d.w.sidebar.sig = ""
	d.w.sidebar.sync()
}

func (d *sideDivider) left() bool {
	return d.w.store().String("terminalSidebarSide", "right") == "left"
}

func (d *sideDivider) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 6} }
func (d *sideDivider) Layout(_ *ui.Ctx, r ui.Rect)      { d.Bounds = r }

func (d *sideDivider) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := d.Bounds
	focus := x.FocusVisible(d)
	bg := t.Line
	if d.dragging || focus || x.Hovered(d) {
		bg = t.AccentBg
	}
	c.FillRoundRect(r, 4, bg)
	grip := t.Faint
	if d.dragging || focus {
		grip = t.Accent
	}
	c.FillRoundRect(ui.Rect{X: r.X + 2, Y: math.Round(r.Y + r.H/2 - 16), W: r.W - 4, H: 32}, 2, grip)
}

func (d *sideDivider) Event(x *ui.Ctx, e *ui.Event) bool {
	if d.collapsed() {
		d.Cursor = ui.CursorHand
		d.Tooltip = "Double-click or press Enter or Space to show the sidebar."
		d.Label = "Show terminal sidebar"
	} else {
		d.Cursor = ui.CursorResizeEW
		d.Tooltip = "Drag to resize. Double-click or press Enter or Space to hide the sidebar. Arrow keys resize; Home resets."
		d.Label = "Resize or hide terminal sidebar"
	}
	switch e.Kind {
	case ui.MouseMove:
		if d.dragging {
			dir := -1.0
			if d.left() {
				dir = 1
			}
			lo, hi := d.limits()
			v := max(lo, min(hi, int(math.Round(float64(d.initial)+dir*(e.Pos.X-d.startX)))))
			_ = d.w.store().Set("terminalSidebarWidth", max(260, min(480, v)))
			d.w.sidebar.sync()
		}
		x.Invalidate()
		return true
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		x.Focus(d)
		if d.collapsed() || e.Clicks >= 2 {
			return true
		}
		d.dragging, d.startX, d.initial = true, e.Pos.X, d.width()
		return true
	case ui.MouseUp:
		d.dragging = false
		if e.Button == ui.ButtonLeft && e.Clicks >= 2 {
			d.setCollapsed(!d.collapsed())
		}
		x.Invalidate()
		return true
	case ui.KeyDown:
		switch e.Key {
		case ui.KeyEnter, ui.KeySpace:
			d.setCollapsed(!d.collapsed())
			return true
		case ui.KeyArrowLeft, ui.KeyArrowRight, ui.KeyHome, ui.KeyEnd:
			d.setCollapsed(false)
			_, hi := d.limits()
			step := 10
			if e.Shift() {
				step = 40
			}
			grow := e.Key == ui.KeyArrowLeft
			if d.left() {
				grow = !grow
			}
			v := d.width()
			switch e.Key {
			case ui.KeyHome:
				v = 300
			case ui.KeyEnd:
				v = hi
			default:
				if grow {
					v += step
				} else {
					v -= step
				}
			}
			d.setWidth(v)
			return true
		}
	}
	return false
}
