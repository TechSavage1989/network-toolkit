package app

import (
	"context"
	"math"
	"net/url"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// TerminalRevision is the ownership revision of a Terminal session (set by
// the Terminal; 0 while sessions are not popped out), sent with a binding
// of kind "terminal".
var TerminalRevision func(sessionID string) uint64

// explorerOut is one drag of a file list's selection to Windows Explorer
// (remote-drag.js): after 5 px the job is registered ("direct": metadata
// only), and when the pointer leaves the window it is handed to Windows'
// copy-only drag. A drag that never left, or a list that changed, cancels
// the job.
type explorerOut struct {
	shell     *Shell
	from      ui.Point
	body      map[string]any
	valid     func() bool
	copied    func(id string)
	fail      func(msg string)
	started   bool
	handed    bool
	ready     bool
	waiting   bool
	discarded bool
	id        string
	err       error
}

func (d *explorerOut) move(at ui.Point) {
	if !d.started {
		if math.Hypot(at.X-d.from.X, at.Y-d.from.Y) < 5 {
			return
		}
		d.started = true
		d.register()
	}
	b := d.shell.Bounds
	outside := at.X < b.X || at.Y < b.Y || at.X >= b.Right() || at.Y >= b.Bottom()
	if outside && !d.handed {
		d.handed = true
		if d.ready {
			d.handoff()
		} else {
			d.waiting = true
		}
	}
}

// release ends the gesture: a drag that was never handed over is cancelled.
func (d *explorerOut) release() {
	if !d.handed {
		d.discard()
	}
}

func (d *explorerOut) register() {
	Go(d.shell, func() (string, error) {
		var out struct {
			ID string `json:"id"`
		}
		err := d.shell.Engine.Post(context.Background(), "/api/explorer-transfer", d.body, &out)
		return out.ID, err
	}, func(id string, err error) {
		d.id, d.err, d.ready = id, err, true
		if err == nil && !d.handed && !d.valid() {
			d.discard()
			return
		}
		if d.waiting {
			d.handoff()
		}
	})
}

func (d *explorerOut) handoff() {
	if d.err != nil || d.id == "" {
		if d.err != nil {
			d.fail(d.err.Error())
		}
		return
	}
	if !d.valid() {
		d.discard()
		return
	}
	id := d.id
	d.shell.DragToExplorer(id, func(outcome string, err error) {
		if err != nil {
			d.fail(err.Error())
			d.discard()
			return
		}
		if outcome == "copied" {
			d.copied(id)
			return
		}
		d.discard()
	})
}

func (d *explorerOut) discard() {
	if d.id == "" || d.discarded {
		return
	}
	d.discarded = true
	e, id := d.shell.Engine, d.id
	go e.Post(context.Background(), "/api/explorer-transfer", map[string]any{"action": "cancel", "id": id}, nil)
}

// explorerBinding is the selection's binding for a drag out, or nil where
// none is offered (FTP: remote-browser.js prepares SFTP copies only).
func (c *rbClient) explorerBinding(side string) map[string]any {
	if side == "local" {
		return map[string]any{"kind": "local"}
	}
	if c.k != "ssh" || !c.connected {
		return nil
	}
	if c.sessionID != "" {
		var rev uint64
		if TerminalRevision != nil {
			rev = TerminalRevision(c.sessionID)
		}
		return map[string]any{"kind": "terminal", "sessionId": c.sessionID, "revision": rev}
	}
	if c.connID == "" {
		return nil
	}
	return map[string]any{"kind": "sshConnection", "connectionId": c.connID}
}

// dragOut starts a drag of side's selection from at, or returns nil.
func (c *rbClient) dragOut(side string, at ui.Point) *explorerOut {
	s := c.page.shell
	if s == nil || !s.CanDragToExplorer() || c.busy {
		return nil
	}
	binding := c.explorerBinding(side)
	items := c.pane(side).chosen()
	if binding == nil || len(items) == 0 {
		return nil
	}
	var paths []string
	for _, e := range items {
		paths = append(paths, e.Path)
	}
	epoch, folder := c.epoch, c.pane(side).path
	return &explorerOut{shell: s, from: at,
		body:   map[string]any{"action": "direct", "binding": binding, "paths": paths},
		valid:  func() bool { return c.epoch == epoch && c.pane(side).path == folder && !c.busy },
		copied: func(id string) { c.watchExplorerCopy(id) },
		fail:   func(msg string) { c.setNote(msg, "error") },
	}
}

// watchExplorerCopy follows a dropped copy to its end in the activity.
func (c *rbClient) watchExplorerCopy(id string) {
	type state struct {
		State   string `json:"state"`
		Message string `json:"message"`
		Entries int    `json:"entries"`
		Bytes   int64  `json:"bytes"`
	}
	s := c.page.shell
	var poll func()
	poll = func() {
		Go(s, func() (state, error) {
			var st state
			ctx, cancel := c.ctx()
			defer cancel()
			err := s.Engine.Get(ctx, "/api/explorer-transfer?id="+url.QueryEscape(id), &st)
			return st, err
		}, func(st state, err error) {
			if err != nil {
				c.setNote("Windows Explorer copy: "+err.Error(), "error")
				return
			}
			switch st.State {
			case "finished", "failed", "cancelled":
				kind := map[string]string{"finished": "success", "failed": "error"}[st.State]
				if kind == "" {
					kind = "info"
				}
				msg := st.Message
				if msg == "" {
					msg = "Windows Explorer copy " + st.State + "."
				}
				c.log(msg, kind)
				c.setNote(msg, kind)
				return
			}
			msg := st.Message
			if msg == "" {
				msg = "Copying to Windows Explorer…"
			}
			c.setNote(msg+" · "+itoa(st.Entries)+" items · "+rbBytes(st.Bytes), "info")
			time.AfterFunc(400*time.Millisecond, func() { s.Post(poll) })
		})
	}
	poll()
}
