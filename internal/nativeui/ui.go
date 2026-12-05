package nativeui

import (
	"time"
)

// Host is what the window system provides to the interface.
type Host interface {
	// Invalidate asks for a repaint soon (coalesced).
	Invalidate()
	SetCursor(Cursor)
	ClipboardText() (string, bool)
	SetClipboardText(string) bool
	// After runs fn on the UI thread after d; the returned func cancels it.
	After(d time.Duration, fn func()) (cancel func())
	// Measurer measures text without a paint in progress.
	Measurer() Canvas
	// Close asks to close the window (the app's normal close path decides).
	Close()
}

// Ctx is passed to every widget call.
type Ctx struct {
	Theme Theme
	Host  Host
	UI    *UI
}

// Invalidate requests a repaint.
func (x *Ctx) Invalidate() {
	if x.Host != nil {
		x.Host.Invalidate()
	}
}

// Focused reports whether w has keyboard focus.
func (x *Ctx) Focused(w Widget) bool { return x.UI != nil && x.UI.focus == w }

// FocusVisible reports whether w has focus that came from the keyboard
// (:focus-visible): true after Tab or another key press, false after a
// mouse press, so a clicked control shows no focus ring.
func (x *Ctx) FocusVisible(w Widget) bool { return x.Focused(w) && x.UI.keyboard }

// Hovered reports whether the pointer is over w (or a child of w).
func (x *Ctx) Hovered(w Widget) bool {
	if x.UI == nil || x.UI.hover == nil {
		return false
	}
	return x.UI.hover == w || x.UI.hoverChain[w]
}

// Pressed reports whether w holds the pointer capture with a button down.
func (x *Ctx) Pressed(w Widget) bool { return x.UI != nil && x.UI.capture == w && x.UI.buttonDown }

// Focus moves keyboard focus to w (nil clears it).
func (x *Ctx) Focus(w Widget) {
	if x.UI != nil {
		x.UI.SetFocus(w)
	}
}

// Capture sends pointer events to w until the button is released.
func (x *Ctx) Capture(w Widget) {
	if x.UI != nil {
		x.UI.capture = w
	}
}

// WindowSize is the window's size (for rules that depend on it, as CSS
// media queries on the viewport do).
func (x *Ctx) WindowSize() Size {
	if x.UI == nil {
		return Size{}
	}
	return x.UI.size
}

// Measure is the host measurer's MeasureText.
func (x *Ctx) Measure(f Font, s string) Size {
	if x.Host == nil || x.Host.Measurer() == nil {
		return Size{W: float64(len([]rune(s))) * f.Size * 0.55, H: LineHeight(f)}
	}
	return x.Host.Measurer().MeasureText(f, s)
}

// Overlay is a layer above the page: a menu, dropdown list, dialog or toast.
type Overlay struct {
	Widget Widget
	// Modal overlays draw the backdrop and keep input from what is under them.
	Modal bool
	// Dismiss is called on Escape and, for non-modal overlays, on a press
	// and release both outside the overlay (never on a drag that ends outside).
	Dismiss func()
	// Anchor positions a popup: Place returns its rectangle in the window.
	Place func(x *Ctx, window Rect) Rect
	// restore is the focus to return to when the overlay closes.
	restore        Widget
	pressedOutside bool
}

// UI is one window's interface: a root widget plus overlays.
type UI struct {
	Ctx      Ctx
	Root     Widget
	overlays []*Overlay
	size     Size

	focus      Widget
	hover      Widget
	hoverChain map[Widget]bool
	capture    Widget
	buttonDown bool
	// keyboard is the focus-visible mode: the last interaction was a key.
	keyboard bool
	lastPos  Point
	// Shortcut sees every key before the focused control (app shortcuts).
	Shortcut func(x *Ctx, e *Event) bool

	tooltip      string
	tooltipAt    Point
	tooltipTimer func()
}

// NewUI makes the interface for a window.
func NewUI(theme Theme, host Host, root Widget) *UI {
	u := &UI{Root: root, hoverChain: map[Widget]bool{}}
	u.Ctx = Ctx{Theme: theme, Host: host, UI: u}
	return u
}

// SetTheme switches light/dark and repaints.
func (u *UI) SetTheme(t Theme) {
	u.Ctx.Theme = t
	u.Ctx.Invalidate()
}

// Resize lays the tree out for a new client size.
func (u *UI) Resize(s Size) {
	u.size = s
	u.Layout()
}

// Layout lays out the root and overlays again (after a change of content).
func (u *UI) Layout() {
	x := &u.Ctx
	win := Rect{0, 0, u.size.W, u.size.H}
	if u.Root != nil {
		u.Root.Layout(x, win)
	}
	for _, o := range u.overlays {
		r := win
		if o.Place != nil {
			r = o.Place(x, win)
		} else {
			s := MeasureOf(x, o.Widget, Size{win.W - 40, win.H - 40})
			s.W, s.H = minf(s.W, win.W-40), minf(s.H, win.H*0.9)
			r = Rect{(win.W - s.W) / 2, (win.H - s.H) / 2, s.W, s.H}
		}
		o.Widget.Layout(x, r)
	}
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// Paint draws the whole window.
func (u *UI) Paint(c Canvas) {
	x := &u.Ctx
	win := Rect{0, 0, u.size.W, u.size.H}
	c.FillRect(win, x.Theme.Bg)
	if u.Root != nil {
		u.Root.Paint(x, c)
	}
	for _, o := range u.overlays {
		if o.Modal {
			c.FillRect(win, x.Theme.Backdrop)
		}
		o.Widget.Paint(x, c)
	}
	if u.tooltip != "" {
		paintTooltip(x, c, u.tooltip, u.tooltipAt, win)
	}
}

// Open shows an overlay and returns a function that closes it.
func (u *UI) Open(o *Overlay) (close func()) {
	o.restore = u.focus
	u.overlays = append(u.overlays, o)
	u.Layout()
	if o.Modal {
		u.SetFocus(firstFocusable(o.Widget))
	}
	u.Ctx.Invalidate()
	return func() { u.CloseOverlay(o) }
}

// CloseOverlay removes o and returns focus to where it was.
func (u *UI) CloseOverlay(o *Overlay) {
	for i, have := range u.overlays {
		if have == o {
			u.overlays = append(u.overlays[:i], u.overlays[i+1:]...)
			if o.restore != nil {
				u.SetFocus(o.restore)
			}
			u.Ctx.Invalidate()
			return
		}
	}
}

// Overlays returns the open overlays, bottom first.
func (u *UI) Overlays() []*Overlay { return u.overlays }

func (u *UI) top() *Overlay {
	if len(u.overlays) == 0 {
		return nil
	}
	return u.overlays[len(u.overlays)-1]
}

// SetFocus moves focus, sending FocusOut and FocusIn.
func (u *UI) SetFocus(w Widget) {
	if u.focus == w {
		return
	}
	x := &u.Ctx
	if u.focus != nil {
		u.focus.Event(x, &Event{Kind: FocusOut})
	}
	u.focus = w
	if w != nil {
		w.Event(x, &Event{Kind: FocusIn})
	}
	x.Invalidate()
}

// Focus returns the focused widget.
func (u *UI) Focus() Widget { return u.focus }

func (u *UI) layerRoot() Widget {
	if o := u.top(); o != nil && o.Modal {
		return o.Widget
	}
	return u.Root
}

func (u *UI) hit(p Point) Widget {
	for i := len(u.overlays) - 1; i >= 0; i-- {
		o := u.overlays[i]
		if h := HitTest(o.Widget, p); h != nil {
			return h
		}
		if o.Modal {
			return nil
		}
	}
	return HitTest(u.Root, p)
}

// Dispatch handles one input event from the host.
func (u *UI) Dispatch(e *Event) {
	x := &u.Ctx
	if e.Kind == MouseMove || e.Kind == MouseDown || e.Kind == MouseUp {
		u.lastPos = e.Pos
	}
	switch e.Kind {
	case MouseMove, MouseLeave:
		var target Widget
		if e.Kind == MouseMove {
			target = u.hit(e.Pos)
		}
		u.setHover(target, e.Pos)
		if u.capture != nil {
			u.capture.Event(x, e)
			x.Invalidate()
			return
		}
		if target != nil {
			u.bubble(target, e)
		}
		if x.Host != nil {
			x.Host.SetCursor(u.cursorAt(u.hover))
		}
	case MouseDown:
		u.hideTooltip()
		u.buttonDown = true
		u.keyboard = false
		if o := u.top(); o != nil && !o.Modal && HitTest(o.Widget, e.Pos) == nil {
			o.pressedOutside = true
		}
		target := u.hit(e.Pos)
		if target == nil {
			return
		}
		if f := focusTarget(u, target); f != nil {
			u.SetFocus(f)
		}
		u.capture = target
		u.bubble(target, e)
		x.Invalidate()
	case MouseUp:
		u.buttonDown = false
		cap := u.capture
		u.capture = nil
		if o := u.top(); o != nil && !o.Modal && o.pressedOutside {
			o.pressedOutside = false
			if HitTest(o.Widget, e.Pos) == nil && o.Dismiss != nil {
				o.Dismiss()
				x.Invalidate()
				return
			}
		}
		if cap != nil {
			u.bubble(cap, e)
		}
		x.Invalidate()
	case MouseWheel:
		if t := u.hit(e.Pos); t != nil {
			u.bubble(t, e)
			x.Invalidate()
		}
	case KeyDown, Char, KeyUp:
		// As Chromium: a key without Ctrl or Alt makes focus visible.
		if e.Kind == KeyDown && !e.Ctrl() && !e.Alt() && !isModifierKey(e.Key) {
			u.keyboard = true
		}
		if e.Kind == KeyDown && e.Key == KeyEscape {
			if o := u.top(); o != nil && o.Dismiss != nil {
				if u.focus == nil || !u.focus.Event(x, e) {
					o.Dismiss()
				}
				x.Invalidate()
				return
			}
		}
		if e.Kind == KeyDown && u.Shortcut != nil && u.top() == nil && u.Shortcut(x, e) {
			x.Invalidate()
			return
		}
		if u.focus != nil && u.bubble(u.focus, e) {
			x.Invalidate()
			return
		}
		if e.Kind == KeyDown && e.Key == KeyTab && !e.Ctrl() {
			u.moveFocus(!e.Shift())
			x.Invalidate()
		}
	}
}

// bubble sends e to target, then its ancestors, until one handles it.
func (u *UI) bubble(target Widget, e *Event) bool {
	x := &u.Ctx
	root := u.Root
	for i := len(u.overlays) - 1; i >= 0; i-- {
		if contains(u.overlays[i].Widget, target) {
			root = u.overlays[i].Widget
			break
		}
	}
	for w := target; w != nil; w = Parent(root, w) {
		if w.Base().Disabled {
			return false
		}
		if w.Event(x, e) {
			return true
		}
	}
	return false
}

func contains(root, target Widget) bool {
	found := false
	Walk(root, func(w Widget) bool {
		if w == target {
			found = true
			return false
		}
		return true
	})
	return found
}

func (u *UI) setHover(w Widget, p Point) {
	if w == u.hover {
		return
	}
	u.hover = w
	u.hoverChain = map[Widget]bool{}
	root := u.Root
	if o := u.top(); o != nil && contains(o.Widget, w) {
		root = o.Widget
	}
	for p := w; p != nil; p = Parent(root, p) {
		u.hoverChain[p] = true
	}
	u.hideTooltip()
	if w != nil {
		if tip := tooltipOf(root, w); tip != "" && u.Ctx.Host != nil {
			u.tooltipTimer = u.Ctx.Host.After(600*time.Millisecond, func() {
				u.tooltip, u.tooltipAt = tip, Point{p.X, w.Base().Bounds.Bottom() + 6}
				u.Ctx.Invalidate()
			})
		}
	}
	u.Ctx.Invalidate()
}

func tooltipOf(root, w Widget) string {
	for p := w; p != nil; p = Parent(root, p) {
		if p.Base().Tooltip != "" {
			return p.Base().Tooltip
		}
	}
	return ""
}

func (u *UI) hideTooltip() {
	if u.tooltipTimer != nil {
		u.tooltipTimer()
		u.tooltipTimer = nil
	}
	if u.tooltip != "" {
		u.tooltip = ""
		u.Ctx.Invalidate()
	}
}

func (u *UI) cursorAt(w Widget) Cursor {
	if w == nil {
		return CursorArrow
	}
	root := u.layerRoot()
	for p := w; p != nil; p = Parent(root, p) {
		if p.Base().Disabled {
			return CursorNotAllowed
		}
		if p.Base().Cursor != CursorArrow {
			return p.Base().Cursor
		}
	}
	return CursorArrow
}

func focusTarget(u *UI, w Widget) Widget {
	root := u.layerRoot()
	for p := w; p != nil; p = Parent(root, p) {
		if p.Base().Focusable && !p.Base().Disabled {
			return p
		}
	}
	return nil
}

func firstFocusable(root Widget) Widget {
	var f Widget
	Walk(root, func(w Widget) bool {
		if w.Base().Focusable && !w.Base().Disabled {
			f = w
			return false
		}
		return true
	})
	return f
}

func (u *UI) moveFocus(forward bool) {
	var list []Widget
	Walk(u.layerRoot(), func(w Widget) bool {
		if w.Base().Focusable && !w.Base().Disabled {
			list = append(list, w)
		}
		return true
	})
	if len(list) == 0 {
		return
	}
	idx := -1
	for i, w := range list {
		if w == u.focus {
			idx = i
		}
	}
	if forward {
		idx = (idx + 1) % len(list)
	} else if idx <= 0 {
		idx = len(list) - 1
	} else {
		idx--
	}
	u.SetFocus(list[idx])
}

func paintTooltip(x *Ctx, c Canvas, s string, at Point, win Rect) {
	f := x.Theme.SansFont(11, WeightNormal)
	m := c.MeasureText(f, s)
	r := Rect{at.X, at.Y, m.W + 16, m.H + 8}
	if r.Right() > win.W-4 {
		r.X = win.W - 4 - r.W
	}
	if r.Bottom() > win.H-4 {
		r.Y = at.Y - r.H - 30
	}
	c.FillRoundRect(r, 6, x.Theme.Panel2)
	c.StrokeRoundRect(r, 6, 1, x.Theme.Border)
	c.Text(f, x.Theme.Text, r.X+8, r.Y+4, s)
}

// pointer is the last pointer position in window coordinates.
func (u *UI) pointer() Point { return u.lastPos }

// Pointer is the last pointer position (for controls that paint per-part hover).
func (x *Ctx) Pointer() Point {
	if x.UI == nil {
		return Point{-1, -1}
	}
	return x.UI.lastPos
}

// isModifierKey is Shift, Ctrl, Alt and the Windows keys on their own.
func isModifierKey(k Key) bool {
	switch k {
	case 0x10, 0x11, 0x12, 0x5B, 0x5C, 0xA0, 0xA1, 0xA2, 0xA3, 0xA4, 0xA5:
		return true
	}
	return false
}
