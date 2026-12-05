package tools

import (
	"context"
	"encoding/json"
	"math"
	"networktoolkit/internal/nativeui/appstate"
	"os"
	"regexp"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// App settings (appSettings in index.html with ux-settings.js enhance): a
// searchable list of sections beside their settings. Every change goes
// through the same state keys and /api/ routes as the page.

var settingsCategories = []string{"General", "Appearance", "Terminal", "Editor", "Graphs", "Transfers", "Network", "Updates", "Confirmations"}

var settingsTools = map[string][][2]string{
	"terminal":      {{"Open Terminal preferences", "terminal"}},
	"editor":        {{"Open Text Editor preferences", "editor"}},
	"graphs":        {{"Customize diagnostic and graph colors", "diagnostic-colors"}, {"Open monitoring graphs", "monitor"}},
	"transfers":     {{"Open SFTP preferences", "sftp"}, {"Open FTP/FTPS preferences", "ftp"}, {"Open TFTP preferences", "tftp"}},
	"network":       {{"Open IP configuration", "local"}, {"Open Hosts file editor", "hosts"}},
	"confirmations": {{"Review Terminal confirmation options", "terminal"}},
}

var settingsNotes = map[string]string{
	"terminal":      "Terminal fonts, appearance, tabs, and session controls are available through Terminal tools. Saved choices are retained.",
	"editor":        "The Text Editor retains its appearance, indentation, wrapping and save preferences.",
	"graphs":        "Graph scale, zoom, history and follow preferences stay attached to the graphs they affect.",
	"transfers":     "Protocol-specific transfer preferences remain with SFTP, FTP/FTPS and TFTP. Connection security and overwrite reviews are unchanged.",
	"network":       "Network settings and Hosts file changes continue to require an explicit review and Windows approval.",
	"confirmations": "Closing active sessions, discarding unsaved work, overwriting files, changing system settings, deleting security data and installing updates keep their existing safety checks. Low-risk saved targets can be restored with Undo.",
}

var appAccentSamples = []string{"#82b6ff", "#8bdac0", "#c3b3fa", "#f2b9d0", "#facf92", "#9fcaec", "#286dbb", "#398c6d", "#ac739f"}

// openSettings is the open App settings dialog, if any.
var openSettings *settingsDialog

type settingsDialog struct {
	e        *env
	dlg      *ui.Dialog
	search   *ui.TextField
	buttons  map[string]*xbtn
	sections map[string]*ui.Box
	active   string
	storage  *ui.Box
	vendor   *ui.Box
	updates  *ui.Box
}

// settingRow is .setting-row: a title and description beside a control.
func settingRow(title, desc string, control ui.Widget) ui.Widget {
	text := ui.VBox(3, ui.Text(title, 12, ui.WeightSemibold, ui.ToneText), &ui.Label{Text: desc, Size: 11, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.5})
	text.Align = ui.AlignStretch
	r := &settingRowW{text: text, control: control}
	r.Children = []ui.Widget{text}
	if control != nil {
		r.Children = append(r.Children, control)
	}
	return r
}

// settingRowW lays the text out in the width the control leaves, so its
// description wraps to as many lines as it needs (grid 1fr auto).
type settingRowW struct {
	ui.Node
	text    *ui.Box
	control ui.Widget
	// padY replaces settingPadY (the help sheet's rows are 12 px); center
	// puts the text in the middle of a taller control (.ux-help-row).
	padY   float64
	center bool
}

func (r *settingRowW) pad() float64 {
	if r.padY > 0 {
		return r.padY
	}
	return settingPadY
}

const settingPadY, settingGap = 9.0, 12.0

func (r *settingRowW) controlSize(x *ui.Ctx, w float64) ui.Size {
	if r.control == nil || r.control.Base().Hidden {
		return ui.Size{}
	}
	return ui.MeasureOf(x, r.control, ui.Size{W: w, H: math.Inf(1)})
}

func (r *settingRowW) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	cs := r.controlSize(x, a.W)
	tw := a.W - cs.W
	if cs.W > 0 {
		tw -= settingGap
	}
	ts := ui.MeasureOf(x, r.text, ui.Size{W: tw, H: math.Inf(1)})
	return ui.Size{W: a.W, H: math.Max(ts.H, cs.H) + 2*r.pad() + 1}
}

func (r *settingRowW) Layout(x *ui.Ctx, b ui.Rect) {
	r.Bounds = b
	cs := r.controlSize(x, b.W)
	tw := b.W - cs.W
	if cs.W > 0 {
		tw -= settingGap
		inner := b.H - 2*r.pad() - 1
		r.control.Layout(x, ui.Rect{X: b.X + b.W - cs.W, Y: b.Y + r.pad() + (inner-cs.H)/2, W: cs.W, H: cs.H})
	}
	ts := ui.MeasureOf(x, r.text, ui.Size{W: tw, H: math.Inf(1)})
	y := b.Y + r.pad()
	if r.center {
		y += (b.H - 2*r.pad() - 1 - ts.H) / 2
	}
	r.text.Layout(x, ui.Rect{X: b.X, Y: y, W: tw, H: ts.H})
}

func (r *settingRowW) Paint(x *ui.Ctx, c ui.Canvas) {
	c.FillRect(ui.Rect{X: r.Bounds.X, Y: r.Bounds.Y + r.Bounds.H - 1, W: r.Bounds.W, H: 1}, x.Theme.Line)
	r.text.Paint(x, c)
	if r.control != nil && !r.control.Base().Hidden {
		r.control.Paint(x, c)
	}
}

func (r *settingRowW) Event(x *ui.Ctx, e *ui.Event) bool { return false }

func h3(text string) *ui.Label { return ui.Text(text, 14, ui.WeightBold, ui.ToneText) }

func stack(gap float64, kids ...ui.Widget) *ui.Box {
	b := ui.VBox(gap, kids...)
	b.Align = ui.AlignStretch
	return b
}

func (e *env) statusString(key string) string {
	var s string
	if raw, ok := e.app.Status[key]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

// openAppSettings is appSettings(): category picks the section shown first.
func (e *env) openAppSettings(category string) {
	if openSettings != nil && openSettings.dlg != nil {
		openSettings.selectSection(category)
		return
	}
	if lastCtx == nil {
		return
	}
	s := &settingsDialog{e: e, buttons: map[string]*xbtn{}, sections: map[string]*ui.Box{}}
	openSettings = s
	nav := stack(5)
	nav.FixedW = 190
	s.search = ui.NewTextField("Search settings", func(string) { s.filter() })
	s.search.Height, s.search.FontSize, s.search.Clear = 32, 12, true
	nav.Children = append(nav.Children, marginBottom(s.search, 8))
	content := stack(0)
	content.Grow = 1
	for _, name := range settingsCategories {
		key := strings.ToLower(name)
		b := newXbtn(name, "", "nav", 12, 10, 30, func() { s.selectSection(key) })
		b.Left = true
		s.buttons[key] = b
		nav.Children = append(nav.Children, b)
		sec := stack(0, marginBottom(h3(name), 10))
		s.sections[key] = sec
		content.Children = append(content.Children, sec)
	}
	s.buildGeneral()
	s.buildAppearance()
	s.updates = stack(0)
	s.sections["updates"].Children = append(s.sections["updates"].Children, s.updates)
	s.sections["confirmations"].Children = append(s.sections["confirmations"].Children, settingRow("Stop the app", "Ends running diagnostics and stops the local engine.",
		newXbtn("Quit app", "power", "danger", 13, 14, 36, func() { e.confirmQuit() })))
	for _, name := range settingsCategories {
		key := strings.ToLower(name)
		note, ok := settingsNotes[key]
		if !ok {
			continue
		}
		sec := s.sections[key]
		sec.Children = append(sec.Children, marginTop(helpLine(note), 10))
		for _, t := range settingsTools[key] {
			t := t
			b := smallBtn(t[0], "", "ghost", func() { s.openTool(t[1]) })
			b.Tooltip = t[0]
			sec.Children = append(sec.Children, marginTop(ui.HBox(0, b), 8))
		}
	}
	layout := ui.HBox(18, nav, content)
	layout.Align = ui.AlignStart
	s.dlg = ui.NewDialog("App settings", withMinH(layout, 280), ui.NewButton("Done", "", ui.BtnPrimary, func() { s.dlg.Close() }))
	s.dlg.Wide = true
	s.dlg.OnClose = func() {
		if openSettings == s {
			openSettings = nil
		}
	}
	s.selectSection(category)
	s.renderUpdates()
	s.dlg.Show(lastCtx)
	s.loadStorage()
	s.loadVendor()
	e.updater().load(false)
}

func marginBottom(w ui.Widget, px float64) *ui.Box {
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{w}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.Style.Padding.Bottom = px
	return b
}

func (s *settingsDialog) selectSection(name string) {
	key := strings.ToLower(orText(name, "general"))
	if _, ok := s.sections[key]; !ok {
		key = "general"
	}
	s.search.SetValue("")
	s.active = key
	for k, sec := range s.sections {
		sec.Hidden = k != key
		sec.Style.Padding, sec.Style.Border = ui.Insets{}, ui.Transparent
	}
	for k, b := range s.buttons {
		b.Hidden = false
		b.Selected = k == key
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// sectionText is the text a section's search matches (textContent).
func sectionText(w ui.Widget) string {
	var b strings.Builder
	ui.Walk(w, func(c ui.Widget) bool {
		if c.Base().Hidden {
			return false
		}
		switch v := c.(type) {
		case *ui.Label:
			b.WriteString(v.Text + " ")
		case *xbtn:
			b.WriteString(v.Text + " ")
		case *ui.Button:
			b.WriteString(v.Text + " ")
		case *ui.Checkbox:
			b.WriteString(v.Text + " ")
		case *ui.Select:
			for _, o := range v.Options {
				if o.Value == v.Value {
					b.WriteString(o.Text + " ")
				}
			}
		case *noticeW:
			b.WriteString(v.label.Text + " ")
		case *kvGrid:
			for _, it := range v.items {
				b.WriteString(it[0] + " " + it[1] + " ")
			}
		}
		return true
	})
	return b.String()
}

func (s *settingsDialog) filter() {
	q := strings.ToLower(strings.TrimSpace(s.search.Value))
	if q == "" {
		v := s.search.Value
		s.selectSection(s.active)
		s.search.SetValue(v)
		return
	}
	for _, name := range settingsCategories {
		key := strings.ToLower(name)
		sec := s.sections[key]
		sec.Hidden = false
		match := strings.Contains(strings.ToLower(sectionText(sec)), q)
		sec.Hidden = !match
		s.buttons[key].Hidden = !match
		sec.StyleFn = nil
		if match {
			sec.StyleFn = func(x *ui.Ctx) ui.Style {
				return ui.Style{Padding: ui.Insets{Bottom: 12}, Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
			}
		}
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (s *settingsDialog) openTool(page string) {
	s.dlg.Close()
	if page == "diagnostic-colors" {
		s.e.diagnosticColors()
		return
	}
	s.e.navigate(page)
}

// ---- General ----

func (s *settingsDialog) buildGeneral() {
	e := s.e
	label := ui.NewTextField("Client, location or ticket number", func(v string) { e.app.State.Set("reportLabel", v) })
	label.SetValue(e.app.State.String("reportLabel", ""))
	label.Height, label.FontSize = 32, 12
	kids := []ui.Widget{
		formField("Default report label", label, ""),
		marginTop(notice("", "info", "", "Preferences, saved targets, and connection profiles are stored in the app data folder. Diagnostic results stay in the current session until you export them."), 2),
	}
	if raw, ok := e.app.Status["storageWritable"]; ok && string(raw) == "false" {
		kids = append(kids, marginTop(notice("warn", "alert", "", "The app data folder is not writable. Settings may not persist. Choose a writable data location below."), 12))
	}
	s.storage = stack(0)
	s.vendor = stack(0)
	s.renderStorage()
	s.renderVendor()
	computer := orText(e.app.System.Hostname, "Offline")
	osName := orText(e.statusString("os"), orText(e.app.System.OS, "Offline"))
	arch := orText(e.statusString("arch"), orText(e.app.System.Arch, "Not available"))
	kids = append(kids, marginTop(s.storage, 18), marginTop(s.vendor, 18),
		marginTop(kvGridOf([][2]string{{"Version", orText(e.statusString("version"), e.shell.Version)}, {"Computer", computer}, {"Operating system", osName}, {"Architecture", arch}}), 18))
	s.sections["general"].Children = append(s.sections["general"].Children, kids...)
}

// ---- Appearance ----

func (e *env) themeName() string {
	if lastCtx != nil && lastCtx.Theme.Name != "" {
		return lastCtx.Theme.Name
	}
	return e.app.State.String("theme", "dark")
}

func (e *env) currentAccent() string {
	c := e.app.State.String("accentColor", "")
	if _, ok := ui.ParseColor(c, false); ok && len(c) == 7 {
		return strings.ToLower(c)
	}
	if e.themeName() == "light" {
		return "#1765c5"
	}
	return "#6eabff"
}

// applyAccent is applyAccentColor: the saved accent over the current theme,
// or the theme's own when none is saved.
func (e *env) applyAccent(preview string) {
	if lastCtx == nil {
		return
	}
	t := ui.ThemeNamed(e.themeName())
	appstate.ApplyDiagnosticColors(&t, e.diagColors())
	color := preview
	if color == "" {
		color = e.app.State.String("accentColor", "")
	}
	if p, ok := ui.ParseColor(color, false); ok && color != "" {
		t.Accent = ui.Hex(p.Hex)
		t.AccentBg = ui.Mix(t.Accent, 0.16, t.Panel)
	}
	lastCtx.UI.SetTheme(t)
}

// interfaceMode is the saved choice of the main window's interface.
func (e *env) interfaceMode() string {
	if e.app.State.String("interfaceMode", "native") == "classic" {
		return "classic"
	}
	return "native"
}

func (s *settingsDialog) buildAppearance() {
	e := s.e
	theme := ui.NewSelect([]ui.Option{{Value: "dark", Text: "Dark"}, {Value: "light", Text: "Light"}}, e.themeName(), func(v string) {
		if v != e.themeName() && e.shell.OnTheme != nil {
			e.shell.OnTheme()
		}
		e.app.State.Set("theme", v)
		e.applyAccent("")
		s.syncAccent()
	})
	theme.FixedW = 120
	accent := s.accentPicker()
	sec := s.sections["appearance"]
	mode := ui.NewSelect([]ui.Option{{Value: "native", Text: "Native"}, {Value: "classic", Text: "Classic"}}, e.interfaceMode(), func(v string) {
		e.app.State.Set("interfaceMode", v)
	})
	mode.FixedW = 120
	sec.Children = append(sec.Children, settingRow("Appearance", "Choose a neutral dark or light interface.", theme),
		settingRow("Interface", "Native draws the app directly with Windows. Classic is the previous screen, which uses WebView2 or a browser window. A change applies the next time Network Toolkit starts.", mode),
		accent, s.timeSettings())
}

var accentControls struct {
	button *ui.ColorButton
	hex    *ui.TextField
}

func (s *settingsDialog) syncAccent() {
	c := s.e.currentAccent()
	if accentControls.button != nil {
		accentControls.button.SetValue(c)
	}
	if accentControls.hex != nil && (lastCtx == nil || !lastCtx.Focused(accentControls.hex)) {
		accentControls.hex.SetValue(c)
	}
}

func (s *settingsDialog) accentPicker() ui.Widget {
	e := s.e
	setAccent := func(v string) {
		e.app.State.Set("accentColor", v)
		e.applyAccent("")
		s.syncAccent()
	}
	btn := ui.NewColorButton(e.currentAccent(), "App accent color", nil)
	btn.Options = ui.ColorPickerOptions{Title: "App accent color", DefaultValue: onOff(e.themeName() == "light", "#1765c5", "#6eabff"),
		OnPreview: func(hex string, reset bool) {
			if reset {
				e.applyAccent(onOff(e.themeName() == "light", "#1765c5", "#6eabff"))
			} else {
				e.applyAccent(hex)
			}
		},
		OnApply: func(hex string, reset bool) {
			if reset {
				hex = ""
			}
			setAccent(hex)
		},
		OnCancel: func(string) { e.applyAccent(""); s.syncAccent() },
	}
	if lastCtx != nil {
		btn.Options.Background = colorHex(lastCtx.Theme.Panel)
	}
	hex := ui.NewTextField("", func(v string) {
		if p, ok := ui.ParseColor(strings.TrimSpace(v), false); ok && len(strings.TrimSpace(v)) == 7 {
			setAccent(strings.ToLower(p.Hex))
		}
	})
	hex.Mono, hex.FontSize, hex.Height, hex.FixedW = true, 11, 30, 105
	hex.SetValue(e.currentAccent())
	accentControls.button, accentControls.hex = btn, hex
	def := smallBtn("Default", "", "ghost", func() { setAccent("") })
	row := ui.HBox(10, btn, hex, def)
	row.Align, row.Wrap = ui.AlignCenter, true
	sw := ui.HBox(7)
	sw.Wrap = true
	for _, c := range appAccentSamples {
		c := c
		col := ui.Hex(c)
		holder := &ui.Box{}
		f := &ui.Fixed{Node: ui.Node{FixedW: 30, FixedH: 21}}
		holder.Children = []ui.Widget{f}
		holder.Focusable, holder.Cursor, holder.Tooltip, holder.Label = true, ui.CursorHand, "Use "+c, "Use accent "+c
		f.PaintFn = func(x *ui.Ctx, cv ui.Canvas, r ui.Rect) {
			cv.FillRoundRect(r, 5, col)
			cv.StrokeRoundRect(r, 5, 2, ui.Mix(col, 0.4, x.Theme.Border))
			if x.Hovered(holder) || x.FocusVisible(holder) {
				cv.StrokeRoundRect(ui.Rect{X: r.X - 4, Y: r.Y - 4, W: r.W + 8, H: r.H + 8}, 7, 2, x.Theme.Accent)
			}
		}
		holder.OnClick = func() { setAccent(c) }
		f = nil
		_ = f
		sw.Children = append(sw.Children, holder)
	}
	box := stack(8, ui.Text("App accent color", 12, ui.WeightSemibold, ui.ToneText), row, sw,
		helpLine("Choose a color to preview HEX/RGB values, palettes and saved colors. Apply keeps the change; Cancel restores the current accent."))
	box.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(12, 0), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return box
}

func colorHex(c ui.Color) string {
	const d = "0123456789abcdef"
	b := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range []uint8{c.R, c.G, c.B} {
		b[1+2*i], b[2+2*i] = d[v>>4], d[v&15]
	}
	return string(b)
}

// timeSettings is resultTimeSettingsHTML.
func (s *settingsDialog) timeSettings() ui.Widget {
	e := s.e
	var prefs map[string]any
	e.app.State.Get("resultTimePreferences", &prefs)
	str := func(k, def string) string {
		if v, ok := prefs[k].(string); ok && v != "" {
			return v
		}
		return def
	}
	clockSel := ui.NewSelect([]ui.Option{{Value: "24", Text: "24-hour (15:30)"}, {Value: "12", Text: "12-hour (3:30 PM)"}}, str("hourFormat", "12"), nil)
	modeSel := ui.NewSelect([]ui.Option{{Value: "local", Text: "Computer local time"}, {Value: "utc", Text: "UTC"}, {Value: "named", Text: "Choose timezone"}}, str("zoneMode", "local"), nil)
	zone := ui.NewTextField("", nil)
	zone.SetValue(str("timeZone", ""))
	zone.Height, zone.FontSize = 32, 12
	zoneField := formField("Timezone", zone, "")
	zoneField.Children = append(zoneField.Children, helpLine("Choose or type a timezone, such as America/New_York. Named timezones adjust for daylight-saving time when applicable."))
	preview := &ui.Label{Size: 11, Mono: true, Tone: ui.ToneMuted}
	update := func(save bool) {
		draft := map[string]any{"hourFormat": clockSel.Value, "zoneMode": modeSel.Value, "timeZone": strings.TrimSpace(zone.Value)}
		valid := true
		if modeSel.Value == "named" {
			_, err := time.LoadLocation(strings.TrimSpace(zone.Value))
			valid = err == nil && strings.TrimSpace(zone.Value) != ""
		}
		zoneField.Hidden = modeSel.Value != "named"
		zone.Invalid = !valid
		if valid {
			saved := map[string]any{}
			e.app.State.Get("resultTimePreferences", &saved)
			setTimePreferences(draft)
			preview.Text = "Preview: " + formatTime(time.Now(), true, false)
			if !save {
				setTimePreferences(saved)
			}
		} else {
			preview.Text = "Preview: Enter a valid timezone to preview it."
		}
		if save && valid {
			e.app.State.Set("resultTimePreferences", draft)
		}
		if lastCtx != nil {
			lastCtx.Invalidate()
		}
	}
	clockSel.OnChange = func(string) { update(true) }
	modeSel.OnChange = func(string) { update(true) }
	zone.OnChange = func(string) { update(false) }
	zone.OnEnter = func() { update(true) }
	update(false)
	grid := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 12}
	grid.Children = []ui.Widget{formField("Clock format", clockSel, ""), formField("Display timezone", modeSel, "")}
	box := stack(10, h3("Timestamps"), grid, zoneField, preview, helpLine("Used for result lists, graph details and reports."))
	box.Style.Padding = ui.Insets{Top: 14, Bottom: 14}
	return box
}

// ---- Confirmations ----

func (e *env) confirmQuit() {
	var dlg *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	quit := ui.NewButton("Quit app", "power", ui.BtnDanger, func() {
		dlg.Close()
		if openSettings != nil {
			openSettings.dlg.Close()
		}
		e.app.State.Flush(func(error) {
			if e.shell.OnQuit != nil {
				e.shell.OnQuit()
			}
		})
	})
	dlg = ui.NewDialog("Quit Network Toolkit", &ui.Label{Text: "Close this workspace and stop its diagnostics? Connections still in this window will close. Export results you want to keep before quitting.", Size: 13, Tone: ui.ToneText, Wrap: true, LineHeight: 1.5}, cancel, quit)
	dlg.Show(lastCtx)
}

// ---- data location (storageSettingsHTML) ----

type storageStatus struct {
	RootDir         string `json:"rootDir"`
	WorkspaceDir    string `json:"workspaceDir"`
	DefaultDir      string `json:"defaultDir"`
	Explicit        bool   `json:"explicit"`
	NextRootDir     string `json:"nextRootDir"`
	RestartRequired bool   `json:"restartRequired"`
	DeletePending   bool   `json:"deletePending"`
	CopyPending     bool   `json:"copyPending"`
}

var storageUI = struct {
	info     *storageStatus
	err      string
	draft    *string
	copy     bool
	busy     bool
	deleting bool
}{copy: true}

func (s *settingsDialog) loadStorage() {
	e := s.e
	app.Go(e.shell, func() (*storageStatus, error) {
		var st storageStatus
		err := e.app.Engine.Get(context.Background(), "/api/storage", &st)
		return &st, err
	}, func(st *storageStatus, err error) {
		if err != nil {
			storageUI.err = "Data location could not be loaded: " + err.Error()
		} else {
			storageUI.info, storageUI.err = st, ""
			if storageUI.draft == nil {
				d := orText(st.NextRootDir, st.RootDir)
				storageUI.draft = &d
			}
		}
		s.renderStorage()
	})
}

func (s *settingsDialog) renderStorage() {
	e := s.e
	kids := []ui.Widget{ui.Text("App data location", 11, ui.WeightSemibold, ui.ToneText), marginTop(helpLine("Preferences, saved targets and connections, trusted SSH keys, vendor updates, window positions, and browser cache use the app data folder."), 6)}
	info := storageUI.info
	online := e.app.Jobs.Online()
	if info == nil {
		kids = append(kids, marginTop(helpLine(orText(storageUI.err, "Loading data location...")), 6))
		s.storage.Children = kids
		return
	}
	disabled := storageUI.busy || !online || info.Explicit
	items := [][2]string{{"Current data folder", orText(info.RootDir, "Not reported")}, {"Default data folder", orText(info.DefaultDir, "Not reported")}}
	if info.WorkspaceDir != "" && info.WorkspaceDir != info.RootDir {
		items = append(items, [2]string{"This workspace", info.WorkspaceDir})
	}
	if info.RestartRequired {
		items = append(items, [2]string{"Next launch", orText(info.NextRootDir, info.DefaultDir)})
	}
	grid := kvGridOf(items)
	grid.Compact = true
	kids = append(kids, marginTop(grid, 8))
	if info.Explicit {
		kids = append(kids, marginTop(notice("info", "info", "", "This run uses an explicit data directory. Relaunch without the directory override to change the default location."), 2))
	}
	path := ui.NewTextField(orText(info.DefaultDir, "Full folder path"), func(v string) { storageUI.draft = &v })
	draft := orText(info.NextRootDir, info.RootDir)
	if storageUI.draft != nil {
		draft = *storageUI.draft
	}
	path.SetValue(draft)
	path.Height, path.FontSize, path.ReadOnly = 32, 12, disabled
	copyBox := ui.NewCheckbox("Copy current saved settings", storageUI.copy, func(v bool) { storageUI.copy = v })
	copyBox.Disabled = disabled
	copyRow := stack(3, copyBox, &ui.Label{Text: "Copies profiles, trusted keys, vendor updates, window positions, and Text Editor tabs kept for the next launch. Existing app files at the destination are not overwritten. Live browser cache is not copied.", Size: 11, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.45})
	copyRow.Style.Padding = ui.Sym(6, 0)
	apply := smallBtn(onOff(storageUI.busy, "Applying...", "Apply for next launch"), "", "default", func() { s.applyStorage(false, path.Value) })
	def := smallBtn("Use default location", "", "ghost", func() { s.applyStorage(true, "") })
	apply.Disabled, def.Disabled = disabled, disabled
	kids = append(kids, marginTop(formField("Data folder for the next launch", path, "Use a full folder path. The running workspace stays in its current location until the app restarts."), 10),
		copyRow, ui.HBox(8, apply, def))
	if storageUI.err != "" {
		kids = append(kids, marginTop(notice("warn", "alert", "", storageUI.err), 10))
	}
	if info.RestartRequired {
		text := "The new location is saved for the next launch. Close and reopen all Network Toolkit workspaces to use it."
		if info.CopyPending {
			text += " Copied settings will also be refreshed safely when this workspace closes."
		}
		kids = append(kids, marginTop(notice("info", "info", "", text), 10))
	}
	del := smallBtn("Delete data and close", "", "danger", func() { s.confirmDeleteStorage() })
	del.Disabled = !online || storageUI.busy || storageUI.deleting
	kids = append(kids, marginTop(settingRow("Delete stored app data", "Closes the app, then removes its saved data and cache from the current data folder.", del), 6))
	s.storage.Children = kids
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (s *settingsDialog) applyStorage(useDefault bool, value string) {
	e := s.e
	info := storageUI.info
	if storageUI.busy || !e.app.Jobs.Online() || info == nil || info.Explicit {
		return
	}
	path := strings.TrimSpace(value)
	if useDefault {
		path = ""
	}
	storageUI.draft = &path
	storageUI.busy, storageUI.err = true, ""
	s.renderStorage()
	e.app.State.Flush(func(error) {
		app.Go(e.shell, func() (*storageStatus, error) {
			var out struct {
				Storage storageStatus `json:"storage"`
			}
			err := e.app.Engine.Do(context.Background(), "PUT", "/api/storage/location", map[string]any{"path": path, "copyExisting": storageUI.copy}, &out)
			return &out.Storage, err
		}, func(st *storageStatus, err error) {
			storageUI.busy = false
			if err != nil {
				storageUI.err = "The data location was not changed: " + err.Error()
			} else {
				storageUI.info = st
				d := orText(st.NextRootDir, st.RootDir)
				storageUI.draft = &d
				e.toast("Data location saved for the next launch.", "success")
			}
			s.renderStorage()
		})
	})
}

func (s *settingsDialog) confirmDeleteStorage() {
	e := s.e
	if !e.app.Jobs.Online() || storageUI.deleting {
		return
	}
	folder := "Current app data folder"
	if storageUI.info != nil && storageUI.info.RootDir != "" {
		folder = storageUI.info.RootDir
	}
	var dlg *ui.Dialog
	errL := &ui.Label{Size: 11, Tone: ui.ToneBad, Wrap: true}
	var confirm *ui.Button
	typed := ui.NewTextField("DELETE APP DATA", func(v string) { confirm.Disabled = v != "DELETE APP DATA" })
	typed.Height, typed.FontSize = 34, 12
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	confirm = ui.NewButton("Delete data and close", "", ui.BtnDanger, func() {
		if typed.Value != "DELETE APP DATA" || storageUI.deleting {
			return
		}
		storageUI.deleting = true
		confirm.Disabled, cancel.Disabled = true, true
		e.app.State.Flush(func(error) {
			app.Go(e.shell, func() (struct{}, error) {
				return struct{}{}, e.app.Engine.Post(context.Background(), "/api/storage/delete", map[string]any{"confirmation": "DELETE APP DATA"}, nil)
			}, func(_ struct{}, err error) {
				if err != nil {
					storageUI.deleting = false
					errL.Text = err.Error()
					cancel.Disabled = false
					confirm.Disabled = typed.Value != "DELETE APP DATA"
					if lastCtx != nil {
						lastCtx.Invalidate()
					}
					return
				}
				dlg.Close()
				if openSettings != nil {
					openSettings.dlg.Close()
				}
				e.toast("Data deletion requested. The app is closing.", "")
			})
		})
	})
	confirm.Disabled = true
	body := stack(0,
		notice("warn", "alert", "", "This closes this workspace and its detached terminals, then deletes the saved app data of Network Toolkit, its Terminal app and its Text Editor app in the current data folder."),
		marginTop(&ui.Label{Text: "This includes settings, saved targets and connection profiles, macros, trusted SSH keys, vendor database updates, window positions, browser cache, and the tabs and unsaved text that the Text Editor (in the main window and as its own app) kept for the next launch. Your folder choice, exported reports and encrypted credential vaults (including retained legacy backups) are kept. Automatic vault unlock is forgotten; the master password or recovery key will be needed again. Delete a vault separately from Password manager. Unrelated files in the folder are left in place.", Size: 13, Tone: ui.ToneText, Wrap: true, LineHeight: 1.5}, 12),
		marginTop(kvGridOf([][2]string{{"Data folder", folder}}), 12),
		helpLine("Close any other Network Toolkit workspace using this data folder first. The app will refuse deletion while another workspace is using it."),
		marginTop(formField("Type DELETE APP DATA to confirm", typed, ""), 12), errL)
	dlg = ui.NewDialog("Delete stored app data and close", body, cancel, confirm)
	dlg.Wide = true
	dlg.Show(lastCtx)
}

// ---- vendor database (vendorSettingsHTML) ----

type vendorStatus struct {
	Source     string `json:"source"`
	SourceDate string `json:"sourceDate"`
	UpdatedAt  string `json:"updatedAt"`
	Entries    *int   `json:"entries"`
	Bundled    bool   `json:"bundled"`
	Updating   bool   `json:"updating"`
	Error      string `json:"error"`
}

var vendorUI struct {
	status    *vendorStatus
	err       string
	busy      bool
	operation string
}

func (s *settingsDialog) loadVendor() {
	e := s.e
	if !e.app.Jobs.Online() {
		return
	}
	app.Go(e.shell, func() (*vendorStatus, error) {
		var st vendorStatus
		err := e.app.Engine.Get(context.Background(), "/api/vendors/status", &st)
		return &st, err
	}, func(st *vendorStatus, err error) {
		if err != nil {
			vendorUI.err = "Could not read the vendor database status: " + err.Error()
		} else {
			vendorUI.status, vendorUI.err = st, ""
		}
		s.renderVendor()
	})
}

func (s *settingsDialog) renderVendor() {
	e := s.e
	data := vendorUI.status
	busy := vendorUI.busy || data != nil && data.Updating
	unavailable := !e.app.Jobs.Online()
	head := ui.HBox(8, h3("Vendor database"))
	head.Align = ui.AlignCenter
	if data != nil {
		head.Children = append(head.Children, pill("plain", onOff(data.Bundled, "Bundled database", "Updated database")))
	}
	kids := []ui.Widget{marginBottom(head, 10), helpLine("Offline IEEE MAC vendor data. Database updates run only when requested.")}
	if data != nil {
		entries := "Not reported"
		if data.Entries != nil {
			entries = groupThousands(*data.Entries)
		}
		last := "Not reported"
		if data.UpdatedAt != "" {
			last = dateTime(data.UpdatedAt)
		} else if data.Bundled {
			last = "Bundled with this release"
		}
		kids = append(kids, marginTop(kvGridOf([][2]string{{"Source", orText(data.Source, "Not reported")}, {"Source date", orText(data.SourceDate, "Not reported")}, {"Entries", entries}, {"Last updated", last}}), 12))
	} else {
		kids = append(kids, helpLine(onOff(unavailable, "Open the executable to inspect or update the database.", "Loading vendor database status...")))
	}
	if busy {
		kids = append(kids, marginBottom(notice("info", "refresh", "", orText(vendorUI.operation, "Updating vendor database...")), 12))
	}
	if msg := vendorUI.err; msg != "" || data != nil && data.Error != "" {
		if msg == "" {
			msg = data.Error
		}
		kids = append(kids, marginBottom(notice("warn", "alert", "", msg), 12))
	}
	upd := smallBtn("Update database", "refresh", "default", func() { s.changeVendor("update", nil) })
	imp := smallBtn("Import IEEE CSV", "upload", "ghost", func() { s.importVendor() })
	reset := smallBtn("Reset to bundled", "", "ghost", func() { s.changeVendor("reset", nil) })
	upd.Disabled, imp.Disabled = unavailable || busy, unavailable || busy
	reset.Disabled = unavailable || busy || data != nil && data.Bundled
	row := ui.HBox(6, upd, imp, reset)
	row.Wrap = true
	kids = append(kids, row, helpLine("Refresh neighbors or run a new scan to use changed vendor data. Existing results remain the recorded snapshot."))
	s.vendor.Children = kids
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (s *settingsDialog) changeVendor(op string, body any) {
	e := s.e
	if vendorUI.busy || !e.app.Jobs.Online() {
		return
	}
	vendorUI.busy, vendorUI.err = true, ""
	vendorUI.operation = map[string]string{"import": "Importing vendor database...", "reset": "Restoring bundled vendor database..."}[op]
	if vendorUI.operation == "" {
		vendorUI.operation = "Updating vendor database..."
	}
	s.renderVendor()
	if body == nil {
		body = map[string]any{}
	}
	app.Go(e.shell, func() (*vendorStatus, error) {
		// The update downloads for up to a minute, past the client's usual
		// limit, so it is read as a stream.
		rc, err := e.app.Engine.Stream(context.Background(), "POST", "/api/vendors/"+op, body)
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		var out struct {
			Database *vendorStatus `json:"database"`
		}
		if err := json.NewDecoder(rc).Decode(&out); err != nil {
			return nil, err
		}
		return out.Database, nil
	}, func(st *vendorStatus, err error) {
		vendorUI.busy, vendorUI.operation = false, ""
		if err != nil {
			msg := err.Error()
			vendorUI.err = "Vendor database change failed: " + msg
			if !rePreviousKept.MatchString(msg) {
				vendorUI.err += " The previous database is still in use."
			}
			e.toast(vendorUI.err, "error")
		} else {
			if st != nil {
				vendorUI.status = st
			}
			e.toast(onOff(op == "reset", "Bundled vendor database restored. Refresh neighbors or run a new scan.", "Vendor database updated. Refresh neighbors or run a new scan."), "success")
			if st == nil {
				s.loadVendor()
			}
		}
		s.renderVendor()
	})
}

func (s *settingsDialog) importVendor() {
	e := s.e
	e.shell.OpenFile("Import IEEE CSV", []app.FileFilter{{Label: "CSV files", Pattern: "*.csv"}, {Label: "All files", Pattern: "*.*"}}, func(path string) {
		if path == "" {
			return
		}
		st, err := os.Stat(path)
		if err == nil && st.Size() > 16*1024*1024 {
			e.toast("Choose an IEEE CSV file no larger than 16 MiB.", "error")
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			e.toast(err.Error(), "error")
			return
		}
		if strings.TrimSpace(string(data)) == "" {
			e.toast("Choose a non-empty IEEE CSV file.", "error")
			return
		}
		s.changeVendor("import", map[string]any{"csv": string(data)})
	})
}

var rePreviousKept = regexp.MustCompile(`(?i)previous database[^.]*\b(?:kept|use)\b`)
