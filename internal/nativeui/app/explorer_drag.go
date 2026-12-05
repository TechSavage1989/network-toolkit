package app

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// ErrExplorerDragUnavailable means this window cannot drag files to
// Windows Explorer (not Windows, or no native host connected).
var ErrExplorerDragUnavailable = errors.New("dragging files to Windows Explorer is not available here")

// ExplorerDragHost runs the claimed copy drag on the window thread (the
// Windows host sets it to desktop.RunExplorerDrag, which lets the mouse
// capture go first; afterwards the host sends the widget its MouseUp). It
// returns "copied" or "cancelled", or "" when nothing was dragged.
type ExplorerDragHost func() (string, error)

var explorerGesture atomic.Uint64

// SetExplorerDrag connects the shell to the host's Explorer drag.
func (s *Shell) SetExplorerDrag(h ExplorerDragHost) { s.explorerDrag = h }

// CanDragToExplorer reports whether DragToExplorer can work in this window
// (pages leave out "Drag files to Windows Explorer" hints otherwise).
func (s *Shell) CanDragToExplorer() bool { return s.explorerDrag != nil && s.Engine != nil }

// DragToExplorer hands a prepared /api/explorer-transfer job (the id that
// "prepare", "direct" or "document" returned, once it is ready) to
// Windows' copy-only file drag, as the page does when the pointer leaves
// the window with the left button held: it arms the job for a new
// gesture, then the host claims it and runs the drag while the button is
// still down. Call it from the widget's MouseMove during its drag, once.
// done runs on the window thread with "copied" or "cancelled", or an
// error (the job is disarmed again when nothing was dragged).
func (s *Shell) DragToExplorer(id string, done func(outcome string, err error)) {
	if done == nil {
		done = func(string, error) {}
	}
	if !s.CanDragToExplorer() {
		done("", ErrExplorerDragUnavailable)
		return
	}
	gesture := explorerGesture.Add(1)
	if gesture > 1_000_000 {
		explorerGesture.Store(1)
		gesture = 1
	}
	call := func(action string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return s.Engine.Post(ctx, "/api/explorer-transfer", map[string]any{"action": action, "id": id, "gesture": gesture}, nil)
	}
	go func() {
		if err := call("arm"); err != nil {
			s.Post(func() { done("", err) })
			return
		}
		s.Post(func() {
			outcome, err := s.explorerDrag()
			if outcome == "" {
				go call("disarm")
			}
			done(outcome, err)
		})
	}()
}
