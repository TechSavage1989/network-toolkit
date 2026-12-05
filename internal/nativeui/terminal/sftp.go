package terminal

import (
	"context"
	"errors"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

// The SFTP tab of the Terminal sidebar (terminal-sftp-sidebar.js): a compact
// file browser over the SFTP subsystem of the selected SSH terminal's own
// authenticated connection. Every request goes through /api/remote-browser
// with only the session ID, so the engine checks the terminal's owner; no
// credentials are read here.

// Other pages set these when they can take the work over (nil hides the
// control, as the page hides what cannot work).
var (
	// EditRemoteFile opens (or creates) a text file of a terminal's SSH
	// connection in the Text Editor; afterSave runs after each save.
	EditRemoteFile func(sh *app.Shell, f RemoteFile) error
	// OpenSFTPTool shows the File Transfer page's SFTP client on a terminal.
	OpenSFTPTool func(sh *app.Shell, sessionID string)
	// PreferEditorConnection shows the Text Editor with this terminal chosen
	// as its connection (and path selected, when given).
	PreferEditorConnection func(sh *app.Shell, sessionID, path string)
)

// RemoteFile is a text file reached through a terminal's SSH connection
// (binding kind "terminal").
type RemoteFile struct {
	SessionID string
	// Revision is the session's ownership revision (terminalSessionRevision)
	// for the binding {kind:'terminal', sessionId, revision}.
	Revision  uint64
	Path      string
	Name      string
	Create    bool
	AfterSave func()
}

type sftpEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	Size      any    `json:"size"`
}

type sftpModel struct {
	id, identity string
	status       string // idle, checking, supported, unsupported
	folder, home string
	entries      []sftpEntry
	selected     string
	filter       string
	loading      bool
	busy         bool
	err          string
	loaded       bool
	// gen changes with every listing, so a drag or a dialog that started on
	// an older one can tell.
	gen int
}

type sftpClip struct {
	path, session string
	directory     bool
	move          bool
}

type sftpUI struct {
	w        *Workspace
	models   map[string]*sftpModel
	clip     *sftpClip
	shown    string // session the browser was built for
	rowsSig  string // what the rows were built from
	panel    *ui.Box
	check    *ui.Box
	checkMsg *ui.Label
	browser  *ui.Box
	title    *ui.Label
	who      *ui.Label
	address  *ui.TextField
	filter   *ui.TextField
	note     *ui.Box
	noteText *ui.Label
	list     *ui.Box
	scroll   *ui.Scroll
	status   *ui.Label
	foot     *ui.Label
	free     []*btn // disabled while busy
	needFile []*btn // need a selection
	editor   *btn
	edit     *btn
	newFile  *btn
	expand   *btn
}

var unsafeSFTPName = regexp.MustCompile(`[\\/\x00\r\n]`)

func safeSFTPName(n string) bool {
	return n != "" && n != "." && n != ".." && len(n) <= 255 && !unsafeSFTPName.MatchString(n)
}

func sftpParent(p string) string {
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		p = "."
	}
	if p == "/" || p == "." {
		return p
	}
	at := strings.LastIndex(p, "/")
	switch {
	case at < 0:
		return "."
	case at == 0:
		return "/"
	}
	return p[:at]
}

func sftpJoin(dir, name string) string {
	if dir == "" {
		dir = "."
	}
	return strings.TrimSuffix(dir, "/") + "/" + name
}

func localJoin(base, name string) string {
	sep := "/"
	if strings.Contains(base, `\`) {
		sep = `\`
	}
	return strings.TrimRight(base, `\/`) + sep + name
}

func shownBytes(v any) string {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	case string:
		f, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return ""
		}
		n = f
	default:
		return ""
	}
	switch {
	case n >= 1048576:
		return strconv.FormatFloat(n/1048576, 'f', 1, 64) + " MB"
	case n >= 1024:
		return strconv.Itoa(int(math.Round(n/1024))) + " KB"
	}
	return strconv.Itoa(int(n)) + " B"
}

func newSFTPUI(w *Workspace) *sftpUI {
	f := &sftpUI{w: w, models: map[string]*sftpModel{}}
	f.build()
	return f
}

// eligible is the page's eligible(): a connected SSH terminal this window owns.
func sftpEligible(s *session) bool {
	return s != nil && s.info.ID != "" && s.info.Type == "ssh" && s.info.State == "connected"
}

func sftpIdentity(s *session) string {
	return s.info.ID + "|" + s.info.Host + "|" + strconv.Itoa(s.info.Port)
}

// current is the model of the selected terminal, made on first use (sync).
func (f *sftpUI) current() *sftpModel {
	s := f.w.current()
	if !sftpEligible(s) {
		return nil
	}
	key := sftpIdentity(s)
	m := f.models[s.info.ID]
	if m == nil || m.identity != key {
		m = &sftpModel{id: s.info.ID, identity: key, status: "idle", folder: "."}
		f.models[s.info.ID] = m
	}
	return m
}

func (f *sftpUI) available() bool { return f.current() != nil }

// forget drops a closed terminal's browser.
func (f *sftpUI) forget(id string) { delete(f.models, id) }

func (f *sftpUI) live(m *sftpModel) bool { return m != nil && f.models[m.id] == m }

func (f *sftpUI) post(ctx context.Context, body map[string]any, out any) error {
	body["protocol"] = "ssh"
	if id, ok := body["sessionId"].(string); ok && id != "" {
		ctx = ownedCtx(ctx, f.w.revision, id)
	}
	return f.w.api.E.Post(ctx, "/api/remote-browser", body, out)
}

// request is the page's request(): only a browser that offered SFTP.
func (f *sftpUI) request(m *sftpModel, action string, extra map[string]any) (map[string]any, error) {
	if m.status != "supported" {
		return nil, errors.New("This SSH session does not support SFTP browsing.")
	}
	body := map[string]any{"sessionId": m.id, "action": action}
	for k, v := range extra {
		body[k] = v
	}
	var out map[string]any
	err := f.post(context.Background(), body, &out)
	return out, err
}

// probe opens the SFTP subsystem only when Files is shown (never on connect:
// some switches close the whole connection on a second channel).
func (f *sftpUI) probe(m *sftpModel) {
	if m == nil || m.status != "idle" {
		return
	}
	m.status = "checking"
	app.Go(f.w.shell, func() (bool, error) {
		var out struct {
			Supported bool `json:"supported"`
		}
		err := f.post(context.Background(), map[string]any{"sessionId": m.id, "action": "probe"}, &out)
		return out.Supported, err
	}, func(ok bool, err error) {
		if !f.live(m) {
			return
		}
		m.status = "unsupported"
		if err == nil && ok {
			m.status = "supported"
		}
		f.w.sync()
	})
}

func (f *sftpUI) load(m *sftpModel, where string) {
	if m == nil || m.status != "supported" || m.loading {
		return
	}
	if where == "" {
		where = "."
	}
	m.loading, m.err = true, ""
	f.paint()
	app.Go(f.w.shell, func() (map[string]any, error) {
		return f.request(m, "list", map[string]any{"path": where})
	}, func(out map[string]any, err error) {
		if !f.live(m) {
			return
		}
		m.loading, m.loaded = false, true
		if err != nil {
			m.err = errMsg(err)
			f.paint()
			return
		}
		folder, _ := out["path"].(string)
		if folder == "" {
			folder = where
		}
		m.folder = folder
		if m.home == "" {
			m.home = folder
		}
		var list []sftpEntry
		if raw, ok := out["entries"].([]any); ok {
			for _, r := range raw {
				v, _ := r.(map[string]any)
				name, _ := v["name"].(string)
				if !safeSFTPName(name) {
					continue
				}
				p, _ := v["path"].(string)
				dir, _ := v["directory"].(bool)
				list = append(list, sftpEntry{Name: name, Path: p, Directory: dir, Size: v["size"]})
			}
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Directory != list[j].Directory {
				return list[i].Directory
			}
			return naturalLess(list[i].Name, list[j].Name)
		})
		m.entries, m.selected = list, ""
		m.gen++
		f.paint()
	})
}

// naturalLess is localeCompare with numeric:true, sensitivity:'base'.
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

func (m *sftpModel) find(p string) *sftpEntry {
	for i := range m.entries {
		if m.entries[i].Path == p {
			return &m.entries[i]
		}
	}
	return nil
}

func (m *sftpModel) chosen() *sftpEntry { return m.find(m.selected) }

// ---- widgets ----

// sftpBtn is .tsftp-toolbar/.tsftp-file-tools .btn.small.ghost: padding 5px 7px,
// 11 px text, 13 px icons.
func sftpBtn(text, icon, tip string, kind int, fn func()) *btn {
	b := newBtn(text, icon, kind, fn)
	b.PadV, b.PadH, b.H, b.IconSize, b.Gap = 5, 7, 26, 13, 5
	b.Tooltip = tip
	if tip != "" && text == "" {
		b.Label = tip
	}
	return b
}

func (f *sftpUI) build() {
	t := f
	f.checkMsg = ui.Text("", 10, ui.WeightNormal, ui.ToneText)
	f.checkMsg.Wrap = true
	f.check = boxed(ui.AxisColumn, 0, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 5, Padding: ui.Sym(7, 9)}
	}, f.checkMsg)
	f.check = &ui.Box{Node: ui.Node{Children: []ui.Widget{f.check}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(10, 8)}}

	f.title = ui.Text("", 12, ui.WeightBold, ui.ToneText)
	f.title.Wrap = true
	f.who = ui.Text("", 10, ui.WeightNormal, ui.ToneMuted)
	f.who.Wrap = true
	conn := boxed(ui.AxisColumn, 3, func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 10, Left: 11, Right: 11, Bottom: 8}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, f.title, f.who)
	conn.Align = ui.AlignStretch

	f.editor = sftpBtn("Editor", "fileEdit", "Open this connection in the Text Editor", kindGhost, func() { t.command("textEditor") })
	up := sftpBtn("", "arrowUp", "Parent folder", kindGhost, func() { t.command("up") })
	home := sftpBtn("", "home", "Home directory", kindGhost, func() { t.command("home") })
	root := sftpBtn("/", "", "Root directory", kindGhost, func() { t.command("root") })
	refresh := sftpBtn("", "refresh", "Refresh files", kindGhost, func() { t.command("refresh") })
	folder := sftpBtn("+ Folder", "", "", kindGhost, func() { t.command("new") })
	f.expand = sftpBtn("Expand", "", "Open full two-pane SFTP browser", kindGhost, func() { t.command("full") })
	fromWin := sftpBtn("From Windows", "", "Upload files from Windows", kindGhost, func() { t.command("uploadWindows") })
	tools := &ui.Box{Node: ui.Node{Children: []ui.Widget{f.editor, up, home, root, refresh, folder, f.expand, fromWin}}, Axis: ui.AxisRow, Gap: 5, Wrap: true, Align: ui.AlignCenter}
	tools.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(7), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}

	f.address = ui.NewTextField("Remote folder", nil)
	f.address.FontSize = 10
	f.address.FixedH = 30
	f.address.Grow, f.address.Shrink = 1, true
	f.address.Label = "Remote SFTP folder"
	go1 := sftpBtn("Go", "", "", kindGhost, nil)
	go1.H = 30
	goTo := func() {
		if m := t.current(); m != nil {
			p := strings.TrimSpace(t.address.Value)
			if p == "" {
				p = "."
			}
			t.load(m, p)
		}
	}
	go1.OnClick = goTo
	f.address.OnEnter = goTo
	pathRow := &ui.Box{Node: ui.Node{Children: []ui.Widget{f.address, go1}}, Axis: ui.AxisRow, Gap: 5, Align: ui.AlignCenter, Style: ui.Style{Padding: ui.Insets{Top: 7, Left: 8, Right: 8, Bottom: 4}}}

	f.filter = ui.NewTextField("Filter remote files", func(v string) {
		if m := t.current(); m != nil {
			m.filter = v
			t.paint()
		}
	})
	f.filter.FontSize = 11
	f.filter.FixedH = 30
	f.filter.Clear = true
	f.filter.Label = "Filter SFTP files"
	filterRow := &ui.Box{Node: ui.Node{Children: []ui.Widget{f.filter}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 4, Left: 8, Right: 8, Bottom: 7}}}

	f.noteText = ui.Text("", 10, ui.WeightNormal, ui.ToneText)
	f.noteText.Wrap = true
	f.note = boxed(ui.AxisColumn, 0, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 5, Padding: ui.Sym(7, 9)}
	}, f.noteText)
	f.note = &ui.Box{Node: ui.Node{Children: []ui.Widget{f.note}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(2, 8)}}
	f.note.Hidden = true

	f.list = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(4, 6)}}
	f.scroll = ui.NewScroll(&sftpList{Box: f.list, f: f})
	f.scroll.Grow, f.scroll.Shrink = 1, true

	upload := sftpBtn("Upload", "", "", kindGhost, func() { t.command("upload") })
	download := sftpBtn("Download", "", "", kindGhost, func() { t.command("download") })
	rename := sftpBtn("Rename", "", "", kindGhost, func() { t.command("rename") })
	del := sftpBtn("Delete", "", "", kindDanger, func() { t.command("delete") })
	del.Clear = true
	f.edit = sftpBtn("Edit", "", "", kindGhost, func() { t.command("edit") })
	f.newFile = sftpBtn("+ File", "", "", kindGhost, func() { t.command("newFile") })
	preview := sftpBtn("Preview", "", "", kindGhost, func() { t.command("preview") })
	f.free = []*btn{folder, upload, f.newFile}
	f.needFile = []*btn{download, rename, del, f.edit, preview}
	fileTools := &growWrap{gap: 5, basis: 75, min: 65}
	fileTools.Children = []ui.Widget{upload, download, rename, del, f.edit, f.newFile, preview}
	fileToolsBox := boxed(ui.AxisColumn, 0, func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(8), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}, fileTools)

	f.status = ui.Text("Ready", 10, ui.WeightNormal, ui.ToneMuted)
	f.foot = ui.Text("", 10, ui.WeightNormal, ui.ToneMuted)
	footer := &ui.Box{Node: ui.Node{Children: []ui.Widget{f.status, ui.Spacer(), f.foot}}, Axis: ui.AxisRow, Gap: 4, Align: ui.AlignCenter}
	footer.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 9), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	f.browser = &ui.Box{Node: ui.Node{Children: []ui.Widget{conn, tools, pathRow, filterRow, f.note, f.scroll, fileToolsBox, footer}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	f.panel = &ui.Box{Node: ui.Node{Children: []ui.Widget{f.check, f.browser}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
}

// render is the page's render(panel, entry): the check note until SFTP is
// known to work, then the browser.
func (f *sftpUI) render() {
	m := f.current()
	s := f.w.current()
	if m == nil {
		f.check.Hidden, f.browser.Hidden = true, true
		return
	}
	if m.status != "supported" {
		f.probe(m)
		f.browser.Hidden, f.check.Hidden = true, false
		f.shown = ""
		if m.status == "unsupported" {
			f.checkMsg.Text, f.checkMsg.Tone = "This device does not offer SFTP file browsing on this connection.", ui.ToneBad
		} else {
			f.checkMsg.Text, f.checkMsg.Tone = "Checking whether this device offers SFTP file browsing…", ui.ToneText
		}
		return
	}
	f.check.Hidden, f.browser.Hidden = true, false
	if f.shown != m.id {
		f.shown = m.id
		name := s.info.Label
		if name == "" {
			name = s.info.Host
		}
		f.title.Text = name
		f.title.Tooltip = s.info.Host
		f.who.Text = s.info.Username + "@" + s.info.Host
		f.browser.Label = "SFTP browser for " + name
		f.filter.SetValue(m.filter)
		f.editor.Hidden = PreferEditorConnection == nil
		f.edit.Hidden = EditRemoteFile == nil
		f.newFile.Hidden = EditRemoteFile == nil
		f.expand.Hidden = OpenSFTPTool == nil
		f.foot.Text = f.dragHint()
		if f.w.x != nil && f.w.x.Focused(f.address) {
			// keep what is being typed
		} else {
			f.address.SetValue(m.folder)
		}
	}
	f.paint()
	if !m.loaded && !m.loading {
		f.load(m, m.folder)
	}
}

// paint is the page's paint(): rows, selection, buttons and the note.
func (f *sftpUI) paint() {
	m := f.current()
	if m == nil || f.shown != m.id {
		return
	}
	if f.w.x == nil || !f.w.x.Focused(f.address) {
		f.address.SetValue(m.folder)
	}
	q := strings.ToLower(m.filter)
	sig := m.id + "|" + strconv.Itoa(m.gen) + "|" + strconv.FormatBool(m.loading) + "|" + q
	var rows []ui.Widget
	switch {
	case sig == f.rowsSig:
		rows = f.list.Children
	case m.loading:
		rows = append(rows, sftpEmpty("Loading folder..."))
	default:
		for i := range m.entries {
			e := m.entries[i]
			if q != "" && !strings.Contains(strings.ToLower(e.Name), q) {
				continue
			}
			rows = append(rows, f.row(m, e))
		}
		if len(rows) == 0 {
			msg := "This folder is empty."
			if m.filter != "" {
				msg = "No matching files."
			}
			rows = append(rows, sftpEmpty(msg))
		}
	}
	f.list.Children, f.rowsSig = rows, sig
	if m.busy {
		f.status.Text = "Working..."
	} else if len(m.entries) == 1 {
		f.status.Text = "1 item"
	} else {
		f.status.Text = strconv.Itoa(len(m.entries)) + " items"
	}
	for _, b := range f.free {
		b.Disabled = m.busy
	}
	for _, b := range f.needFile {
		b.Disabled = m.selected == "" || m.busy
	}
	f.message(m.err, m.err != "")
	if f.w.x != nil {
		f.w.x.Invalidate()
	}
}

func (f *sftpUI) message(text string, bad bool) {
	f.noteText.Text = text
	f.noteText.Tone = ui.ToneText
	if bad {
		f.noteText.Tone = ui.ToneBad
	}
	f.note.Hidden = text == ""
}

func sftpEmpty(text string) ui.Widget {
	l := ui.Text(text, 11, ui.WeightNormal, ui.ToneMuted)
	return &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignCenter, Style: ui.Style{Padding: ui.Sym(16, 8)}}
}

// ---- rows ----

// sftpList takes right-clicks on the list's empty space (the folder menu).
type sftpList struct {
	*ui.Box
	f *sftpUI
}

func (l *sftpList) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseDown && e.Button == ui.ButtonRight {
		if m := l.f.current(); m != nil {
			l.f.menu(x, m, nil, ui.Rect{X: e.Pos.X, Y: e.Pos.Y})
		}
		return true
	}
	return false
}

// sftpRow is .tsftp-item: a 17 px icon, the name (wrapping) and the size.
type sftpRow struct {
	ui.Node
	f    *sftpUI
	m    *sftpModel
	e    sftpEntry
	name *ui.Label
	size string
	drag *sftpDrag
}

// sftpDrag is the page's pointer bridge (remote-drag.js): a press that moves
// registers a copy-only Explorer job for the row ("direct"), and leaving the
// window with the button held hands it to Windows' file drag.
type sftpDrag struct {
	from      ui.Point
	started   bool
	handed    bool
	id        string
	err       error
	ready     bool
	waiting   bool // the pointer left before the job was registered
	gen       int
	discarded bool
}

func (f *sftpUI) row(m *sftpModel, e sftpEntry) *sftpRow {
	r := &sftpRow{f: f, m: m, e: e}
	r.name = ui.Text(e.Name, 11, ui.WeightNormal, ui.ToneText)
	r.name.Wrap, r.name.LineHeight = true, 1.4
	r.name.ColorFn = func(x *ui.Ctx) ui.Color {
		if r.m.selected == r.e.Path {
			return x.Theme.Accent
		}
		return x.Theme.Text
	}
	if !e.Directory {
		r.size = shownBytes(e.Size)
	}
	r.Focusable, r.Cursor, r.Label, r.Tooltip = true, ui.CursorHand, e.Name, e.Path
	r.Children = []ui.Widget{r.name}
	return r
}

func (r *sftpRow) sizeW(x *ui.Ctx) float64 {
	if r.size == "" {
		return 0
	}
	return math.Min(62, x.Measure(x.Theme.SansFont(9, ui.WeightNormal), r.size).W)
}

func (r *sftpRow) nameW(x *ui.Ctx, w float64) float64 {
	gaps := 6.0
	if r.size != "" {
		gaps = 12
	}
	return math.Max(10, w-12-17-gaps-r.sizeW(x))
}

func (r *sftpRow) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	ns := ui.MeasureOf(x, r.name, ui.Size{W: r.nameW(x, a.W), H: math.Inf(1)})
	return ui.Size{W: a.W, H: math.Max(29, ns.H+14)}
}

func (r *sftpRow) Layout(x *ui.Ctx, b ui.Rect) {
	r.Bounds = b
	nw := r.nameW(x, b.W)
	ns := ui.MeasureOf(x, r.name, ui.Size{W: nw, H: math.Inf(1)})
	r.name.Layout(x, ui.Rect{X: b.X + 6 + 17 + 6, Y: b.Y + (b.H-ns.H)/2, W: nw, H: ns.H})
}

func (r *sftpRow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	sel := r.m.selected == r.e.Path
	fg := t.Text
	if sel {
		c.FillRoundRect(b, 5, t.AccentBg)
		fg = t.Accent
	} else if x.Hovered(r) {
		c.FillRoundRect(b, 5, t.Hover)
	}
	icon := "file"
	if r.e.Directory {
		icon = "folder"
	}
	ui.Icon(c, icon, ui.Rect{X: b.X + 6 + 1, Y: b.Y + (b.H-15)/2, W: 15, H: 15}, fg)
	r.name.Paint(x, c)
	if r.size != "" {
		f := t.SansFont(9, ui.WeightNormal)
		sw := r.sizeW(x)
		ui.TextCentered(c, f, t.Muted, b.Right()-6-sw, b, ui.TextFits(c, f, r.size, sw))
	}
	if x.FocusVisible(r) {
		ring(c, x, b)
	}
}

func (r *sftpRow) Event(x *ui.Ctx, e *ui.Event) bool {
	f, m := r.f, r.m
	switch e.Kind {
	case ui.MouseMove:
		x.Invalidate()
		if d := r.drag; d != nil && x.Pressed(r) {
			r.dragMove(x, e.Pos)
		}
	case ui.MouseUp:
		if d := r.drag; d != nil {
			r.drag = nil
			if !d.handed {
				r.discard(d)
			}
		}
	case ui.MouseDown:
		if m.busy || !f.live(m) {
			return true
		}
		x.Focus(r)
		m.selected = r.e.Path
		f.paint()
		if e.Button == ui.ButtonLeft && e.Clicks < 2 && f.w.shell.CanDragToExplorer() && !e.Ctrl() && !e.Shift() && !e.Alt() {
			r.drag = &sftpDrag{from: e.Pos, gen: m.gen}
		}
		if e.Button == ui.ButtonRight {
			f.menu(x, m, m.chosen(), ui.Rect{X: e.Pos.X, Y: e.Pos.Y})
			return true
		}
		if e.Clicks == 2 {
			f.open(m, r.e)
		}
		return true
	case ui.KeyDown:
		switch {
		case e.Key == ui.KeyEnter:
			f.open(m, r.e)
			return true
		case e.Key == 0x5D || (e.Key == ui.KeyF10 && e.Shift()):
			m.selected = r.e.Path
			f.paint()
			f.menu(x, m, m.chosen(), r.Bounds)
			return true
		case e.Key == ui.KeySpace:
			m.selected = r.e.Path
			f.paint()
			return true
		}
	}
	return false
}

func (r *sftpRow) valid(d *sftpDrag) bool {
	return r.drag == d && r.f.current() == r.m && r.m.gen == d.gen && !r.m.busy && !r.m.loading && r.m.find(r.e.Path) != nil
}

func (r *sftpRow) dragMove(x *ui.Ctx, at ui.Point) {
	d := r.drag
	if !d.started {
		if math.Hypot(at.X-d.from.X, at.Y-d.from.Y) < 5 {
			return
		}
		d.started = true
		r.register(d)
	}
	b := r.f.w.shell.Bounds
	outside := at.X < b.X || at.Y < b.Y || at.X >= b.Right() || at.Y >= b.Bottom()
	if outside && !d.handed {
		d.handed = true
		if d.ready {
			r.handoff(d)
		} else {
			d.waiting = true
		}
	}
}

// register is register(g): only metadata, nothing read or armed yet.
func (r *sftpRow) register(d *sftpDrag) {
	f, m := r.f, r.m
	body := map[string]any{"action": "direct", "binding": map[string]any{"kind": "terminal", "sessionId": m.id, "revision": f.w.revision(m.id)}, "paths": []string{r.e.Path}}
	app.Go(f.w.shell, func() (string, error) {
		var out struct {
			ID string `json:"id"`
		}
		err := f.w.api.E.Post(context.Background(), "/api/explorer-transfer", body, &out)
		return out.ID, err
	}, func(id string, err error) {
		d.id, d.err, d.ready = id, err, true
		if err == nil && (!r.valid(d) && !d.handed) {
			r.discard(d)
			return
		}
		if d.waiting {
			r.handoff(d)
		}
	})
}

func (r *sftpRow) handoff(d *sftpDrag) {
	f := r.f
	if d.err != nil || d.id == "" {
		if d.err != nil {
			f.w.toast(d.err.Error())
		}
		return
	}
	if r.f.current() != r.m || r.m.gen != d.gen {
		r.discard(d)
		return
	}
	id := d.id
	f.w.shell.DragToExplorer(id, func(outcome string, err error) {
		if err != nil {
			f.w.toast(err.Error())
			r.discard(d)
			return
		}
		if outcome == "copied" {
			f.watchCopy(id)
			return
		}
		r.discard(d)
	})
}

func (r *sftpRow) discard(d *sftpDrag) {
	if d.id == "" || d.discarded {
		return
	}
	d.discarded = true
	id := r.f.w.api.E
	go id.Post(context.Background(), "/api/explorer-transfer", map[string]any{"action": "cancel", "id": d.id}, nil)
}

// watchCopy follows a dropped copy to its end (poll(job)), showing its
// progress in the footer and the result as a toast.
func (f *sftpUI) watchCopy(id string) {
	type state struct {
		State   string `json:"state"`
		Message string `json:"message"`
		Entries int    `json:"entries"`
		Bytes   int64  `json:"bytes"`
	}
	var poll func()
	poll = func() {
		app.Go(f.w.shell, func() (state, error) {
			var s state
			err := f.w.api.E.Get(context.Background(), "/api/explorer-transfer?id="+url.QueryEscape(id), &s)
			return s, err
		}, func(s state, err error) {
			if err != nil {
				f.foot.Text = ""
				f.w.toast(err.Error())
				return
			}
			switch s.State {
			case "finished", "failed", "cancelled":
				f.foot.Text = f.dragHint()
				kind := "info"
				if s.State == "failed" {
					kind = "error"
				}
				f.w.shell.Toast(s.Message, kind)
				return
			}
			msg := s.Message
			if msg == "" {
				msg = "Copying to Windows Explorer…"
			}
			f.foot.Text = msg + " · " + strconv.Itoa(s.Entries) + " items · " + groupDigits(uint64(s.Bytes)) + " B"
			time.AfterFunc(400*time.Millisecond, func() { f.w.shell.Post(poll) })
		})
	}
	poll()
}

func (f *sftpUI) dragHint() string {
	if f.w.shell.CanDragToExplorer() {
		return "Drag files to Windows Explorer"
	}
	return ""
}

// open is the double click: a folder opens, a file goes to the Text Editor
// (or its preview when the editor cannot take it).
func (f *sftpUI) open(m *sftpModel, e sftpEntry) {
	m.selected = e.Path
	if e.Directory {
		f.load(m, e.Path)
		return
	}
	if EditRemoteFile == nil {
		f.preview(m)
		return
	}
	f.editFile(m, false)
}

// ---- commands ----

func (f *sftpUI) command(name string) {
	m := f.current()
	if m == nil || m.status != "supported" {
		return
	}
	file := m.chosen()
	switch name {
	case "up":
		f.load(m, sftpParent(m.folder))
	case "home":
		home := m.home
		if home == "" {
			home = "."
		}
		f.load(m, home)
	case "root":
		f.load(m, "/")
	case "refresh":
		f.load(m, m.folder)
	case "full":
		if OpenSFTPTool != nil {
			OpenSFTPTool(f.w.shell, m.id)
		}
	case "preview":
		f.preview(m)
	case "textEditor":
		if PreferEditorConnection != nil {
			p := ""
			if file != nil && !file.Directory {
				p = file.Path
			}
			PreferEditorConnection(f.w.shell, m.id, p)
		}
	case "edit":
		f.editFile(m, false)
	case "newFile":
		f.editFile(m, true)
	case "uploadWindows":
		f.uploadFromWindows(m)
	case "copy", "cut":
		if file != nil {
			f.clip = &sftpClip{path: file.Path, directory: file.Directory, session: m.id, move: name == "cut"}
			f.w.shell.Toast("Ready to paste "+file.Name, "info")
		}
	case "paste":
		f.paste(m)
	case "copyPath":
		p := m.folder
		if file != nil {
			p = file.Path
		}
		if f.w.x != nil && f.w.x.Host != nil && f.w.x.Host.SetClipboardText(p) {
			f.w.shell.Toast("Copied.", "success")
		}
	case "open":
		if file != nil && file.Directory {
			f.load(m, file.Path)
		}
	case "permissions":
		f.permissions(m)
	case "upload", "download", "new", "rename", "delete":
		f.operation(name)
	}
}

func (f *sftpUI) menu(x *ui.Ctx, m *sftpModel, file *sftpEntry, at ui.Rect) {
	cmd := func(name string) func() { return func() { f.command(name) } }
	var items []ui.MenuItem
	if file != nil {
		if file.Directory {
			items = append(items, ui.MenuItem{Text: "Open folder", Action: cmd("open")})
		} else {
			if EditRemoteFile != nil {
				items = append(items, ui.MenuItem{Text: "Edit text file", Action: cmd("edit")})
			}
			items = append(items, ui.MenuItem{Text: "Preview", Action: cmd("preview")})
		}
		items = append(items,
			ui.MenuItem{Text: "Download", Action: cmd("download")},
			ui.MenuItem{Text: "Rename", Action: cmd("rename")},
			ui.MenuItem{Text: "Copy", Action: cmd("copy")},
			ui.MenuItem{Text: "Cut / Move", Action: cmd("cut")},
			ui.MenuItem{Text: "Permissions", Action: cmd("permissions")},
			ui.MenuItem{Text: "Delete", Action: cmd("delete")},
			ui.MenuItem{Text: "Copy path", Action: cmd("copyPath")})
	}
	items = append(items,
		ui.MenuItem{Text: "Paste here", Action: cmd("paste")},
		ui.MenuItem{Text: "New folder", Action: cmd("new")})
	if EditRemoteFile != nil {
		items = append(items, ui.MenuItem{Text: "New text file", Action: cmd("newFile")})
	}
	items = append(items,
		ui.MenuItem{Text: "Upload from Windows", Action: cmd("uploadWindows")},
		ui.MenuItem{Text: "Refresh", Action: cmd("refresh")})
	ui.OpenMenu(x, at, items, 165)
}

// stillHere is the page's re-check after an await: the same terminal, folder
// and listing, not busy.
func (f *sftpUI) stillHere(m *sftpModel, folder string, gen int) bool {
	return f.current() == m && m.folder == folder && m.gen == gen && !m.busy
}

func (f *sftpUI) editFile(m *sftpModel, create bool) {
	if EditRemoteFile == nil {
		return
	}
	file := m.chosen()
	if !create && (file == nil || file.Directory) {
		f.message("Select one text file.", false)
		return
	}
	folder, gen := m.folder, m.gen
	open := func(name string) {
		if !f.stillHere(m, folder, gen) {
			f.message("The SSH session or folder changed. Open the folder again.", true)
			return
		}
		if !safeSFTPName(name) {
			f.message("Enter a valid file name.", true)
			return
		}
		p := sftpJoin(folder, name)
		if !create {
			p = file.Path
		}
		err := EditRemoteFile(f.w.shell, RemoteFile{SessionID: m.id, Revision: f.w.revision(m.id), Path: p, Name: name, Create: create, AfterSave: func() {
			if f.live(m) {
				f.load(m, m.folder)
			}
		}})
		if err != nil {
			f.message("Cannot edit: "+err.Error(), true)
		}
	}
	if !create {
		open(file.Name)
		return
	}
	f.prompt("New text file", "New UTF-8 text file name:", "new-file.txt", "Create file", open)
}

// prompt is NetworkToolkitDialogs.prompt: a message, one field, Cancel and
// the accept button (Enter accepts).
func (f *sftpUI) prompt(title, message, value, accept string, done func(string)) {
	if f.w.x == nil {
		return
	}
	field := ui.NewTextField("", nil)
	field.SetValue(value)
	msg := ui.Text(message, 13, ui.WeightNormal, ui.ToneText)
	msg.Wrap = true
	body := ui.VBox(10, msg, field)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	ok := func() {
		v := strings.TrimSpace(field.Value)
		d.Close()
		done(v)
	}
	field.OnEnter = ok
	d = ui.NewDialog(title, body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton(accept, "", ui.BtnPrimary, ok))
	d.Show(f.w.x)
	f.w.x.Focus(field)
	field.SelectAll()
}

func (f *sftpUI) uploadFromWindows(m *sftpModel) {
	if m.busy {
		return
	}
	folder := m.folder
	app.OpenFile(f.w.shell, "Upload to "+folder, []app.FileFilter{{Label: "All files", Pattern: "*.*"}}, func(local string) {
		if local == "" || !f.live(m) || m.busy || m.folder != folder {
			return
		}
		name := local[strings.LastIndexAny(local, `\/`)+1:]
		if !safeSFTPName(name) {
			f.message("0 uploaded, 1 failed", true)
			return
		}
		m.busy = true
		f.paint()
		app.Go(f.w.shell, func() (map[string]any, error) {
			return f.request(m, "upload", map[string]any{"path": sftpJoin(folder, name), "localPath": local, "overwrite": false})
		}, func(_ map[string]any, err error) {
			m.busy = false
			if err != nil {
				m.err = errMsg(err)
				f.message("0 uploaded, 1 failed", true)
			} else {
				f.message("1 uploaded", false)
			}
			f.load(m, m.folder)
		})
	})
}

func (f *sftpUI) paste(m *sftpModel) {
	c := f.clip
	if c == nil || c.path == "" || m.busy {
		return
	}
	if c.session != "" && c.session != m.id {
		f.message("Copying across SSH sessions is not supported. Use the full file browser.", true)
		return
	}
	name := c.path[strings.LastIndex(c.path, "/")+1:]
	if !safeSFTPName(name) {
		return
	}
	target := sftpJoin(m.folder, name)
	if target == c.path {
		f.message("Choose a different destination folder.", true)
		return
	}
	m.busy = true
	f.paint()
	app.Go(f.w.shell, func() (struct{}, error) {
		if c.move {
			_, err := f.request(m, "rename", map[string]any{"path": c.path, "newPath": target})
			return struct{}{}, err
		}
		return struct{}{}, f.remoteCopy(m, c.path, c.directory, target, new(int))
	}, func(_ struct{}, err error) {
		m.busy = false
		if err != nil {
			m.err = errMsg(err)
			f.paint()
			return
		}
		if c.move && f.clip == c {
			f.clip = nil
		}
		f.load(m, m.folder)
	})
}

// The recursive helpers run off the window thread, one request at a time, at
// most 1,500 items, as the page's.

func (f *sftpUI) remoteCopy(m *sftpModel, src string, dir bool, target string, count *int) error {
	if *count++; *count > 1500 {
		return errors.New("Maximum 1,500 items per folder copy")
	}
	if !dir {
		_, err := f.request(m, "copy", map[string]any{"path": src, "newPath": target})
		return err
	}
	if target == src || strings.HasPrefix(target, strings.TrimSuffix(src, "/")+"/") {
		return errors.New("Cannot copy a folder inside itself")
	}
	if _, err := f.request(m, "mkdir", map[string]any{"path": target}); err != nil {
		return err
	}
	kids, err := f.children(m, src)
	if err != nil {
		return err
	}
	for _, k := range kids {
		if err := f.remoteCopy(m, k.Path, k.Directory, sftpJoin(target, k.Name), count); err != nil {
			return err
		}
	}
	return nil
}

func (f *sftpUI) children(m *sftpModel, dir string) ([]sftpEntry, error) {
	out, err := f.request(m, "list", map[string]any{"path": dir})
	if err != nil {
		return nil, err
	}
	var list []sftpEntry
	raw, _ := out["entries"].([]any)
	for _, r := range raw {
		v, _ := r.(map[string]any)
		name, _ := v["name"].(string)
		if !safeSFTPName(name) {
			return nil, errors.New("Unsafe directory entry")
		}
		p, _ := v["path"].(string)
		d, _ := v["directory"].(bool)
		list = append(list, sftpEntry{Name: name, Path: p, Directory: d})
	}
	return list, nil
}

func (f *sftpUI) remoteDelete(m *sftpModel, e sftpEntry, count *int) error {
	if *count++; *count > 1500 {
		return errors.New("Maximum 1,500 items per delete operation")
	}
	if !e.Directory {
		_, err := f.request(m, "remove", map[string]any{"path": e.Path, "confirm": true})
		return err
	}
	if e.Path == "/" || e.Path == "." {
		return errors.New("Deleting remote root is not allowed")
	}
	kids, err := f.children(m, e.Path)
	if err != nil {
		return err
	}
	for _, k := range kids {
		if err := f.remoteDelete(m, k, count); err != nil {
			return err
		}
	}
	_, err = f.request(m, "rmdir", map[string]any{"path": e.Path, "confirm": true})
	return err
}

func (f *sftpUI) download(m *sftpModel, e sftpEntry, local string, count *int) error {
	if *count++; *count > 1500 {
		return errors.New("Maximum 1,500 items per folder download")
	}
	if !e.Directory {
		_, err := f.request(m, "download", map[string]any{"path": e.Path, "localPath": local, "overwrite": false})
		return err
	}
	if err := f.w.api.E.Post(context.Background(), "/api/transfer/local-files", map[string]any{"action": "mkdir", "path": local}, nil); err != nil {
		return err
	}
	kids, err := f.children(m, e.Path)
	if err != nil {
		return err
	}
	for _, k := range kids {
		if err := f.download(m, k, localJoin(local, k.Name), count); err != nil {
			return err
		}
	}
	return nil
}

// operation is the page's operationDialog: new folder, rename, delete,
// upload and download, each a form dialog whose submit is apply().
func (f *sftpUI) operation(action string) {
	m := f.current()
	if m == nil || m.busy || f.w.x == nil {
		return
	}
	sel := m.chosen()
	var (
		title, label string
		field        *ui.TextField
		overwrite    *ui.Checkbox
		confirm      *ui.Checkbox
		kids         []ui.Widget
	)
	labelled := func(text string, fld *ui.TextField) ui.Widget {
		return mfield(text, fld)
	}
	newField := func(value, placeholder string) *ui.TextField {
		fl := ui.NewTextField(placeholder, nil)
		fl.SetValue(value)
		return fl
	}
	switch {
	case action == "new":
		title, label = "Create remote folder", "Create folder"
		field = newField("", "New folder")
		kids = append(kids, labelled("Folder name", field))
	case action == "rename" && sel != nil:
		title, label = "Rename remote item", "Rename"
		field = newField(sel.Name, "")
		kids = append(kids, labelled("New name", field))
	case action == "delete" && sel != nil:
		title, label = "Delete remote item", "Delete"
		extra := ""
		if sel.Directory {
			extra = " This includes all files and subfolders."
		}
		kids = append(kids, ui.HBox(0, ui.Text("Delete ", 13, ui.WeightNormal, ui.ToneText), ui.Text(sel.Name, 13, ui.WeightBold, ui.ToneText), ui.Text(" permanently?"+extra, 13, ui.WeightNormal, ui.ToneText)))
		confirm = mcheck("I confirm permanent deletion", false)
		kids = append(kids, confirm)
	case action == "upload":
		title, label = "Upload to "+m.folder, "Upload"
		field = newField("", `C:\Users\...\file.txt`)
		overwrite = mcheck("Overwrite existing remote file", false)
		kids = append(kids, labelled("Path to local file", field), overwrite)
	case action == "download" && sel != nil:
		title, label = "Download "+sel.Name, "Download"
		if sel.Directory {
			field = newField("", `C:\Users\Public\Downloads`)
			kids = append(kids, labelled("Destination parent folder on this computer", field), muted12("Creates a folder named "+sel.Name+" and downloads its contents. Existing files are not overwritten."))
		} else {
			field = newField("", `C:\Users\...\`+sel.Name)
			overwrite = mcheck("Overwrite existing local file", false)
			kids = append(kids, labelled("Save to this local file path", field), overwrite)
		}
	default:
		f.w.shell.Toast("Select a file for this action.", "info")
		return
	}
	body := ui.VBox(12, kids...)
	body.Align = ui.AlignStretch
	kind := ui.BtnPrimary
	if action == "delete" {
		kind = ui.BtnDanger
	}
	selected := m.selected
	var d *ui.Dialog
	submit := func() {
		value := ""
		if field != nil {
			value = strings.TrimSpace(field.Value)
		}
		f.apply(d, m, action, selected, value, overwrite != nil && overwrite.Checked, confirm != nil && confirm.Checked)
	}
	if field != nil {
		field.OnEnter = submit
	}
	d = ui.NewDialog(title, body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton(label, "", kind, submit))
	d.Wide = true
	d.Show(f.w.x)
	if field != nil {
		f.w.x.Focus(field)
	}
}

func (f *sftpUI) apply(d *ui.Dialog, m *sftpModel, action, selected, value string, overwrite, confirmed bool) {
	if !f.live(m) || m.status != "supported" || m.busy || f.current() != m {
		return
	}
	sel := m.find(selected)
	bad := func(msg string) { f.w.shell.Toast(msg, "error") }
	var run func() error
	cmd := ""
	switch action {
	case "new":
		if !safeSFTPName(value) {
			bad("Enter a valid folder name.")
			return
		}
		cmd = "mkdir"
		p := sftpJoin(m.folder, value)
		run = func() error { _, err := f.request(m, "mkdir", map[string]any{"path": p}); return err }
	case "rename":
		if sel == nil || !safeSFTPName(value) {
			bad("Enter a valid new name.")
			return
		}
		cmd = "rename"
		from, to := sel.Path, sftpJoin(sftpParent(sel.Path), value)
		run = func() error {
			_, err := f.request(m, "rename", map[string]any{"path": from, "newPath": to})
			return err
		}
	case "delete":
		if sel == nil || !confirmed {
			bad("Confirm the permanent deletion.")
			return
		}
		e := *sel
		cmd = "remove"
		if e.Directory {
			cmd = "recursive-delete"
		}
		run = func() error { return f.remoteDelete(m, e, new(int)) }
	case "upload":
		if value == "" || len(value) > 4096 {
			bad("Enter a valid local path.")
			return
		}
		name := value[strings.LastIndexAny(value, `\/`)+1:]
		if !safeSFTPName(name) {
			bad("Invalid local file name.")
			return
		}
		cmd = "upload"
		p := sftpJoin(m.folder, name)
		run = func() error {
			_, err := f.request(m, "upload", map[string]any{"path": p, "localPath": value, "overwrite": overwrite})
			return err
		}
	case "download":
		if sel == nil || value == "" || len(value) > 4096 {
			bad("Select a file/folder and local destination.")
			return
		}
		e := *sel
		if e.Directory {
			cmd = "download-folder"
			dest := localJoin(value, e.Name)
			run = func() error { return f.download(m, e, dest, new(int)) }
		} else {
			cmd = "download"
			run = func() error {
				_, err := f.request(m, "download", map[string]any{"path": e.Path, "localPath": value, "overwrite": overwrite})
				return err
			}
		}
	}
	if run == nil {
		return
	}
	d.Close()
	m.busy, m.err = true, ""
	f.paint()
	app.Go(f.w.shell, func() (struct{}, error) { return struct{}{}, run() }, func(_ struct{}, err error) {
		m.busy = false
		if err != nil {
			m.err = errMsg(err)
			f.w.shell.Toast("SFTP "+cmd+": "+m.err, "error")
			f.paint()
			return
		}
		f.w.shell.Toast("SFTP "+cmd+" completed.", "success")
		f.load(m, m.folder)
	})
}

func (f *sftpUI) preview(m *sftpModel) {
	sel := m.chosen()
	if sel == nil || sel.Directory {
		f.w.shell.Toast("Choose a file to preview.", "info")
		return
	}
	e := *sel
	app.Go(f.w.shell, func() (map[string]any, error) {
		return f.request(m, "preview", map[string]any{"path": e.Path})
	}, func(out map[string]any, err error) {
		if err != nil {
			f.message(errMsg(err), true)
			return
		}
		if b, _ := out["binary"].(bool); b {
			f.w.shell.Toast("Binary files cannot be previewed.", "info")
			return
		}
		if f.w.x == nil {
			return
		}
		text, _ := out["content"].(string)
		area := ui.NewTextArea("", nil)
		area.Mono, area.ReadOnly, area.FontSize = true, true, 11
		area.FixedH = math.Max(120, f.w.Bounds.H*0.6)
		area.SetValue(text)
		area.Select(0, 0)
		area.Node.Label = "Preview of " + e.Name
		var d *ui.Dialog
		d = ui.NewDialog("Preview "+e.Name, area, ui.NewButton("Close", "", ui.BtnPrimary, func() { d.Close() }))
		d.Wide = true
		d.Show(f.w.x)
	})
}

var octal = regexp.MustCompile(`^[0-7]{3,4}$`)

func (f *sftpUI) permissions(m *sftpModel) {
	file := m.chosen()
	if file == nil || m.busy {
		return
	}
	folder, p, gen := m.folder, file.Path, m.gen
	value := "0644"
	if file.Directory {
		value = "0755"
	}
	f.prompt("SFTP permissions", "Permissions in octal (for example, 0644 or 0755):", value, "Apply permissions", func(v string) {
		if !f.stillHere(m, folder, gen) || m.selected != p {
			f.message("The SSH session or selected file changed. Select the file again.", true)
			return
		}
		if !octal.MatchString(v) {
			f.message("Invalid octal permissions", true)
			return
		}
		app.Go(f.w.shell, func() (map[string]any, error) {
			return f.request(m, "chmod", map[string]any{"path": p, "permissions": v})
		}, func(_ map[string]any, err error) {
			if err != nil {
				f.message(errMsg(err), true)
				return
			}
			if f.current() == m && m.folder == folder {
				f.load(m, folder)
			}
		})
	})
}

// growWrap is a flex-wrap row whose items share each line (flex:1 1 basis,
// min-width): .tsftp-file-tools.
type growWrap struct {
	ui.Node
	gap, basis, min float64
}

func (g *growWrap) visible() []ui.Widget {
	var out []ui.Widget
	for _, c := range g.Children {
		if !c.Base().Hidden {
			out = append(out, c)
		}
	}
	return out
}

func (g *growWrap) lines(w float64) [][]ui.Widget {
	var out [][]ui.Widget
	var line []ui.Widget
	used := 0.0
	for _, c := range g.visible() {
		add := g.basis
		if len(line) > 0 {
			add += g.gap
		}
		if len(line) > 0 && used+add > w {
			out = append(out, line)
			line, used, add = nil, 0, g.basis
		}
		line = append(line, c)
		used += add
	}
	if len(line) > 0 {
		out = append(out, line)
	}
	return out
}

func (g *growWrap) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	n := len(g.lines(a.W))
	if n == 0 {
		return ui.Size{W: a.W}
	}
	return ui.Size{W: a.W, H: float64(n)*26 + float64(n-1)*g.gap}
}

func (g *growWrap) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	y := r.Y
	for _, line := range g.lines(r.W) {
		n := float64(len(line))
		w := math.Max(g.min, (r.W-(n-1)*g.gap)/n)
		px := r.X
		for _, c := range line {
			c.Layout(x, ui.Rect{X: px, Y: y, W: w, H: 26})
			px += w + g.gap
		}
		y += 26 + g.gap
	}
}

func (g *growWrap) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &g.Node) }
func (g *growWrap) Event(*ui.Ctx, *ui.Event) bool { return false }

// errMsg is the engine's own message (error.message on the page).
func errMsg(err error) string {
	var e *engine.Error
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return err.Error()
}
