package editor

import (
	"context"
	"net/url"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// Remote file access of a detached editor window (checkAccess, syncRequests
// and manageAccess of editor-files-sidebar.js): such a window uses Windows
// files directly, but the main window's SFTP connections only after the
// main window allows it (/api/editor-views/current/explorer, then
// /explorer/{view}). Saved passwords and terminal control never leave the
// main window.

const (
	accessIntro   = "Use Windows files directly. Request access only to the main window’s existing SFTP connections."
	accessWaiting = "Waiting for approval in the main Network Toolkit window."
	accessHelp    = "Your open documents remain available. Connection credentials and terminal control stay in the main window."
)

// explorerAccess is the detached window's side.
type explorerAccess struct {
	allowed, pending bool
	checking         bool
	gen              int
	card             *ui.Box
	msg              *ui.Label
	request          *ui.Button
}

type accessState struct {
	Allowed bool `json:"allowed"`
	Pending bool `json:"pending"`
}

// explorerRequest is one row of explorerRequests (main window).
type explorerRequest struct {
	ViewID    string `json:"viewId"`
	Name      string `json:"name"`
	RequestID string `json:"requestId"`
	Pending   bool   `json:"pending"`
	Allowed   bool   `json:"allowed"`
}

func (e *Editor) viewsCall(method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return e.backend.Views(ctx, method, path, body, out)
}

// newAccessCard is .nt-editor-files-access.
func (s *edSidebar) newAccessCard() {
	a := &explorerAccess{}
	a.msg = ui.Text(accessIntro, 11, ui.WeightNormal, ui.ToneText)
	a.msg.Wrap = true
	a.request = ui.NewButton("Request access", "", ui.BtnGhost, func() { s.requestAccess() })
	a.request.Small = true
	help := ui.Text(accessHelp, 11, ui.WeightNormal, ui.ToneMuted)
	help.Wrap = true
	a.card = &ui.Box{Node: ui.Node{Children: []ui.Widget{a.msg, ui.HBox(0, a.request), help}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 8, Style: ui.Style{Padding: ui.Uniform(6)}}
	s.access = a
}

// needsAccess reports whether what the sidebar shows needs the main
// window's connections.
func (s *edSidebar) needsAccess() bool {
	if s.access == nil || s.prefs.Collapsed {
		return false
	}
	p := s.panel()
	return p == "connections" || p == "files" && s.prefs.Side == "remote"
}

// syncAccess puts the card in place of a panel that needs access, and
// checks the access while it shows.
func (s *edSidebar) syncAccess() {
	a := s.access
	if a == nil || s.filesBody == nil {
		return
	}
	need := s.needsAccess()
	card := need && !a.allowed
	if card {
		if s.panel() == "connections" {
			s.content.Children = []ui.Widget{a.card}
		} else {
			s.filesBody.Children = []ui.Widget{a.card}
		}
	} else if s.files != nil {
		s.filesBody.Children = []ui.Widget{s.files.Files()}
	} else {
		s.filesBody.Children = nil
	}
	if !need {
		a.gen++ // stops a pending check's polling
		return
	}
	if !a.checking {
		s.checkAccess()
	}
}

func (s *edSidebar) showAccess() {
	a := s.access
	a.msg.Text = accessIntro
	if a.pending {
		a.msg.Text = accessWaiting
	}
	a.request.Disabled = a.pending
	s.e.relayout()
}

// checkAccess reads the window's access, again every 1.5 s while pending.
func (s *edSidebar) checkAccess() {
	a, e := s.access, s.e
	a.checking = true
	a.gen++
	gen := a.gen
	go func() {
		var st accessState
		err := e.viewsCall("GET", "/current/explorer", nil, &st)
		e.post(func() {
			a.checking = false
			if gen != a.gen {
				return
			}
			if err != nil {
				a.msg.Text = err.Error()
				e.relayout()
				return
			}
			was := a.allowed
			a.allowed, a.pending = st.Allowed, st.Pending
			s.showAccess()
			if a.allowed != was {
				s.sync()
			}
			if a.pending && s.needsAccess() {
				e.after(1500*time.Millisecond, func() {
					if gen == a.gen && !a.checking && s.needsAccess() {
						s.checkAccess()
					}
				})
			}
		})
	}()
}

func (s *edSidebar) requestAccess() {
	a, e := s.access, s.e
	a.request.Disabled = true
	go func() {
		err := e.viewsCall("POST", "/current/explorer", map[string]any{}, nil)
		e.post(func() {
			if err != nil {
				a.request.Disabled = false
				a.msg.Text = err.Error()
				e.relayout()
				return
			}
			s.checkAccess()
		})
	}()
}

// ---- The main window's side ----

// syncExplorerRequests shows the banner while a window waits for an
// answer and the Files panel's "Editor window access" while any has one.
func (e *Editor) syncExplorerRequests(rows []explorerRequest) {
	e.accessRows = rows
	pending := false
	for _, r := range rows {
		pending = pending || r.Pending
	}
	if s := e.sidebar; s.manage != nil {
		s.manage.Hidden = len(rows) == 0
	}
	if pending && e.accessBar == nil {
		msg := ui.Text("An editor window requests SFTP explorer access.", 11, ui.WeightNormal, ui.ToneText)
		msg.Wrap, msg.Grow, msg.Shrink = true, 1, true
		review := ui.NewButton("Review", "", ui.BtnPrimary, e.manageAccess)
		review.Small = true
		bar := &ui.Box{Node: ui.Node{Children: []ui.Widget{msg, review}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8}
		bar.Label = "Editor SFTP explorer access"
		bar.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Background: x.Theme.AccentBg, Border: x.Theme.Accent, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 12)}
		}
		e.accessBar = &ui.Box{Node: ui.Node{Children: []ui.Widget{bar}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(4, 8)}}
		kids := []ui.Widget{}
		for _, w := range e.main.Children {
			kids = append(kids, w)
			if w == e.options {
				kids = append(kids, e.accessBar)
			}
		}
		e.main.Children = kids
		e.relayout()
	}
	if !pending && e.accessBar != nil {
		kids := e.main.Children[:0]
		for _, w := range e.main.Children {
			if w != e.accessBar {
				kids = append(kids, w)
			}
		}
		e.main.Children = kids
		e.accessBar = nil
		e.relayout()
	}
}

// manageAccess is the Editor SFTP explorer access dialog.
func (e *Editor) manageAccess() {
	if e.x == nil {
		return
	}
	intro := ui.Text("Allow a separate editor window to use the SFTP connections currently open in the main window. Local Windows files are available independently. This does not share saved passwords or terminal control. Open editor files remain protected from explorer changes.", 13, ui.WeightNormal, ui.ToneText)
	intro.Wrap = true
	list := ui.VBox(8, intro)
	var dlg *ui.Dialog
	for _, row := range e.accessRows {
		row := row
		name := row.Name
		if name == "" {
			name = "Editor window"
		}
		label := ui.Text(name, 13, ui.WeightNormal, ui.ToneText)
		label.Grow, label.Shrink = 1, true
		var buttons []ui.Widget
		answer := func(allow bool, b *ui.Button) func() {
			return func() {
				b.Disabled = true
				go func() {
					err := e.viewsCall("POST", "/explorer/"+url.PathEscape(row.ViewID), map[string]any{"requestId": row.RequestID, "allow": allow}, nil)
					e.post(func() {
						if err != nil {
							b.Disabled = false
							e.setMessage(err.Error(), true)
							return
						}
						rest := []explorerRequest{}
						for _, r := range e.accessRows {
							if r.ViewID != row.ViewID {
								rest = append(rest, r)
							}
						}
						e.syncExplorerRequests(rest)
						dlg.Close()
					})
				}()
			}
		}
		if row.Pending {
			allow := ui.NewButton("Allow", "", ui.BtnPrimary, nil)
			allow.Small = true
			allow.OnClick = answer(true, allow)
			buttons = append(buttons, allow)
		}
		text := "Revoke"
		if row.Pending {
			text = "Decline"
		}
		deny := ui.NewButton(text, "", ui.BtnGhost, nil)
		deny.Small = true
		deny.OnClick = answer(false, deny)
		buttons = append(buttons, deny)
		line := &ui.Box{Node: ui.Node{Children: []ui.Widget{label, ui.HBox(6, buttons...)}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8}
		list.Children = append(list.Children, line)
	}
	closeBtn := ui.NewButton("Close", "", ui.BtnGhost, nil)
	dlg = ui.NewDialog("Editor SFTP explorer access", list, closeBtn)
	closeBtn.OnClick = func() { dlg.Close() }
	dlg.Show(e.x)
}
