package editor

import (
	"encoding/json"
	"math"
	"networktoolkit/internal/nativeui/app"

	ui "networktoolkit/internal/nativeui"
)

// The editor sidebar (editor-files-sidebar.js): a rail with Docs, Connect
// and Files, one panel beside it, and a resize edge facing the document. It
// docks left (default) or right, and its panel, width, side and open state
// are editorFilesPreferences. Clicking the open panel's tab closes the
// panel; the rail stays.

const filesPrefKey = "editorFilesPreferences"

var sidebarPanels = []struct{ id, label, name, icon string }{
	{"documents", "Docs", "Documents", "documents"},
	{"connections", "Connect", "Connections", "connect"},
	{"files", "Files", "Files", "folder"},
}

// filesPrefs is editorFilesPreferences.
type filesPrefs struct {
	Side      string  `json:"side"`
	Panel     string  `json:"panel"`
	Width     float64 `json:"width"`
	Collapsed bool    `json:"collapsed"`
	Dock      string  `json:"dock"`
}

type edSidebar struct {
	ui.Box
	e       *Editor
	prefs   filesPrefs
	shown   map[string]bool // editorPreferences.sidebarPanels
	rail    *ui.Box
	tabs    map[string]*edRailTab
	dock    *edIconButton
	content *ui.Box
	panels  map[string]ui.Widget
	docs    *docList
	resize  *edResize
	// files is the window's view of the file clients (nil until the page
	// is built in a shell); localTab and remoteTab are the location tabs.
	files               *app.EditorFiles
	localTab, remoteTab *ui.Button
	listed              bool
	// filesBody holds the Files panel's browser; access is a detached
	// window's remote access, manage the main window's access button.
	filesBody *ui.Box
	access    *explorerAccess
	manage    *ui.Button
}

func newSidebar(e *Editor) *edSidebar {
	s := &edSidebar{e: e, tabs: map[string]*edRailTab{}, panels: map[string]ui.Widget{}, shown: map[string]bool{"documents": true, "connections": true, "files": true}}
	s.prefs = filesPrefs{Side: "local", Panel: "files", Width: 300, Dock: "left"}
	s.Axis, s.Align = ui.AxisRow, ui.AlignStretch
	tabs := &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	for _, p := range sidebarPanels {
		t := &edRailTab{s: s, id: p.id, text: p.label, name: p.name, icon: p.icon}
		t.Focusable, t.Cursor, t.Label = true, ui.CursorHand, p.name
		s.tabs[p.id] = t
		tabs.Children = append(tabs.Children, t)
	}
	s.dock = &edIconButton{icon: "arrowSwap", side: 27, glyph: 14, onClick: s.swapDock}
	s.dock.Focusable, s.dock.Cursor = true, ui.CursorHand
	s.rail = &ui.Box{Node: ui.Node{Children: []ui.Widget{tabs, ui.Spacer(), s.dock}}, Axis: ui.AxisColumn, Align: ui.AlignCenter}
	s.rail.FixedW = 43
	s.rail.StyleFn = func(x *ui.Ctx) ui.Style {
		pad := ui.Insets{Top: 4, Bottom: 6}
		if !s.prefs.Collapsed {
			pad.Right = 1
		}
		return ui.Style{Background: x.Theme.Panel2, Padding: pad, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, !s.prefs.Collapsed, false, false)}
	}
	s.docs = newDocList(e)
	s.panels["documents"] = s.docs
	s.panels["connections"] = placeholder("Connections are being rebuilt for the native window.")
	s.panels["files"] = placeholder("Files are being rebuilt for the native window.")
	s.content = &ui.Box{Node: ui.Node{Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	s.resize = &edResize{s: s}
	s.resize.Focusable, s.resize.Cursor = true, ui.CursorResizeEW
	s.resize.Label, s.resize.Tooltip = "Resize or hide editor sidebar", "Drag to resize. Double-click or press Enter or Space to hide. Arrow keys resize; Home or End selects a size limit."
	s.StyleFn = func(x *ui.Ctx) ui.Style {
		right := s.prefs.Dock == "right"
		pad := ui.Insets{Right: 1}
		if right {
			pad = ui.Insets{Left: 1}
		}
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, !right, false, right), Padding: pad}
	}
	s.sync()
	return s
}

func placeholder(text string) ui.Widget {
	l := ui.Text(text, 11, ui.WeightNormal, ui.ToneMuted)
	l.Wrap = true
	return &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(12)}}
}

// anyShown reports whether a rail tab is on (with none the sidebar is gone).
func (s *edSidebar) anyShown() bool {
	for _, p := range sidebarPanels {
		if s.shown[p.id] {
			return true
		}
	}
	return false
}

// panel is the panel on show: the chosen one, or the first remaining one
// in rail order when it was turned off (in memory only).
func (s *edSidebar) panel() string {
	if s.shown[s.prefs.Panel] {
		return s.prefs.Panel
	}
	for _, p := range sidebarPanels {
		if s.shown[p.id] {
			return p.id
		}
	}
	return s.prefs.Panel
}

// sync lays the sidebar out for its state.
func (s *edSidebar) sync() {
	s.Hidden = !s.anyShown()
	panel := s.panel()
	for id, t := range s.tabs {
		t.Hidden = !s.shown[id]
		open := id == panel && !s.prefs.Collapsed
		if open {
			t.Tooltip = "Close " + t.name
		} else {
			t.Tooltip = "Open " + t.name
		}
	}
	label := "Move editor sidebar to right"
	if s.prefs.Dock == "right" {
		label = "Move editor sidebar to left"
	}
	s.dock.Label, s.dock.Tooltip = label, label
	s.content.Children = []ui.Widget{s.panels[panel]}
	s.content.Hidden = s.prefs.Collapsed
	s.resize.Hidden = s.prefs.Collapsed
	if s.prefs.Collapsed {
		s.FixedW = 44
		s.Children = []ui.Widget{s.rail}
	} else {
		s.FixedW = s.prefs.Width
		if s.prefs.Dock == "right" {
			s.Children = []ui.Widget{s.resize, s.rail, s.content}
		} else {
			s.Children = []ui.Widget{s.rail, s.content, s.resize}
		}
	}
	if panel == "documents" && !s.prefs.Collapsed {
		s.docs.render()
	}
	s.syncFiles()
	s.syncAccess()
}

// readFiles applies editorFilesPreferences with the page's defaults.
func (s *edSidebar) readFiles(raw json.RawMessage) {
	var v struct {
		Side      string   `json:"side"`
		Panel     string   `json:"panel"`
		Width     *float64 `json:"width"`
		Collapsed bool     `json:"collapsed"`
		Dock      string   `json:"dock"`
	}
	_ = json.Unmarshal(raw, &v)
	p := filesPrefs{Side: "local", Panel: "files", Width: 300, Dock: "left", Collapsed: v.Collapsed}
	if v.Side == "remote" {
		p.Side = "remote"
	}
	if v.Dock == "right" {
		p.Dock = "right"
	}
	for _, q := range sidebarPanels {
		if q.id == v.Panel {
			p.Panel = v.Panel
		}
	}
	if v.Width != nil && !math.IsNaN(*v.Width) && !math.IsInf(*v.Width, 0) {
		p.Width = math.Max(220, math.Min(600, *v.Width))
	}
	s.prefs = p
	s.sync()
}

// readShown applies editorPreferences.sidebarPanels (absent or not false:
// shown).
func (s *edSidebar) readShown(raw json.RawMessage) {
	var v map[string]any
	_ = json.Unmarshal(raw, &v)
	for _, p := range sidebarPanels {
		off, _ := v[p.id].(bool)
		_, has := v[p.id]
		s.shown[p.id] = !(has && !off)
	}
	s.sync()
}

func (s *edSidebar) remember() {
	if s.e.prefs != nil && !s.e.reading {
		_ = s.e.prefs.Set(filesPrefKey, s.prefs)
	}
}

func (s *edSidebar) changed() {
	s.sync()
	s.remember()
	s.e.relayout()
}

// open is a rail tab's click: the open panel's tab closes the panel.
func (s *edSidebar) open(id string) {
	if id == s.panel() && !s.prefs.Collapsed {
		s.prefs.Collapsed = true
	} else {
		s.prefs.Panel, s.prefs.Collapsed = id, false
	}
	s.changed()
}

func (s *edSidebar) toggle() {
	s.prefs.Collapsed = !s.prefs.Collapsed
	s.changed()
}

func (s *edSidebar) swapDock() {
	if s.prefs.Dock == "right" {
		s.prefs.Dock = "left"
	} else {
		s.prefs.Dock = "right"
	}
	s.changed()
	s.e.placeWorkspace()
	s.e.relayout()
}

func (s *edSidebar) setWidth(w float64) {
	w = math.Round(math.Max(220, math.Min(600, w)))
	if w == s.prefs.Width {
		return
	}
	s.prefs.Width = w
	s.FixedW = w
	s.e.relayout()
}

// railKey moves through the visible rail tabs with Up, Down, Home and End.
func (s *edSidebar) railKey(x *ui.Ctx, from string, key ui.Key) bool {
	var ids []string
	at := 0
	for _, p := range sidebarPanels {
		if s.shown[p.id] {
			if p.id == from {
				at = len(ids)
			}
			ids = append(ids, p.id)
		}
	}
	if len(ids) == 0 {
		return false
	}
	switch key {
	case ui.KeyArrowUp:
		at = (at - 1 + len(ids)) % len(ids)
	case ui.KeyArrowDown:
		at = (at + 1) % len(ids)
	case ui.KeyHome:
		at = 0
	case ui.KeyEnd:
		at = len(ids) - 1
	default:
		return false
	}
	id := ids[at]
	if id != s.panel() || s.prefs.Collapsed {
		s.prefs.Panel, s.prefs.Collapsed = id, false
		s.changed()
	}
	x.Focus(s.tabs[id])
	return true
}

// edRailTab is .terminal-sidebar-tab: 42x65, icon over a 9 px label.
type edRailTab struct {
	ui.Node
	s                    *edSidebar
	id, text, name, icon string
}

func (r *edRailTab) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 42, H: 65} }
func (r *edRailTab) Layout(_ *ui.Ctx, b ui.Rect)      { r.Bounds = b }
func (r *edRailTab) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	sel := r.s.panel() == r.id && !r.s.prefs.Collapsed
	fg := t.Muted
	if sel {
		c.FillRoundRect(b, 6, t.AccentBg)
		c.FillRect(ui.Rect{X: b.X, Y: b.Y + 3, W: 2, H: b.H - 6}, t.Accent)
		fg = t.Accent
	} else if x.Hovered(r) {
		c.FillRoundRect(b, 6, t.Hover)
		fg = t.Text
	}
	ui.Icon(c, r.icon, ui.Rect{X: b.X + 13.5, Y: b.Y + 15.6, W: 17, H: 17}, fg)
	f := t.SansFont(9, ui.WeightNormal)
	tw := c.MeasureText(f, r.text).W
	c.Text(f, fg, b.X+(b.W-tw)/2, b.Y+38.6+(10.8-ui.LineHeight(f))/2, r.text)
	if x.FocusVisible(r) {
		focusRing(c, x, b)
	}
}

func (r *edRailTab) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.KeyDown && r.s.railKey(x, r.id, e.Key) {
		return true
	}
	return pressed(e, &r.Node, func() { r.s.open(r.id) })
}

// edIconButton is .iconbtn: a square button with an icon.
type edIconButton struct {
	ui.Node
	icon        string
	side, glyph float64
	onClick     func()
}

func (b *edIconButton) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: b.side, H: b.side} }
func (b *edIconButton) Layout(_ *ui.Ctx, r ui.Rect)      { b.Bounds = r }
func (b *edIconButton) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := b.Bounds
	bg, border, fg := t.Panel, t.Border, t.Muted
	if x.Hovered(b) {
		bg, border, fg = t.Hover, t.Faint, t.Text
	}
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, border)
	ui.Icon(c, b.icon, ui.Rect{X: r.X + (r.W-b.glyph)/2, Y: r.Y + (r.H-b.glyph)/2, W: b.glyph, H: b.glyph}, fg)
	if x.FocusVisible(b) {
		focusRing(c, x, r)
	}
}
func (b *edIconButton) Event(x *ui.Ctx, e *ui.Event) bool { return pressed(e, &b.Node, b.onClick) }

// edResize is .nt-editor-files-resize: the 5 px edge facing the document,
// with a 32 px grip in its middle.
type edResize struct {
	ui.Node
	s     *edSidebar
	from  float64 // the shell's edge away from the document at the press
	moved bool
}

func (h *edResize) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 5} }
func (h *edResize) Layout(_ *ui.Ctx, r ui.Rect)      { h.Bounds = r }
func (h *edResize) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := h.Bounds
	bg, grip := t.Line, t.Faint
	focused := x.FocusVisible(h)
	if x.Hovered(h) || focused || x.Pressed(h) {
		bg = t.AccentBg
	}
	if focused {
		grip = t.Accent
	}
	c.FillRect(r, bg)
	c.FillRoundRect(ui.Rect{X: r.X + 1, Y: r.Y + r.H/2 - 16, W: r.W - 2, H: 32}, 2, grip)
}

func (h *edResize) Event(x *ui.Ctx, e *ui.Event) bool {
	s := h.s
	switch e.Kind {
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		if e.Clicks == 2 {
			s.toggle()
			return true
		}
		b := s.Bounds
		h.from, h.moved = b.X, false
		if s.prefs.Dock == "right" {
			h.from = b.Right()
		}
		return true
	case ui.MouseMove:
		if !x.Pressed(h) {
			return false
		}
		w := e.Pos.X - h.from
		if s.prefs.Dock == "right" {
			w = h.from - e.Pos.X
		}
		h.moved = true
		s.setWidth(w)
		return true
	case ui.MouseUp:
		if h.moved {
			s.remember()
		}
		return true
	case ui.KeyDown:
		switch e.Key {
		case ui.KeyEnter, ui.KeySpace:
			s.toggle()
		case ui.KeyHome:
			s.setWidth(220)
			s.remember()
		case ui.KeyEnd:
			s.setWidth(600)
			s.remember()
		case ui.KeyArrowLeft, ui.KeyArrowRight:
			step := 20.0
			if e.Key == ui.KeyArrowLeft {
				step = -20
			}
			if s.prefs.Dock == "right" {
				step = -step
			}
			s.setWidth(s.prefs.Width + step)
			s.remember()
		default:
			return false
		}
		return true
	}
	return false
}

// pressed runs fn on a left click released over n, or on Enter or Space.
func pressed(e *ui.Event, n *ui.Node, fn func()) bool {
	switch e.Kind {
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && n.Bounds.Contains(e.Pos) && fn != nil {
			fn()
		}
		return true
	case ui.KeyDown:
		if (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && fn != nil {
			fn()
			return true
		}
	}
	return false
}

func focusRing(c ui.Canvas, x *ui.Ctx, r ui.Rect) {
	c.StrokeRoundRect(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, 5, 2, x.Theme.Accent)
}
