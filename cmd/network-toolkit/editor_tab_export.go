package main

// A Text Editor tab dragged out of the window as a file (owner request after
// v1.21.92: "drag a tab straight out of the text editor and have it become a
// saved doc to be placed anywhere"). The tab's current text, unsaved changes
// included, is written to a private copy in the same staging folders as an
// Explorer copy of SFTP or local files, and the native window offers that file
// to Windows with the existing copy-only drag (CF_HDROP with a real path, so
// Explorer, the desktop and browser upload boxes accept it). The original file
// and the document are never changed; the copy is removed when the drag ends.
//
// The page sends either the bytes of a page-held document, already encoded as
// its Save would write them, or the buffer of a disk-backed document it owns
// (uid, lease and revision), which is encoded here from one snapshot.
import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"networktoolkit/internal/editorbuffer"
)

// The largest page-held document the page encodes is 16 MiB, sent as Base64.
const explorerDocumentMaxData = 16 << 20
const explorerDocumentRequestBytes = explorerDocumentMaxData/3*4 + 64<<10

// A tab drag is armed within moments of being prepared.
const explorerDocumentLifetime = 2 * time.Minute

type explorerDocumentSource struct {
	Name     string              `json:"name"`
	Data     []byte              `json:"data,omitempty"`
	UID      string              `json:"uid,omitempty"`
	Lease    uint64              `json:"lease,omitempty"`
	Revision uint64              `json:"revision,omitempty"`
	Format   editorbuffer.Format `json:"format"`
}

var errExplorerDocumentGone = errors.New("This tab changed or moved before the file could be prepared. Drag it again.")

func (a *application) prepareDocumentExport(w http.ResponseWriter, r *http.Request, req explorerTransferRequest) {
	src := req.Document
	owner := explorerRequestOwner(r)
	if strings.HasPrefix(owner, terminalExplorerOwnerPrefix) {
		jsonError(w, 403, "Only a Text Editor window can drag its tabs out as files.")
		return
	}
	if src == nil || req.ID != "" || len(req.Paths) != 0 || req.Binding.Kind != "" || req.Gesture != 0 {
		jsonError(w, 400, "Invalid file copy request.")
		return
	}
	if err := validateExplorerDropName(src.Name); err != nil {
		jsonError(w, 400, "This tab's name cannot be used as a file name.")
		return
	}
	paged := src.UID == ""
	if paged && (src.Lease != 0 || src.Revision != 0 || src.Format != (editorbuffer.Format{})) || len(src.Data) > explorerDocumentMaxData || !paged && len(src.Data) != 0 {
		jsonError(w, 400, "Invalid file copy request.")
		return
	}
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	write := func(ctx context.Context, out io.Writer) (int64, error) {
		n, err := out.Write(src.Data)
		return int64(n), err
	}
	if !paged {
		encode, size, err := a.documentExportEncoder(ctx, owner, src)
		if err != nil {
			cancel()
			jsonError(w, 409, err.Error())
			return
		}
		if size > explorerExportMaxBytes {
			cancel()
			jsonError(w, 409, "Prepared copy exceeds 2 GiB.")
			return
		}
		write = encode
	}
	guard := a.localExplorerGuard(owner)
	j := &explorerTransferJob{id: randomHex(16), owner: owner, state: "preparing", names: []string{src.Name}, note: "Preparing " + src.Name + "…", cancel: cancel, expires: time.Now().Add(explorerDocumentLifetime)}
	j.valid = func() bool { return guard() && a.explorerCallerValid(owner) }
	if !a.addExplorerJob(j) {
		cancel()
		if !paged {
			// Release the snapshot the encoder holds.
			write(ctx, io.Discard)
		}
		jsonError(w, 409, "Finish or cancel the existing prepared copy first.")
		return
	}
	m := &a.explorerTransfers
	m.mu.Lock()
	response := exportJobStatus(j)
	m.mu.Unlock()
	go a.stageDocumentExport(ctx, j, src.Name, write)
	a.watchExplorerJob(ctx, j)
	jsonResponse(w, 202, response)
}

// documentExportEncoder takes one snapshot of a disk-backed document that this
// window owns at the revision the page shows. The returned function writes it
// in the document's format and always releases the snapshot.
func (a *application) documentExportEncoder(ctx context.Context, owner string, src *explorerDocumentSource) (func(context.Context, io.Writer) (int64, error), int64, error) {
	m := a.editorViews
	if m == nil || len(src.UID) > 128 {
		return nil, 0, errExplorerDocumentGone
	}
	m.mu.Lock()
	g := m.documents[src.UID]
	if !m.callerLocked(owner) || g == nil || g.owner != owner || g.lease != src.Lease || g.pending != "" || g.buffer == nil {
		m.mu.Unlock()
		return nil, 0, errExplorerDocumentGone
	}
	disk := g.buffer
	m.mu.Unlock()
	disk.mu.Lock()
	v, closed, loading, docCtx := disk.imported, disk.closed, disk.loading, disk.ctx
	disk.mu.Unlock()
	if closed || loading || v == nil {
		return nil, 0, errExplorerDocumentGone
	}
	if v.Binary {
		return nil, 0, errors.New("This tab is not a text file, so it cannot be dragged out as one. Its original file is unchanged.")
	}
	snapshot, err := v.Buffer.Snapshot()
	if err != nil {
		return nil, 0, errExplorerDocumentGone
	}
	if snapshot.Revision != src.Revision {
		snapshot.Close()
		return nil, 0, errExplorerDocumentGone
	}
	size, encode, err := snapshot.PrepareEncoding(ctx, src.Format, nil)
	if err != nil {
		snapshot.Close()
		return nil, 0, err
	}
	return func(ctx context.Context, out io.Writer) (int64, error) {
		defer snapshot.Close()
		if out == io.Discard {
			return 0, nil
		}
		if docCtx != nil {
			// Closing or reloading the document stops the copy.
			var stop context.CancelFunc
			ctx, stop = context.WithCancel(ctx)
			defer stop()
			defer context.AfterFunc(docCtx, stop)()
		}
		counter := &countingWriterTo{w: out}
		err := encode(ctx, counter)
		return counter.n, err
	}, size, nil
}

type countingWriterTo struct {
	w io.Writer
	n int64
}

func (c *countingWriterTo) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func (a *application) stageDocumentExport(ctx context.Context, j *explorerTransferJob, name string, write func(context.Context, io.Writer) (int64, error)) {
	stage, err := os.MkdirTemp("", "ntk-explorer-copy-")
	var written int64
	dest := ""
	if err == nil {
		dest = filepath.Join(stage, name)
		var out *os.File
		out, err = os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			written, err = write(ctx, out)
			if closeErr := out.Close(); err == nil {
				err = closeErr
			}
		} else {
			write(ctx, io.Discard)
		}
	} else {
		write(ctx, io.Discard)
	}
	m := &a.explorerTransfers
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && !j.valid() {
		err = errors.New("The editor window closed.")
	}
	if err != nil || m.jobs[j.id] != j || j.state != "preparing" {
		if stage != "" {
			os.RemoveAll(stage)
		}
		if j.state == "preparing" {
			j.state = "failed"
			j.note = "The file could not be prepared."
			if err != nil {
				j.note = "The file could not be prepared: " + err.Error()
			}
		}
		return
	}
	j.stage = stage
	j.paths = []string{dest}
	j.entries = 1
	j.bytes = written
	j.state = "ready"
	j.note = "Drop " + name + " on the desktop, in a folder or on a page."
}
