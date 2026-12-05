//go:build windows

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrNoExplorerDrag means no armed explorer-transfer job could be claimed:
// the button was released, the window is not in front, or nothing is armed.
var ErrNoExplorerDrag = errors.New("no file drag is ready")

// RunExplorerDrag is the native interface's half of the Explorer copy drag
// that runNativeFileDrag does for the page: it claims the armed
// /api/explorer-transfer job of this session (GET /native), acknowledges
// it ("start"), runs the same copy-only OLE drag of the staged files (or
// the deferred copy of a direct job) and reports the outcome ("finish").
// Call it on the window's thread while the left button is held. release
// runs just before the drag starts (the window lets its mouse capture go).
// The outcome is "copied", "cancelled" or "failed"; "" means nothing was
// dragged.
func RunExplorerDrag(ctx context.Context, hwnd uintptr, base, token string, release func()) (string, error) {
	endpoint := strings.TrimRight(base, "/") + "/api/explorer-transfer"
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") && !strings.HasPrefix(endpoint, "http://localhost:") && !strings.HasPrefix(endpoint, "http://[::1]:") {
		return "", errors.New("the file drag needs the local engine")
	}
	if !nativeFileDragHeld(hwnd) {
		return "", ErrNoExplorerDrag
	}
	client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/native", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Session-Token", token)
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		res.Body.Close()
		return "", ErrNoExplorerDrag
	}
	var job nativeFileDragJob
	d := json.NewDecoder(io.LimitReader(res.Body, 64<<10))
	d.DisallowUnknownFields()
	err = d.Decode(&job)
	res.Body.Close()
	if err != nil || !validNativeFileDrag(job) {
		return "", ErrNoExplorerDrag
	}
	if !nativeFileDragTransition(ctx, client, endpoint, token, job.ID, job.Gesture, "start", "") {
		return "", ErrNoExplorerDrag
	}
	finished := make(chan struct{})
	dragCtx, cancel := context.WithCancel(ctx)
	go monitorNativeFileDragLease(dragCtx, cancel, finished, client, endpoint, token, job.ID)
	outcome := "cancelled"
	var effect uint32
	if nativeFileDragHeld(hwnd) {
		if release != nil {
			release()
		}
		if job.Direct {
			effect, err = runNativeDeferredFileCopyDrag(dragCtx, hwnd, client, endpoint, token, job)
		} else {
			effect, err = runNativeFileCopyDrag(dragCtx, hwnd, job.Paths)
		}
		if err != nil {
			outcome = "failed"
		} else if effect&1 != 0 {
			outcome = "copied"
		}
	}
	close(finished)
	cancel()
	cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
	nativeFileDragTransition(cleanup, client, endpoint, token, job.ID, job.Gesture, "finish", outcome)
	stop()
	return outcome, err
}
