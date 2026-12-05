package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// Saved connections in the Text Editor's Connections panel
// (editor-saved-connections.js and connectSavedSource of file-editor.js):
// the saved SSH and FTP / FTPS profiles are listed under "Saved connections
// — connect explicitly"; Connect opens one in the file client with its
// normal host-key check and sign-in. A detached editor window lists saved
// SSH profiles only and asks the main window to review one (Request
// connection); nothing is connected or shared until the main window does.

// SavedProfile is a saved connection's display metadata
// (/api/editor-views/saved-connections): ID is "ssh:<id>" or "ftp:<id>",
// Protocol "ssh", "ftp" or "ftps".
type SavedProfile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
}

// valid is safeProfile of editor-saved-connections.js.
func (p SavedProfile) valid() bool {
	idOK := (strings.HasPrefix(p.ID, "ssh:") || strings.HasPrefix(p.ID, "ftp:")) && len(p.ID) > 4 && len([]rune(p.ID)) <= 104
	return idOK && len([]rune(p.Name)) <= 100 && len(p.Host) <= 255 && p.Port > 0 && p.Port <= 65535 &&
		(p.Protocol == "ssh" || p.Protocol == "ftp" || p.Protocol == "ftps")
}

const savedRoute = "/api/editor-views/saved-connections"

type savedState struct {
	profiles []SavedProfile
	pending  string // a detached window's request id
	busy     bool   // a Connect or Request runs
	connectB *ui.Button
	banner   *ui.Box
	err      string
}

// listSaved reads the saved connections for this window, off the UI thread.
func (f *EditorFiles) listSaved(ctx context.Context) ([]SavedProfile, string, error) {
	var v struct {
		Profiles       []SavedProfile `json:"profiles"`
		PendingRequest string         `json:"pendingRequest"`
	}
	if err := f.s.Engine.Get(ctx, savedRoute, &v); err != nil {
		return nil, "", err
	}
	var out []SavedProfile
	for _, p := range v.Profiles {
		if p.valid() && (!f.Detached || p.Protocol == "ssh") {
			out = append(out, p)
		}
	}
	return out, v.PendingRequest, nil
}

func (p SavedProfile) label() string {
	return fmt.Sprintf("%s — %s %s:%d", p.Name, strings.ToUpper(p.Protocol), p.Host, p.Port)
}

// savedOptions are the picker's saved rows.
func (f *EditorFiles) savedOptions() []ui.Option {
	var out []ui.Option
	for _, p := range f.saved.profiles {
		out = append(out, ui.Option{Value: "saved:" + p.ID, Text: p.label(), Group: "Saved connections — connect explicitly"})
	}
	return out
}

func (f *EditorFiles) selectedSaved() (SavedProfile, bool) {
	if f.sources == nil || !strings.HasPrefix(f.sources.Value, "saved:") {
		return SavedProfile{}, false
	}
	id := strings.TrimPrefix(f.sources.Value, "saved:")
	for _, p := range f.saved.profiles {
		if p.ID == id {
			return p, true
		}
	}
	return SavedProfile{}, false
}

// syncSaved is updateRemoteActions: Use for a connected source, Connect
// (Request connection in a detached window) for a saved one.
func (f *EditorFiles) syncSaved() {
	b := f.saved.connectB
	if b == nil {
		return
	}
	_, saved := f.selectedSaved()
	f.useB.Hidden = saved
	b.Hidden = !saved
	b.Disabled = !saved || f.saved.busy
	switch {
	case f.saved.busy:
		b.Text = "Please wait…"
	case f.Detached:
		b.Text = "Request connection"
	default:
		b.Text = "Connect"
	}
	b.Label = b.Text
	if f.saved.banner != nil {
		f.saved.banner.Hidden = !f.Detached || f.saved.pending == ""
	}
}

// savedHint is the picker's hint (refreshConnectedSources).
func (f *EditorFiles) savedHint(connected int) string {
	saved := len(f.saved.profiles)
	switch {
	case f.Detached:
		if saved > 0 {
			return "Select a saved SSH connection, then Request connection. The main workspace must review it; credentials stay there."
		}
		return "Open Files and request explorer access from the main workspace before listing saved connections."
	case connected > 0:
		return "Uses the selected authenticated connection. Saving checks for external file changes."
	case saved > 0:
		return "Select a saved connection, then use Connect or Request connection. Listing and selection do not connect."
	}
	return ""
}

// connectSaved is connectSavedSource().
func (f *EditorFiles) connectSaved() {
	p, ok := f.selectedSaved()
	if !ok || f.saved.busy {
		return
	}
	choice := f.sources.Value
	f.saved.busy = true
	f.syncSaved()
	done := func(msg string, err error) {
		f.saved.busy = false
		if f.sources.Value == choice {
			if err != nil {
				f.hint.Text = "Connection was not completed: " + err.Error()
				f.s.Toast(err.Error(), "error")
			} else {
				f.hint.Text = msg
			}
		}
		f.syncSaved()
		f.relayout()
	}
	if f.Detached {
		Go(f.s, func() (string, error) {
			var v struct {
				RequestID string `json:"requestId"`
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := f.s.Engine.Post(ctx, savedRoute+"/request", map[string]any{"id": p.ID}, &v)
			return v.RequestID, err
		}, func(id string, err error) {
			if err == nil {
				f.saved.pending = id
			}
			done("Review this request in the main window. After connecting, use Update access in Files and approve again. No connection has been delegated yet.", err)
		})
		return
	}
	pending, err := f.UseSaved(p)
	msg := "Connection available. Refresh the connected list to browse files."
	if pending {
		msg = "Finish the host verification or sign-in shown here, then Refresh the connected list."
	}
	done(msg, err)
	f.RefreshSources()
}

// cancelSavedRequest is cancelRequest() of a detached window.
func (f *EditorFiles) cancelSavedRequest() {
	id := f.saved.pending
	if !f.Detached || id == "" {
		return
	}
	Go(f.s, func() (struct{}, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return struct{}{}, f.s.Engine.Post(ctx, savedRoute+"/cancel", map[string]any{"requestId": id}, nil)
	}, func(_ struct{}, err error) {
		if err != nil {
			f.s.Toast(err.Error(), "error")
			return
		}
		if f.saved.pending == id {
			f.saved.pending = ""
		}
		f.syncSaved()
		f.relayout()
	})
}

// savedBanner is the detached window's pending request notice.
func (f *EditorFiles) savedBanner() *ui.Box {
	if f.saved.banner == nil {
		text := para("Saved connection requested in the main window. Approval here does not connect or share credentials.", 11, ui.ToneText)
		text.Grow = 1
		cancel := ui.NewButton("Cancel request", "", ui.BtnGhost, f.cancelSavedRequest)
		cancel.Small = true
		b := styled(ui.AxisRow, 8, func(t ui.Theme) ui.Style {
			return ui.Style{Background: t.AccentBg, Border: ui.Mix(t.Accent, 0.4, t.Panel), BorderW: 1, Radius: 6, Padding: ui.Sym(7, 9)}
		}, text, cancel)
		b.Align = ui.AlignCenter
		b.Hidden = true
		f.saved.banner = b
	}
	return f.saved.banner
}

// UseSaved is useSavedEditorProfile(k, id, expected) of remote-browser.js:
// it opens the saved profile p in the main window's file client, after
// checking that the profile still matches what was listed (and reviewed).
// It connects at once only when the profile signs in without a typed secret
// (a protected credential or a key); otherwise it shows the connection
// settings with a note. pending reports a connection still under way.
func (f *EditorFiles) UseSaved(p SavedProfile) (pending bool, err error) {
	if f.Detached {
		return false, errors.New("Connection approvals stay in the main window.")
	}
	if f.page == nil || !p.valid() {
		return false, errors.New("Saved connections must be opened in the main window.")
	}
	k, id := p.ID[:3], p.ID[4:]
	v := f.view(k)
	c := v.c
	var row map[string]any
	for _, r := range v.libraryRows("saved") {
		if str(r["id"]) == id {
			row = r
			break
		}
	}
	if row == nil {
		return false, errors.New("The saved profile no longer exists. Refresh the list.")
	}
	protocol := "ssh"
	if k == "ftp" {
		protocol = "ftp"
		if s := str(row["security"]); s == "explicit" || s == "implicit" {
			protocol = "ftps"
		}
	}
	port, _ := strconv.Atoi(str(row["port"]))
	if str(row["name"]) != p.Name || str(row["host"]) != p.Host || port != p.Port || protocol != p.Protocol {
		return false, errors.New("The saved profile changed. Refresh and review it again.")
	}
	if c.connecting || c.busy {
		return false, errors.New("Finish or cancel the existing connection operation first.")
	}
	if c.connected || c.connID != "" || c.sessionID != "" {
		if c.connected && c.profileID == id && c.cfg.Host == p.Host && c.cfg.Port == p.Port && c.cfg.Username == str(row["username"]) {
			f.showClient(k)
			return false, nil
		}
		return false, errors.New("The file client already has another active connection. Use that connected session, or save its open documents and disconnect it explicitly first.")
	}
	c.cfg.password, c.cfg.passphrase = "", ""
	f.k = k
	f.render()
	signsIn := str(row["credentialId"]) != "" || (k == "ssh" && str(row["authMethod"]) == "key")
	switch cred := str(row["credentialId"]); {
	case cred != "" && c.credential(cred) == nil:
		v.useLibrary(row, false)
		c.withCredentials(func() {
			if c.profileID == id && c.cfg.CredentialID == cred && !c.connected && !c.connecting {
				c.connect()
			}
		})
	case signsIn:
		v.useLibrary(row, true)
	default:
		v.useLibrary(row, false)
		c.setNote("Enter a password or select a protected credential, then connect.", "info")
	}
	f.relayout()
	return !c.connected, nil
}

// showClient shows protocol k's client in the Files panel (Use).
func (f *EditorFiles) showClient(k string) {
	f.k, f.side = k, "remote"
	f.render()
	if f.OnFiles != nil {
		f.OnFiles(k)
	}
	f.relayout()
}
