// Package editor is the native Text Editor: the page of web/assets/file-editor.js
// and its parts (Find window, Document Map and List, comparison, text tools)
// drawn with internal/nativeui. Every document is held by the engine as a
// disk-backed buffer (editor_disk.go); the view keeps one page of lines around
// what is shown, so a file of any size stays responsive (AGENTS.md, Text
// Editor scalability). The engine stays the only place that searches, edits,
// encodes and saves, through the same routes and checks as the web page.
package editor

import (
	"context"
	"fmt"
	"net/url"

	"networktoolkit/internal/nativeui/engine"
)

// Metadata is editorbuffer.Metadata as the route returns it.
type Metadata struct {
	Revision uint64 `json:"revision"`
	Units    int64  `json:"units"`
	Bytes    int64  `json:"bytes"`
	Lines    int64  `json:"lines"`
	Dirty    bool   `json:"dirty"`
	CanUndo  bool   `json:"canUndo"`
	CanRedo  bool   `json:"canRedo"`
}

// Window is a stretch of the document (editorbuffer.Window).
type Window struct {
	Metadata
	Start     int64  `json:"start"`
	Text      string `json:"text"`
	Line      int64  `json:"line"`
	Column    int64  `json:"column"`
	LineUnits int64  `json:"lineUnits"`
}

// Format is how a document is written (editorbuffer.Format).
type Format struct {
	Encoding string `json:"encoding"`
	BOM      bool   `json:"bom"`
	EOL      string `json:"eol"`
}

// Status is the buffer's "status" answer.
type Status struct {
	Loading    bool     `json:"loading"`
	BytesRead  int64    `json:"bytesRead"`
	Metadata   Metadata `json:"metadata"`
	Format     Format   `json:"format"`
	Hash       string   `json:"hash"`
	Path       string   `json:"path"`
	NewLineEOL string   `json:"newLineEol"`
}

// Binding is the document's file access (editorBinding).
type Binding struct {
	Kind string `json:"kind"`
	// SessionID and Revision name an SSH terminal's session (kind
	// "terminal"): the engine reads and writes the file through it.
	SessionID string `json:"sessionId,omitempty"`
	Revision  uint64 `json:"revision,omitempty"`
	// ConnectionID names the File Transfer page's SFTP connection (kind
	// "sshConnection").
	ConnectionID string `json:"connectionId,omitempty"`
}

// Identity is the editorDocumentSnapshot of a document being opened: a disk
// buffer starts from an empty identity (openDiskDocument).
type Identity struct {
	ID       string   `json:"id"`
	UID      string   `json:"uid"`
	Path     string   `json:"path"`
	Source   string   `json:"source"`
	Binding  Binding  `json:"binding"`
	Encoding string   `json:"encoding"`
	EOL      string   `json:"eol"`
	SavedEOL string   `json:"savedEol"`
	SavedEnc string   `json:"savedEncoding"`
	BOM      bool     `json:"bom"`
	Untitled bool     `json:"untitled"`
	Language string   `json:"language"`
	Undo     []string `json:"undo"`
	Redo     []string `json:"redo"`
}

// Request is the buffer route's body (editorDiskRequest); only the fields
// the native editor sends.
type Request struct {
	RequestID string  `json:"requestId,omitempty"`
	Lease     uint64  `json:"lease"`
	Action    string  `json:"action"`
	Revision  uint64  `json:"revision"`
	Start     int64   `json:"start"`
	Line      *int64  `json:"line,omitempty"`
	Limit     int     `json:"limit,omitempty"`
	Align     bool    `json:"align,omitempty"`
	From      int64   `json:"from"`
	To        int64   `json:"to"`
	Text      string  `json:"text"`
	Path      string  `json:"path,omitempty"`
	Overwrite bool    `json:"overwrite,omitempty"`
	Format    *Format `json:"format,omitempty"`
	// Size is the columns of a Document Map sample (action map).
	Size int64 `json:"size,omitempty"`
	// A text tool (editor_text_tools.go): its id and options, and the job
	// of tool-status and tool-cancel.
	Tool    string       `json:"tool,omitempty"`
	Options *ToolOptions `json:"options,omitempty"`
	Job     string       `json:"job,omitempty"`

	// The Find window (editor_find.go): its search, the searched range, the
	// position Find Next starts at, wrap-around, the kind of a background
	// search, the replacement and the separator of Copy Marked Text.
	Search    *Search      `json:"search,omitempty"`
	Within    *[2]int64    `json:"within,omitempty"`
	At        int64        `json:"at"`
	Backwards bool         `json:"backwards,omitempty"`
	Wrap      bool         `json:"wrap,omitempty"`
	Kind      string       `json:"kind,omitempty"`
	Replace   string       `json:"replacement,omitempty"`
	Separator string       `json:"separator,omitempty"`
	Marks     []MarkSearch `json:"marks,omitempty"`
	// Remote is an FTP document's connection settings (requestPayload of
	// the browser), sent afresh with save and reload.
	Remote map[string]any `json:"remote,omitempty"`
}

// Search is editorbuffer.Search: what the Find window looks for.
type Search struct {
	Query     string `json:"query"`
	Regex     bool   `json:"regex"`
	MatchCase bool   `json:"matchCase"`
	WholeWord bool   `json:"wholeWord"`
	DotAll    bool   `json:"dotAll"`
}

// MarkSearch is one mark of Copy Marked Text: its search and range.
type MarkSearch struct {
	Search Search    `json:"search"`
	Within *[2]int64 `json:"within"`
}

// Match is the answer of "find" (editorbuffer.Match).
type Match struct {
	Revision uint64 `json:"revision"`
	Found    bool   `json:"found"`
	From     int64  `json:"from"`
	To       int64  `json:"to"`
	Line     int64  `json:"line"`
	Wrapped  bool   `json:"wrapped"`
}

// Hit is one match of "find-matches".
type Hit struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
	Line int64 `json:"line"`
}

// Row is one row of a Find All result (editorbuffer.Row).
type Row struct {
	Line     int64      `json:"line"`
	Start    int64      `json:"start"`
	Text     string     `json:"text"`
	CutStart bool       `json:"cutStart"`
	CutEnd   bool       `json:"cutEnd"`
	Hits     [][2]int64 `json:"hits"`
}

// FindRequest is the body of /api/editor-views/find: the search history and
// the background searches' status, rows and cancel.
type FindRequest struct {
	Action string  `json:"action"`
	Job    string  `json:"job,omitempty"`
	Start  int64   `json:"start,omitempty"`
	Limit  int     `json:"limit,omitempty"`
	List   string  `json:"list,omitempty"`
	Value  string  `json:"value,omitempty"`
	Search *Search `json:"search,omitempty"`
}

// JobState is a background search's state, and its answer once done.
type JobState struct {
	Job      string    `json:"job"`
	Kind     string    `json:"kind"`
	State    string    `json:"state"` // running, done or failed
	Progress float64   `json:"progress"`
	Error    string    `json:"error"`
	Revision uint64    `json:"revision"`
	Rows     int64     `json:"rows"`
	Hits     int64     `json:"hits"`
	Count    int64     `json:"count"`
	Lines    []int64   `json:"lines"`
	More     bool      `json:"more"`
	Text     string    `json:"text"`
	Metadata *Metadata `json:"metadata"`
	From     int64     `json:"from"`
	To       int64     `json:"to"`
	Items    []Row     `json:"items"`
}

// SaveResult is the answer of "save".
type SaveResult struct {
	Metadata Metadata `json:"metadata"`
	Hash     string   `json:"hash"`
	Path     string   `json:"path"`
}

// Backend reaches the engine's editor routes. Tests give an in-memory one.
type Backend interface {
	// Open asks the engine to open a disk buffer for id (mode "" reads
	// id.Path, "draft" starts an empty document) and returns its lease.
	Open(ctx context.Context, id Identity, mode string, remote map[string]any) (uint64, error)
	// Buffer sends one action to the document's buffer route.
	Buffer(ctx context.Context, uid string, req Request, out any) error
	// Release gives the document back (closing its buffer).
	Release(ctx context.Context, uid string, lease uint64) error
	// Find reaches /api/editor-views/find (history, pattern checks and the
	// background searches' status, rows, cancel and release).
	Find(ctx context.Context, req FindRequest, out any) error
	// Compare reaches /api/editor-views/buffers/compare (the comparison of
	// two disk buffers: start, status, locate, page, map, cancel).
	Compare(ctx context.Context, req CompareRequest, out any) error
	// Views reaches the window ownership routes of /api/editor-views (the
	// state, transfers, accept, cancel and complete).
	Views(ctx context.Context, method, path string, body, out any) error
}

// EngineBackend is the Backend over the engine's HTTP routes.
type EngineBackend struct{ Client *engine.Client }

func (b EngineBackend) Open(ctx context.Context, id Identity, mode string, remote map[string]any) (uint64, error) {
	var out struct {
		Lease uint64 `json:"lease"`
	}
	body := map[string]any{"document": id}
	if mode != "" {
		body["mode"] = mode
	}
	if remote != nil {
		body["remote"] = remote
	}
	if err := b.Client.Post(ctx, "/api/editor-views/buffers/open", body, &out); err != nil {
		return 0, err
	}
	if out.Lease == 0 {
		return 0, fmt.Errorf("the engine did not open the document")
	}
	return out.Lease, nil
}

func (b EngineBackend) Buffer(ctx context.Context, uid string, req Request, out any) error {
	return b.Client.Post(ctx, "/api/editor-views/documents/"+url.PathEscape(uid)+"/buffer", req, out)
}

func (b EngineBackend) Release(ctx context.Context, uid string, lease uint64) error {
	return b.Client.Post(ctx, "/api/editor-views/documents/"+url.PathEscape(uid)+"/release", map[string]any{"lease": lease}, nil)
}

func (b EngineBackend) Find(ctx context.Context, req FindRequest, out any) error {
	return b.Client.Post(ctx, "/api/editor-views/find", req, out)
}

func (b EngineBackend) Compare(ctx context.Context, req CompareRequest, out any) error {
	return b.Client.Post(ctx, "/api/editor-views/buffers/compare", req, out)
}

// Views reaches /api/editor-views<path>.
func (b EngineBackend) Views(ctx context.Context, method, path string, body, out any) error {
	return b.Client.Do(ctx, method, "/api/editor-views"+path, body, out)
}
