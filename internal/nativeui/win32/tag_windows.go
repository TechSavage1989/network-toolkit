//go:build windows

package win32

import (
	"fmt"
	"math"
	"strconv"
	"unsafe"

	"networktoolkit/internal/nativeui"
)

// Window tags let a Text Editor tab dragged with Alt find the editor window
// it was dropped on (editor-drag.js's cross-window path): each editor
// window keeps its engine's port and its editor view in two window
// properties, which another process of the app reads at the drop point.
// They name a window only; moving a document still goes through the
// engine's checked transfer.

var (
	pSetPropW        = user32.NewProc("SetPropW")
	pGetPropW        = user32.NewProc("GetPropW")
	pWindowFromPoint = user32.NewProc("WindowFromPoint")
	pGetAncestor     = user32.NewProc("GetAncestor")
	pClientToScreen  = user32.NewProc("ClientToScreen")
)

const (
	tagPortProp = "NetworkToolkit.EnginePort"
	tagViewProp = "NetworkToolkit.EditorView"
	tagMain     = 1
	tagViewBit  = 0x10000000
	gaRoot      = 2
)

// SetTag marks the window as an editor window of the engine at port: view
// "" is the main window, otherwise the detached editor view's id.
func (w *Window) SetTag(port int, view string) {
	value := uintptr(tagMain)
	if view != "" {
		if len(view) > 7 {
			view = view[:7]
		}
		n, err := strconv.ParseUint(view, 16, 32)
		if err != nil {
			return
		}
		value = uintptr(n) | tagViewBit
	}
	call(pSetPropW, w.hwnd, uintptr(unsafe.Pointer(u16(tagPortProp))), uintptr(port))
	call(pSetPropW, w.hwnd, uintptr(unsafe.Pointer(u16(tagViewProp))), value)
}

// TagAt reads the tag of the top-level window under client point p of this
// window: the engine port, "main" or the first 7 hex digits of an editor
// view id, and whether that window is this one. A window without a tag
// gives port 0.
func (w *Window) TagAt(p nativeui.Point) (port int, view string, self bool) {
	pt := point{int32(math.Round(p.X * w.scale)), int32(math.Round(p.Y * w.scale))}
	call(pClientToScreen, w.hwnd, ptr(&pt))
	packed := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32
	h := call(pWindowFromPoint, packed)
	if h == 0 {
		return 0, "", false
	}
	root := call(pGetAncestor, h, gaRoot)
	if root == 0 {
		root = h
	}
	port = int(call(pGetPropW, root, uintptr(unsafe.Pointer(u16(tagPortProp)))))
	v := call(pGetPropW, root, uintptr(unsafe.Pointer(u16(tagViewProp))))
	switch {
	case v == tagMain:
		view = "main"
	case v&tagViewBit != 0:
		view = fmt.Sprintf("%07x", v&^tagViewBit)
	}
	return port, view, root == w.hwnd
}
