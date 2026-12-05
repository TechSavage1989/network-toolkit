package editor

import (
	"fmt"
	"regexp"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// Saved connection requests (editor-saved-connections.js syncRequests and
// manageRequests): a detached editor window asks the main window to open a
// saved SSH connection. The main window reviews it; Review / Connect uses
// the file client's normal host-key check and sign-in, and the requesting
// window still needs Update access approved separately.

type savedRequest struct {
	ViewID    string           `json:"viewId"`
	RequestID string           `json:"requestId"`
	Name      string           `json:"name"`
	Profile   app.SavedProfile `json:"profile"`
}

// syncSavedRequests shows the banner while any window waits for review.
func (e *Editor) syncSavedRequests(rows []savedRequest) {
	var ok []savedRequest
	for _, r := range rows {
		if hex32.MatchString(r.ViewID) && hex32.MatchString(r.RequestID) && r.Profile.ID != "" {
			if r.Name == "" {
				r.Name = "Editor window"
			}
			ok = append(ok, r)
		}
	}
	e.savedRows = ok
	if len(ok) > 0 && e.savedBar == nil {
		msg := ui.Text("An editor window requests a saved SSH connection.", 11, ui.WeightNormal, ui.ToneText)
		msg.Wrap, msg.Grow, msg.Shrink = true, 1, true
		review := ui.NewButton("Review connection", "", ui.BtnPrimary, e.manageSavedRequests)
		review.Small = true
		bar := &ui.Box{Node: ui.Node{Children: []ui.Widget{msg, review}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8}
		bar.Label = "Saved connection requests"
		bar.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Background: x.Theme.AccentBg, Border: x.Theme.Accent, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 12)}
		}
		e.savedBar = &ui.Box{Node: ui.Node{Children: []ui.Widget{bar}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(4, 8)}}
		kids := []ui.Widget{}
		for _, w := range e.main.Children {
			kids = append(kids, w)
			if w == e.options {
				kids = append(kids, e.savedBar)
			}
		}
		e.main.Children = kids
		e.relayout()
	}
	if len(ok) == 0 && e.savedBar != nil {
		kids := e.main.Children[:0]
		for _, w := range e.main.Children {
			if w != e.savedBar {
				kids = append(kids, w)
			}
		}
		e.main.Children = kids
		e.savedBar = nil
		e.relayout()
	}
}

// manageSavedRequests is the Saved connection requests dialog.
func (e *Editor) manageSavedRequests() {
	if e.x == nil {
		return
	}
	intro := ui.Text("Review the destination before using its existing host-key verification and sign-in flow. This does not share credentials or approve new editor file access. After connecting, the requesting editor must use Update access and you must approve it separately.", 13, ui.WeightNormal, ui.ToneText)
	intro.Wrap = true
	list := ui.VBox(8, intro)
	var dlg *ui.Dialog
	for _, row := range e.savedRows {
		row := row
		label := ui.Text(fmt.Sprintf("%s — %s (%s:%d)", row.Name, row.Profile.Name, row.Profile.Host, row.Profile.Port), 13, ui.WeightNormal, ui.ToneText)
		label.Wrap, label.Grow, label.Shrink = true, 1, true
		answer := func(connect bool, b *ui.Button) func() {
			return func() {
				b.Disabled = true
				go func() {
					var out struct {
						Connect bool             `json:"connect"`
						Profile app.SavedProfile `json:"profile"`
					}
					err := e.viewsCall("POST", "/saved-connections/review", map[string]any{"viewId": row.ViewID, "requestId": row.RequestID, "connect": connect}, &out)
					e.post(func() {
						if err != nil {
							b.Disabled = false
							e.toast(err.Error(), "error")
							return
						}
						rest := []savedRequest{}
						for _, r := range e.savedRows {
							if r != row {
								rest = append(rest, r)
							}
						}
						e.syncSavedRequests(rest)
						dlg.Close()
						if out.Connect {
							e.connectReviewed(row.Profile, out.Profile)
						}
					})
				}()
			}
		}
		review := ui.NewButton("Review / Connect", "", ui.BtnPrimary, nil)
		review.Small = true
		review.OnClick = answer(true, review)
		decline := ui.NewButton("Decline", "", ui.BtnGhost, nil)
		decline.Small = true
		decline.OnClick = answer(false, decline)
		line := &ui.Box{Node: ui.Node{Children: []ui.Widget{label, ui.HBox(6, review, decline)}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8}
		list.Children = append(list.Children, line)
	}
	closeBtn := ui.NewButton("Close", "", ui.BtnGhost, nil)
	dlg = ui.NewDialog("Saved connection requests", list, closeBtn)
	closeBtn.OnClick = func() { dlg.Close() }
	dlg.Show(e.x)
}

// connectReviewed opens the reviewed profile in the main window's file
// client, only when the engine answered with the destination reviewed.
func (e *Editor) connectReviewed(asked, got app.SavedProfile) {
	if asked != got {
		e.toast("The requested destination changed. Request it again.", "error")
		return
	}
	s := e.sidebar
	if s.files == nil {
		e.toast("Saved connections must be opened in the main window.", "error")
		return
	}
	s.show("connections")
	pending, err := s.files.UseSaved(got)
	if err != nil {
		e.toast(err.Error(), "error")
		return
	}
	msg := "Connection available. Refresh the connected list to browse files."
	if pending {
		msg = "Finish the host verification or sign-in shown here, then Refresh the connected list."
	}
	e.toast(msg+" Update access remains a separate approval.", "info")
}

var hex32 = regexp.MustCompile(`^[a-f0-9]{32}$`)

// toast is the page's toast(); without a shell it is the status message.
func (e *Editor) toast(text, kind string) {
	if e.win != nil && e.win.sh != nil {
		e.win.sh.Toast(text, kind)
		return
	}
	e.setMessage(text, kind == "error")
}
