package app

import (
	"math"
	"time"

	"networktoolkit/internal/nativeui"
)

// Toasts (.toast-stack and toast() in index.html): short messages at the
// bottom right of the window, 3.8 s each (6.5 s for an error). The same
// message again restarts its timer instead of adding a second one.

type toastStack struct {
	ctx   *nativeui.Ctx
	items []*toastItem
	ov    *nativeui.Overlay
	box   *nativeui.Box
}

type toastItem struct {
	text, kind string
	w          *nativeui.Box
	timer      *time.Timer
}

var toasts = map[*Shell]*toastStack{}

func (s *Shell) toastStack() *toastStack {
	st := toasts[s]
	if st == nil {
		st = &toastStack{}
		toasts[s] = st
	}
	return st
}

// Layout records the window's context, so a toast can open its overlay from
// an engine answer, then lays the shell out.
func (s *Shell) Layout(x *nativeui.Ctx, r nativeui.Rect) {
	s.toastStack().ctx = x
	s.Box.Layout(x, r)
}

// ToastUndo shows message with an Undo button for 10 s (offerUndo in
// ux-settings.js); restore runs once when Undo is pressed in time.
func (s *Shell) ToastUndo(message string, restore func()) {
	st := s.toastStack()
	if st.ctx == nil || st.ctx.UI == nil || restore == nil {
		return
	}
	it := &toastItem{text: message, kind: "undo"}
	remove := func() {
		it.timer.Stop()
		for i, t := range st.items {
			if t == it {
				st.items = append(st.items[:i:i], st.items[i+1:]...)
				break
			}
		}
		st.sync()
	}
	undo := nativeui.NewButton("Undo", "", nativeui.BtnGhost, func() {
		remove()
		restore()
	})
	undo.Small = true
	it.w = toastWidget(message, "")
	it.w.Children = append(it.w.Children, undo)
	it.w.Align = nativeui.AlignCenter
	st.items = append(st.items, it)
	it.timer = time.AfterFunc(10*time.Second, func() { s.Post(remove) })
	st.sync()
}

// Toast shows message at the bottom right. kind is "", "error" or "success".
// Call it on the window thread (from an event, or inside Post or Go's done).
func (s *Shell) Toast(message, kind string) {
	st := s.toastStack()
	if message == "" || st.ctx == nil || st.ctx.UI == nil {
		return
	}
	var it *toastItem
	for _, t := range st.items {
		if t.text == message && t.kind == kind {
			it = t
			t.timer.Stop()
		}
	}
	if it == nil {
		it = &toastItem{text: message, kind: kind, w: toastWidget(message, kind)}
		st.items = append(st.items, it)
	}
	d := 3800 * time.Millisecond
	if kind == "error" {
		d = 6500 * time.Millisecond
	}
	it.timer = time.AfterFunc(d, func() {
		s.Post(func() {
			for i, t := range st.items {
				if t == it {
					st.items = append(st.items[:i:i], st.items[i+1:]...)
					break
				}
			}
			st.sync()
		})
	})
	st.sync()
}

func toastWidget(message, kind string) *nativeui.Box {
	icon, tone := "info", nativeui.ToneText
	switch kind {
	case "error":
		icon, tone = "alert", nativeui.ToneBad
	case "success":
		icon, tone = "check", nativeui.ToneGood
	}
	l := &nativeui.Label{Text: message, Size: 12, Wrap: true, Tone: tone}
	l.Shrink = true
	ic := &nativeui.Fixed{Node: nativeui.Node{FixedW: 18, FixedH: 18}, PaintFn: func(x *nativeui.Ctx, c nativeui.Canvas, r nativeui.Rect) {
		nativeui.Icon(c, icon, r, tone.Color(x.Theme))
	}}
	b := nativeui.HBox(9, ic, l)
	b.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		st := nativeui.Style{Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 9, Padding: nativeui.Sym(12, 16)}
		if kind == "error" {
			st.Border = nativeui.Mix(x.Theme.Bad, 0.5, x.Theme.Border)
		}
		return st
	}
	return b
}

func (st *toastStack) sync() {
	x := st.ctx
	if len(st.items) == 0 {
		if st.ov != nil {
			x.UI.CloseOverlay(st.ov)
			st.ov = nil
			x.Invalidate()
		}
		return
	}
	if st.box == nil {
		st.box = &nativeui.Box{Axis: nativeui.AxisColumn, Gap: 8, Align: nativeui.AlignEnd}
	}
	st.box.Children = st.box.Children[:0]
	for _, t := range st.items {
		st.box.Children = append(st.box.Children, t.w)
	}
	if st.ov == nil {
		st.ov = &nativeui.Overlay{Widget: st.box, Place: func(x *nativeui.Ctx, win nativeui.Rect) nativeui.Rect {
			s := nativeui.MeasureOf(x, st.box, nativeui.Size{W: 420, H: win.H})
			w := math.Min(420, s.W)
			return nativeui.Rect{X: win.W - 23 - w, Y: win.H - 22 - s.H, W: w, H: s.H}
		}}
		x.UI.Open(st.ov)
	}
	x.Invalidate()
}
