package tools

import (
	"math/rand"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// Saved targets (renderProfiles, profileDialog, saveProfile and
// savedTargetCard in index.html). state.profiles is a shared saved list:
// entries keep every member they were saved with, and the list is only
// shortened by the user's own Delete.

func init() {
	app.Register("profiles", app.Page{
		Eyebrow:     "Home",
		Title:       "Saved targets",
		Description: "Keep commonly used devices, hosts, and scan ranges close at hand.",
		Build:       func(s *app.Shell) ui.Widget { return pageScroll(newProfilesPage(envOf(s)).root) },
		Actions: func(s *app.Shell) ui.Widget {
			e := envOf(s)
			add := newXbtn("Add target", "plus", "primary", 12, 10, 30, func() { e.profileDialog("") })
			add.Gap = 6
			return add
		},
	})
}

var profileTools = []string{"quick", "ping", "trace", "dns", "tcp", "http", "tls", "identify", "discover", "monitor", "wol"}

func (e *env) profiles() []map[string]any {
	var list []map[string]any
	e.app.State.Get("profiles", &list)
	return list
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

type profilesPage struct {
	e     *env
	root  *root
	list  *DataList
	empty ui.Widget
}

func newProfilesPage(e *env) *profilesPage {
	p := &profilesPage{e: e}
	p.root = pageRoot()
	add := ui.NewButton("Add target", "plus", ui.BtnPrimary, func() { e.profileDialog("") })
	addRow := ui.HBox(0, add)
	addRow.Justify = ui.AlignCenter
	addRow.Style.Padding.Bottom = 28
	inner := ui.VBox(0, emptyState("bookmark", "Your saved targets live here", "Add a device, hostname, or subnet to quickly return to it later.", false), negTop(addRow, 22))
	inner.Align = ui.AlignStretch
	p.empty = card(ui.Insets{}, inner)
	p.list = e.dataList(&ListConfig{
		ID: "saved-targets", View: "saved-targets", Name: "saved targets",
		Columns: []ListCol{
			{ID: "name", Name: "Name", Value: func(r any) any { return str(r.(map[string]any), "name") }},
			{ID: "target", Name: "Target", Type: "ip", Value: func(r any) any { return str(r.(map[string]any), "target") }},
			{ID: "tool", Name: "Tool", Value: func(r any) any { return titleFor(orText(str(r.(map[string]any), "tool"), "quick")) }},
			{ID: "note", Name: "Notes", Value: func(r any) any { return str(r.(map[string]any), "note") }},
		},
		Rows: func() []any {
			list := e.profiles()
			out := make([]any, len(list))
			for i, m := range list {
				out[i] = m
			}
			return out
		},
		Search: func(r any) string {
			m := r.(map[string]any)
			return strings.Join([]string{str(m, "name"), str(m, "target"), titleFor(str(m, "tool")), str(m, "note")}, " ")
		},
		DefaultSort: "name", PageSize: 24,
		Card: func(r any) ui.Widget { return e.savedTargetCard(r.(map[string]any)) },
		CardGrid: func(g *Grid, w float64) {
			v := viewport(w)
			g.Gap = 16
			switch {
			case v <= 760:
				g.Cols = repeatCols(1)
			case v <= 1200:
				g.Cols = repeatCols(2)
			default:
				g.Cols = repeatCols(3)
			}
		},
	})
	e.app.State.Subscribe("profiles", p.refresh)
	p.refresh()
	return p
}

// negTop pulls a widget up (margin-top:-px).
func negTop(w ui.Widget, px float64) ui.Widget {
	return &shiftUp{Widget: w, by: px}
}

type shiftUp struct {
	ui.Widget
	by float64
}

func (s *shiftUp) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	m := s.Widget.Measure(x, a)
	m.H -= s.by
	return m
}
func (s *shiftUp) Layout(x *ui.Ctx, r ui.Rect) {
	r.Y -= s.by
	r.H += s.by
	s.Widget.Layout(x, r)
}

func (p *profilesPage) refresh() {
	if len(p.e.profiles()) == 0 {
		p.root.Children = []ui.Widget{p.empty}
	} else {
		p.root.Children = []ui.Widget{p.list}
		p.list.Refresh()
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// savedTargetCard is .panel.profile.
func (e *env) savedTargetCard(m map[string]any) ui.Widget {
	id, name, target, tool := str(m, "id"), str(m, "name"), str(m, "target"), str(m, "tool")
	icon := "server"
	if t, ok := toolTable[tool]; ok {
		icon = t.Icon
	}
	tile := &ui.Fixed{Node: ui.Node{FixedW: 33, FixedH: 33}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRoundRect(r, 9, x.Theme.AccentBg)
		ui.Icon(c, icon, ui.Rect{X: r.X + 8, Y: r.Y + 8, W: 17, H: 17}, x.Theme.Accent)
	}}
	h3 := &ui.Label{Text: name, Size: 14, Weight: ui.WeightBold, Tone: ui.ToneText, Wrap: true}
	tag := &ui.Label{Text: titleFor(orText(tool, "quick")), Size: 10, Tone: ui.ToneFaint}
	titles := ui.VBox(2, h3, tag)
	titles.Grow, titles.Shrink = 1, true
	edit := ui.NewIconButton("edit", "Edit "+name, func() { e.profileDialog(id) })
	edit.Tooltip = "Edit target"
	head := ui.HBox(10, tile, titles, edit)
	head.Align = ui.AlignCenter

	addr := &ui.Label{Text: target, Size: 12, Mono: true, ColorFn: func(x *ui.Ctx) ui.Color { return x.Theme.Accent }, Wrap: true}
	addrBox := &ui.Box{Node: ui.Node{Children: []ui.Widget{addr}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 13, Bottom: 7}}}
	note := &ui.Label{Text: orText(str(m, "note"), "No notes"), Size: 11, Tone: ui.ToneMuted, Wrap: true}

	use := ui.NewButton("Use target", "play", ui.BtnPrimary, func() { e.useTarget(target, orText(tool, "quick")) })
	use.Small = true
	del := ui.NewIconButton("trash", "Delete "+name, func() { e.deleteProfile(id) })
	del.Tooltip = "Delete target"
	actions := ui.HBox(8, use, e.entryToolsButton(targetEntry(target, tool)), del)
	actions.Align, actions.Justify = ui.AlignCenter, ui.AlignBetween
	actions.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 12}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	return card(ui.Uniform(17), head, addrBox, withMinH(note, 35), marginTop(actions, 12))
}

// toolForSavedTarget turns a device check of a network into Network discovery.
func toolForSavedTarget(tool, target string) string {
	if tool != "quick" {
		return tool
	}
	if _, err := parseSubnet(strings.TrimSpace(target)); err == nil {
		return "discover"
	}
	return tool
}

// profileDialog is the Save target / Edit saved target dialog.
func (e *env) profileDialog(id string) { e.profileDialogFor(id, "", "") }

// saveCurrentTarget is data-action save-current: the dialog prefilled with
// the tool's current target.
func (e *env) saveCurrentTarget(tool string) {
	e.profileDialogFor("", e.currentTarget(tool), tool)
}

func (e *env) profileDialogFor(id, curTarget, curTool string) {
	if lastCtx == nil {
		return
	}
	var found map[string]any
	for _, p := range e.profiles() {
		if id != "" && str(p, "id") == id {
			found = p
		}
	}
	if id != "" && found == nil {
		return
	}
	name, target, tool, note := "", e.app.State.String("target", ""), "quick", ""
	if found != nil {
		name, target, tool, note = str(found, "name"), str(found, "target"), str(found, "tool"), str(found, "note")
	} else if _, ok := toolTable[e.shell.Active]; ok {
		tool = e.shell.Active
	}
	if found == nil && curTool != "" {
		target = curTarget
		if _, ok := toolTable[curTool]; ok {
			tool = curTool
		}
	}
	nameF := ui.NewTextField("Core switch, domain controller, branch subnet...", nil)
	nameF.SetValue(name)
	targetF := ui.NewTextField("192.168.10.1", nil)
	targetF.SetValue(target)
	targetF.Clear = true
	var opts []ui.Option
	for _, t := range profileTools {
		opts = append(opts, ui.Option{Value: t, Text: toolTable[t].Name})
	}
	toolS := ui.NewSelect(opts, tool, nil)
	noteA := ui.NewTextArea("Location, purpose or troubleshooting context", nil)
	noteA.SetValue(note)
	form := ui.VBox(14,
		ui.Field("Name", nameF, ""),
		ui.Field("Hostname, IP, subnet, URL or MAC", targetF, ""),
		ui.Field("Default tool", toolS, ""),
		ui.Field("Notes", noteA, ""),
	)
	form.Align = ui.AlignStretch
	title := "Save target"
	if id != "" {
		title = "Edit saved target"
	}
	var dlg *ui.Dialog
	save := func() {
		if e.saveProfile(id, clip(strings.TrimSpace(nameF.Value), 100), clip(strings.TrimSpace(targetF.Value), 512), toolS.Value, clip(strings.TrimSpace(noteA.Value), 2000)) {
			dlg.Close()
		}
	}
	nameF.OnEnter, targetF.OnEnter = save, save
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	ok := ui.NewButton("Save target", "save", ui.BtnPrimary, save)
	dlg = ui.NewDialog(title, form, cancel, ok)
	dlg.Show(lastCtx)
	lastCtx.UI.SetFocus(nameF)
}

// saveProfile adds or replaces a saved target; false keeps the dialog open.
func (e *env) saveProfile(id, name, target, tool, note string) bool {
	if name == "" || target == "" {
		e.toast("Enter a name and target.", "error")
		return false
	}
	list := e.profiles()
	if id == "" {
		if msg := appstate.Full("profiles", len(list)); msg != "" {
			e.toast(msg, "error")
			return false
		}
		id = "target-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + randomBase36(5)
	}
	tool = toolForSavedTarget(tool, target)
	idx := -1
	for i, p := range list {
		if str(p, "id") == id {
			idx = i
		}
	}
	if idx < 0 {
		list = append(list, map[string]any{"id": id, "name": name, "target": target, "tool": tool, "note": note})
	} else {
		// The page saves exactly these five members.
		list[idx] = map[string]any{"id": id, "name": name, "target": target, "tool": tool, "note": note}
	}
	e.app.State.Set("profiles", list)
	e.toast("Target added to the workspace.", "success")
	return true
}

func randomBase36(n int) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := make([]byte, n)
	for i := range b {
		b[i] = digits[rand.Intn(36)]
	}
	return string(b)
}

// deleteProfile removes a saved target and offers Undo.
func (e *env) deleteProfile(id string) {
	list := e.profiles()
	idx := -1
	for i, p := range list {
		if str(p, "id") == id {
			idx = i
		}
	}
	if idx < 0 {
		return
	}
	removed := list[idx]
	list = append(list[:idx:idx], list[idx+1:]...)
	e.app.State.Set("profiles", list)
	e.shell.ToastUndo("Saved target removed. Restore it?", func() {
		now := e.profiles()
		for _, p := range now {
			if str(p, "id") == id {
				e.toast("The saved target already exists. Nothing was replaced.", "error")
				return
			}
		}
		at := idx
		if at > len(now) {
			at = len(now)
		}
		now = append(now[:at:at], append([]map[string]any{removed}, now[at:]...)...)
		e.app.State.Set("profiles", now)
		e.toast("Saved target restored.", "success")
	})
}

// useTarget is index.html's useTarget: it puts a value in the tool's form
// and opens the tool.
func (e *env) useTarget(value, tool string) {
	value = strings.TrimSpace(value)
	if _, ok := toolTable[tool]; !ok {
		tool = "quick"
	}
	_, err := parseSubnet(value)
	subnet := err == nil
	discover := func() {
		e.app.State.Set("networkRange", value)
		e.app.State.Set("networkRangeCleared", value == "")
		e.app.State.Set("networkAdapter", "custom")
		e.setForm("discover", "target", value)
	}
	switch {
	case subnet:
		if tool == "quick" || tool == "ping" || tool == "tcp" {
			tool = "discover"
		}
		if tool != "discover" {
			e.toast("Use Network discovery for a network or address range.", "error")
			return
		}
		discover()
	case tool == "discover":
		discover()
	case tool == "wol":
		e.setForm("wol", "target", value)
	default:
		e.app.State.Set("target", value)
		if tool == "ping" || tool == "tcp" {
			e.setForm(tool, "scope", "single")
		}
	}
	e.navigate(tool)
}
