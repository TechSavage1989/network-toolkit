package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"networktoolkit/internal/nativeui/engine"
)

// SessionInfo is the engine's description of a session (terminal.SessionInfo).
type SessionInfo struct {
	ID                     string  `json:"id"`
	WorkingDirectory       string  `json:"workingDirectory,omitempty"`
	Elevated               bool    `json:"elevated,omitempty"`
	ProfileID              string  `json:"profileId,omitempty"`
	LineEnding             string  `json:"lineEnding,omitempty"`
	Type                   string  `json:"type"`
	Label                  string  `json:"label"`
	ManualName             string  `json:"manualName,omitempty"`
	NameRevision           uint64  `json:"nameRevision"`
	NameExplicit           bool    `json:"nameExplicit"`
	LabelSource            string  `json:"labelSource,omitempty"`
	Host                   string  `json:"host,omitempty"`
	Port                   int     `json:"port,omitempty"`
	Username               string  `json:"username,omitempty"`
	SSHCompatibility       string  `json:"sshCompatibility,omitempty"`
	SSHAutoContinueNotices bool    `json:"sshAutoContinueNotices"`
	SerialPort             string  `json:"serialPort,omitempty"`
	State                  string  `json:"state"`
	CreatedAt              string  `json:"createdAt"`
	UpdatedAt              string  `json:"updatedAt"`
	Cols                   int     `json:"cols"`
	Rows                   int     `json:"rows"`
	BytesReceived          uint64  `json:"bytesReceived"`
	BytesSent              uint64  `json:"bytesSent"`
	Error                  string  `json:"error,omitempty"`
	ErrorCode              string  `json:"errorCode,omitempty"`
	Prompt                 *Prompt `json:"prompt,omitempty"`
}

// Prompt is a question the engine asks during sign-in (host key trust,
// keyboard-interactive, sign-in notices).
type Prompt struct {
	ID                   string        `json:"id"`
	Kind                 string        `json:"kind"`
	Title                string        `json:"title"`
	ServerName           string        `json:"serverName,omitempty"`
	Message              string        `json:"message"`
	Host                 string        `json:"host,omitempty"`
	Port                 int           `json:"port,omitempty"`
	Algorithm            string        `json:"algorithm,omitempty"`
	Fingerprint          string        `json:"fingerprint,omitempty"`
	PreviousFingerprints []string      `json:"previousFingerprints,omitempty"`
	Changed              bool          `json:"changed,omitempty"`
	Fields               []PromptField `json:"fields,omitempty"`
	Actions              []string      `json:"actions"`
}

// PromptReply is POST /api/terminals/{id}/respond.
type PromptReply struct {
	PromptID    string   `json:"promptId"`
	Action      string   `json:"action"`
	Answers     []string `json:"answers,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// PromptField is one question of a keyboard-interactive prompt.
type PromptField struct {
	Label string `json:"label"`
	Echo  bool   `json:"echo"`
}

// Event is one entry of the event feed.
type Event struct {
	Seq       uint64       `json:"seq"`
	SessionID string       `json:"sessionId"`
	Type      string       `json:"type"`
	Data      []byte       `json:"data,omitempty"`
	Message   string       `json:"message,omitempty"`
	Session   *SessionInfo `json:"session,omitempty"`
}

// Batch is GET /api/terminals/events.
type Batch struct {
	Events   []Event         `json:"events"`
	Next     uint64          `json:"next"`
	Oldest   uint64          `json:"oldest"`
	Lost     bool            `json:"lost"`
	Reset    bool            `json:"reset"`
	Sessions []SessionInfo   `json:"sessions"`
	View     json.RawMessage `json:"viewState"`
}

// Feed long-polls the engine's terminal events, as pollTerminalFeed does,
// and hands each batch to the window thread.
type Feed struct {
	engine *engine.Client
	post   func(func())
	stop   context.CancelFunc
	// gen counts starts (window thread): a batch read by an earlier loop
	// is dropped, so output is never applied twice after a rewind.
	gen int
	// OnBatch runs on the window thread.
	OnBatch func(b *Batch)
	// OnError runs on the window thread with "" when the feed recovers.
	OnError func(msg string)
}

// NewFeed makes a feed; Start begins polling.
func NewFeed(e *engine.Client, post func(func())) *Feed { return &Feed{engine: e, post: post} }

// Start polls from the beginning until Stop.
func (f *Feed) Start() { f.StartAt(0) }

// StartAt polls the events after seq until Stop.
func (f *Feed) StartAt(after uint64) {
	if f.stop != nil || f.engine == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.stop = cancel
	f.gen++
	go f.loop(ctx, f.gen, after)
}

// Stop ends polling; batches already read are dropped.
func (f *Feed) Stop() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
		f.gen++
	}
}

// Restart polls again from the events after seq (rewindTerminalFeed).
func (f *Feed) Restart(after uint64) {
	f.Stop()
	f.StartAt(after)
}

func (f *Feed) loop(ctx context.Context, gen int, after uint64) {
	failed := false
	for ctx.Err() == nil {
		var b Batch
		rc, err := f.engine.Stream(ctx, "GET", "/api/terminals/events?after="+strconv.FormatUint(after, 10)+"&wait=15000", nil)
		if err == nil {
			err = json.NewDecoder(rc).Decode(&b)
			rc.Close()
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			failed = true
			msg := "Terminal output connection interrupted: " + err.Error() + " Reconnecting..."
			f.post(func() {
				if f.gen == gen && f.OnError != nil {
					f.OnError(msg)
				}
			})
			select {
			case <-time.After(1500 * time.Millisecond):
			case <-ctx.Done():
				return
			}
			continue
		}
		if b.Next > 0 {
			after = b.Next
		}
		recovered := failed
		failed = false
		batch := b
		f.post(func() {
			if f.gen != gen {
				return
			}
			if recovered && f.OnError != nil {
				f.OnError("")
			}
			if f.OnBatch != nil {
				f.OnBatch(&batch)
			}
		})
	}
}

// Input queues bytes for one session and sends them in order in chunks of
// 16 KiB, as enqueueTerminalInput/drainTerminalInput do: at most 1 MiB is
// queued, a failed send keeps the rest for Retry.
type Input struct {
	engine  *engine.Client
	post    func(func())
	id      string
	chunks  []inputChunk
	bytes   int
	sending bool
	// Err is the last send failure; input waits until Retry.
	Err error
	// OnChange runs on the window thread when queue state changes.
	OnChange func()
	// Rev is the session's ownership revision (API.Rev), read on the
	// window thread when a send starts.
	Rev func(id string) uint64
}

type inputChunk struct {
	data   []byte
	origin string
}

// MaxQueuedInput is the page's 1 MiB local limit.
const MaxQueuedInput = 1 << 20

// ErrInputFull is returned when the queue would pass MaxQueuedInput.
var ErrInputFull = errors.New("That input was not queued because it exceeds the 1 MiB local limit. Wait for pending input, then send a smaller amount.")

// NewInput makes the queue for session id.
func NewInput(e *engine.Client, post func(func()), id string) *Input {
	return &Input{engine: e, post: post, id: id}
}

// Queued is the number of bytes waiting.
func (in *Input) Queued() int { return in.bytes }

// Send queues data (origin "user", "pager", "paste", "reply").
func (in *Input) Send(data []byte, origin string) error {
	if len(data) == 0 {
		return nil
	}
	if len(data) > MaxQueuedInput || in.bytes+len(data) > MaxQueuedInput {
		return ErrInputFull
	}
	for i := 0; i < len(data); i += 16384 {
		end := min(i+16384, len(data))
		in.chunks = append(in.chunks, inputChunk{append([]byte(nil), data[i:end]...), origin})
	}
	in.bytes += len(data)
	in.drain()
	return nil
}

// Retry sends what a failure left queued.
func (in *Input) Retry() {
	in.Err = nil
	in.drain()
}

// Drop forgets queued input (session closed).
func (in *Input) Drop() {
	in.chunks, in.bytes, in.Err = nil, 0, nil
}

func (in *Input) drain() {
	if in.sending || in.Err != nil || len(in.chunks) == 0 || in.engine == nil {
		return
	}
	in.sending = true
	// Merge consecutive chunks of the same origin up to 16 KiB.
	first := in.chunks[0]
	data := append([]byte(nil), first.data...)
	n := 1
	for n < len(in.chunks) && in.chunks[n].origin == first.origin && len(data)+len(in.chunks[n].data) <= 16384 {
		data = append(data, in.chunks[n].data...)
		n++
	}
	body := map[string]any{"data": data}
	if first.origin == "pager" {
		body["origin"] = "pager"
	}
	ctx := ownedCtx(context.Background(), in.Rev, in.id)
	go func() {
		err := in.engine.Post(ctx, "/api/terminals/"+in.id+"/input", body, nil)
		in.post(func() {
			in.sending = false
			if err != nil {
				in.Err = fmt.Errorf("Terminal input was not sent: %w", err)
			} else {
				in.chunks = in.chunks[n:]
				in.bytes -= len(data)
			}
			if in.OnChange != nil {
				in.OnChange()
			}
			in.drain()
		})
	}()
}

// API is the engine's terminal routes. Rev is terminalSessionRevision: the
// session's ownership revision, sent as X-Terminal-Revision with every
// change to a session (the page's api() does this for input, resize,
// control, respond, disconnect, reconnect, rename and remove), so a request
// from a window that no longer owns the session is refused.
type API struct {
	E   *engine.Client
	Rev func(id string) uint64
}

// ownedCtx adds the session's ownership revision to ctx.
func ownedCtx(ctx context.Context, rev func(string) uint64, id string) context.Context {
	if rev == nil {
		return ctx
	}
	return engine.WithHeader(ctx, "X-Terminal-Revision", strconv.FormatUint(rev(id), 10))
}

func (a API) owned(ctx context.Context, id string) context.Context { return ownedCtx(ctx, a.Rev, id) }

func (a API) path(id, action string) string {
	if action == "" {
		return "/api/terminals/" + id
	}
	return "/api/terminals/" + id + "/" + action
}

// Connect opens a session (POST /api/terminals).
func (a API) Connect(ctx context.Context, req map[string]any) (SessionInfo, error) {
	var out struct {
		Session SessionInfo `json:"session"`
	}
	err := a.E.Post(ctx, "/api/terminals", req, &out)
	return out.Session, err
}

// List returns the sessions (GET /api/terminals).
func (a API) List(ctx context.Context) ([]SessionInfo, error) {
	var out struct {
		Sessions []SessionInfo `json:"sessions"`
	}
	err := a.E.Get(ctx, "/api/terminals", &out)
	return out.Sessions, err
}

func (a API) Resize(ctx context.Context, id string, cols, rows int) error {
	return a.E.Post(a.owned(ctx, id), a.path(id, "resize"), map[string]int{"cols": cols, "rows": rows}, nil)
}
func (a API) Disconnect(ctx context.Context, id string) error {
	return a.E.Post(a.owned(ctx, id), a.path(id, "disconnect"), map[string]any{}, nil)
}
func (a API) Reconnect(ctx context.Context, id string) (SessionInfo, error) {
	var out struct {
		Session SessionInfo `json:"session"`
	}
	err := a.E.Post(a.owned(ctx, id), a.path(id, "reconnect"), map[string]any{}, &out)
	return out.Session, err
}
func (a API) Remove(ctx context.Context, id string) error {
	return a.E.Do(a.owned(ctx, id), "DELETE", a.path(id, ""), nil, nil)
}
func (a API) Respond(ctx context.Context, id string, body PromptReply) error {
	return a.E.Post(a.owned(ctx, id), a.path(id, "respond"), body, nil)
}
func (a API) Control(ctx context.Context, id string, body map[string]any) error {
	return a.E.Post(a.owned(ctx, id), a.path(id, "control"), body, nil)
}
func (a API) Rename(ctx context.Context, id, label string, clear bool) error {
	return a.E.Post(a.owned(ctx, id), a.path(id, "rename"), map[string]any{"label": label, "clear": clear}, nil)
}
func (a API) LineEnding(ctx context.Context, id, ending string) error {
	return a.E.Post(ctx, a.path(id, "line-ending"), map[string]any{"lineEnding": ending}, nil)
}
