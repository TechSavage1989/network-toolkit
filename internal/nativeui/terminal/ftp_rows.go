package terminal

// FTP / FTPS connections in the Saved and Recent sidebars
// (session-sidebar.js transferItems, transferRowsHTML and the
// data-transfer-session-* handlers). A row opens the FTP client; saved rows
// can move to a folder; the remove button always asks first.

import (
	"encoding/json"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// OpenFTPEntry opens a saved ("saved") or recent ("recent") FTP connection
// in the FTP client (openLibraryEntry). FTP rows are hidden while it is nil,
// as the standalone Terminal hides .transfer-session-section.
var OpenFTPEntry func(sh *app.Shell, kind, id string)

type ftpItem struct {
	ID, Name, Host, Username, Security, Folder string
	Port                                       int
	raw                                        map[string]json.RawMessage
}

func (it ftpItem) title() string {
	if it.Name != "" {
		return it.Name
	}
	return it.Host
}

func (it ftpItem) detail() string {
	sec := it.Security
	if sec == "" {
		sec = "ftp"
	}
	return it.Username + "@" + it.Host + ":" + strconv.Itoa(it.Port) + " · " + sec
}

func ftpKey(kind string) string {
	if kind == "saved" {
		return "ftpProfiles"
	}
	return "ftpRecent"
}

// ftpItems is transferItems(kind): entries with an id and a host.
func (w *Workspace) ftpItems(kind string) []ftpItem {
	var list []map[string]json.RawMessage
	if json.Unmarshal(w.store().Raw(ftpKey(kind)), &list) != nil {
		return nil
	}
	var out []ftpItem
	for _, r := range list {
		var it ftpItem
		s := func(k string) string {
			var v string
			_ = json.Unmarshal(r[k], &v)
			return v
		}
		it.ID, it.Name, it.Host, it.Username, it.Security, it.Folder = s("id"), s("name"), s("host"), s("username"), s("security"), s("folder")
		var port json.Number
		if json.Unmarshal(r["port"], &port) == nil {
			if n, err := port.Int64(); err == nil {
				it.Port = int(n)
			}
		} else if n, err := strconv.Atoi(s("port")); err == nil {
			it.Port = n
		}
		if it.ID == "" || it.Host == "" {
			continue
		}
		it.raw = r
		out = append(out, it)
	}
	return out
}

func ftpInFolder(it ftpItem, filter string) bool {
	return sessionInFolder(profile{Folder: it.Folder}, filter)
}

// ftpSection is transferRowsHTML(kind, query, filter): nil when there is
// nothing to show.
func (s *sidebar) ftpSection(kind, q, filter string) []ui.Widget {
	if OpenFTPEntry == nil || (kind != "saved" && kind != "recent") {
		return nil
	}
	all := s.w.ftpItems(kind)
	var rows []ui.Widget
	for _, it := range all {
		if kind == "saved" && !ftpInFolder(it, filter) {
			continue
		}
		hay := strings.ToLower(strings.Join([]string{it.Name, it.Folder, it.Host, it.Username, it.Security}, " "))
		if q != "" && !strings.Contains(hay, q) {
			continue
		}
		rows = append(rows, &ftpRow{s: s, kind: kind, it: it})
	}
	if kind == "saved" && filter != "" && len(rows) == 0 || len(all) == 0 {
		return nil
	}
	out := []ui.Widget{&ftpHead{count: len(all)}}
	if len(rows) == 0 {
		out = append(out, &ui.Box{Node: ui.Node{Children: []ui.Widget{hint("No matching FTP/FTPS connections.")}}, Style: ui.Style{Padding: ui.Sym(10, 6)}})
	}
	return append(out, rows...)
}

// ftpHead is the "FTP / FTPS" heading with its count.
type ftpHead struct {
	ui.Node
	count int
}

func (h *ftpHead) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 30} }
func (h *ftpHead) Layout(_ *ui.Ctx, r ui.Rect)      { h.Bounds = r }
func (h *ftpHead) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := h.Bounds
	c.FillRect(r, t.Panel2)
	c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, t.Line)
	f := t.SansFont(12, ui.WeightSemibold)
	tw := c.MeasureText(f, "FTP / FTPS").W
	ui.TextCentered(c, f, t.Text, r.X+8, r, "FTP / FTPS")
	ui.TextCentered(c, t.SansFont(10, ui.WeightNormal), t.Muted, r.X+8+tw+6, r, strconv.Itoa(h.count))
}
func (h *ftpHead) Event(*ui.Ctx, *ui.Event) bool { return false }

// ftpRow is a data-transfer-session row.
type ftpRow struct {
	ui.Node
	s     *sidebar
	kind  string
	it    ftpItem
	delR  ui.Rect
	foldR ui.Rect
}

func (r *ftpRow) Measure(*ui.Ctx, ui.Size) ui.Size {
	r.Focusable, r.Cursor = true, ui.CursorHand
	r.Tooltip = "Open in FTP/FTPS client"
	return ui.Size{W: 100, H: 51.5}
}

func (r *ftpRow) Layout(_ *ui.Ctx, b ui.Rect) {
	r.Bounds = b
	r.delR = ui.Rect{X: b.Right() - 30, Y: b.Y + (b.H-30)/2, W: 26, H: 30}
	r.foldR = ui.Rect{}
	if r.kind == "saved" {
		r.foldR = ui.Rect{X: r.delR.X - 26, Y: r.delR.Y, W: 26, H: 30}
	}
}

func (r *ftpRow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	hover := x.Hovered(r)
	if hover || x.Focused(r) {
		c.FillRoundRect(b, 6, t.Hover)
	}
	ui.Icon(c, "ftp", ui.Rect{X: b.X + 6, Y: b.Y + (b.H-16)/2, W: 16, H: 16}, t.Muted)
	tx := b.X + 30
	edge := r.delR.X
	if r.kind == "saved" {
		edge = r.foldR.X
	}
	avail := edge - 6 - tx
	nf := t.SansFont(11, ui.WeightSemibold)
	sf := t.SansFont(10, ui.WeightNormal)
	lines := []string{r.it.detail()}
	if r.kind == "saved" && r.it.Folder != "" {
		lines = append(lines, r.it.Folder)
	}
	y := b.Y + (b.H-(ui.LineHeight(nf)+float64(len(lines))*ui.LineHeight(sf)))/2
	c.Text(nf, t.Text, tx, y, ui.TextFits(c, nf, r.it.title(), avail))
	y += ui.LineHeight(nf)
	for _, l := range lines {
		c.Text(sf, t.Muted, tx, y, ui.TextFits(c, sf, l, avail))
		y += ui.LineHeight(sf)
	}
	if r.kind == "saved" {
		col := t.Muted
		if hover && r.foldR.Contains(x.Pointer()) {
			c.FillRoundRect(r.foldR, 6, t.AccentBg)
			col = t.Accent
		}
		ui.Icon(c, "folder", ui.Rect{X: r.foldR.X + 6, Y: r.foldR.Y + 8, W: 14, H: 14}, col)
	}
	if hover {
		col := t.Muted
		if r.delR.Contains(x.Pointer()) {
			c.FillRoundRect(r.delR, 6, t.Panel)
			c.StrokeRoundRect(r.delR, 6, 1, t.Border)
			col = t.Text
		}
		ui.Icon(c, "close", ui.Rect{X: r.delR.X + 5, Y: r.delR.Y + 5, W: 16, H: 16}, col)
	}
	if x.FocusVisible(r) {
		ring(c, x, b)
	}
}

func (r *ftpRow) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		x.Invalidate()
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button != ui.ButtonLeft {
			return true
		}
		switch {
		case r.delR.Contains(e.Pos):
			r.remove(x)
		case r.kind == "saved" && r.foldR.Contains(e.Pos):
			r.folderDialog()
		case e.Clicks < 2:
			// The entry is a button: one click opens it (a double click
			// is the same open, not a second one).
			r.open()
		}
		return true
	case ui.KeyDown:
		switch e.Key {
		case ui.KeyEnter, ui.KeySpace:
			r.open()
			return true
		case ui.KeyDelete:
			r.remove(x)
			return true
		}
	}
	return false
}

func (r *ftpRow) open() {
	if OpenFTPEntry != nil {
		OpenFTPEntry(r.s.w.shell, r.kind, r.it.ID)
	}
}

func ftpSignature(raw map[string]json.RawMessage) string { return string(jsonValue(raw)) }

func (w *Workspace) ftpCurrent(kind, id string) (ftpItem, bool) {
	for _, it := range w.ftpItems(kind) {
		if it.ID == id {
			return it, true
		}
	}
	return ftpItem{}, false
}

// remove always confirms (data-transfer-session-remove) and refuses an
// entry that changed while the question was open.
func (r *ftpRow) remove(x *ui.Ctx) {
	w := r.s.w
	before := ftpSignature(r.it.raw)
	var d *ui.Dialog
	do := func() {
		cur, ok := w.ftpCurrent(r.kind, r.it.ID)
		if !ok || ftpSignature(cur.raw) != before {
			w.shell.Toast("The connection entry changed. Select it again.", "error")
			return
		}
		var list []json.RawMessage
		if json.Unmarshal(w.store().Raw(ftpKey(r.kind)), &list) != nil {
			return
		}
		var next []json.RawMessage
		for _, item := range list {
			var head struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(item, &head) == nil && head.ID == r.it.ID {
				continue
			}
			next = append(next, item)
		}
		if next == nil {
			next = []json.RawMessage{}
		}
		_ = w.store().Set(ftpKey(r.kind), next)
		r.s.changed()
	}
	d = ui.NewDialog("Remove FTP / FTPS connection", hint("Remove this FTP/FTPS connection from "+r.kind+"?"),
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton("Remove connection", "trash", ui.BtnDanger, func() { d.Close(); do() }))
	d.Show(x)
}

// updateFTP changes one saved FTP connection where it is in the list.
func (w *Workspace) updateFTP(id string, fn func(p map[string]json.RawMessage)) bool {
	var list []map[string]json.RawMessage
	if json.Unmarshal(w.store().Raw("ftpProfiles"), &list) != nil {
		return false
	}
	for i := range list {
		var rid string
		_ = json.Unmarshal(list[i]["id"], &rid)
		if rid == id {
			fn(list[i])
			_ = w.store().Set("ftpProfiles", list)
			return true
		}
	}
	return false
}

func (r *ftpRow) folderDialog() {
	w := r.s.w
	if w.x == nil {
		return
	}
	sig := ftpSignature(r.it.raw)
	folder, folderBox := folderInput(r.it.Folder, w.folderNames)
	body := ui.VBox(12, ui.Text(r.it.title(), 13, ui.WeightNormal, ui.ToneText), folderBox)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	submit := func() {
		cur, ok := w.ftpCurrent("saved", r.it.ID)
		if !ok || ftpSignature(cur.raw) != sig {
			d.Close()
			w.shell.Toast("This session changed. Open its actions again.", "")
			return
		}
		f := sessionFolder(folder.f.Value)
		w.updateFTP(r.it.ID, func(p map[string]json.RawMessage) { p["folder"] = jsonValue(f) })
		d.Close()
		r.s.changed()
	}
	folder.f.OnEnter = submit
	d = ui.NewDialog("Move saved session", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }), ui.NewButton("Move session", "", ui.BtnPrimary, submit))
	d.Wide = true
	d.Show(w.x)
}
