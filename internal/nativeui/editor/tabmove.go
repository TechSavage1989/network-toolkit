package editor

import (
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// tabAway is a document tab being dragged away from its strip
// (editor-drag.js): a plain drag released away from the tabs opens the
// document in a new editor window; a drag begun with Alt shows the detach
// target and moves the document to the editor window it is dropped on.
type tabAway struct {
	doc   *Document
	strip *ui.TabStrip
	at    ui.Point
	alt   bool
}

// tabAwayFor is a strip's OnDragAway.
func (e *Editor) tabAwayFor(side int) func(x *ui.Ctx, i int, at ui.Point, phase string, alt bool) {
	return func(x *ui.Ctx, i int, at ui.Point, phase string, alt bool) {
		list := e.docsOf(side)
		if i < 0 || i >= len(list) {
			e.away = nil
			return
		}
		strip := e.tabs
		if side == 1 && e.panes[1] != nil {
			strip = e.panes[1].tabs
		}
		switch phase {
		case "move":
			e.away = &tabAway{doc: list[i], strip: strip, at: at, alt: alt}
		case "back":
			e.away = nil
		case "drop":
			e.away = nil
			e.dropAway(list[i], at, alt)
		}
		e.invalidate()
	}
}

// cancelAway ends a tab drag on Escape; the tab stays where it was.
func (e *Editor) cancelAway() bool {
	if e.away == nil {
		return false
	}
	e.away.strip.CancelDrag()
	e.away = nil
	e.invalidate()
	return true
}

func (e *Editor) windowsReady() bool { return e.win != nil && e.win.available }

// overTabs reports a point over one of this editor's tab strips (a drop
// there is not a detach: the strip reorders, or nothing happens).
func (e *Editor) overTabs(p ui.Point) bool {
	for _, t := range []*ui.TabStrip{e.tabs, e.paneTabs(1)} {
		if t != nil && !t.Hidden && t.Bounds.Inset(ui.Insets{Left: -40, Right: -40, Top: -24, Bottom: -24}).Contains(p) {
			return true
		}
	}
	return false
}

func (e *Editor) paneTabs(side int) *ui.TabStrip {
	if side == 1 && e.split && e.panes[1] != nil {
		return e.panes[1].tabs
	}
	return nil
}

// detachZone is .nt-editor-drag-detach: 12 px below the lowest tab strip,
// 12 px in from each side, at least 54 px tall.
func (e *Editor) detachZone(x *ui.Ctx) ui.Rect {
	top := e.tabs.Bounds.Bottom()
	if t := e.paneTabs(1); t != nil {
		top = math.Max(top, t.Bounds.Bottom())
	}
	f := x.Theme.SansFont(13, 600)
	h := math.Max(54, 12*2+2*2+ui.LineHeight(f))
	return ui.Rect{X: e.Bounds.X + 12, Y: top + 12, W: e.Bounds.W - 24, H: h}
}

const detachZoneText = "Drop tab here to open a new editor window"

// dropAway acts on a tab released away from its strip.
func (e *Editor) dropAway(d *Document, at ui.Point, alt bool) {
	if !alt {
		if e.overTabs(at) {
			return
		}
		if !e.windowsReady() {
			e.setMessage("Use a desktop editor window to detach documents.", true)
			return
		}
		e.detachTo(d, "new")
		return
	}
	if !e.windowsReady() {
		e.setMessage("Use a desktop editor window to detach documents.", true)
		return
	}
	if e.x != nil && e.detachZone(e.x).Contains(at) {
		e.detachTo(d, "new")
		return
	}
	if dest := e.windowAt(at); dest != "" {
		e.detachTo(d, dest)
		return
	}
	if e.overTabs(at) {
		return
	}
	e.setMessage("Original tab kept. "+errNoWindowHere.Error(), true)
}

// windowAt names the other editor window of this engine under at: "main",
// an editor view id, or "" for none.
func (e *Editor) windowAt(at ui.Point) string {
	sh := e.win.sh
	if sh == nil || sh.WindowAt == nil || sh.EnginePort == 0 {
		return ""
	}
	port, view, self := sh.WindowAt(at)
	if self || port != sh.EnginePort || view == "" {
		return ""
	}
	if view == "main" {
		if e.win.self == "" {
			return ""
		}
		return "main"
	}
	for _, v := range e.win.views {
		if v.ID != e.win.self && v.State != "closed" && v.State != "returned" && strings.HasPrefix(strings.ToLower(v.ID), view) {
			return v.ID
		}
	}
	return ""
}

func (e *Editor) detachTo(d *Document, dest string) {
	e.win.move([]*Document{d}, dest, func(err error) {
		if err != nil {
			e.setMessage("The document could not detach. "+err.Error(), true)
		}
	})
}

// paintAway draws the detach target of an Alt drag and the drag's
// indicator (.nt-editor-tab-drag-indicator) beside the pointer.
func (e *Editor) paintAway(x *ui.Ctx, c ui.Canvas) {
	a := e.away
	if a == nil {
		return
	}
	th := x.Theme
	if a.alt && e.windowsReady() {
		z := e.detachZone(x)
		c.FillRoundRect(z, 8, th.Panel)
		ui.DashedBorder(c, z, 8, 2, th.Accent)
		f := th.SansFont(13, 600)
		w := x.Measure(f, detachZoneText).W
		c.Text(f, th.Text, z.X+(z.W-w)/2, z.Y+(z.H-ui.LineHeight(f))/2, detachZoneText)
		return
	}
	if a.alt {
		return
	}
	text := "Native editor windows are unavailable"
	if e.windowsReady() {
		text = "Release to detach this document · Esc cancels"
	}
	f := th.SansFont(12, ui.WeightNormal)
	tw := math.Min(x.Measure(f, text).W, 280-22)
	r := ui.Rect{X: a.at.X + 12, Y: a.at.Y + 16, W: tw + 22, H: ui.LineHeight(f) + 18}
	if b := e.Bounds; !b.Empty() {
		r.X = math.Max(b.X+6, math.Min(b.Right()-r.W-6, r.X))
		r.Y = math.Max(b.Y+6, math.Min(b.Bottom()-r.H-6, r.Y))
	}
	c.FillRoundRect(r, 7, th.Panel)
	c.StrokeRoundRect(r, 7, 1, th.Accent)
	c.Text(f, th.Text, r.X+11, r.Y+9, text)
}
