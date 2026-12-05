package terminal

// Linked terminal windows (index.html terminal views): Detach moves a live
// session or the whole workspace to its own window, Reattach brings it back.
// The engine keeps the transport; windows hand the display over as a
// snapshot and the owner of each session is the window named in the
// engine's view state. Requests from a window that no longer owns a session
// are refused through the ownership revision (API.Rev).
//
// In the main window (Shell.View() == nil) this file polls the views,
// detaches, asks for a return and accepts returned displays. In a detached
// window (`--terminal-view`) it restores the display it was given, tells
// the engine it is ready, keeps a checkpoint of the display, and returns
// the session or workspace when asked or closed.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

type viewInfo struct {
	Workspace  bool     `json:"workspace,omitempty"`
	SessionIDs []string `json:"sessionIds"`
	ID         string   `json:"id"`
	SessionID  string   `json:"sessionId"`
	State      string   `json:"state"`
	Revision   uint64   `json:"revision"`
	Note       string   `json:"note,omitempty"`
}

func (v *viewInfo) holds(id string) bool {
	if v.SessionID == id {
		return true
	}
	if v.Workspace {
		for _, s := range v.SessionIDs {
			if s == id {
				return true
			}
		}
	}
	return false
}

type viewOwner struct {
	ViewID   string `json:"viewId"`
	Revision uint64 `json:"revision"`
	Ready    *bool  `json:"ready,omitempty"`
}

func (o viewOwner) ready() bool { return o.Ready == nil || *o.Ready }

type viewState struct {
	Available   bool                 `json:"available"`
	Views       []viewInfo           `json:"views"`
	Owners      map[string]viewOwner `json:"owners"`
	HomePresent *bool                `json:"homePresent,omitempty"`
}

// screenSnapshot is terminalScreenSnapshot.
type screenSnapshot struct {
	OutputBlocks *outputBlocks   `json:"outputBlocks,omitempty"`
	Fresh        bool            `json:"fresh,omitempty"`
	Data         string          `json:"data"`
	Emulator     json.RawMessage `json:"emulator"`
	Cols         int             `json:"cols"`
	Rows         int             `json:"rows"`
	ViewportY    int             `json:"viewportY"`
	After        uint64          `json:"after"`
	Config       *Config         `json:"config"`
}

// outputBlocks carries the console bar's per-session switches
// (terminalOutputBlocks: version 1, choice, settings).
type outputBlocks struct {
	Version  int             `json:"version"`
	Choice   string          `json:"choice"`
	Settings outputSettings  `json:"settings"`
	Blocks   json.RawMessage `json:"blocks"`
}

type outputSettings struct {
	AutoPager       *bool  `json:"autoPager,omitempty"`
	AutoScroll      *bool  `json:"autoScroll,omitempty"`
	PasteReview     *bool  `json:"pasteReview,omitempty"`
	IncludeCommands *bool  `json:"pasteIncludeCommands,omitempty"`
	PagerKey        string `json:"pagerKey,omitempty"`
}

// workspaceSnapshot is terminalWorkspaceSnapshot.
type workspaceSnapshot struct {
	Sessions  map[string]screenSnapshot  `json:"sessions"`
	Panes     []string                   `json:"panes"`
	Active    string                     `json:"active"`
	PaneFocus int                        `json:"paneFocus"`
	Maximized int                        `json:"maximized"`
	Display   map[string]json.RawMessage `json:"display,omitempty"`
}

// displayKeys are the settings a workspace carries to and from its window
// (terminalWorkspaceDisplay).
var displayKeys = []string{"terminalTabOrder", "colorPickerPreferences", "terminalConfirmClose", "terminalConfirmReconnectAll", "terminalConfirmDisconnectAll", "terminalConfirmCloseAll", "terminalComposerCollapsed", "terminalMacroConfirmation", "terminalAppearance", "terminalSyntax", "terminalBehavior", "terminalActiveActionsPosition", "terminalSidebarCollapsed", "terminalSidebarTab", "terminalSidebarSide", "terminalSidebarWidth", "terminalRecentCollapsed", "terminalSavedCollapsed", "terminalSavedManualOrder", "terminalSessionConfirmDelete", "theme", "terminalInteraction", "terminalFontSize", "terminalHighlight", "terminalLayout", "terminalConnection", "terminalProfiles"}

// detachState is the window's part of the view registry.
type detachState struct {
	views      viewState
	returnWork map[string]bool
	err        string
	// Detached window.
	view      *app.ViewInfo
	workspace bool
	sessionID string
	ready     bool
	returning bool
	returned  bool
	failed    bool
	// moving is terminalWorkspaceTransferBusy.
	moving       bool
	polling      bool
	pollStarted  bool
	checkpointAt time.Time
	checkBusy    bool
	wsSig        string
	// feedAfter is terminalFeedAfter: the last event applied.
	feedAfter uint64
}

// detached reports a detached window; single is a one-session window.
func (w *Workspace) detached() bool { return w.dv.view != nil }
func (w *Workspace) single() bool   { return w.dv.view != nil && !w.dv.workspace }

// owner is terminalSessionOwner.
func (w *Workspace) owner(id string) viewOwner {
	if o, ok := w.dv.views.Owners[id]; ok {
		return o
	}
	return viewOwner{}
}

// viewFor is terminalViewForSession.
func (w *Workspace) viewFor(id string) *viewInfo {
	for i := range w.dv.views.Views {
		if w.dv.views.Views[i].holds(id) {
			return &w.dv.views.Views[i]
		}
	}
	return nil
}

func (w *Workspace) myViewID() string {
	if w.dv.view != nil {
		return w.dv.view.ID
	}
	return ""
}

// canMutate is terminalOwnerCanMutate.
func (w *Workspace) canMutate(s *session) bool {
	if s == nil || s.restoring || s.awaiting {
		return false
	}
	o := w.owner(s.info.ID)
	if w.detached() {
		return w.dv.ready && (w.dv.workspace || s.info.ID == w.dv.sessionID) && o.ViewID == w.myViewID() && o.ready()
	}
	return o.ViewID == "" && o.ready()
}

// shown is terminalEntryShown: this window displays the session's output.
func (w *Workspace) shown(s *session) bool {
	if s == nil {
		return false
	}
	if w.detached() {
		if w.dv.workspace {
			return w.owner(s.info.ID).ViewID == w.myViewID()
		}
		return s.info.ID == w.dv.sessionID
	}
	v, o := w.viewFor(s.info.ID), w.owner(s.info.ID)
	return o.ViewID == "" && (v == nil || v.State == "returned") && !s.restoring
}

// remote reports a session this window lists but another window shows.
func (w *Workspace) remote(s *session) bool { return s != nil && !w.detached() && !w.shown(s) }

// workspaceEntries is terminalWorkspaceEntries.
func (w *Workspace) workspaceEntries() []*session {
	var out []*session
	for _, id := range w.order {
		s := w.sessions[id]
		if s == nil {
			continue
		}
		if w.detached() {
			if w.owner(id).ViewID == w.myViewID() {
				out = append(out, s)
			}
		} else if w.owner(id).ViewID == "" && w.viewFor(id) == nil {
			out = append(out, s)
		}
	}
	return out
}

// workspaceView is terminalWorkspaceView.
func (w *Workspace) workspaceView(s *session) *viewInfo {
	if s != nil {
		if v := w.viewFor(s.info.ID); v != nil {
			return v
		}
	}
	for i := range w.dv.views.Views {
		v := &w.dv.views.Views[i]
		if v.Workspace && v.State != "returned" {
			return v
		}
	}
	return nil
}

// viewNotice is terminalViewNotice.
func (w *Workspace) viewNotice(s *session) string {
	if w.dv.err != "" {
		return w.dv.err
	}
	if w.dv.moving {
		return "Moving the terminal workspace to its own window..."
	}
	if s == nil {
		if v := w.workspaceView(nil); !w.detached() && v != nil && v.Workspace {
			return "A terminal workspace is open in a detached window. Use Reattach workspace to return it here."
		}
		return ""
	}
	if s.busy {
		if w.detached() {
			return "Returning this live session to its home workspace..."
		}
		return "Moving this live session to a detached window..."
	}
	if v := w.viewFor(s.info.ID); !w.detached() && v != nil && v.State != "returned" {
		switch v.State {
		case "opening":
			return "Opening the detached window. The existing connection remains live."
		case "return_requested":
			return "Waiting for the detached window to return this session."
		}
		return "This session is open in a detached window. Reattach it to use it here."
	}
	return s.viewNote
}

// singleDetachReason is terminalSingleDetachReason.
func (w *Workspace) singleDetachReason(s *session) string {
	switch {
	case s == nil:
		return "Choose a connected session to move only one tab."
	case !w.canMutate(s) || s.busy:
		return "This session must be ready in this window before it can move on its own."
	case s.info.Prompt != nil || s.info.State == "awaiting_input":
		return "Finish authentication before moving only this session. Moving the workspace preserves its pending prompt."
	case s.info.State != "connected":
		return "A session can move on its own after it connects. Move the workspace to include starting or closed sessions."
	case s.input.Err != nil:
		return "Resolve the queued input warning before moving only this session."
	case s.serial != nil && s.serial.busy != "":
		return "Wait for the serial control request before moving only this session."
	}
	return ""
}

// ---- snapshots ----

// capture is captureTerminalSnapshot.
func (w *Workspace) capture(s *session) (screenSnapshot, error) {
	data, state, err := s.view.Emu.Capture(0)
	if err != nil {
		return screenSnapshot{}, err
	}
	cols, rows := s.view.Emu.Size()
	cfg := s.cfg
	cfg.CredentialID = ""
	p := s.out.prefs
	snap := screenSnapshot{Data: data, Emulator: state, Cols: cols, Rows: rows, ViewportY: s.view.viewportY(), After: w.dv.feedAfter, Config: &cfg,
		OutputBlocks: &outputBlocks{Version: 1, Choice: s.out.choice, Settings: outputSettings{AutoPager: p.autoPager, AutoScroll: p.autoScroll, PasteReview: p.pasteReview, IncludeCommands: p.include, PagerKey: p.pagerKey}, Blocks: json.RawMessage("[]")}}
	if s.lastSeq > snap.After {
		snap.After = s.lastSeq
	}
	return snap, nil
}

// restore is restoreTerminalSnapshot.
func (w *Workspace) restore(s *session, snap screenSnapshot) error {
	s.restoring = true
	defer func() { s.restoring = false }()
	if snap.Fresh {
		s.view.Emu.Write([]byte("\x1bc"))
	} else if err := s.view.Restore(snap.Data, snap.Emulator, snap.ViewportY); err != nil {
		return err
	}
	if snap.Config != nil {
		raw, _ := json.Marshal(snap.Config)
		s.cfg = SafeConfig(raw)
	}
	if s.out != nil && s.out.pagerCancel != nil {
		s.out.pagerCancel()
	}
	s.out = newOutState()
	if b := snap.OutputBlocks; b != nil && b.Version == 1 {
		if b.Choice != "" {
			s.out.choice = b.Choice
		}
		st := b.Settings
		s.out.prefs = sessionPrefs{autoPager: st.AutoPager, autoScroll: st.AutoScroll, pasteReview: st.PasteReview, include: st.IncludeCommands}
		if oneOf(st.PagerKey, "auto", "space", "enter") {
			s.out.prefs.pagerKey = st.PagerKey
		}
	}
	s.lastSeq = snap.After
	s.outRev++
	s.snapRev = s.outRev
	return nil
}

// captureWorkspace is captureTerminalWorkspace.
func (w *Workspace) captureWorkspace(entries []*session) (workspaceSnapshot, error) {
	ws := workspaceSnapshot{Sessions: map[string]screenSnapshot{}, Display: w.displayPrefs()}
	ids := map[string]bool{}
	for _, s := range entries {
		snap, err := w.capture(s)
		if err != nil {
			return ws, err
		}
		ws.Sessions[s.info.ID] = snap
		ids[s.info.ID] = true
	}
	for _, id := range w.panes {
		if !ids[id] {
			id = ""
		}
		ws.Panes = append(ws.Panes, id)
	}
	if ids[w.active] {
		ws.Active = w.active
	}
	ws.PaneFocus = max(0, min(3, w.paneFocus))
	ws.Maximized = -1
	if len(entries) > 0 {
		ws.Maximized = w.paneMax
	}
	return ws, nil
}

// displayPrefs is terminalWorkspaceDisplay: the settings the workspace's
// window shows, as stored.
func (w *Workspace) displayPrefs() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for _, k := range displayKeys {
		if raw := w.store().Raw(k); len(raw) > 0 && string(raw) != "null" {
			out[k] = append(json.RawMessage(nil), raw...)
		}
	}
	return out
}

// applyDisplay is applyTerminalWorkspaceDisplay: the settings a returned
// workspace changed come back to this window.
func (w *Workspace) applyDisplay(d map[string]json.RawMessage) {
	for _, k := range displayKeys {
		if k == "terminalProfiles" {
			// Saved sessions are shared data: the workspace window saved
			// its changes itself.
			continue
		}
		if raw, ok := d[k]; ok && len(raw) > 0 && string(raw) != "null" && string(w.store().Raw(k)) != string(raw) {
			_ = w.store().Set(k, raw)
		}
	}
	w.restyle()
}

// restoreWorkspace is restoreTerminalWorkspace.
func (w *Workspace) restoreWorkspace(ws workspaceSnapshot, infos []SessionInfo, note string, home bool) ([]*session, error) {
	if ws.Sessions == nil {
		return nil, errors.New("The transferred terminal workspace is unavailable.")
	}
	byID := map[string]SessionInfo{}
	for _, in := range infos {
		byID[in.ID] = in
	}
	ids := make([]string, 0, len(ws.Sessions))
	for id := range ws.Sessions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var restored []*session
	for _, id := range ids {
		snap := ws.Sessions[id]
		info, ok := byID[id]
		if !ok {
			if s := w.sessions[id]; s != nil {
				info = s.info
			} else {
				return restored, errors.New("A retained terminal session is unavailable.")
			}
		}
		info.Cols, info.Rows = snap.Cols, snap.Rows
		s := w.upsert(info)
		if s == nil {
			continue
		}
		s.busy, s.awaiting = true, home
		if err := w.restore(s, snap); err != nil {
			return restored, err
		}
		s.viewNote = note
		restored = append(restored, s)
	}
	if !home {
		w.applyDisplay(ws.Display)
	}
	if len(restored) > 0 {
		least := uint64(math.MaxUint64)
		if home {
			least = w.dv.feedAfter
		}
		for _, s := range restored {
			least = min(least, s.lastSeq)
		}
		w.dv.feedAfter = least
	}
	return restored, nil
}

// applyPanes is applyTerminalWorkspacePanes.
func (w *Workspace) applyPanes(ws workspaceSnapshot) {
	ids := map[string]bool{}
	for id := range ws.Sessions {
		if w.sessions[id] != nil {
			ids[id] = true
		}
	}
	for i := range w.panes {
		w.panes[i] = ""
		if i < len(ws.Panes) && ids[ws.Panes[i]] {
			w.panes[i] = ws.Panes[i]
		}
	}
	w.paneFocus = max(0, min(w.paneCount()-1, ws.PaneFocus))
	focused := w.panes[w.paneFocus]
	switch {
	case ids[ws.Active]:
		w.active = ws.Active
	case ws.Active == "" && focused == "":
		w.active = ""
	case focused != "":
		w.active = focused
	default:
		w.active = ""
		for _, id := range w.panes {
			if id != "" {
				w.active = id
				break
			}
		}
		if w.active == "" {
			for id := range ids {
				w.active = id
				break
			}
		}
	}
	w.paneMax = -1
	if ws.Maximized >= 0 && ws.Maximized < w.paneCount() {
		w.paneMax = ws.Maximized
	}
}

// ---- view state and polling ----

// receiveViewState is receiveTerminalViewState.
func (w *Workspace) receiveViewState(raw json.RawMessage) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	var v viewState
	if json.Unmarshal(raw, &v) != nil {
		return
	}
	if w.dv.workspace {
		var current, incoming *viewInfo
		for i := range w.dv.views.Views {
			if w.dv.views.Views[i].ID == w.myViewID() {
				current = &w.dv.views.Views[i]
			}
		}
		for i := range v.Views {
			if v.Views[i].ID == w.myViewID() {
				incoming = &v.Views[i]
			}
		}
		if current != nil && (incoming == nil || incoming.Revision < current.Revision) {
			return
		}
	}
	var views []viewInfo
	for _, vi := range v.Views {
		if vi.ID != "" && (vi.SessionID != "" || vi.Workspace) {
			views = append(views, vi)
		}
	}
	v.Views = views
	if v.Owners == nil {
		v.Owners = map[string]viewOwner{}
	}
	w.dv.views = v
	w.noteOwners(raw)
	for _, s := range w.sessions {
		o := w.owner(s.info.ID)
		if s.awaiting && o.ViewID == "" && o.ready() && w.viewFor(s.info.ID) == nil {
			s.awaiting, s.busy = false, false
			w.rewindFeed(s.lastSeq)
		}
	}
	if !w.detached() {
		for _, vi := range w.dv.views.Views {
			if vi.State == "returned" && !w.dv.returnWork[vi.ID] {
				w.acceptReturned(vi)
			}
		}
	}
}

// pollDelay is terminalViewPollDelay.
func (w *Workspace) pollDelay() time.Duration {
	slow := false
	for _, v := range w.dv.views.Views {
		if v.State == "opening" || v.State == "return_requested" {
			return 100 * time.Millisecond
		}
		slow = slow || v.State == "detached"
	}
	if slow {
		return 250 * time.Millisecond
	}
	return time.Second
}

// startViews is startTerminalViews.
func (w *Workspace) startViews() {
	if w.dv.pollStarted || w.shell.Engine == nil {
		return
	}
	w.dv.pollStarted = true
	w.pollViews()
}

func (w *Workspace) schedulePoll() {
	if w.dv.returned || !w.dv.pollStarted {
		return
	}
	time.AfterFunc(w.pollDelay(), func() { w.shell.Post(w.pollViews) })
}

// pollViews is pollTerminalViews.
func (w *Workspace) pollViews() {
	if w.dv.polling || w.dv.returned {
		return
	}
	w.dv.polling = true
	type answer struct {
		View      *viewInfo       `json:"view"`
		ViewState json.RawMessage `json:"viewState"`
	}
	path := "/api/terminal-views"
	if w.detached() {
		path = "/api/terminal-views/current?metadata=1"
	}
	app.Go(w.shell, func() (json.RawMessage, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var raw json.RawMessage
		err := w.shell.Engine.Get(ctx, path, &raw)
		return raw, err
	}, func(raw json.RawMessage, err error) {
		w.dv.polling = false
		defer w.schedulePoll()
		if err != nil {
			var he *engine.Error
			if errors.As(err, &he) && he.Status == 404 {
				return
			}
			w.dv.err = "Live terminal windows could not be checked: " + err.Error()
			w.sync()
			return
		}
		if strings.HasPrefix(w.dv.err, "Live terminal windows could not") {
			w.dv.err = ""
		}
		if !w.detached() {
			w.receiveViewState(raw)
			w.sync()
			return
		}
		var a answer
		_ = json.Unmarshal(raw, &a)
		w.receiveViewState(a.ViewState)
		if a.View != nil {
			var known *viewInfo
			for i := range w.dv.views.Views {
				if w.dv.views.Views[i].ID == w.myViewID() {
					known = &w.dv.views.Views[i]
				}
			}
			if !w.dv.workspace || known == nil || a.View.Revision >= known.Revision {
				w.dv.views.Views = []viewInfo{*a.View}
				if a.View.State == "return_requested" && !w.dv.returning {
					w.returnDetached()
				}
			}
		}
		w.checkpoint()
		w.sync()
	})
}

// rewindFeed is rewindTerminalFeed.
func (w *Workspace) rewindFeed(after uint64) {
	if w.feed == nil {
		return
	}
	w.dv.feedAfter = min(w.dv.feedAfter, after)
	w.feed.Restart(w.dv.feedAfter)
}

// pauseFeed stops output while a display moves (withTerminalFeedPaused);
// the returned function starts it again from the last applied event.
func (w *Workspace) pauseFeed() func() {
	if w.feed == nil {
		return func() {}
	}
	w.feed.Stop()
	return func() {
		if !w.dv.returned {
			w.feed.Restart(w.dv.feedAfter)
		}
	}
}

// settle is settleTerminalOutgoing: nothing may move while input is still
// on its way.
func (w *Workspace) settle(s *session) error {
	if s.input.Err != nil && s.input.Queued() > 0 && live(s.info.State) {
		return errors.New("Resolve the queued input warning first.")
	}
	if s.serial != nil && s.serial.busy != "" {
		return errors.New("Wait for the current serial or authentication request to finish first.")
	}
	if s.input.sending || live(s.info.State) && s.input.Queued() > 0 {
		return errors.New("The session is still sending input or updating its size. Try again in a moment.")
	}
	return nil
}

func (w *Workspace) post(path string, body, out any) func() error {
	return func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return w.shell.Engine.Post(ctx, path, body, out)
	}
}

// ---- main window: detach, reattach, accept ----

// detachSession is detachTerminal.
func (w *Workspace) detachSession(s *session) {
	if w.single() || s == nil || s.busy || w.dv.moving || w.dv.returning || w.shell.Engine == nil {
		return
	}
	if reason := w.singleDetachReason(s); reason != "" || !w.dv.views.Available {
		if reason == "" {
			reason = "Session detachment is unavailable."
		}
		w.toast(reason)
		return
	}
	if err := w.settle(s); err != nil {
		w.toast("Could not detach the session: " + err.Error())
		return
	}
	snap, err := w.capture(s)
	if err != nil {
		w.toast("Could not detach the session: " + err.Error())
		return
	}
	s.busy = true
	if w.dv.workspace {
		w.dv.moving = true
	}
	resume := w.pauseFeed()
	w.sync()
	path := "/api/terminal-views"
	if w.dv.workspace {
		path = "/api/terminal-views/current/detach-session"
	}
	type answer struct {
		View      *viewInfo       `json:"view"`
		ViewState json.RawMessage `json:"viewState"`
	}
	id := s.info.ID
	app.Go(w.shell, func() (answer, error) {
		var a answer
		err := w.post(path, map[string]any{"sessionId": id, "snapshot": snap}, &a)()
		if err == nil && (a.View == nil || a.View.ID == "") {
			err = errors.New("The app did not return a detached view.")
		}
		return a, err
	}, func(a answer, err error) {
		s.busy = false
		w.dv.moving = false
		defer func() { resume(); w.sync() }()
		if err != nil {
			w.toast("Could not detach the session: " + err.Error())
			return
		}
		s.lastSeq = snap.After
		s.viewNote = ""
		if len(a.ViewState) > 0 {
			w.receiveViewState(a.ViewState)
		} else {
			var keep []viewInfo
			for _, v := range w.dv.views.Views {
				if v.SessionID != id {
					keep = append(keep, v)
				}
			}
			w.dv.views.Views = append(keep, *a.View)
			f := false
			w.setOwner(id, viewOwner{ViewID: a.View.ID, Revision: a.View.Revision, Ready: &f})
		}
		w.shell.Toast("Live session moved to a detached window.", "success")
	})
}

// detachWorkspace is detachTerminalWorkspace.
func (w *Workspace) detachWorkspace() {
	if w.detached() || w.dv.moving || w.shell.Engine == nil || !w.dv.views.Available {
		return
	}
	entries := w.workspaceEntries()
	for _, s := range entries {
		if err := w.settle(s); err != nil {
			w.toast("Could not detach the terminal workspace: " + err.Error())
			return
		}
	}
	ws, err := w.captureWorkspace(entries)
	if err != nil {
		w.toast("Could not detach the terminal workspace: " + err.Error())
		return
	}
	w.dv.moving, w.dv.err = true, ""
	for _, s := range entries {
		s.busy = true
	}
	resume := w.pauseFeed()
	w.sync()
	type answer struct {
		View      *viewInfo       `json:"view"`
		ViewState json.RawMessage `json:"viewState"`
	}
	app.Go(w.shell, func() (answer, error) {
		var a answer
		err := w.post("/api/terminal-views/workspace", map[string]any{"workspace": ws}, &a)()
		if err == nil && (a.View == nil || !a.View.Workspace) {
			err = errors.New("The app did not return a detached workspace.")
		}
		return a, err
	}, func(a answer, err error) {
		w.dv.moving = false
		for _, s := range entries {
			s.busy = false
		}
		defer func() { resume(); w.sync() }()
		if err != nil {
			w.toast("Could not detach the terminal workspace: " + err.Error())
			return
		}
		if len(a.ViewState) > 0 {
			w.receiveViewState(a.ViewState)
		} else {
			w.dv.views.Views = append(w.dv.views.Views, *a.View)
			f := false
			for _, s := range entries {
				w.setOwner(s.info.ID, viewOwner{ViewID: a.View.ID, Revision: a.View.Revision, Ready: &f})
			}
		}
		for _, s := range entries {
			s.lastSeq = ws.Sessions[s.info.ID].After
		}
		if w.cform != nil {
			w.cform.clearSecrets()
		}
		w.shell.Toast("Terminal workspace moved to its own window. Reattach it at any time.", "success")
	})
}

// requestReattach is requestTerminalReattach.
func (w *Workspace) requestReattach(s *session) {
	if w.detached() {
		w.returnDetached()
		return
	}
	v := w.workspaceView(s)
	if v == nil || v.State == "returned" || v.State == "return_requested" {
		return
	}
	id := v.ID
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.post("/api/terminal-views/"+url.PathEscape(id)+"/reattach", map[string]any{}, nil)()
	}, func(_ struct{}, err error) {
		if err != nil {
			w.toast("Could not request reattachment: " + err.Error())
			return
		}
		for i := range w.dv.views.Views {
			if w.dv.views.Views[i].ID == id {
				w.dv.views.Views[i].State = "return_requested"
			}
		}
		w.sync()
		w.pollViews()
	})
}

// acceptReturned is acceptReturnedTerminal and
// acceptReturnedTerminalWorkspace.
func (w *Workspace) acceptReturned(v viewInfo) {
	if w.detached() || w.dv.returnWork[v.ID] {
		return
	}
	if w.dv.returnWork == nil {
		w.dv.returnWork = map[string]bool{}
	}
	w.dv.returnWork[v.ID] = true
	resume := w.pauseFeed()
	type answer struct {
		View      viewInfo           `json:"view"`
		Snapshot  *screenSnapshot    `json:"snapshot"`
		Session   *SessionInfo       `json:"session"`
		Workspace *workspaceSnapshot `json:"workspace"`
		Sessions  []SessionInfo      `json:"sessions"`
	}
	fail := func(err error) {
		what := "session display"
		if v.Workspace {
			what = "terminal workspace"
		}
		w.dv.err = "The returning " + what + " could not be restored: " + err.Error()
		if v.Workspace {
			w.dv.err = "The returning terminal workspace could not be restored: " + err.Error()
		}
	}
	app.Go(w.shell, func() (answer, error) {
		var a answer
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := w.shell.Engine.Get(ctx, "/api/terminal-views/"+url.PathEscape(v.ID)+"/snapshot", &a)
		return a, err
	}, func(a answer, err error) {
		done := func() {
			delete(w.dv.returnWork, v.ID)
			resume()
			w.sync()
		}
		if err != nil {
			fail(err)
			done()
			return
		}
		if a.View.State != "returned" || a.View.Revision != v.Revision {
			done()
			return
		}
		var entries []*session
		var ws workspaceSnapshot
		if v.Workspace {
			if a.Workspace == nil {
				fail(errors.New("The transferred terminal workspace is unavailable."))
				done()
				return
			}
			ws = *a.Workspace
			entries, err = w.restoreWorkspace(ws, a.Sessions, a.View.Note, true)
		} else {
			s := w.sessions[v.SessionID]
			if s == nil && a.Session != nil {
				s = w.upsert(*a.Session)
			}
			if s == nil || a.Snapshot == nil {
				err = errors.New("The returning session is unavailable.")
			} else {
				s.busy, s.awaiting = true, true
				err = w.restore(s, *a.Snapshot)
				w.dv.feedAfter = min(w.dv.feedAfter, a.Snapshot.After)
				s.viewNote = a.View.Note
				entries = []*session{s}
			}
		}
		if err != nil {
			fail(err)
			done()
			return
		}
		rev := a.View.Revision
		app.Go(w.shell, func() (json.RawMessage, error) {
			var out struct {
				ViewState json.RawMessage `json:"viewState"`
			}
			err := w.post("/api/terminal-views/"+url.PathEscape(v.ID)+"/accept", map[string]any{"revision": rev}, &out)()
			return out.ViewState, err
		}, func(state json.RawMessage, err error) {
			if err != nil {
				fail(err)
				done()
				return
			}
			for _, s := range entries {
				s.awaiting, s.busy = false, false
				w.refit(s)
			}
			if len(state) > 0 {
				w.receiveViewState(state)
			} else {
				var keep []viewInfo
				for _, x := range w.dv.views.Views {
					if x.ID != v.ID {
						keep = append(keep, x)
					}
				}
				w.dv.views.Views = keep
				t := true
				for _, s := range entries {
					w.setOwner(s.info.ID, viewOwner{Revision: rev, Ready: &t})
				}
			}
			w.dv.err = ""
			if v.Workspace {
				w.applyDisplay(ws.Display)
				w.applyPanes(ws)
				w.shell.Toast("Terminal workspace reattached.", "success")
			} else if s := entries[0]; s != nil {
				inPane := false
				for i := 0; i < w.paneCount(); i++ {
					inPane = inPane || w.panes[i] == s.info.ID
				}
				if !inPane {
					for i := 0; i < w.paneCount(); i++ {
						if w.panes[i] == "" {
							w.paneFocus = i
							break
						}
					}
					w.showInPane(s.info.ID)
				}
			}
			done()
		})
	})
}

// moveWindow is moveTerminalWindow (the Detach / Reattach button).
func (w *Workspace) moveWindow() {
	s := w.current()
	if v := w.workspaceView(s); w.detached() || v != nil && v.State != "returned" {
		w.requestReattach(s)
		return
	}
	if !w.dv.views.Available || w.dv.moving || w.x == nil {
		return
	}
	entries := w.workspaceEntries()
	scope := len(entries) > 1 || len(w.sessions) > len(entries) || w.paneCount() > 1
	if !scope || len(entries) == 0 {
		w.detachWorkspace()
		return
	}
	reason := w.singleDetachReason(s)
	name := "No active session"
	if s != nil {
		name, _ = tabLabels(s.info)
	}
	detail := reason
	if detail == "" {
		detail = "Move this connection only. Other tabs and panes stay here."
	}
	var d *ui.Dialog
	one := ui.NewButton("Move session", "", ui.BtnDefault, func() { d.Close(); w.detachSession(s) })
	one.Disabled = reason != ""
	all := ui.NewButton("Move workspace", "", ui.BtnPrimary, func() { d.Close(); w.detachWorkspace() })
	n := len(entries)
	plural := "s"
	if n == 1 {
		plural = ""
	}
	card := func(title string, lines []string, b *ui.Button) ui.Widget {
		col := []ui.Widget{ui.Text(title, 12, ui.WeightBold, ui.ToneText)}
		for _, l := range lines {
			lb := ui.Text(l, 11, ui.WeightNormal, ui.ToneMuted)
			lb.Wrap = true
			col = append(col, lb)
		}
		text := ui.VBox(3, col...)
		text.Grow = 1
		row := ui.HBox(10, text, b)
		row.Align = ui.AlignCenter
		return boxed(ui.AxisRow, 0, func(x *ui.Ctx) ui.Style {
			return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Sym(10, 12)}
		}, row)
	}
	help := ui.Text("These windows remain linked. Use Reattach in the toolbar to return the existing connections.", 11, ui.WeightNormal, ui.ToneMuted)
	help.Wrap = true
	body := ui.VBox(10,
		card("Active session", []string{name, detail}, one),
		card("Whole workspace", []string{"Move this workspace, its layout, and " + strconv.Itoa(n) + " retained session" + plural + ". Empty panes and pending authentication can move too."}, all),
		help)
	body.Align = ui.AlignStretch
	d = ui.NewDialog("Move terminal to a linked window", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }))
	d.Wide = true
	d.Show(w.x)
}

// syncDetach is renderTerminalViewControls for the Detach button.
func (w *Workspace) syncDetach() {
	b := w.detach
	if b == nil {
		return
	}
	s := w.current()
	v := w.workspaceView(s)
	returning := w.detached() || v != nil && v.State != "returned"
	if returning {
		label := "Reattach session"
		if v != nil && v.Workspace || w.dv.workspace {
			label = "Reattach workspace"
		}
		switch {
		case w.dv.returning || s != nil && s.busy:
			label = "Returning..."
		case v != nil && v.State == "return_requested":
			label = "Return requested"
		}
		b.Label, b.Icon = label, "restore"
		b.Tooltip = "Return this existing session to the home window."
		if v != nil && v.Workspace || w.dv.workspace {
			b.Tooltip = "Return this linked workspace and its connections to the home window."
		}
		b.Disabled = w.shell.Engine == nil || w.dv.moving || s != nil && s.busy || w.dv.returning || w.detached() && !w.dv.ready || !w.detached() && v != nil && v.State == "return_requested"
	} else {
		b.Label, b.Icon = "Detach", "maximize"
		b.Tooltip = "Detached workspaces are available in the Windows application."
		if w.dv.views.Available {
			b.Tooltip = "Move this terminal workspace to its own linked window. When scopes differ, choose the active session or the whole workspace."
		}
		busy := false
		for _, e := range w.workspaceEntries() {
			busy = busy || e.busy
		}
		ws := false
		for _, x := range w.dv.views.Views {
			ws = ws || x.Workspace && x.State != "returned"
		}
		b.Disabled = !w.dv.views.Available || w.shell.Engine == nil || w.dv.moving || busy || ws
	}
	b.Text = b.Label
}

// ---- detached window ----

// initDetached is initDetachedTerminal.
func (w *Workspace) initDetached() {
	type answer struct {
		View      *viewInfo          `json:"view"`
		ViewState json.RawMessage    `json:"viewState"`
		Snapshot  *screenSnapshot    `json:"snapshot"`
		Session   *SessionInfo       `json:"session"`
		Workspace *workspaceSnapshot `json:"workspace"`
		Sessions  []SessionInfo      `json:"sessions"`
	}
	fail := func(err error) {
		w.dv.err = "The live terminal view could not be opened: " + err.Error()
		w.toast(w.dv.err)
		w.sync()
	}
	app.Go(w.shell, func() (answer, error) {
		var a answer
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := w.shell.Engine.Get(ctx, "/api/terminal-views/current", &a)
		return a, err
	}, func(a answer, err error) {
		if err != nil {
			fail(err)
			return
		}
		v := a.View
		if v == nil || v.ID != w.myViewID() {
			fail(errors.New("The detached view does not match this window."))
			return
		}
		w.dv.workspace, w.dv.sessionID = v.Workspace, v.SessionID
		w.applyViewMode()
		var entries []*session
		if w.dv.workspace {
			if len(a.ViewState) > 0 {
				w.receiveViewState(a.ViewState)
			} else {
				w.dv.views.Views = []viewInfo{*v}
				f := false
				for _, id := range v.SessionIDs {
					w.setOwner(id, viewOwner{ViewID: v.ID, Revision: v.Revision, Ready: &f})
				}
			}
			if a.Workspace == nil {
				fail(errors.New("The transferred terminal workspace is unavailable."))
				return
			}
			entries, err = w.restoreWorkspace(*a.Workspace, a.Sessions, "", false)
			if err != nil {
				fail(err)
				return
			}
			w.applyPanes(*a.Workspace)
		} else {
			if a.Session == nil || a.Session.ID != w.dv.sessionID || a.Snapshot == nil {
				fail(errors.New("The detached view does not match this session."))
				return
			}
			w.dv.views.Views = []viewInfo{*v}
			f := false
			w.setOwner(a.Session.ID, viewOwner{ViewID: v.ID, Revision: v.Revision, Ready: &f})
			info := *a.Session
			info.Cols, info.Rows = a.Snapshot.Cols, a.Snapshot.Rows
			s := w.upsert(info)
			if s == nil {
				fail(errors.New("The detached view does not match this session."))
				return
			}
			s.busy = true
			if err := w.restore(s, *a.Snapshot); err != nil {
				fail(err)
				return
			}
			w.dv.feedAfter = a.Snapshot.After
			entries = []*session{s}
			w.active = s.info.ID
			w.panes = [4]string{s.info.ID}
			w.paneFocus = 0
		}
		app.Go(w.shell, func() (answer, error) {
			var r answer
			err := w.post("/api/terminal-views/current/ready", map[string]any{}, &r)()
			return r, err
		}, func(r answer, err error) {
			if err != nil {
				fail(err)
				return
			}
			if len(r.ViewState) > 0 {
				w.receiveViewState(r.ViewState)
			} else {
				nv := *v
				if r.View != nil {
					nv = *r.View
				}
				w.dv.views.Views = []viewInfo{nv}
				t := true
				for _, s := range entries {
					w.setOwner(s.info.ID, viewOwner{ViewID: v.ID, Revision: nv.Revision, Ready: &t})
				}
			}
			w.dv.ready = true
			for _, s := range entries {
				s.busy = false
				w.refit(s)
			}
			if w.feed != nil {
				w.feed.Restart(w.dv.feedAfter)
			}
			w.startViews()
			w.sync()
		})
		w.sync()
	})
}

// checkpoint is checkpointDetachedTerminal / checkpointDetachedWorkspace:
// the engine keeps the display so a window that stops answering can be
// returned without losing it.
func (w *Workspace) checkpoint() {
	if !w.detached() || !w.dv.ready || w.dv.returning || w.dv.checkBusy || w.dv.moving || time.Since(w.dv.checkpointAt) < 5*time.Second {
		return
	}
	var body map[string]any
	var mark func()
	if w.dv.workspace {
		sig := w.workspaceSig()
		if sig == w.dv.wsSig {
			return
		}
		ws, err := w.captureWorkspace(w.workspaceEntries())
		if err != nil {
			return
		}
		body = map[string]any{"workspace": ws}
		mark = func() { w.dv.wsSig = sig }
	} else {
		s := w.sessions[w.dv.sessionID]
		if s == nil || s.snapRev == s.outRev {
			return
		}
		snap, err := w.capture(s)
		if err != nil {
			return
		}
		rev := s.outRev
		body = map[string]any{"snapshot": snap}
		mark = func() { s.snapRev = rev }
	}
	w.dv.checkBusy = true
	w.dv.checkpointAt = time.Now()
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.post("/api/terminal-views/current/checkpoint", body, nil)()
	}, func(_ struct{}, err error) {
		w.dv.checkBusy = false
		if err != nil {
			w.dv.err = "The live view checkpoint could not be updated: " + err.Error()
			if w.dv.workspace {
				w.dv.err = "The terminal workspace checkpoint could not be updated: " + err.Error()
			}
			w.sync()
			return
		}
		mark()
		if w.dv.err != "" && !w.dv.returning {
			w.dv.err = ""
			w.sync()
		}
	})
}

func (w *Workspace) workspaceSig() string {
	type part struct {
		ID, State, Prompt string
		Rev               uint64
	}
	var parts []part
	for _, s := range w.workspaceEntries() {
		p := part{ID: s.info.ID, State: s.info.State, Rev: s.outRev}
		if s.info.Prompt != nil {
			p.Prompt = s.info.Prompt.ID
		}
		parts = append(parts, p)
	}
	b, _ := json.Marshal([]any{w.displayPrefs(), w.panes, w.active, w.paneFocus, w.paneMax, parts})
	return string(b)
}

// returnDetached is returnDetachedTerminal / returnDetachedWorkspace.
func (w *Workspace) returnDetached() {
	if !w.detached() || w.dv.returning || w.dv.moving || w.dv.returned {
		return
	}
	if !w.dv.ready {
		w.shell.Toast("The detached terminal is still loading. Try again in a moment.", "")
		return
	}
	if w.dv.workspace && w.cform != nil && w.cform.busy {
		w.shell.Toast("The connection request is still being submitted. Reattach after it appears as a session.", "")
		return
	}
	entries := w.workspaceEntries()
	if !w.dv.workspace {
		entries = nil
		if s := w.sessions[w.dv.sessionID]; s != nil {
			entries = []*session{s}
		}
	}
	if len(entries) == 0 && !w.dv.workspace {
		return
	}
	failed := func(err error) {
		what := "The live session could not be returned: "
		if w.dv.workspace {
			what = "The terminal workspace could not be returned: "
		}
		w.dv.err = what + err.Error()
		w.dv.failed = true
		w.toast(w.dv.err)
	}
	for _, s := range entries {
		if err := w.settle(s); err != nil {
			failed(err)
			w.sync()
			return
		}
	}
	var body map[string]any
	if w.dv.workspace {
		ws, err := w.captureWorkspace(entries)
		if err != nil {
			failed(err)
			w.sync()
			return
		}
		body = map[string]any{"workspace": ws}
	} else {
		snap, err := w.capture(entries[0])
		if err != nil {
			failed(err)
			w.sync()
			return
		}
		body = map[string]any{"snapshot": snap}
	}
	w.dv.returning, w.dv.err = true, ""
	for _, s := range entries {
		s.busy = true
	}
	resume := w.pauseFeed()
	w.sync()
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.post("/api/terminal-views/current/reattach", body, nil)()
	}, func(_ struct{}, err error) {
		if err != nil {
			w.dv.returning = false
			for _, s := range entries {
				s.busy = false
			}
			resume()
			failed(err)
			w.sync()
			return
		}
		w.dv.returned = true
		if w.cform != nil {
			w.cform.clearSecrets()
		}
		if w.dv.workspace {
			w.dv.err = "This terminal workspace has returned to its home window."
		} else {
			for _, s := range entries {
				s.viewNote = "This live session has returned to its home workspace."
			}
		}
		w.sync()
		if w.shell.ForceClose != nil {
			w.shell.ForceClose()
		}
	})
}

// beforeClose returns the window's sessions before it closes (the page's
// closeApp: a detached window returns instead of quitting). A second close
// after a failed return lets the engine restore the last checkpoint.
func (w *Workspace) beforeClose() bool {
	if w.dv.returned || w.dv.failed || !w.dv.ready {
		return true
	}
	w.returnDetached()
	return false
}

// RegisterView builds a detached Terminal window.
func init() {
	app.RegisterView(app.ViewTerminal, func(s *app.Shell) ui.Widget { return NewWorkspace(s) })
}

// wanted reports a session this window lists: every session in the main
// window; in a detached window only the sessions assigned to it.
func (w *Workspace) wanted(id string) bool {
	if !w.detached() {
		return true
	}
	if !w.dv.workspace {
		return id != "" && id == w.dv.sessionID
	}
	if w.sessions[id] != nil || w.owner(id).ViewID == w.myViewID() {
		return true
	}
	for _, v := range w.dv.views.Views {
		if v.ID == w.myViewID() && v.holds(id) {
			return true
		}
	}
	return false
}

// applyViewMode is the page's DETACHED_TERMINAL chrome: a one-session
// window has no tabs, layout or pane heads, its sidebar shows Macros only
// and Settings shows the display settings.
func (w *Workspace) applyViewMode() {
	single := w.single()
	w.tabs.Hidden = single
	w.layoutSel.Hidden = single
	if w.layoutHelp != nil {
		w.layoutHelp.Hidden = single
	}
	if single {
		w.paneMax = -1
	}
	w.sync()
}

// placeholder is the notice a pane shows instead of a session's screen.
func (w *Workspace) placeholder(s *session) string {
	if s == nil || w.detached() {
		return ""
	}
	if s.awaiting || s.restoring {
		return "The existing terminal display is being restored. Its session and output are retained."
	}
	if w.remote(s) {
		label := "Reattach session"
		if v := w.viewFor(s.info.ID); v != nil && v.Workspace {
			label = "Reattach workspace"
		}
		return "This existing session is open in a linked window. Use " + label + " in the toolbar to return it here."
	}
	return ""
}

// displaySettings is detachedTerminalSettings.
func (w *Workspace) displaySettings() {
	if w.x == nil {
		return
	}
	cur := "dark"
	if w.x.Theme.Name == "light" {
		cur = "light"
	}
	theme := ui.NewSelect([]ui.Option{{Value: "dark", Text: "Dark"}, {Value: "light", Text: "Light"}}, cur, func(v string) {
		if v != cur && w.shell.OnTheme != nil {
			cur = v
			w.shell.OnTheme()
		}
	})
	theme.Label = "Color theme"
	theme.FixedW = 140
	desc := ui.Text("Choose the colors for this live terminal view.", 11, ui.WeightNormal, ui.ToneMuted)
	desc.Wrap = true
	text := ui.VBox(2, ui.Text("Appearance", 12, ui.WeightBold, ui.ToneText), desc)
	text.Grow = 1
	row := ui.HBox(12, text, theme)
	row.Align = ui.AlignCenter
	help := ui.Text("Closing this window returns its terminal workspace and connections to the home window. Use Disconnect to end a connection.", 11, ui.WeightNormal, ui.ToneMuted)
	help.Wrap = true
	body := ui.VBox(12, row, help)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	d = ui.NewDialog("Terminal display settings", body, ui.NewButton("Done", "", ui.BtnPrimary, func() { d.Close() }))
	d.Show(w.x)
}

func (w *Workspace) setOwner(id string, o viewOwner) {
	if w.dv.views.Owners == nil {
		w.dv.views.Owners = map[string]viewOwner{}
	}
	w.dv.views.Owners[id] = o
}
