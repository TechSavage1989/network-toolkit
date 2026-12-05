package editor

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	ui "networktoolkit/internal/nativeui"
)

// Tab drag-out as a file (editor-drag.js mode "file", tabFileSource): the
// tab's file icon drags the tab out of the window as a copy of its text,
// unsaved changes included, through the ordinary Explorer copy job of the
// engine (/api/explorer-transfer "document"). It never reorders or moves
// the tab and never writes the original.

// tabDragAPI is what the drag needs from the window: the engine's
// requests and the host's copy-only file drag.
type tabDragAPI struct {
	call func(ctx context.Context, method, path string, body, out any) error
	drag func(id string, done func(outcome string, err error))
}

// tabDrag is one icon drag, from its first 5 px to the end of its copy.
type tabDrag struct {
	doc       *Document
	name      string
	id        string
	held      bool // the button is still down
	ready     bool
	handed    bool
	discarded bool
}

var (
	reservedFile = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)
	shortcutFile = regexp.MustCompile(`(?i)\.(lnk|url)$`)
	tabFileExt   = regexp.MustCompile(`\.[^.]{1,16}$`)
)

// tabFileName is the page's tabFileName: the tab's name as a file name
// Explorer accepts.
func tabFileName(d *Document) string {
	name := ""
	if d.Path != "" {
		name = d.Name()
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.TrimRight(name, ". "))
	if name == "" {
		name = "Untitled.txt"
	}
	if reservedFile.MatchString(name) {
		name = "_" + name
	}
	if shortcutFile.MatchString(name) {
		name += ".txt"
	}
	// The page counts UTF-16 units; runes are close enough and never longer.
	if utf8.RuneCountInString(name) > 200 {
		ext := tabFileExt.FindString(name)
		r := []rune(strings.TrimSuffix(name, ext))
		name = string(r[:200-utf8.RuneCountInString(ext)]) + ext
	}
	return name
}

// enableTabDrag turns the tab icons into drag handles (only where the
// window can start Windows' file drag).
func (e *Editor) enableTabDrag(api tabDragAPI) {
	e.dragAPI = &api
	e.tabs.OnFileDrag = e.tabFileDragFor(0)
	if e.panes[1] != nil {
		e.panes[1].tabs.OnFileDrag = e.tabFileDragFor(1)
	}
}

func (e *Editor) tabFileDragFor(side int) func(x *ui.Ctx, i int, phase string) {
	if e.dragAPI == nil {
		return nil
	}
	return func(x *ui.Ctx, i int, phase string) {
		list := e.docsOf(side)
		switch phase {
		case "start":
			if i >= 0 && i < len(list) {
				e.startTabDrag(list[i])
			}
		case "end":
			e.endTabDrag()
		}
	}
}

// tabFileRefusal is tabFileSource's refusal, "" when the tab can be dragged.
func (e *Editor) tabFileRefusal(d *Document) string {
	switch {
	case e.indexOf(d) < 0 || d.moved:
		return "This tab is no longer open."
	case d.Loading || d.frozen || d.Lease == 0:
		return "Wait for " + d.Name() + " to finish opening."
	case d.Binary:
		return d.Name() + " is not a text file, so it cannot be dragged out as one."
	}
	return ""
}

func (e *Editor) startTabDrag(d *Document) {
	if e.tabDrag != nil {
		return
	}
	if why := e.tabFileRefusal(d); why != "" {
		e.setMessage(why, true)
		return
	}
	g := &tabDrag{doc: d, name: tabFileName(d), held: true}
	e.tabDrag = g
	e.setMessage("Preparing "+g.name+"…", false)
	// After the edits on their way (flush): the worker runs this once
	// every earlier request was answered, so d.rev is the shown revision.
	d.enqueue(func(ctx context.Context) func() {
		src := map[string]any{"name": g.name, "uid": d.UID, "lease": d.Lease, "revision": d.rev, "format": d.Format}
		return func() { go e.prepareTabFile(g, src) }
	})
}

// prepareTabFile asks for the copy job and waits until it is ready
// (prepareFile of the page).
func (e *Editor) prepareTabFile(g *tabDrag, src map[string]any) {
	api := e.dragAPI
	call := func(method, path string, body, out any) error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return api.call(ctx, method, path, body, out)
	}
	var job struct {
		ID      string `json:"id"`
		State   string `json:"state"`
		Message string `json:"message"`
	}
	err := call("POST", "/api/explorer-transfer", map[string]any{"action": "document", "document": src}, &job)
	if err == nil {
		id := job.ID
		e.post(func() { g.id = id })
		for n := 0; job.State != "ready"; n++ {
			if job.State != "" && job.State != "preparing" {
				err = errors.New(job.Message)
				if job.Message == "" {
					err = errors.New("The file could not be prepared.")
				}
				break
			}
			if e.tabDragGone(g) {
				break
			}
			wait := 25 * time.Millisecond
			if n >= 40 {
				wait = 100 * time.Millisecond
			}
			time.Sleep(wait)
			job.State = ""
			if err = call("GET", "/api/explorer-transfer?id="+url.QueryEscape(id), nil, &job); err != nil {
				break
			}
		}
	}
	e.post(func() {
		if err != nil {
			e.discardTabFile(g)
			e.finishTabDrag(g)
			e.setMessage(err.Error(), true)
			return
		}
		g.ready = true
		if !g.held || e.tabDrag != g {
			// Released before Windows took the drag: nothing is saved.
			e.discardTabFile(g)
			e.finishTabDrag(g)
			return
		}
		e.handTabFile(g)
	})
}

// tabDragGone reads from the worker side whether the gesture ended.
func (e *Editor) tabDragGone(g *tabDrag) bool {
	gone := make(chan bool, 1)
	e.post(func() { gone <- !g.held || e.tabDrag != g })
	select {
	case v := <-gone:
		return v
	case <-time.After(2 * time.Second):
		return false
	}
}

// handTabFile starts Windows' copy-only drag while the button is down.
func (e *Editor) handTabFile(g *tabDrag) {
	g.handed = true
	e.setMessage("Drop to save "+g.name+" · Esc cancels", false)
	e.dragAPI.drag(g.id, func(outcome string, err error) {
		switch {
		case err != nil:
			e.discardTabFile(g)
			e.finishTabDrag(g)
			e.setMessage(err.Error(), true)
		case outcome == "copied":
			e.watchTabFile(g)
		default:
			e.discardTabFile(g)
			e.finishTabDrag(g)
			e.setMessage("No file was saved. Drop the tab on the desktop, in a folder or on a page that accepts files.", false)
		}
	})
}

// watchTabFile follows the dropped copy to its end (watchFile).
func (e *Editor) watchTabFile(g *tabDrag) {
	api := e.dragAPI
	go func() {
		var s struct {
			State   string `json:"state"`
			Message string `json:"message"`
		}
		var err error
		for i := 0; i < 3000; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			s.State, s.Message = "", ""
			err = api.call(ctx, "GET", "/api/explorer-transfer?id="+url.QueryEscape(g.id), nil, &s)
			cancel()
			if err != nil || s.State == "finished" || s.State == "failed" || s.State == "cancelled" {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		e.post(func() {
			e.finishTabDrag(g)
			switch {
			case err != nil:
				e.setMessage(err.Error(), true)
			case s.State == "finished":
				e.setMessage("Saved a copy of "+g.name+" where you dropped it.", false)
			case s.State == "failed":
				msg := s.Message
				if msg == "" {
					msg = "Windows did not complete the copy."
				}
				e.setMessage(msg, true)
			case s.State == "cancelled":
				e.setMessage("No file was saved. Drop the tab on the desktop, in a folder or on a page that accepts files.", false)
			}
		})
	}()
}

// endTabDrag is the button's release.
func (e *Editor) endTabDrag() {
	g := e.tabDrag
	if g == nil {
		return
	}
	g.held = false
	if g.handed {
		return
	}
	// Before the copy was ready the preparation ends it when it answers.
	if g.ready {
		e.discardTabFile(g)
		e.finishTabDrag(g)
	}
	e.setMessage("", false)
}

func (e *Editor) finishTabDrag(g *tabDrag) {
	if e.tabDrag == g {
		e.tabDrag = nil
	}
}

// discardTabFile cancels the job (discardFile); its staged copy goes with it.
func (e *Editor) discardTabFile(g *tabDrag) {
	if g.id == "" || g.discarded {
		return
	}
	g.discarded = true
	api, id := e.dragAPI, g.id
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = api.call(ctx, "POST", "/api/explorer-transfer", map[string]any{"action": "cancel", "id": id}, nil)
	}()
}
