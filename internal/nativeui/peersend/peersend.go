// Package peersend is the receiving half of peer send (web/assets/peer-send.js)
// for the native windows: one poller per window asks the engine's
// /api/peer-send/inbox once a second, reports what can take text, hands a
// waiting request to the page of its kind and acknowledges the result.
//
// The main window receives both kinds through one inbox (its sessions as
// "targets", its documents as "documents"), so the Terminal and the Text
// Editor never poll on their own: each registers a Provider here.
// Only text travels; a Provider delivers it through the same code as a send
// inside one window and never replaces an open dialog.
package peersend

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"networktoolkit/internal/nativeui/app"
)

// Target is one destination another app may list (peerTarget).
type Target struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	Connected bool   `json:"connected,omitempty"`
	Unsaved   bool   `json:"unsaved,omitempty"`
	Busy      bool   `json:"busy,omitempty"`
	Active    bool   `json:"active,omitempty"`
}

// Request is a waiting request as the inbox hands it over. Raw is the whole
// object (a "documents" request carries more than text).
type Request struct {
	RequestID string `json:"requestId"`
	Text      string `json:"text"`
	// Session is the terminal session (kind "terminal").
	Session string `json:"session"`
	// Target is the document id or "new", Where "end", "cursor", "start",
	// "line" or "pick", Line the line for "line", Label the new document's
	// title (kind "editor").
	Target string          `json:"target"`
	Where  string          `json:"where"`
	Line   int             `json:"line"`
	Label  string          `json:"label"`
	Raw    json.RawMessage `json:"-"`
}

// Result is what the page did: OK with an Outcome ("sent", "review",
// "inserted", "pick", ...) or an Error the sender shows.
type Result struct {
	OK      bool
	Outcome string
	Error   string
	Items   json.RawMessage
}

// Provider is one page's part. Targets and Receive run on the window
// thread; Receive calls done exactly once.
type Provider struct {
	Targets func() []Target
	Receive func(req Request, done func(Result))
}

// Kinds.
const (
	Terminal  = "terminal"
	Editor    = "editor"
	Documents = "documents"
)

type receiver struct {
	sh        *app.Shell
	mode      string // "main", "terminal" or "editor"
	providers map[string]Provider
	started   bool
	wantMain  bool
	checking  bool
	polling   bool
	receiving bool
	reported  string
	stopped   bool
}

var (
	mu        sync.Mutex
	receivers = map[*app.Shell]*receiver{}
	// Interval is the inbox poll (peer-send.js: once a second).
	Interval = time.Second
)

func of(sh *app.Shell) *receiver {
	mu.Lock()
	defer mu.Unlock()
	r := receivers[sh]
	if r == nil {
		r = &receiver{sh: sh, providers: map[string]Provider{}}
		receivers[sh] = r
	}
	return r
}

// Register adds the page of kind (Terminal, Editor or Documents) to the
// window's receiver. Call it on the window thread.
func Register(sh *app.Shell, kind string, p Provider) {
	if sh == nil {
		return
	}
	r := of(sh)
	r.providers[kind] = p
	r.maybeStartMain()
}

// Start begins receiving: mode "terminal" or "editor" for a standalone app
// (peer-send.js start), "main" for the main window (startMain: only when
// its engine reports status.peerReceive). Later calls do nothing.
func Start(sh *app.Shell, mode string) {
	if sh == nil || sh.Engine == nil || mode != "main" && mode != Terminal && mode != Editor {
		return
	}
	r := of(sh)
	if r.started {
		return
	}
	r.started, r.mode = true, mode
	r.schedule()
}

// StartMain starts the main window's receiver once its engine reports
// status.peerReceive and both the Terminal and the Text Editor have
// registered: the main window answers for both kinds, so it never reports
// itself ready while one of them could not take the text. Call it on the
// window thread.
func StartMain(sh *app.Shell) {
	if sh == nil || sh.Engine == nil {
		return
	}
	r := of(sh)
	r.wantMain = true
	r.maybeStartMain()
}

func (r *receiver) maybeStartMain() {
	if !r.wantMain || r.started || r.checking || r.providers[Terminal].Receive == nil || r.providers[Editor].Receive == nil {
		return
	}
	r.checking = true
	sh := r.sh
	app.Go(sh, func() (bool, error) {
		var st struct {
			PeerReceive bool `json:"peerReceive"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := sh.Engine.Get(ctx, "/api/status", &st)
		return st.PeerReceive, err
	}, func(ok bool, err error) {
		r.checking = false
		if err == nil && ok && !r.stopped {
			Start(sh, "main")
		}
	})
}

// Stop ends receiving (the window closes). Call it on the window thread.
func Stop(sh *app.Shell) {
	mu.Lock()
	r := receivers[sh]
	delete(receivers, sh)
	mu.Unlock()
	if r != nil {
		r.stopped = true
	}
}

func (r *receiver) schedule() {
	time.AfterFunc(Interval, func() { r.sh.Post(r.poll) })
}

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	typePattern = regexp.MustCompile(`^[a-z0-9-]{0,24}$`)
)

// clip is peer-send.js clip(): control characters become spaces.
func clip(s string, limit int) string {
	s = strings.Map(func(c rune) rune {
		if c < 0x20 || c >= 0x7f && c <= 0x9f {
			return ' '
		}
		return c
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit])
	}
	return s
}

func (r *receiver) list(kind string, limit int) []Target {
	p, ok := r.providers[kind]
	out := []Target{}
	if !ok || p.Targets == nil {
		return out
	}
	for _, t := range p.Targets() {
		if !idPattern.MatchString(t.ID) {
			continue
		}
		t.Name = clip(t.Name, 160)
		if !typePattern.MatchString(t.Type) {
			t.Type = ""
		}
		out = append(out, t)
		if len(out) == limit {
			break
		}
	}
	return out
}

// reportBody is peer-send.js reportBody().
func (r *receiver) reportBody() map[string]any {
	if r.mode == "main" {
		return map[string]any{"targets": r.list(Terminal, 64), "documents": r.list(Editor, 200)}
	}
	limit := 64
	if r.mode == Editor {
		limit = 200
	}
	return map[string]any{"targets": r.list(r.mode, limit)}
}

func (r *receiver) call(method, route string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if method == "GET" {
		return r.sh.Engine.Get(ctx, "/api/peer-send/"+route, out)
	}
	return r.sh.Engine.Post(ctx, "/api/peer-send/"+route, body, out)
}

type inbox struct {
	Request json.RawMessage `json:"request"`
	Report  *bool           `json:"report"`
	Kind    string          `json:"kind"`
}

func (r *receiver) poll() {
	if r.stopped {
		return
	}
	defer r.schedule()
	if r.polling || r.receiving {
		return
	}
	r.polling = true
	app.Go(r.sh, func() (inbox, error) {
		var in inbox
		err := r.call("GET", "inbox", nil, &in)
		return in, err
	}, func(in inbox, err error) {
		r.polling = false
		if err != nil || r.stopped {
			return
		}
		// An engine with peer send always answers with a "report" flag.
		if in.Report != nil {
			body := r.reportBody()
			raw, _ := json.Marshal(body)
			if *in.Report || r.reported == "" || string(raw) != r.reported {
				sent := string(raw)
				app.Go(r.sh, func() (struct{}, error) { return struct{}{}, r.call("POST", "report", body, nil) }, func(_ struct{}, err error) {
					if err == nil {
						r.reported = sent
					}
				})
			}
		}
		if len(in.Request) > 0 && string(in.Request) != "null" {
			r.receive(in.Request, in.Kind)
		}
	})
}

// receive is peer-send.js receive(): a standalone app takes its own kind
// (and the Text Editor documents); the main window is told the kind.
func (r *receiver) receive(raw json.RawMessage, kind string) {
	var req Request
	if json.Unmarshal(raw, &req) != nil || req.RequestID == "" {
		return
	}
	req.Raw = raw
	own := r.mode
	if r.mode == "main" {
		own = ""
		if kind == Terminal || kind == Editor {
			own = kind
		}
	}
	if kind == Documents {
		own = ""
		if r.mode == Editor {
			own = Documents
		}
	}
	r.receiving = true
	finished := false
	done := func(res Result) {
		if finished {
			return
		}
		finished = true
		body := map[string]any{"requestId": req.RequestID, "ok": false}
		if res.OK {
			body["ok"], body["outcome"] = true, res.Outcome
			if len(res.Items) > 0 {
				body["items"] = res.Items
			}
		} else {
			msg := res.Error
			if msg == "" {
				msg = "The text was not accepted."
			}
			if r := []rune(msg); len(r) > 280 {
				msg = string(r[:280])
			}
			body["error"] = msg
		}
		app.Go(r.sh, func() (struct{}, error) { return struct{}{}, r.call("POST", "ack", body, nil) }, func(struct{}, error) {
			r.receiving = false
		})
	}
	p, ok := r.providers[own]
	if !ok || p.Receive == nil {
		done(Result{Error: name(r.mode) + " cannot take the text right now."})
		return
	}
	func() {
		defer func() {
			if v := recover(); v != nil {
				done(Result{Error: "The text could not be delivered."})
			}
		}()
		p.Receive(req, done)
	}()
}

func name(mode string) string {
	switch mode {
	case Terminal:
		return "Network Toolkit Terminal"
	case Editor:
		return "Network Toolkit Text Editor"
	}
	return "Network Toolkit"
}
