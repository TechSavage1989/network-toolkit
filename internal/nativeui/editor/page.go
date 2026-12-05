package editor

import (
	"errors"
	"fmt"
	"networktoolkit/internal/nativeui/syntax"
	"networktoolkit/internal/nativeui/terminal"
	"path/filepath"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// Editor is the Text Editor's window (.nt-editor-window): toolbar, options
// row, document tabs, the text and the status bar.
type Editor struct {
	ui.Box
	backend Backend
	post    func(func())
	x       *ui.Ctx

	docs   []*Document
	active *Document

	labels   bool // toolbar shows text (More → View → Toolbar buttons)
	toolbar  *ui.Box
	buttons  map[string]*toolButton
	options  *ui.Box
	eol      *ui.Select
	indent   *ui.Select
	wrap     *ui.Checkbox
	syntax   *ui.Checkbox
	language *ui.Select
	encoding *ui.Select
	bom      *ui.Checkbox
	fontSize *ui.TextField
	palette  *ui.Select
	tabs     *ui.TabStrip
	view     *View
	empty    *ui.Box
	body     *ui.Box // the document area: tabs, the text or the empty state
	sidebar  *edSidebar
	docMap   *docMap
	work     *ui.Box // .nt-editor-workspace: the sidebar, the document area and the map
	message  *ui.Label
	position *ui.Label
	size     *ui.Label

	// Preferences (editorPreferences).
	wordWrap     bool
	highlight    bool
	askOnClose   bool
	paletteName  string
	prefs        PrefStore
	customColors map[string]string
	syntaxWin    syntaxWindow
	syntaxWin2   syntaxWindow // the right pane's, in split view
	reading      bool         // applying editorPreferences: nothing is written back
	mapOn        bool         // editorPreferences.documentMap
	mapWidth     float64      // editorPreferences.documentMapWidth (0: the default)

	// find is the Find window, its Search results panel, marks and bookmarks.
	find *finder
	// Split view: the two panes, whether both show, the active one, each
	// document's view and the panes' grid.
	panes  [2]*pane
	split  bool
	side   int
	groups map[*Document]int
	grid   *splitGrid
	// cmp is the comparison while Compare is on.
	cmp *comparison

	// tools is the Text tools menu, the running tool and its bar.
	tools toolsState
	// preferred is the connection the Terminal asked the Files panel to show.
	preferred *preferredSource
	// sendTerm opens the Terminal's Send to terminal (terminal.SendFromEditor).
	sendTerm func(terminal.EditorSend) error
	// winMenu is the open Move or merge box.
	winMenu *windowMenu
	// accessRows and accessBar: detached windows asking for SFTP access.
	accessRows []explorerRequest
	accessBar  ui.Widget
	// savedRows and savedBar: detached windows asking for a saved connection.
	savedRows []savedRequest
	savedBar  ui.Widget
	// dragAPI and tabDrag: a tab dragged out as a file (tabdrag.go).
	dragAPI *tabDragAPI
	// away is the tab being dragged away from its strip (tabmove.go).
	away    *tabAway
	tabDrag *tabDrag
	// insertBar is the pick-a-position bar of Send to Text Editor.
	insertBar ui.Widget
	// closing is set once the user chose to close the window.
	closing bool
	// keepForClose keeps the session before the window closes (session
	// restore) and names the documents it kept; they are not asked about.
	keepForClose func() map[*Document]bool
	// win moves documents between editor windows (nil without a shell).
	win  *windowSync
	main *ui.Box

	// dialogs abstract the native file pickers (tests replace them).
	pickOpen func() (string, error)
	pickSave func(suggest string) (string, error)
}

// errCancelled is a closed file picker.
var errCancelled = errors.New("cancelled")

// New makes the editor over a backend; post runs a function on the window thread.
func NewEditor(b Backend, post func(func())) *Editor {
	e := &Editor{backend: b, post: post, buttons: map[string]*toolButton{}, highlight: true, askOnClose: true, paletteName: "auto", customColors: map[string]string{}, pickOpen: openFileDialog, pickSave: saveFileDialog}
	e.Grow = 1
	e.Label = "Network Toolkit text editor"
	e.buildToolbar()
	e.buildOptions()
	e.buildToolBar()
	e.tabs = e.newTabsFor(0)
	e.view = NewView()
	e.find = newFinder(e)
	e.hookView(e.view)
	e.empty = e.emptyState()
	e.body = &ui.Box{Node: ui.Node{Children: []ui.Widget{e.tabs, e.view, e.empty}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	e.initPanes()
	e.sidebar = newSidebar(e)
	e.docMap = newDocMap(e)
	e.work = &ui.Box{Node: ui.Node{Grow: 1, Shrink: true}, Axis: ui.AxisRow, Align: ui.AlignStretch}
	e.placeWorkspace()
	e.message = ui.Text("Ready", 10, ui.WeightNormal, ui.ToneMuted)
	e.message.Grow = 1
	e.message.Shrink = true
	e.position = ui.Text("", 10, ui.WeightNormal, ui.ToneMuted)
	e.size = ui.Text("", 10, ui.WeightNormal, ui.ToneMuted)
	status := &ui.Box{Node: ui.Node{Children: []ui.Widget{e.message, e.find.results.toggle, e.position, e.size}}, Axis: ui.AxisRow, Gap: 12, Align: ui.AlignCenter}
	status.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 12), Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	e.main = &ui.Box{Node: ui.Node{Children: []ui.Widget{e.toolbar, e.options, e.tools.wrap, e.work, e.find.results, status}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	e.main.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 8, Padding: ui.Uniform(1)}
	}
	// The Find window floats over the editor: a child painted last.
	e.Children = []ui.Widget{e.main, e.find.win}
	e.refresh()
	return e
}

// placeWorkspace orders the workspace for the sidebar's dock.
func (e *Editor) placeWorkspace() {
	off := !e.mapOn || e.cmp != nil
	e.docMap.Hidden, e.docMap.resize.Hidden = off, off
	if e.sidebar.prefs.Dock == "right" {
		e.work.Children = []ui.Widget{e.body, e.docMap.resize, e.docMap, e.sidebar}
	} else {
		e.work.Children = []ui.Widget{e.sidebar, e.body, e.docMap.resize, e.docMap}
	}
}

func (e *Editor) buildToolbar() {
	b := func(id, icon, label, text, tip string, f func()) *toolButton {
		t := newToolButton(icon, label, text, tip, f)
		e.buttons[id] = t
		return t
	}
	save := b("save", "save", "Save", "Save", "Save (Ctrl+S)", func() { e.Save(false) })
	save.Kind = ui.BtnPrimary
	more := b("more", "", "More", "More", "", func() { e.openMore() })
	more.TextOnly, more.Chevron, more.MutedText = true, true, true
	children := []ui.Widget{
		b("new", "fileNew", "New document", "New", "New document (Ctrl+N)", e.New),
		b("browse", "openFolder", "Open file", "Open file", "Open file (Ctrl+O)", e.Open),
		save,
		b("saveAs", "saveAs", "Save as", "Save as", "Save as (Ctrl+Shift+S)", func() { e.Save(true) }),
		b("reload", "refresh", "Reload", "Reload", "Reload", e.Reload),
		b("compare", "compare", "Compare documents", "Compare", "Compare documents", e.toggleCompare),
		b("detach", "external", "Detach editor", "Detach", "Detach editor", e.detachEditor),
		b("moveMerge", "moveMerge", "Move or merge documents", "Move / merge", "Move or merge documents. Move a tab or all documents without creating competing copies.", e.toggleWindowMenu),
		b("split", "split", "Split view", "Split", "Split view", e.toggleSplit),
		rule(),
		b("undo", "undo", "Undo", "Undo", "Undo (Ctrl+Z)", func() { e.history(false) }),
		b("redo", "redo", "Redo", "Redo", "Redo (Ctrl+Y)", func() { e.history(true) }),
		b("find", "search", "Find", "Find", "Open the Find window on Find (Ctrl+F)", func() { e.find.toggle("find") }),
		b("replace", "replace", "Replace", "Replace", "Open the Find window on Replace (Ctrl+H)", func() { e.find.toggle("replace") }),
		b("goto", "goto", "Go to line", "Go to line", "Go to line (Ctrl+G)", e.GoToLine),
		b("sendTerminal", "sendTerminal", "Send to terminal", "Send to terminal", "Send to terminal: the selection or the whole document (Ctrl+Shift+Enter)", e.sendToTerminal),
		b("tools", "tools", "Text tools", "Tools", "Text tools: lines, encode and decode, format", e.openTools),
		more,
		b("close", "close", "Close text editor", "Close editor", "Close the text editor", e.CloseAll),
	}
	// The tree holds the buttons themselves, so hover and focus find them.
	for i, w := range children {
		if tb, ok := w.(*toolButton); ok {
			tb.setLabels(e.labels)
			children[i] = tb.Button
		}
	}
	e.toolbar = &ui.Box{Node: ui.Node{Children: children}, Axis: ui.AxisRow, Gap: 6, Align: ui.AlignCenter, Wrap: true}
	e.toolbar.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 6, Right: 8, Bottom: 7, Left: 8}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
}

// setLabels switches the toolbar between icons and text.
func (e *Editor) setLabels(on bool) {
	e.labels = on
	for _, b := range e.buttons {
		b.setLabels(on)
	}
	e.relayout()
	e.keepPreferences()
}

func (e *Editor) buildOptions() {
	opts := func(pairs ...string) []ui.Option {
		out := make([]ui.Option, 0, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, ui.Option{Value: pairs[i], Text: pairs[i+1]})
		}
		return out
	}
	e.eol = optSelect(opts("LF", "LF", "CRLF", "CRLF", "CR", "CR"), "LF", 60, func(v string) { e.setFormat(func(f *Format) { f.EOL = v }) })
	e.indent = optSelect(opts("4", "4 spaces", "2", "2 spaces", "0", "Tabs"), "4", 80, e.setIndent)
	e.wrap = newOptCheck("Wrap", false, func(on bool) {
		e.wordWrap = on
		for _, v := range e.views() {
			v.SetWrap(on)
		}
		e.invalidate()
		e.keepPreferences()
	})
	e.syntax = newOptCheck("Highlight", true, func(on bool) { e.highlight = on; e.keepPreferences() })
	langs := []ui.Option{{Value: "", Text: "Auto"}}
	for _, l := range syntax.Languages() {
		langs = append(langs, ui.Option{Value: l.ID, Text: l.Label})
	}
	e.language = optSelect(langs, "", 215, func(v string) {
		if d := e.active; d != nil {
			d.Language = v
			if v != "" {
				d.Language = syntax.Valid(v)
			}
			e.invalidate()
			e.refresh()
		}
	})
	e.encoding = optSelect(opts("UTF-8", "UTF-8", "UTF-16LE", "UTF-16LE", "UTF-16BE", "UTF-16BE"), "UTF-8", 84, func(v string) { e.setFormat(func(f *Format) { f.Encoding = v }) })
	e.bom = newOptCheck("BOM", false, func(on bool) { e.setFormat(func(f *Format) { f.BOM = on }) })
	e.fontSize = ui.NewTextField("", func(v string) {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 10 && n <= 24 {
			e.setFontSize(n)
		}
	})
	e.fontSize.SetValue("13")
	e.fontSize.FixedW, e.fontSize.Height, e.fontSize.FontSize = 50, 26, 11
	e.fontSize.Tooltip = "Hold Ctrl and use the mouse wheel over editor text to zoom"
	e.palette = optSelect(opts("auto", "Follow app", "dark", "Dark", "light", "Light", "pastel", "Pastel", "forest", "Forest", "highContrast", "High contrast", "custom", "Custom"), "auto", 102, func(v string) { e.paletteName = v; e.keepPreferences() })
	e.options = &ui.Box{Node: ui.Node{Children: []ui.Widget{
		optLabel("Line endings", e.eol), optLabel("Indent", e.indent), e.wrap, e.syntax,
		optLabel("Language", e.language), optLabel("Encoding", e.encoding), e.bom,
		optLabel("Font size", e.fontSize), optLabel("Editor colors", e.palette),
	}}, Axis: ui.AxisRow, Gap: 13, Align: ui.AlignCenter, Wrap: true}
	e.options.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 4, Right: 12, Bottom: 4, Left: 12}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
}

// emptyState is what the editor shows with no document open.
func (e *Editor) emptyState() *ui.Box {
	title := ui.Text("No document open", 14, ui.WeightBold, ui.ToneText)
	hint := ui.Text("Open a file or start a new document. Nothing is saved until you choose Save.", 12, ui.WeightNormal, ui.ToneMuted)
	hint.Wrap = true
	open := ui.NewButton("Open file", "openFolder", ui.BtnPrimary, e.Open)
	open.Small = true
	nw := ui.NewButton("New document", "fileNew", ui.BtnDefault, e.New)
	nw.Small = true
	box := &ui.Box{Node: ui.Node{Children: []ui.Widget{title, hint, ui.HBox(8, open, nw)}, Grow: 1}, Axis: ui.AxisColumn, Gap: 10, Justify: ui.AlignCenter, Align: ui.AlignCenter}
	return box
}

// Layout keeps the context for work that finishes later, lays out the
// editor and places the Find window over it.
func (e *Editor) Layout(x *ui.Ctx, r ui.Rect) {
	e.x = x
	e.Bounds = r
	e.main.Layout(x, r)
	if !e.find.win.Hidden {
		e.find.win.Layout(x, e.find.place(x, r))
	}
}

func (e *Editor) Measure(x *ui.Ctx, avail ui.Size) ui.Size { return e.main.Measure(x, avail) }

// focusIn gives a control the keyboard.
func (e *Editor) focusIn(w ui.Widget) {
	if e.x != nil {
		e.x.Focus(w)
	}
}

func (e *Editor) Paint(x *ui.Ctx, c ui.Canvas) {
	e.x = x
	e.Box.Paint(x, c)
	e.paintAway(x, c)
}

func (e *Editor) invalidate() {
	if e.x != nil {
		e.x.Invalidate()
	}
}

func (e *Editor) relayout() {
	if e.x != nil && e.x.UI != nil {
		e.x.UI.Layout()
		e.x.Invalidate()
	}
}

func (e *Editor) setMessage(text string, bad bool) {
	e.message.Text = text
	if bad {
		e.message.Tone = ui.ToneBad
	} else {
		e.message.Tone = ui.ToneMuted
	}
	e.invalidate()
}

// refresh updates the tabs, buttons, options and status bar from the state.
func (e *Editor) refresh() {
	d := e.active
	e.checkOffer()
	e.refreshPanes()
	if !e.split {
		e.view.Doc = d
		e.view.Hidden = d == nil
		e.tabs.Hidden = len(e.docs) == 0
	}
	e.empty.Hidden = len(e.docs) != 0 || e.split
	if e.grid != nil {
		e.grid.Hidden = len(e.docs) == 0
	}
	if e.sidebar != nil && e.sidebar.panel() == "documents" && !e.sidebar.prefs.Collapsed {
		e.sidebar.docs.render()
	}
	for _, id := range []string{"save", "saveAs", "reload", "undo", "redo", "goto", "find", "replace", "sendTerminal", "tools", "compare", "split"} {
		if b := e.buttons[id]; b != nil {
			b.Disabled = d == nil || d.Loading
		}
	}
	e.syncWindowButtons()
	if d != nil {
		e.eol.Value = d.Format.EOL
		if d.Format.EOL == "Mixed" {
			e.eol.Options = append(e.eol.Options[:3:3], ui.Option{Value: "Mixed", Text: "Mixed"})
		} else {
			e.eol.Options = e.eol.Options[:3]
		}
		e.encoding.Value = d.Format.Encoding
		e.encoding.Options = e.encoding.Options[:3]
		if d.Format.Encoding != "" && d.Format.Encoding != "UTF-8" && d.Format.Encoding != "UTF-16LE" && d.Format.Encoding != "UTF-16BE" {
			e.encoding.Options = append(e.encoding.Options, ui.Option{Value: d.Format.Encoding, Text: d.Format.Encoding})
		}
		e.bom.Checked = d.Format.BOM
		e.language.Value = d.Language
		chosen := d.Language
		d.Language = ""
		e.language.Options[0].Text = "Auto (" + syntax.Label(e.languageOf(d)) + ")"
		d.Language = chosen
		// The page reports the start of the selection for a document it holds
		// (the text area's selectionStart) and the caret for a larger,
		// disk-backed one (the disk view's cursor).
		at := d.Caret
		if d.Units() <= 512*1024 && d.Lines() <= 4000 && d.Anchor.Less(at) {
			at = d.Anchor
		}
		e.position.Text = fmt.Sprintf("Ln %s, Col %s%s", group(at.Line+1), group(at.Col+1), e.selectedNote())
		size := group(d.Units()) + " chars, " + group(d.Lines()) + " lines"
		if d.Dirty() {
			size += " · Unsaved"
		}
		if d.Binary {
			size += " · Read-only: not a text file"
		} else if d.Format.EOL == "Mixed" {
			size += " · Mixed line endings"
		}
		e.size.Text = size
	} else {
		e.position.Text, e.size.Text = "", ""
	}
	e.find.selectionChanged()
	e.invalidate()
}

func (e *Editor) selectedNote() string {
	if !e.view.HasSelection() {
		return ""
	}
	from, to, ok := e.view.selectionOffsets()
	if !ok || to <= from {
		return ""
	}
	return " · " + group(to-from) + " selected"
}

// group writes n with thousands separators (toLocaleString in en-US).
func group(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

func (e *Editor) setIndent(v string) {
	n, _ := strconv.Atoi(v)
	if n == 0 {
		for _, v := range e.views() {
			v.Indent, v.TabSize = "\t", 4
		}
	} else {
		for _, v := range e.views() {
			v.Indent, v.TabSize = strings.Repeat(" ", n), n
		}
	}
	e.view.maxWidth = 0
	e.invalidate()
	e.keepPreferences()
}

// setFormat changes how the active document is written; it counts as an
// unsaved change, as in the page.
func (e *Editor) setFormat(change func(*Format)) {
	d := e.active
	if d == nil {
		return
	}
	before := d.Format
	change(&d.Format)
	if d.Format != before {
		d.dirty = true
	}
	e.refresh()
}

func (e *Editor) activate(d *Document) {
	if e.active == d {
		return
	}
	if e.split && d != nil {
		e.side = e.sideOf(d)
		p := e.panes[e.side]
		p.sel = d
		e.view = p.view
	}
	e.active = d
	e.view.Doc = d
	e.view.maxWidth = 0
	if e.x != nil {
		e.panes[e.side].tabs.Reveal(e.x)
	}
	e.refresh()
	e.relayout()
}

func (e *Editor) moveTab(from, to int) {
	if from < 0 || to < 0 || from >= len(e.docs) || to >= len(e.docs) {
		return
	}
	d := e.docs[from]
	e.docs = append(e.docs[:from], e.docs[from+1:]...)
	e.docs = append(e.docs[:to], append([]*Document{d}, e.docs[to:]...)...)
	e.invalidate()
}

func (e *Editor) add(d *Document) {
	e.docs = append(e.docs, d)
	e.activate(d)
}

// New opens an empty document (the page's newDocument).
func (e *Editor) New() {
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	d.ID = "untitled:" + d.UID
	d.Kind, d.Path, d.Untitled, d.Source = "localDraft", "Untitled.txt", true, "Untitled"
	e.add(d)
	d.open("draft", func(err error) {
		if err != nil {
			e.setMessage(err.Error(), true)
			return
		}
		e.setMessage("New file. Save asks where to keep it.", false)
		if e.x != nil {
			e.view.focus(e.x)
		}
	})
}

// Open asks for a file and opens it.
func (e *Editor) Open() {
	path, err := e.pickOpen()
	if err != nil {
		if err != errCancelled {
			e.setMessage(err.Error(), true)
		}
		return
	}
	e.OpenPath(path)
}

// OpenPath opens a local file (or shows it when it is already open).
func (e *Editor) OpenPath(path string) {
	for _, d := range e.docs {
		if !d.Untitled && strings.EqualFold(filepath.Clean(d.Path), filepath.Clean(path)) {
			e.activate(d)
			return
		}
	}
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	d.ID = "local:" + path
	d.Path, d.Kind, d.Source = path, "local", "Local computer"
	e.add(d)
	e.setMessage("Opening "+d.Name()+"...", false)
	d.open("", func(err error) {
		if err != nil {
			e.setMessage("Could not open "+d.Name()+": "+err.Error(), true)
			e.drop(d)
			return
		}
		if d.Binary {
			e.setMessage(d.Name()+" is not a text file. It is shown read-only.", false)
		} else {
			e.setMessage("Opened "+d.Path+".", false)
		}
		if e.x != nil && e.active == d {
			e.view.focus(e.x)
		}
	})
}

// drop removes a tab without asking (its buffer is released).
func (e *Editor) drop(d *Document) {
	for i, have := range e.docs {
		if have != d {
			continue
		}
		side := e.sideOf(d)
		at := 0
		for j, have := range e.docsOf(side) {
			if have == d {
				at = j
			}
		}
		e.docs = append(e.docs[:i], e.docs[i+1:]...)
		delete(e.groups, d)
		d.Close()
		e.find.closed(d)
		if e.active == d {
			e.active = nil
			if list := e.docsOf(side); len(list) > 0 {
				e.activate(list[min(at, len(list)-1)])
			} else if len(e.docs) > 0 {
				e.activate(e.docs[0])
			}
		}
		break
	}
	if len(e.docs) == 0 {
		e.setMessage("Ready", false)
	}
	e.refresh()
	e.relayout()
}

// closeDoc closes a tab, asking first when it has unsaved changes.
func (e *Editor) closeDoc(d *Document) {
	if d.Dirty() && e.askOnClose {
		e.ask(askOptions{title: "Close file", message: "Discard unsaved changes to " + d.Name() + "?", accept: "Discard and close", danger: true}, func(string) { e.drop(d) })
		return
	}
	e.drop(d)
}

// CloseAll is Close editor: every tab, asking once for the unsaved ones.
func (e *Editor) CloseAll() {
	dirty := 0
	for _, d := range e.docs {
		if d.Dirty() {
			dirty++
		}
	}
	closeAll := func(string) {
		for len(e.docs) > 0 {
			e.drop(e.docs[0])
		}
	}
	if dirty > 0 && e.askOnClose {
		e.ask(askOptions{title: "Close editor", message: fmt.Sprintf("Discard unsaved changes in %d file(s)?", dirty), accept: "Discard and close", danger: true}, closeAll)
		return
	}
	closeAll("")
}

// Save writes the active document; as (or an untitled document) asks where.
func (e *Editor) Save(as bool) {
	d := e.active
	if d == nil || d.Loading {
		return
	}
	if d.Binary {
		e.setMessage(d.Name()+" is not a text file. It is shown read-only and cannot be saved from the Text Editor.", true)
		return
	}
	path := ""
	overwrite := false
	if as || d.Untitled {
		p, err := e.pickSave(d.Path)
		if err != nil {
			if err != errCancelled {
				e.setMessage(err.Error(), true)
			}
			return
		}
		if p == d.Path && !d.Untitled {
			e.setMessage("Choose a different path for Save As.", true)
			return
		}
		for _, other := range e.docs {
			if other != d && strings.EqualFold(other.Path, p) {
				e.setMessage("That destination is already open in another tab. Close or save that tab first.", true)
				return
			}
		}
		// The Windows Save dialog has already asked before replacing a file.
		path, overwrite = p, true
	}
	shown := path
	if shown == "" {
		shown = d.Path
	}
	e.setMessage("Saving "+shown+"...", false)
	d.Save(path, d.Format, overwrite, func(err error) {
		if err != nil {
			e.setMessage("Save failed: "+err.Error(), true)
			return
		}
		e.setMessage("Saved "+d.Path+".", false)
		e.refresh()
		if d.afterSave != nil {
			d.afterSave()
		}
	})
}

// Reload reads the file again, asking first when there are unsaved changes.
func (e *Editor) Reload() {
	d := e.active
	if d == nil || d.Loading || d.Untitled {
		return
	}
	run := func(string) {
		d.Reload(func(err error) {
			if err != nil {
				e.setMessage(err.Error(), true)
				return
			}
			e.setMessage("Reloaded "+d.Name()+".", false)
		})
	}
	if d.Dirty() {
		e.ask(askOptions{title: "Reload file", message: "Discard unsaved changes and reload " + d.Name() + "?", accept: "Discard and reload", danger: true}, run)
		return
	}
	run("")
}

func (e *Editor) history(redo bool) {
	d := e.active
	if d == nil {
		return
	}
	if d.Binary {
		e.setMessage(d.Name()+" is not a text file. It is shown read-only.", true)
		return
	}
	d.History(redo, func() {
		// Keep the caret on an existing line.
		if d.Caret.Line > d.Lines()-1 {
			d.Caret = Pos{d.Lines() - 1, 0}
		}
		d.Anchor = d.Caret
		e.refresh()
	})
}

// GoToLine asks for a line number and moves there.
func (e *Editor) GoToLine() {
	d := e.active
	if d == nil {
		return
	}
	count := d.Lines()
	e.ask(askOptions{title: "Go to line", message: "Enter a line number from 1 to " + strconv.FormatInt(count, 10) + ".", value: strconv.FormatInt(d.Caret.Line+1, 10), input: true, accept: "Go",
		validate: func(v string) string {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil || n < 1 || n > d.Lines() {
				return "Enter an existing line number."
			}
			return ""
		}}, func(v string) {
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		e.goLine(d, n-1)
	})
}

// goLine moves the caret to the start of line n, reading its page first.
func (e *Editor) goLine(d *Document, n int64) {
	x := e.x
	if x == nil {
		return
	}
	lh := e.view.lineH()
	d.ScrollY = float64(n)*lh - e.view.Bounds.H/3
	e.view.clampScroll()
	place := func() {
		if e.active != d {
			return
		}
		d.Caret, d.Anchor = Pos{n, 0}, Pos{n, 0}
		e.view.caretOff, e.view.anchorOff = e.view.offsetOr(d.Caret), e.view.offsetOr(d.Caret)
		e.view.focus(x)
		e.refresh()
	}
	if d.HasLine(n) {
		place()
		return
	}
	d.Ensure(n, 1)
	var wait func()
	tries := 0
	wait = func() {
		tries++
		if d.HasLine(n) || tries > 200 {
			place()
			return
		}
		if x.Host != nil {
			x.Host.After(15e6, wait)
		}
	}
	wait()
}

// Event takes the editor's shortcuts from any control inside it.
func (e *Editor) Event(x *ui.Ctx, ev *ui.Event) bool {
	e.x = x
	if ev.Kind == ui.KeyDown && ev.Key == ui.KeyEscape && e.cancelAway() {
		return true
	}
	if ev.Kind == ui.KeyDown && e.find.key(x, ev) {
		return true
	}
	if e.cmp != nil && e.cmp.key(ev) {
		return true
	}
	if ev.Kind != ui.KeyDown || !ev.Ctrl() || ev.Alt() {
		return false
	}
	if e.toolShortcut(ev) {
		return true
	}
	switch ev.Key {
	case 'N':
		e.New()
	case 'O':
		e.Open()
	case 'S':
		e.Save(ev.Shift())
	case 'Z':
		e.history(ev.Shift())
	case 'Y':
		e.history(true)
	case ui.KeyEnter:
		if !ev.Shift() {
			return false
		}
		e.sendToTerminal()
	case 'G':
		e.GoToLine()
	case ui.KeyPageUp, ui.KeyPageDown, ui.KeyTab:
		e.cycle(ev.Key == ui.KeyPageUp || ev.Key == ui.KeyTab && ev.Shift())
	case ui.KeyF4, 'W':
		if e.active != nil {
			e.closeDoc(e.active)
		}
	default:
		return false
	}
	return true
}

func (e *Editor) cycle(back bool) {
	if len(e.docs) < 2 {
		return
	}
	at := 0
	for i, d := range e.docs {
		if d == e.active {
			at = i
		}
	}
	if back {
		at = (at - 1 + len(e.docs)) % len(e.docs)
	} else {
		at = (at + 1) % len(e.docs)
	}
	e.activate(e.docs[at])
}

// newTabs is the document tab strip over the open documents.
func (e *Editor) newTabsFor(side int) *ui.TabStrip {
	label := "Open document tabs"
	if side == 1 {
		label = "right view document tabs"
	}
	t := ui.NewTabStrip(label, func() []ui.StripTab {
		list := e.docsOf(side)
		out := make([]ui.StripTab, len(list))
		for i, d := range list {
			out[i] = ui.StripTab{Name: d.Name(), Dirty: d.Dirty(), Tip: d.Path}
		}
		return out
	}, func() int {
		sel := e.active
		if e.split {
			sel = e.panes[side].sel
		}
		for i, d := range e.docsOf(side) {
			if d == sel {
				return i
			}
		}
		return -1
	})
	at := func(i int) *Document {
		list := e.docsOf(side)
		if i < 0 || i >= len(list) {
			return nil
		}
		return list[i]
	}
	t.OnSelect = func(i int) {
		if d := at(i); d != nil {
			e.activate(d)
		}
	}
	t.OnClose = func(i int) {
		if d := at(i); d != nil {
			e.closeDoc(d)
		}
	}
	t.OnMenu = func(x *ui.Ctx, i int, p ui.Point) {
		if d := at(i); d != nil {
			e.openTabMenu(x, d, p)
		}
	}
	t.OnNew = e.New
	t.OnMove = func(from, to int) {
		a, b := at(from), at(to)
		if a == nil || b == nil {
			return
		}
		e.moveTab(e.indexOf(a), e.indexOf(b))
	}
	t.OnFileDrag = e.tabFileDragFor(side)
	t.OnDragAway = e.tabAwayFor(side)
	t.OnClickActive = func(x *ui.Ctx, i int) {
		if d := at(i); d != nil && d != e.active {
			e.activate(d)
		}
		e.view.focus(x)
	}
	return t
}

func (e *Editor) indexOf(d *Document) int {
	for i, have := range e.docs {
		if have == d {
			return i
		}
	}
	return -1
}

// openTabMenu is the tab's "⋯" and right-click menu (openTabMenu in the page).
func (e *Editor) openTabMenu(x *ui.Ctx, d *Document, at ui.Point) {
	e.activate(d)
	side := e.sideOf(d)
	other, otherSide := "right", 1
	if side == 1 {
		other, otherSide = "left", 0
	}
	list := func() []*Document { return e.docsOf(e.sideOf(d)) }
	pos := func() int {
		for i, o := range list() {
			if o == d {
				return i
			}
		}
		return -1
	}
	move := func(to int) {
		l := list()
		if to < 0 || to >= len(l) || l[to] == d {
			return
		}
		e.moveTab(e.indexOf(d), e.indexOf(l[to]))
	}
	clip := func(s string) {
		if x.Host != nil {
			x.Host.SetClipboardText(s)
		}
	}
	// The page's tab menu (openTabMenu in file-editor.js).
	items := []ui.MenuItem{
		{Text: "Save", Action: func() { e.activate(d); e.Save(false) }, Disabled: d.Binary},
		{Text: "Save as…", Action: func() { e.activate(d); e.Save(true) }, Disabled: d.Binary},
		{Text: "Reload", Action: func() { e.activate(d); e.Reload() }, Disabled: d.Untitled},
		{Text: "Compare to…", Action: func() { e.compareToMenu(x, d, at) }, Disabled: len(e.docs) < 2},
		{Divider: true},
		{Text: "Move to " + other + " view", Action: func() { e.moveToView(d, otherSide) }},
		{Text: "Move to start of view", Action: func() { move(0) }},
		{Text: "Move to end of view", Action: func() { move(len(list()) - 1) }},
		{Text: "Move one tab left (Alt+Shift+Left)", Action: func() { move(pos() - 1) }},
		{Text: "Move one tab right (Alt+Shift+Right)", Action: func() { move(pos() + 1) }},
		{Text: "Move to separate window", Disabled: e.win == nil || !e.win.available || e.canMove([]*Document{d}) != "", Action: func() { e.moveToWindow(d) }},
		{Divider: true},
		{Text: "Copy file name", Action: func() { clip(d.Name()) }},
		{Text: "Copy path", Action: func() { clip(d.Path) }},
		{Divider: true},
		{Text: "Close", Action: func() { e.closeDoc(d) }},
		{Text: "Close other tabs in this view", Action: func() {
			for _, o := range append([]*Document(nil), list()...) {
				if o != d {
					e.closeDoc(o)
				}
			}
		}},
		{Text: "Close tabs to the right", Action: func() {
			l := append([]*Document(nil), list()...)
			for i := pos() + 1; i >= 1 && i < len(l); i++ {
				e.closeDoc(l[i])
			}
		}},
	}
	ui.OpenMenu(x, ui.Rect{X: at.X, Y: at.Y, W: 1, H: 0}, items, 220)
}

// compareToMenu lists the other open documents to compare d with.
func (e *Editor) compareToMenu(x *ui.Ctx, d *Document, at ui.Point) {
	var items []ui.MenuItem
	for _, o := range e.docs {
		if o == d {
			continue
		}
		o := o
		items = append(items, ui.MenuItem{Text: o.Name(), Hint: o.Source, Action: func() { e.compareWith(d, o) }})
	}
	if len(items) == 0 {
		e.setMessage("Open another document in this window to compare.", false)
		return
	}
	ui.OpenMenu(x, ui.Rect{X: at.X, Y: at.Y, W: 1, H: 0}, items, 220)
}

// openContextMenu is the text's right-click menu (editor-context-menu.js:
// the editing commands).
func (e *Editor) openContextMenu(x *ui.Ctx, at ui.Point) {
	v := e.view
	d := e.active
	if d == nil {
		return
	}
	sel := v.HasSelection()
	editable := !d.Binary && !d.Loading && !d.locked
	send := "Send document to terminal…"
	if sel {
		send = "Send selection to terminal…"
	}
	// The page's right-click menu (editor-context-menu.js items()).
	items := []cascadeItem{
		{Label: "Undo", Icon: "undo", Shortcut: "Ctrl+Z", Action: func() { e.history(false) }, Disabled: !editable || !d.CanUndo()},
		{Label: "Redo", Icon: "redo", Shortcut: "Ctrl+Y", Action: func() { e.history(true) }, Disabled: !editable || !d.CanRedo()},
		{Divider: true},
		{Label: "Cut", Icon: "cut", Shortcut: "Ctrl+X", Action: func() { v.Copy(x, true) }, Disabled: !editable || !sel},
		{Label: "Copy", Icon: "copy", Shortcut: "Ctrl+C", Action: func() { v.Copy(x, false) }, Disabled: !sel},
		{Label: "Paste", Icon: "clipboard", Shortcut: "Ctrl+V", Action: func() { v.Paste(x) }, Disabled: !editable},
		{Label: "Select all", Icon: "selectAll", Shortcut: "Ctrl+A", Action: func() { v.SelectAll(x) }, Disabled: d.Units() == 0},
		{Divider: true},
		{Label: send, Icon: "sendTerminal", Shortcut: "Ctrl+Shift+Enter", Action: e.sendToTerminal, Disabled: d.Loading || e.sendTerm == nil},
		{Divider: true},
		{Label: "Find", Icon: "search", Shortcut: "Ctrl+F", Action: func() { e.find.toggle("find") }},
		{Label: "Replace", Icon: "search", Shortcut: "Ctrl+H", Action: func() { e.find.toggle("replace") }, Disabled: !editable},
		{Label: "Go to line", Icon: "goto", Shortcut: "Ctrl+G", Action: e.GoToLine},
		{Divider: true},
	}
	if e.sendTerm == nil {
		// No Terminal to send to in this window (the standalone Text Editor).
		items = append(items[:8:8], items[10:]...)
	}
	items = append(items, e.toolItems()...)
	openCascade(x, at, items, "Text Editor actions", false, 0, func() { e.view.focus(x) })
}

// openMore is the More menu (the page's details.nt-editor-more).
func (e *Editor) openMore() {
	x := e.x
	if x == nil {
		return
	}
	b := e.buttons["more"]
	items := []ui.MenuItem{
		{Text: "Document map", Checked: e.mapOn, Action: func() { e.setDocumentMap(!e.mapOn) }},
		{Text: "Document list", Checked: e.sidebar.shown["documents"], Action: func() { e.setSidebarPanel("documents", !e.sidebar.shown["documents"]) }},
		{Text: "Connections", Checked: e.sidebar.shown["connections"], Action: func() { e.setSidebarPanel("connections", !e.sidebar.shown["connections"]) }},
		{Text: "Files", Checked: e.sidebar.shown["files"], Action: func() { e.setSidebarPanel("files", !e.sidebar.shown["files"]) }},
		{Divider: true},
		{Text: "Toolbar buttons: icons", Checked: !e.labels, Action: func() { e.setLabels(false) }},
		{Text: "Toolbar buttons: text", Checked: e.labels, Action: func() { e.setLabels(true) }},
		{Divider: true},
		{Text: "Confirm unsaved close", Checked: e.askOnClose, Action: func() {
			if !e.askOnClose {
				e.askOnClose = true
				e.keepPreferences()
				return
			}
			e.ask(askOptions{title: "Allow unsaved changes to be discarded?", message: "Closing documents or the app without asking may discard unsaved changes. Saved files will not be deleted. Active saves, window moves and failed-save warnings remain protected.", accept: "Allow discard", danger: true}, func(string) { e.askOnClose = false; e.keepPreferences() })
		}},
		e.sessionMenuItem(),
	}
	ui.OpenMenu(x, b.Bounds, items, 220)
}

// resetLayout puts the editor's panels back to their default sizes and places.
func (e *Editor) resetLayout() {
	e.relayout()
}

// selectOffsets selects [from, to) of d (line: the line of from, -1 when
// unknown) once the page holding it is read, shows it, and runs done.
func (e *Editor) selectOffsets(d *Document, from, to, line int64, done func()) {
	place := func() bool {
		a, ok1 := d.posAt(from)
		b, ok2 := d.posAt(to)
		if !ok1 || !ok2 {
			return false
		}
		d.Anchor, d.Caret = a, b
		if e.active == d && e.x != nil {
			e.view.anchorOff, e.view.caretOff = from, to
			e.view.revealRange(e.x, a, b)
		}
		e.refresh()
		if done != nil {
			done()
		}
		return true
	}
	if place() {
		return
	}
	if line < 0 {
		line = d.Caret.Line
	}
	d.Ensure(line, 1)
	tries := 0
	var wait func()
	wait = func() {
		tries++
		if place() || tries > 400 {
			return
		}
		if e.x != nil && e.x.Host != nil {
			e.x.Host.After(15e6, wait)
		}
	}
	wait()
}

// setFontSize is setEditorFontSize: 10 to 24, kept in editorPreferences.
func (e *Editor) setFontSize(n int) {
	n = max(10, min(24, n))
	if s := strconv.Itoa(n); e.fontSize.Value != s {
		e.fontSize.SetValue(s)
	}
	if float64(n) == e.view.FontSize {
		return
	}
	for _, v := range e.views() {
		v.FontSize, v.maxWidth = float64(n), 0
	}
	e.invalidate()
	e.keepPreferences()
}
