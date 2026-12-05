package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// The TFTP client (web/assets/tftp-connections.js with the tftp tool's form
// and renderFileTransferResult): a transfer runs as a diagnostic job; saved
// and recent entries (tftpProfiles, tftpRecent) hold no secrets because TFTP
// has no authentication.

type tftpForm struct {
	Operation  string `json:"operation"`
	RemotePath string `json:"remotePath"`
	LocalPath  string `json:"localPath"`
	Port       int    `json:"port"`
	BlockSize  int    `json:"blockSize"`
	TimeoutSec int    `json:"timeoutSec"`
	Retries    int    `json:"retries"`
	Overwrite  bool   `json:"overwrite"`
}

func defaultTFTPForm() tftpForm {
	return tftpForm{Operation: "download", Port: 69, BlockSize: 1428, TimeoutSec: 3, Retries: 5}
}

type tftpEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	LastUsed int64  `json:"lastUsed,omitempty"`
	tftpForm
}

type tftpClient struct {
	ui.Node
	page    *transferPage
	app     *appstate.App
	form    tftpForm
	target  string
	local   clientLayout
	jobID   string
	unwatch func()
	filter  string

	rail      *ui.Box
	railBtns  map[string]*railButton
	sidebar   *ui.Box
	sideHead  *ui.Label
	sideBody  *ui.Box
	sideDiv   *dragBar
	main      *ui.Box
	result    *ui.Box
	actDiv    *dragBar
	activity  *ui.Box
	actList   *ui.Box
	connBox   *ui.Box
	libBox    *ui.Box
	libList   *ui.Box
	targetF   *ui.TextField
	runB      *ui.Button
	cancelB   *ui.Button
	sourceSel *ui.Select
	opSel     *ui.Select
	remoteF   *ui.TextField
	localF    *ui.TextField
	nums      map[string]*ui.TextField
	overwrite *ui.Checkbox
}

func newTFTPClient(p *transferPage) ui.Widget {
	c := &tftpClient{page: p, form: defaultTFTPForm(), railBtns: map[string]*railButton{}, nums: map[string]*ui.TextField{}}
	c.Grow = 1
	if p.shell.Engine != nil && p.store != nil {
		c.app = appstate.Of(p.shell.Engine, p.shell.Post)
	}
	c.restore()
	c.buildRail()
	c.buildSidebar()
	c.buildMain()
	c.sideDiv = &dragBar{vertical: true, label: "Resize connection sidebar", onDrag: func(start, delta float64) {
		l := c.prefs()
		w := start + delta
		if l.Side == "right" {
			w = start - delta
		}
		l.Width = int(math.Round(math.Max(260, math.Min(480, w))))
		c.setPrefs(l)
	}, start: func() float64 { return float64(c.prefs().Width) }, reset: func() {
		l := c.prefs()
		l.Width = 300
		c.setPrefs(l)
	}}
	c.actDiv = &dragBar{label: "Resize transfer results and client activity", tooltip: "Drag up to enlarge activity. Arrow keys resize. Double-click or Home resets.", onDrag: func(start, delta float64) {
		l := c.prefs()
		l.ActivityHeight = int(math.Round(math.Max(180, math.Min(1200, start-delta))))
		c.setPrefs(l)
	}, start: func() float64 { return c.activity.Bounds.H }, reset: func() {
		l := c.prefs()
		l.ActivityHeight = 0
		c.setPrefs(l)
	}}
	c.main = ui.VBox(0, c.mainHead(), c.result, c.actDiv, c.activity)
	c.main.Align = ui.AlignStretch
	c.Children = []ui.Widget{c.rail, c.sidebar, c.sideDiv, c.main}
	if c.app != nil {
		c.app.Jobs.Subscribe(func() { c.update(); c.page.layout() })
		if j := c.app.Jobs.Latest("tftp"); j != nil {
			c.watch(j.ID)
		}
	}
	c.update()
	return c
}

// ---- State: target, forms.tftp, tftpProfiles, tftpRecent ----

func (c *tftpClient) restore() {
	st := c.page.store
	if st == nil {
		return
	}
	c.target = strings.TrimSpace(st.String("target", ""))
	var forms map[string]json.RawMessage
	if st.Get("forms", &forms) && forms["tftp"] != nil {
		f := defaultTFTPForm()
		if json.Unmarshal(forms["tftp"], &f) == nil {
			c.form = f
		}
	}
}

func (c *tftpClient) save() {
	st := c.page.store
	if st == nil {
		return
	}
	st.Set("target", c.target)
	all := map[string]any{}
	var forms map[string]json.RawMessage
	if st.Get("forms", &forms) {
		for k, v := range forms {
			all[k] = v
		}
	}
	all["tftp"] = c.form
	st.Set("forms", all)
}

func (c *tftpClient) rows(key string) []tftpEntry {
	var list []tftpEntry
	if st := c.page.store; st != nil {
		st.Get(key, &list)
	}
	return list
}

// rawRows keeps every member of a saved entry (a newer version's fields too).
func (c *tftpClient) rawRows(key string) []map[string]any {
	var list []map[string]any
	if st := c.page.store; st != nil {
		st.Get(key, &list)
	}
	return list
}

func (c *tftpClient) setRows(key string, list []map[string]any) {
	if st := c.page.store; st != nil {
		if list == nil {
			list = []map[string]any{}
		}
		st.Set(key, list)
	}
}

func tftpValid(host string, port int) bool {
	return host != "" && len(host) < 254 && port >= 1 && port <= 65535
}

func tftpID(prefix string) string {
	return prefix + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.FormatInt(time.Now().UnixNano()%2176782336, 36)
}

func (c *tftpClient) entryMap(name, id string) map[string]any {
	return map[string]any{"id": id, "name": name, "host": c.target, "operation": c.form.Operation, "remotePath": c.form.RemotePath, "localPath": c.form.LocalPath,
		"port": c.form.Port, "blockSize": c.form.BlockSize, "timeoutSec": c.form.TimeoutSec, "retries": c.form.Retries, "overwrite": c.form.Overwrite}
}

// recent is recent(target, config): newest first, at most 50.
func (c *tftpClient) recent() {
	if !tftpValid(c.target, c.form.Port) {
		return
	}
	list := c.rawRows("tftpRecent")
	id := ""
	for _, r := range list {
		if str(r["host"]) == c.target && str(r["remotePath"]) == c.form.RemotePath && str(r["operation"]) == c.form.Operation {
			id = str(r["id"])
		}
	}
	if id == "" {
		id = tftpID("tftp-recent-")
	}
	op := "Download"
	if c.form.Operation == "upload" {
		op = "Upload"
	}
	item := c.entryMap(c.target+" - "+op, id)
	item["lastUsed"] = time.Now().UnixMilli()
	out := []map[string]any{item}
	for _, r := range list {
		if str(r["id"]) != id {
			out = append(out, r)
		}
	}
	if len(out) > 50 {
		out = out[:50]
	}
	c.setRows("tftpRecent", out)
}

// load is load(kind, id): the entry's target and form.
func (c *tftpClient) load(kind, id string) bool {
	key := "tftpProfiles"
	if kind == "recent" {
		key = "tftpRecent"
	}
	for _, r := range c.rawRows(key) {
		if str(r["id"]) != id {
			continue
		}
		raw, _ := json.Marshal(r)
		var e tftpEntry
		e.tftpForm = c.form
		if json.Unmarshal(raw, &e) != nil {
			return false
		}
		c.target, c.form = e.Host, e.tftpForm
		c.save()
		c.syncFields()
		c.update()
		c.page.layout()
		return true
	}
	return false
}

// saveProfile is save(): asks for a name; an entry of the same name and
// host is replaced.
func (c *tftpClient) saveProfile() {
	if !tftpValid(c.target, c.form.Port) {
		c.page.shell.Toast("Enter a valid TFTP host and port before saving.", "error")
		return
	}
	snapshot := c.entryMap("", "")
	c.prompt("Save TFTP profile", "Profile name:", c.target, "Save profile", func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			c.page.shell.Toast("Enter a profile name.", "error")
			return
		}
		if fmt.Sprint(c.entryMap("", "")) != fmt.Sprint(snapshot) {
			c.page.shell.Toast("The transfer settings or saved profile changed. Review them before saving.", "error")
			return
		}
		list := c.rawRows("tftpProfiles")
		id := ""
		for _, r := range list {
			if str(r["name"]) == name && str(r["host"]) == c.target {
				id = str(r["id"])
			}
		}
		if id == "" && len(list) >= 50 {
			c.page.shell.Toast("Saved TFTP profiles are full (50). Delete one before saving another.", "error")
			return
		}
		if id == "" {
			id = tftpID("tftp-profile-")
		}
		if len(name) > 100 {
			name = name[:100]
		}
		out := []map[string]any{c.entryMap(name, id)}
		for _, r := range list {
			if str(r["id"]) != id {
				out = append(out, r)
			}
		}
		c.setRows("tftpProfiles", out)
		c.update()
		c.page.layout()
		c.page.shell.Toast("TFTP profile saved.", "success")
	})
}

// prompt is NetworkToolkitDialogs.prompt.
func (c *tftpClient) prompt(title, message, value, accept string, done func(string)) {
	f := ui.NewTextField("", nil)
	f.SetValue(value)
	f.Label = message
	var d *ui.Dialog
	ok := func() { d.Close(); done(f.Value) }
	f.OnEnter = ok
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	acceptB := ui.NewButton(accept, "", ui.BtnPrimary, ok)
	d = ui.NewDialog(title, ui.Field(message, f, ""), cancel, acceptB)
	if c.page.x != nil {
		d.Show(c.page.x)
		c.page.x.Focus(f)
	}
}

// confirm is NetworkToolkitDialogs.confirm.
func (c *tftpClient) confirm(title, message, accept string, done func()) {
	var d *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	acceptB := ui.NewButton(accept, "", ui.BtnDanger, func() { d.Close(); done() })
	d = ui.NewDialog(title, para(message, 12, ui.ToneText), cancel, acceptB)
	if c.page.x != nil {
		d.Show(c.page.x)
	}
}

// ---- Layout preferences (transferClientLayout.tftp) ----

func (c *tftpClient) prefs() clientLayout {
	l := clientLayout{Width: 300, Side: "left", Tab: "settings"}
	st := c.page.store
	if st == nil {
		if c.local.Width != 0 {
			return c.local
		}
		return l
	}
	var all map[string]json.RawMessage
	if st.Get("transferClientLayout", &all) {
		var s clientLayout
		if json.Unmarshal(all["tftp"], &s) == nil {
			if s.Width >= 260 && s.Width <= 480 {
				l.Width = s.Width
			}
			l.Collapsed = s.Collapsed
			if s.Side == "right" {
				l.Side = "right"
			}
			if s.Tab == "saved" || s.Tab == "recent" || s.Tab == "settings" {
				l.Tab = s.Tab
			}
			if s.ActivityHeight >= 180 && s.ActivityHeight <= 1200 {
				l.ActivityHeight = s.ActivityHeight
			}
		}
	}
	return l
}

func (c *tftpClient) setPrefs(l clientLayout) {
	st := c.page.store
	if st == nil {
		c.local = l
	} else {
		all := map[string]any{}
		var existing map[string]json.RawMessage
		if st.Get("transferClientLayout", &existing) {
			for k, x := range existing {
				all[k] = x
			}
		}
		all["tftp"] = l
		st.Set("transferClientLayout", all)
	}
	c.renderSidebar()
	c.page.layout()
}

func (c *tftpClient) selectTab(tab string, toggle bool) {
	l := c.prefs()
	if toggle && l.Tab == tab {
		l.Collapsed = !l.Collapsed
	} else {
		l.Collapsed = false
	}
	l.Tab = tab
	c.setPrefs(l)
}

// ---- Rail and sidebar ----

func (c *tftpClient) buildRail() {
	items := []ui.Widget{}
	for _, t := range [][3]string{{"settings", "Connect", "plug"}, {"saved", "Saved", "bookmark"}, {"recent", "Recent", "clock"}} {
		key := t[0]
		b := &railButton{icon: t[2], text: t[1]}
		b.Focusable, b.Cursor = true, ui.CursorHand
		b.Label = t[1]
		b.Tooltip = map[string]string{"settings": "Connection settings", "saved": "Saved connections", "recent": "Recent connections"}[key]
		b.onClick = func() { c.selectTab(key, true) }
		c.railBtns[key] = b
		items = append(items, b)
	}
	swap := ui.NewIconButton("arrowSwap", "Move connection sidebar to other side", func() {
		l := c.prefs()
		if l.Side == "right" {
			l.Side = "left"
		} else {
			l.Side = "right"
		}
		c.setPrefs(l)
	})
	swap.Tooltip = "Move sidebar to other side"
	items = append(items, ui.Spacer(), swap)
	c.rail = styled(ui.AxisColumn, 2, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(5, 2)}
	}, items...)
	c.rail.Align = ui.AlignCenter
	c.rail.FixedW = 50
}

func (c *tftpClient) numField(key, label string, value int) *ui.Box {
	f := ui.NewTextField("", func(s string) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return
		}
		switch key {
		case "port":
			c.form.Port = n
		case "blockSize":
			c.form.BlockSize = n
		case "timeoutSec":
			c.form.TimeoutSec = n
		case "retries":
			c.form.Retries = n
		}
		c.save()
	})
	f.SetValue(strconv.Itoa(value))
	f.Label = label
	f.Clear = true
	c.nums[key] = f
	return ui.Field(label, f, "")
}

func (c *tftpClient) buildSidebar() {
	c.sideHead = ui.Text("Connection settings", 13, ui.WeightBold, ui.ToneText)
	head := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 14), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, c.sideHead)
	c.targetF = ui.NewTextField("TFTP server hostname or IP", func(s string) { c.target = strings.TrimSpace(s); c.save(); c.update() })
	c.targetF.Mono = true
	c.targetF.Label = "Current target"
	c.targetF.OnEnter = c.run
	c.runB = ui.NewButton("Start TFTP transfer", "play", ui.BtnPrimary, c.run)
	c.cancelB = ui.NewButton("Cancel", "stop", ui.BtnGhost, c.cancel)
	targetBox := ui.Field("Current target", c.targetF, "")
	runRow := ui.HBox(6, c.runB, c.cancelB)
	sep := ui.Separator(true)

	c.sourceSel = ui.NewSelect(nil, "", nil)
	c.sourceSel.Label = "Saved and recent TFTP configurations"
	use := smallBtn("Use connection", "", ui.BtnPrimary, func() {
		v := c.sourceSel.Value
		if v == "" {
			c.page.shell.Toast("Select a saved or recent TFTP connection.", "info")
			return
		}
		parts := strings.SplitN(v, ":", 2)
		if !c.load(parts[0], parts[1]) {
			c.page.shell.Toast("The selected TFTP entry is unavailable.", "error")
		}
	})
	saveB := smallBtn("Save profile", "", ui.BtnGhost, c.saveProfile)
	manage := smallBtn("Profiles / Recent", "", ui.BtnGhost, c.manage)
	picker := styled(ui.AxisColumn, 8, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Line, BorderW: 1, Radius: 8, Padding: ui.Uniform(10)}
	}, ui.Field("Connection configuration", c.sourceSel, ""), ui.HBox(6, use, saveB), ui.HBox(6, manage),
		para("TFTP is connectionless. Saved and recent entries reuse a target, transfer direction, filenames, and retry options.", 11, ui.ToneMuted))
	picker.Align = ui.AlignStretch

	c.opSel = ui.NewSelect([]ui.Option{{Value: "download", Text: "Download from server"}, {Value: "upload", Text: "Upload to server"}}, c.form.Operation, func(s string) { c.form.Operation = s; c.save() })
	c.opSel.Label = "Transfer"
	c.remoteF = ui.NewTextField("config.cfg", func(s string) { c.form.RemotePath = s; c.save() })
	c.remoteF.Label = "Server filename"
	c.localF = ui.NewTextField(`C:\Users\Public\Downloads\config.cfg`, func(s string) { c.form.LocalPath = s; c.save() })
	c.localF.Label = "Local file path"
	browse := smallBtn("Browse local files", "file", ui.BtnGhost, func() { c.browseLocal("") })
	localBox := ui.Field("Local file path", c.localF, "")
	localBox.Children = append(localBox.Children, ui.HBox(0, browse))
	c.overwrite = ui.NewCheckbox("Allow overwrite of local download", c.form.Overwrite, func(b bool) { c.form.Overwrite = b; c.save() })
	over := ui.HBox(0, para("Off by default. Server controls whether remote uploads overwrite files.", 11, ui.ToneMuted))
	over.Style.Padding = ui.Insets{Left: 24}
	pair := func(a, b ui.Widget) *ui.Box {
		r := ui.HBox(8, a, b)
		r.Align = ui.AlignStart
		a.(*ui.Box).Grow, b.(*ui.Box).Grow = 1, 1
		return r
	}
	c.connBox = ui.VBox(10, targetBox, runRow, sep, picker,
		ui.Field("Transfer", c.opSel, ""),
		ui.Field("Server filename", c.remoteF, ""),
		localBox,
		pair(c.numField("port", "TFTP port (UDP)", c.form.Port), c.numField("blockSize", "Requested bytes per block", c.form.BlockSize)),
		pair(c.numField("timeoutSec", "Retry timeout (seconds)", c.form.TimeoutSec), c.numField("retries", "Maximum retries", c.form.Retries)),
		ui.VBox(2, c.overwrite, over),
		para("TFTP has no encryption, authentication, directory browsing, or remote delete. Use only on trusted networks. Supports RFC 1350 and standard option negotiation for block size, timeout and file size. Transfer progress and failures appear in the run results.", 11, ui.ToneMuted))
	c.connBox.Align = ui.AlignStretch

	search := ui.NewTextField("Search sessions", func(s string) { c.filter = strings.ToLower(s); c.renderLibrary(); c.page.layout() })
	search.Clear = true
	search.Label = "Search connections"
	c.libList = ui.VBox(4)
	c.libList.Align = ui.AlignStretch
	footer := ui.HBox(6, smallBtn("Save current", "bookmark", ui.BtnGhost, c.saveProfile), smallBtn("Manage", "", ui.BtnGhost, c.manage))
	c.libBox = ui.VBox(10, search, c.libList, footer)
	c.libBox.Align = ui.AlignStretch

	c.sideBody = ui.VBox(10)
	c.sideBody.Align = ui.AlignStretch
	c.sideBody.Style.Padding = ui.Insets{Top: 12, Right: 14, Bottom: 14, Left: 14}
	scroll := ui.NewScroll(c.sideBody)
	scroll.Grow = 1
	c.sidebar = styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8}
	}, head, scroll)
	c.sidebar.Align = ui.AlignStretch
	c.syncFields()
	c.renderSidebar()
}

func (c *tftpClient) syncFields() {
	c.targetF.SetValue(c.target)
	c.opSel.Value = c.form.Operation
	c.remoteF.SetValue(c.form.RemotePath)
	c.localF.SetValue(c.form.LocalPath)
	for k, v := range map[string]int{"port": c.form.Port, "blockSize": c.form.BlockSize, "timeoutSec": c.form.TimeoutSec, "retries": c.form.Retries} {
		c.nums[k].SetValue(strconv.Itoa(v))
	}
	c.overwrite.Checked = c.form.Overwrite
}

func (c *tftpClient) choices() (saved, recent []tftpEntry) {
	return c.rows("tftpProfiles"), c.rows("tftpRecent")
}

func (c *tftpClient) renderSidebar() {
	l := c.prefs()
	for k, b := range c.railBtns {
		b.selected = !l.Collapsed && k == l.Tab
	}
	saved, recent := c.choices()
	opts := []ui.Option{{Value: "", Text: "Manual transfer"}}
	for _, e := range saved {
		opts = append(opts, ui.Option{Value: "profile:" + e.ID, Text: fmt.Sprintf("%s - %s:%d", e.Name, e.Host, e.Port), Group: "Saved"})
	}
	for _, e := range recent {
		opts = append(opts, ui.Option{Value: "recent:" + e.ID, Text: fmt.Sprintf("%s - %s:%d", e.Name, e.Host, e.Port), Group: "Recent"})
	}
	keep := c.sourceSel.Value
	c.sourceSel.Options = opts
	c.sourceSel.Value = ""
	for _, o := range opts {
		if o.Value == keep {
			c.sourceSel.Value = keep
		}
	}
	switch l.Tab {
	case "saved", "recent":
		c.sideHead.Text = map[string]string{"saved": "Saved connections", "recent": "Recent connections"}[l.Tab]
		c.renderLibrary()
		c.sideBody.Children = []ui.Widget{c.libBox}
	default:
		c.sideHead.Text = "Connection settings"
		c.sideBody.Children = []ui.Widget{c.connBox}
	}
}

// renderLibrary is libraryHTML(tab).
func (c *tftpClient) renderLibrary() {
	l := c.prefs()
	kind, list := "profile", c.rows("tftpProfiles")
	if l.Tab == "recent" {
		kind, list = "recent", c.rows("tftpRecent")
	}
	var rows []ui.Widget
	for _, e := range list {
		e := e
		sub := fmt.Sprintf("%s:%d / %s", e.Host, e.Port, e.Operation)
		if c.filter != "" && !strings.Contains(strings.ToLower(e.Name+" "+sub), c.filter) {
			continue
		}
		text := ui.VBox(2, bold(e.Name, 12), para(sub, 11, ui.ToneMuted))
		text.Grow = 1
		row := cardButton([]ui.Widget{ui.HBox(8, iconGlyph("tftp", 15, toneColor(ui.ToneAccent)), text)}, func() { c.load(kind, e.ID) }, nil)
		row.Align = ui.AlignStretch
		row.Label = "Use " + e.Name
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		what := "saved profiles"
		if kind == "recent" {
			what = "recent transfers"
		}
		rows = []ui.Widget{para("No "+what+" yet.", 12, ui.ToneMuted)}
	}
	c.libList.Children = rows
}

// manage is manage(): every entry with Use, Rename (profiles) and Delete.
func (c *tftpClient) manage() {
	var d *ui.Dialog
	list := ui.VBox(6)
	list.Align = ui.AlignStretch
	var fill func()
	refresh := func() {
		fill()
		c.renderSidebar()
		if c.page.x != nil {
			c.page.shell.Relayout(c.page.x)
		}
	}
	fill = func() {
		list.Children = nil
		saved, recent := c.choices()
		add := func(kind string, e tftpEntry) {
			key := map[string]string{"profile": "tftpProfiles", "recent": "tftpRecent"}[kind]
			label := "Recent: " + e.Name
			if kind == "profile" {
				label = "Saved: " + e.Name
			}
			sub := para(fmt.Sprintf("%s:%d / %s", e.Host, e.Port, e.Operation), 11, ui.ToneMuted)
			sub.Mono = true
			btns := ui.HBox(6, smallBtn("Use", "", ui.BtnGhost, func() { d.Close(); c.load(kind, e.ID) }))
			if kind == "profile" {
				btns.Children = append(btns.Children, smallBtn("Rename", "", ui.BtnGhost, func() {
					c.prompt("Rename TFTP profile", "Profile name:", e.Name, "Rename", func(name string) {
						name = strings.TrimSpace(name)
						if name == "" {
							return
						}
						rows := c.rawRows(key)
						for _, r := range rows {
							if str(r["id"]) == e.ID {
								if str(r["name"]) != e.Name {
									c.page.shell.Toast("The saved profile changed. Open it again.", "error")
									return
								}
								if len(name) > 100 {
									name = name[:100]
								}
								r["name"] = name
							}
						}
						c.setRows(key, rows)
						refresh()
					})
				}))
			}
			btns.Children = append(btns.Children, smallBtn("Delete", "", ui.BtnDanger, func() {
				c.confirm("Delete TFTP connection", "Delete this TFTP "+kind+" entry?", "Delete entry", func() {
					var out []map[string]any
					for _, r := range c.rawRows(key) {
						if str(r["id"]) != e.ID {
							out = append(out, r)
						}
					}
					c.setRows(key, out)
					refresh()
				})
			}))
			row := styled(ui.AxisColumn, 4, func(t ui.Theme) ui.Style {
				return ui.Style{Border: t.Line, BorderW: 1, Radius: 6, Padding: ui.Uniform(8)}
			}, bold(label, 12), sub, btns)
			row.Align = ui.AlignStart
			list.Children = append(list.Children, row)
		}
		for _, e := range saved {
			add("profile", e)
		}
		for _, e := range recent {
			add("recent", e)
		}
		if len(list.Children) == 0 {
			list.Children = []ui.Widget{para("No connections saved or used yet.", 12, ui.ToneMuted)}
		}
	}
	fill()
	scroll := ui.NewScroll(list)
	scroll.FixedH = 360
	body := ui.VBox(10, para("Save frequently used transfer configurations or reopen recent transfers. No credentials are stored because TFTP has no authentication.", 12, ui.ToneText), scroll)
	clear := ui.NewButton("Clear recent", "", ui.BtnGhost, func() {
		reviewed := map[string]string{}
		for _, r := range c.rawRows("tftpRecent") {
			reviewed[str(r["id"])] = fmt.Sprint(r)
		}
		c.confirm("Clear recent TFTP transfers", "Clear recent TFTP transfers? Saved profiles will remain.", "Clear recent", func() {
			var keep []map[string]any
			for _, r := range c.rawRows("tftpRecent") {
				if reviewed[str(r["id"])] != fmt.Sprint(r) {
					keep = append(keep, r)
				}
			}
			c.setRows("tftpRecent", keep)
			refresh()
		})
	})
	done := ui.NewButton("Done", "", ui.BtnPrimary, func() { d.Close() })
	d = ui.NewDialog("TFTP saved and recent connections", body, clear, done)
	d.Wide = true
	if c.page.x != nil {
		d.Show(c.page.x)
	}
}

// browseLocal is the tool's Choose local file dialog.
func (c *tftpClient) browseLocal(location string) {
	var d *ui.Dialog
	var open func(string)
	body := ui.VBox(8)
	open = func(path string) {
		Go(c.page.shell, func() (*srvLocal, error) {
			var l srvLocal
			q := ""
			if path != "" {
				q = "?path=" + url.QueryEscape(path)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err := c.page.shell.Engine.Get(ctx, "/api/transfer/local"+q, &l)
			return &l, err
		}, func(l *srvLocal, err error) {
			if err != nil {
				c.page.shell.Toast("Local file browser: "+err.Error(), "error")
				return
			}
			leaf := c.form.RemotePath
			if i := strings.LastIndexAny(leaf, "\\/"); i >= 0 {
				leaf = leaf[i+1:]
			}
			if leaf == "" || leaf == "." || leaf == ".." {
				leaf = "download.bin"
			}
			sep := `\`
			if !strings.Contains(l.Path, `\`) {
				sep = "/"
			}
			join := l.Path
			if !strings.HasSuffix(join, sep) {
				join += sep
			}
			join += leaf
			choose := func(p string, destination bool) {
				if destination && c.form.Operation == "upload" {
					c.page.shell.Toast("Choose an existing local file for uploads.", "error")
					return
				}
				c.form.LocalPath = p
				c.localF.SetValue(p)
				c.save()
				d.Close()
			}
			roots := ui.HBox(6)
			roots.Wrap = true
			for _, r := range l.Roots {
				r := r
				roots.Children = append(roots.Children, smallBtn(r, "", ui.BtnGhost, func() { open(r) }))
			}
			path := ui.Text(l.Path, 12, ui.WeightNormal, ui.ToneText)
			path.Mono = true
			nav := ui.HBox(6, smallBtn("Parent folder", "", ui.BtnGhost, func() { open(l.Parent) }), smallBtn("Save here as "+leaf, "", ui.BtnPrimary, func() { choose(join, true) }))
			rows := ui.VBox(0)
			rows.Align = ui.AlignStretch
			for _, e := range l.Entries {
				e := e
				size := "Folder"
				icon := "file"
				if !e.Directory {
					size, icon = groupInt(int64(e.size()))+" B", "download"
				}
				name := ui.Text(e.Name, 12, ui.WeightNormal, ui.ToneText)
				name.Grow = 1
				row := cardButton([]ui.Widget{ui.HBox(8, iconGlyph(icon, 13, toneColor(ui.ToneMuted)), name, ui.Text(size, 11, ui.WeightNormal, ui.ToneMuted))}, func() {
					if e.Directory {
						open(e.Path)
					} else {
						choose(e.Path, false)
					}
				}, nil)
				row.flat = true
				row.Align = ui.AlignStretch
				rows.Children = append(rows.Children, row)
			}
			if len(rows.Children) == 0 {
				rows.Children = []ui.Widget{para("This folder is empty.", 11, ui.ToneMuted)}
			}
			scroll := ui.NewScroll(rows)
			scroll.FixedH = 300
			body.Children = []ui.Widget{roots, path, nav, scroll}
			if d == nil {
				cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
				d = ui.NewDialog("Choose local file", body, cancel)
				d.Wide = true
				if c.page.x != nil {
					d.Show(c.page.x)
				}
			} else if c.page.x != nil {
				c.page.shell.Relayout(c.page.x)
			}
		})
	}
	open(location)
}

// ---- Main column: head, result and activity ----

func (c *tftpClient) mainHead() ui.Widget {
	pill := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 999, Padding: ui.Sym(3, 9)}
	}, ui.Text("Transfer configurations", 11, ui.WeightSemibold, ui.ToneText))
	copyB := smallBtn("Copy transfer location", "", ui.BtnGhost, func() {
		in := locInput{scope: "remote", protocol: "tftp", host: c.target, port: c.form.Port}
		if c.form.RemotePath != "" {
			p := c.form.RemotePath
			in.path = &p
		}
		if c.form.LocalPath != "" {
			l := c.form.LocalPath
			in.localPath = &l
		}
		showLocations(c.page.shell, c.page.x, in)
	})
	title := ui.Text("TFTP client", 13, ui.WeightBold, ui.ToneText)
	row := styled(ui.AxisRow, 10, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(8, 10)}
	}, title, pill, ui.Spacer(), copyB)
	wrap := ui.VBox(0, row)
	wrap.Align = ui.AlignStretch
	wrap.Style.Padding = ui.Insets{Bottom: 6}
	return wrap
}

func (c *tftpClient) buildMain() {
	c.result = styled(ui.AxisColumn, 10, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Uniform(14)}
	})
	c.result.Align = ui.AlignStretch
	c.result.Grow = 1
	c.actList = ui.VBox(0)
	c.actList.Align = ui.AlignStretch
	scroll := ui.NewScroll(c.actList)
	scroll.Grow = 1
	c.activity = styled(ui.AxisColumn, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(10, 12)}
	}, ui.Text("Client activity", 12, ui.WeightBold, ui.ToneText), scroll)
	c.activity.Align = ui.AlignStretch
}

func (c *tftpClient) job() *appstate.Job {
	if c.app == nil || c.jobID == "" {
		return nil
	}
	return c.app.Jobs.Get(c.jobID)
}

func (c *tftpClient) watch(id string) {
	if c.unwatch != nil {
		c.unwatch()
	}
	c.jobID = id
	c.unwatch = c.app.Jobs.Watch(id)
}

// run is the tool's Start TFTP transfer.
func (c *tftpClient) run() {
	if c.app == nil {
		return
	}
	if j := c.job(); j.Running() {
		return
	}
	c.target = strings.TrimSpace(c.targetF.Value)
	if c.target == "" {
		c.page.shell.Toast("Enter a TFTP server hostname or IP.", "error")
		if c.page.x != nil {
			c.page.x.Focus(c.targetF)
		}
		return
	}
	if strings.TrimSpace(c.form.RemotePath) == "" || strings.TrimSpace(c.form.LocalPath) == "" {
		c.page.shell.Toast("Choose a server and local file before starting a transfer. TFTP has no encryption.", "error")
		return
	}
	c.save()
	opts := map[string]any{"operation": c.form.Operation, "remotePath": c.form.RemotePath, "localPath": c.form.LocalPath, "port": c.form.Port,
		"blockSize": c.form.BlockSize, "timeoutSec": c.form.TimeoutSec, "retries": c.form.Retries, "overwrite": c.form.Overwrite}
	c.runB.Disabled = true
	c.app.Jobs.Create("tftp", c.target, opts, func(j *appstate.Job, err error) {
		c.runB.Disabled = false
		if err != nil {
			c.page.shell.Toast(err.Error(), "error")
			c.update()
			return
		}
		c.recent()
		c.watch(j.ID)
		c.update()
		c.page.layout()
	})
}

func (c *tftpClient) cancel() {
	if j := c.job(); j.Running() {
		c.app.Jobs.Cancel(j.ID, func(err error) {
			if err != nil {
				c.page.shell.Toast(err.Error(), "error")
			}
		})
	}
}

type tftpProgress struct {
	Type       string   `json:"type"`
	Bytes      float64  `json:"bytes"`
	TotalBytes float64  `json:"totalBytes"`
	Percent    *float64 `json:"percent"`
}

// update draws the result (renderFileTransferResult) and the activity.
func (c *tftpClient) update() {
	j := c.job()
	running := j.Running()
	c.runB.Disabled = running || c.app == nil
	c.cancelB.Hidden = !running
	c.renderSidebar()
	if j == nil {
		g := guidance("tftp", c.app != nil)
		c.result.Children = []ui.Widget{emptyGuide("tftp", g[0], g[1])}
		c.actList.Children = []ui.Widget{para("Transfer progress and activity appear here when you run a transfer.", 12, ui.ToneMuted)}
		return
	}
	var latest *tftpProgress
	for _, e := range j.Events {
		var p tftpProgress
		if len(e.Data) > 0 && json.Unmarshal(e.Data, &p) == nil && p.Type == "transfer-progress" {
			q := p
			latest = &q
		}
	}
	var data map[string]any
	if j.Result != nil && len(j.Result.Data) > 0 {
		json.Unmarshal(j.Result.Data, &data)
	}
	op := str(j.Options["operation"])
	if op == "" {
		op = str(data["operation"])
	}
	head := ui.HBox(10, statusPill(j.Status), ui.Text("TFTP "+strings.ReplaceAll(op, "_", " "), 12, ui.WeightNormal, ui.ToneMuted))
	head.Align = ui.AlignCenter
	if latest != nil {
		b := groupInt(int64(latest.Bytes)) + " bytes"
		if latest.TotalBytes > 0 {
			b += " / " + groupInt(int64(latest.TotalBytes))
		}
		t := ui.Text(b, 12, ui.WeightNormal, ui.ToneText)
		t.Mono = true
		head.Children = append(head.Children, t)
	}
	title := ui.HBox(8, bold("TFTP · "+j.Target, 14), ui.Spacer())
	kids := []ui.Widget{title, head}
	if latest != nil {
		pct := 0.0
		if latest.Percent != nil {
			pct = *latest.Percent
		} else if latest.TotalBytes > 0 {
			pct = 100 * latest.Bytes / latest.TotalBytes
		}
		kids = append(kids, meter(math.Max(0, math.Min(100, pct))))
	}
	switch {
	case j.Result == nil && j.Error != "":
		kids = append(kids, ui.Notice("warn", j.Error, ui.ToneBad), para(recoveryText, 11, ui.ToneMuted))
	case j.Result == nil:
		msg := "Waiting for transfer details."
		if running {
			msg = "Connecting or transferring. Progress updates appear here."
		}
		kids = append(kids, para(msg, 12, ui.ToneMuted))
	default:
		if j.Result.Summary != "" {
			kids = append(kids, para(j.Result.Summary, 12, ui.ToneText))
		}
		num := func(k, unit string) string {
			if v, ok := data[k].(float64); ok {
				return groupInt(int64(v)) + unit
			}
			return ""
		}
		props := [][2]string{{"Server", str(data["server"])}, {"Port", num("port", "")}, {"Operation", str(data["operation"])}, {"Remote path", str(data["remotePath"])},
			{"Local path", str(data["localPath"])}, {"Size", num("sizeBytes", " bytes")}, {"Transferred", num("bytesTransferred", " bytes")},
			{"Block size", num("negotiatedBlockSize", "")}, {"Elapsed", num("elapsedMs", " ms")}, {"Modified (UTC)", str(data["modified"])}}
		grid := ui.HBox(18)
		grid.Wrap = true
		for _, p := range props {
			if p[1] == "" {
				continue
			}
			v := ui.Text(p[1], 12, ui.WeightBold, ui.ToneText)
			v.Wrap = true
			cell := ui.VBox(3, ui.Text(p[0], 11, ui.WeightNormal, ui.ToneMuted), v)
			cell.FixedW = 200
			grid.Children = append(grid.Children, cell)
		}
		if len(grid.Children) > 0 {
			kids = append(kids, grid)
		}
		if j.Error != "" {
			kids = append(kids, ui.Notice("warn", j.Error, ui.ToneBad))
		}
	}
	kids = append(kids, para("TFTP does not authenticate or encrypt transfers. Use SFTP when secure transport is needed.", 11, ui.ToneMuted))
	c.result.Children = kids
	// Client activity: the job's events.
	var rows []ui.Widget
	for _, e := range j.Events {
		e := e
		lvl := e.Level
		if lvl == "" {
			lvl = "info"
		}
		t := ui.Text(rbWhen(e.Time)+"  "+lvl+"  "+e.Message, 12, ui.WeightNormal, ui.ToneText)
		t.Mono, t.Wrap = true, true
		t.ColorFn = func(x *ui.Ctx) ui.Color {
			switch e.Level {
			case "error":
				return x.Theme.Bad
			case "warn", "warning":
				return x.Theme.Warn
			case "success":
				return x.Theme.Good
			}
			return x.Theme.Text
		}
		row := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
			return ui.Style{Padding: ui.Sym(4, 3), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
		}, t)
		t.Grow = 1
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		rows = []ui.Widget{para("Transfer progress and activity appear here when you run a transfer.", 12, ui.ToneMuted)}
	}
	c.actList.Children = rows
}

const recoveryText = "Check the server address, connection and access permissions, then retry. Do not bypass a certificate or host-key warning."

// guidance is NetworkToolkitUX's guidance(tool, available) for tftp.
func guidance(_ string, available bool) [2]string {
	if !available {
		return [2]string{"Transfer files using TFTP", "Open Network_Toolkit.exe to use live network tools. Saved targets, imported reports and calculators are still available offline."}
	}
	return [2]string{"Transfer files using TFTP", "Choose a server and local file before starting a transfer. TFTP has no encryption."}
}

func emptyGuide(icon, title, desc string) ui.Widget {
	tile := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 10, Padding: ui.Uniform(12)}
	}, iconGlyph(icon, 22, toneColor(ui.ToneMuted)))
	t := ui.Text(title, 15, ui.WeightBold, ui.ToneText)
	d := para(desc, 12, ui.ToneMuted)
	b := ui.VBox(8, ui.HBox(0, ui.Spacer(), tile, ui.Spacer()), ui.HBox(0, ui.Spacer(), t, ui.Spacer()), ui.HBox(0, ui.Spacer(), d, ui.Spacer()))
	b.Align = ui.AlignStretch
	b.Style.Padding = ui.Sym(14, 10)
	return b
}

// statusPill is pill(job.status).
func statusPill(status string) ui.Widget {
	label := status
	if label != "" {
		label = strings.ToUpper(label[:1]) + label[1:]
	}
	txt := ui.Text(label, 11, ui.WeightSemibold, ui.ToneText)
	tone := func(t ui.Theme) ui.Color {
		switch status {
		case "completed", "success", "passed":
			return t.Good
		case "failed", "error":
			return t.Bad
		case "running", "queued":
			return t.Accent
		case "cancelled", "warning":
			return t.Warn
		}
		return t.Muted
	}
	txt.ColorFn = func(x *ui.Ctx) ui.Color { return tone(x.Theme) }
	return styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		col := tone(t)
		return ui.Style{Background: ui.Mix(col, 0.12, t.Panel), Border: ui.Mix(col, 0.4, t.Panel), BorderW: 1, Radius: 999, Padding: ui.Sym(3, 9)}
	}, txt)
}

// meter is .transfer-meter: a thin bar filled to pct.
func meter(pct float64) ui.Widget {
	return &ui.Fixed{Node: ui.Node{FixedH: 8}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRoundRect(r, 4, x.Theme.Panel2)
		c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: r.W * pct / 100, H: r.H}, 4, x.Theme.Accent)
	}}
}

// ---- Layout ----

func (c *tftpClient) Measure(_ *ui.Ctx, avail ui.Size) ui.Size {
	return ui.Size{W: avail.W, H: math.Max(380, avail.H)}
}

func (c *tftpClient) Layout(x *ui.Ctx, r ui.Rect) {
	c.Bounds = r
	l := c.prefs()
	const gap = 6
	railW := 50.0
	side := float64(l.Width)
	c.sidebar.Hidden, c.sideDiv.Hidden = l.Collapsed, l.Collapsed
	mainW := r.W - railW - gap
	if !l.Collapsed {
		mainW -= side + gap
	}
	mainW = math.Max(200, mainW)
	xs := r.X
	place := func(w ui.Widget, width float64) {
		w.Layout(x, ui.Rect{X: xs, Y: r.Y, W: width, H: r.H})
		xs += width + gap
	}
	if l.Side == "right" {
		place(c.main, mainW)
		if !l.Collapsed {
			c.sideDiv.Layout(x, ui.Rect{X: xs - gap, Y: r.Y, W: gap, H: r.H})
			place(c.sidebar, side)
		}
		place(c.rail, railW)
	} else {
		place(c.rail, railW)
		if !l.Collapsed {
			place(c.sidebar, side)
			c.sideDiv.Layout(x, ui.Rect{X: xs - gap, Y: r.Y, W: gap, H: r.H})
		}
		place(c.main, mainW)
	}
	h := float64(l.ActivityHeight)
	if h == 0 {
		h = 180
	}
	c.activity.FixedH = math.Max(120, math.Min(h, c.main.Bounds.H-200))
	c.main.Layout(x, c.main.Bounds)
}

func (c *tftpClient) Paint(x *ui.Ctx, cv ui.Canvas) { ui.PaintChildren(x, cv, &c.Node) }
func (c *tftpClient) Event(*ui.Ctx, *ui.Event) bool { return false }
