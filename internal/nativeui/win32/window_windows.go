//go:build windows

package win32

import (
	"errors"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"networktoolkit/internal/nativeui"
)

// Options configure a window.
type Options struct {
	Title string
	// Width and Height are the first client size in DIPs.
	Width, Height float64
	// MinWidth and MinHeight are the smallest client size in DIPs (main 960×600).
	MinWidth, MinHeight float64
	// Dark gives the title bar the dark look (Windows 10 2004 and later honour it).
	Dark bool
	// IconResource names the program's icon group (1-based ordinal), 0 for none.
	IconResource int
	// OnClose decides whether a close request closes the window.
	OnClose func() bool
	// Ready runs on the UI thread once the window exists.
	Ready func(w *Window)
}

// Window is one top-level window that hosts a nativeui.UI. All methods except
// Post must be called on the window's thread.
type Window struct {
	hwnd    uintptr
	UI      *nativeui.UI
	opts    Options
	scale   float64
	paint   *canvas
	measure *canvas
	back    struct {
		dc, bmp, old uintptr
		bits         unsafe.Pointer
		w, h         int32
	}
	timers    map[uintptr]func()
	nextTimer uintptr
	cursor    nativeui.Cursor
	tracking  bool
	buttons   int
	lastClick struct {
		at     time.Time
		pos    nativeui.Point
		button int
		count  int
	}
	highSurrogate uint16
	mu            sync.Mutex
	posted        []func()
}

var (
	windowsMu  sync.Mutex
	windowsBy  = map[uintptr]*Window{}
	creating   *Window
	classOnce  sync.Once
	classErr   error
	gdipOnce   sync.Once
	gdipErr    error
	className  = u16("NetworkToolkitNativeWindow")
	wndProcPtr = syscall.NewCallback(wndProc)
)

func startGDIPlus() error {
	gdipOnce.Do(func() {
		var token uintptr
		in := gdiplusStartupInput{Version: 1}
		if r := call(pGdiplusStartup, ptr(&token), ptr(&in), 0); r != 0 {
			gdipErr = errors.New("GDI+ could not start")
		}
	})
	return gdipErr
}

func register() error {
	classOnce.Do(func() {
		inst := call(pGetModuleHandleW, 0)
		wc := wndClassEx{
			Size:      uint32(unsafe.Sizeof(wndClassEx{})),
			Style:     csHRedraw | csVRedraw,
			WndProc:   wndProcPtr,
			Instance:  inst,
			Cursor:    call(pLoadCursorW, 0, idcArrow),
			ClassName: className,
		}
		if call(pRegisterClassExW, ptr(&wc)) == 0 {
			classErr = errors.New("the window class could not be registered")
		}
	})
	return classErr
}

// EnableDPIAwareness makes the process per-monitor DPI aware (v2 where
// Windows has it). The program's manifest normally does this already.
func EnableDPIAwareness() {
	if pSetProcessDpiAwareCtx.Find() == nil {
		call(pSetProcessDpiAwareCtx, ^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
}

// Run creates the window and runs its message loop until it is destroyed.
// root is the interface; theme its first theme. It locks the OS thread.
func Run(opts Options, theme nativeui.Theme, root nativeui.Widget) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := startGDIPlus(); err != nil {
		return err
	}
	if err := register(); err != nil {
		return err
	}
	w := &Window{opts: opts, scale: 1, timers: map[uintptr]func(){}, nextTimer: 1}
	w.paint = newCanvas(1)
	w.measure = newCanvas(1)
	w.measure.dc = call(pCreateCompatibleDC, 0)
	w.UI = nativeui.NewUI(theme, w, root)
	inst := call(pGetModuleHandleW, 0)
	windowsMu.Lock()
	creating = w
	windowsMu.Unlock()
	hwnd := call(pCreateWindowExW, 0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(u16(opts.Title))),
		wsOverlappedWindow|wsClipChildren, cwUseDefault, cwUseDefault, cwUseDefault, cwUseDefault, 0, 0, inst, 0)
	windowsMu.Lock()
	creating = nil
	windowsMu.Unlock()
	if hwnd == 0 {
		return errors.New("the window could not be created")
	}
	w.setDPI(w.dpi())
	if opts.Width > 0 && opts.Height > 0 {
		w.sizeClient(opts.Width, opts.Height)
	}
	if opts.IconResource > 0 {
		for _, big := range []uintptr{1, 0} {
			sz := uintptr(32)
			if big == 0 {
				sz = 16
			}
			if ic := call(pLoadImageW, inst, uintptr(opts.IconResource), 1 /* IMAGE_ICON */, sz, sz, 0); ic != 0 {
				call(pPostMessageW, hwnd, 0x0080 /* WM_SETICON */, big, ic)
			}
		}
	}
	w.SetDark(opts.Dark)
	call(pShowWindow, hwnd, swShowNormal)
	call(pUpdateWindow, hwnd)
	if opts.Ready != nil {
		opts.Ready(w)
	}
	var m msg
	for {
		r := int32(call(pGetMessageW, ptr(&m), 0, 0, 0))
		if r <= 0 {
			break
		}
		call(pTranslateMessage, ptr(&m))
		call(pDispatchMessageW, ptr(&m))
	}
	return nil
}

func (w *Window) dpi() uint32 {
	if pGetDpiForWindow.Find() == nil {
		if d := uint32(call(pGetDpiForWindow, w.hwnd)); d > 0 {
			return d
		}
	}
	return 96
}

func (w *Window) setDPI(dpi uint32) {
	w.scale = float64(dpi) / 96
	w.paint.setScale(w.scale)
	w.measure.setScale(w.scale)
}

// Scale is the current DIP-to-pixel factor.
func (w *Window) Scale() float64 { return w.scale }

// HWND is the native handle.
func (w *Window) HWND() uintptr { return w.hwnd }

func (w *Window) sizeClient(cw, ch float64) {
	var cr, wr rect
	call(pGetClientRect, w.hwnd, ptr(&cr))
	getWindowRect(w.hwnd, &wr)
	fw := (wr.Right - wr.Left) - (cr.Right - cr.Left)
	fh := (wr.Bottom - wr.Top) - (cr.Bottom - cr.Top)
	call(pSetWindowPos, w.hwnd, 0, 0, 0, uintptr(int32(math.Round(cw*w.scale))+fw), uintptr(int32(math.Round(ch*w.scale))+fh), swpNoZOrder|swpNoActivate|0x0002 /* SWP_NOMOVE */)
}

var pGetWindowRect = user32.NewProc("GetWindowRect")

func getWindowRect(h uintptr, r *rect) { call(pGetWindowRect, h, ptr(r)) }

// SetTitle changes the window title.
func (w *Window) SetTitle(s string) {
	call(pSetWindowTextW, w.hwnd, uintptr(unsafe.Pointer(u16(s))))
}

// SetDark switches the title bar between the light and dark look.
func (w *Window) SetDark(dark bool) {
	if pDwmSetWindowAttribute.Find() != nil {
		return
	}
	v := int32(0)
	if dark {
		v = 1
	}
	call(pDwmSetWindowAttribute, w.hwnd, dwmwaUseImmersiveDarkMode, ptr(&v), 4)
}

// Post runs fn on the window thread soon. Safe from any goroutine.
func (w *Window) Post(fn func()) {
	w.mu.Lock()
	w.posted = append(w.posted, fn)
	w.mu.Unlock()
	call(pPostMessageW, w.hwnd, wmApp, 0, 0)
}

func (w *Window) runPosted() {
	w.mu.Lock()
	fns := w.posted
	w.posted = nil
	w.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	w.Invalidate()
}

// Host implementation.

func (w *Window) Invalidate() { call(pInvalidateRect, w.hwnd, 0, 0) }

func (w *Window) SetCursor(c nativeui.Cursor) {
	w.cursor = c
	call(pSetCursor, cursorHandle(c))
}

func cursorHandle(c nativeui.Cursor) uintptr {
	id := uintptr(idcArrow)
	switch c {
	case nativeui.CursorHand:
		id = idcHand
	case nativeui.CursorText:
		id = idcIBeam
	case nativeui.CursorResizeEW:
		id = idcSizeWE
	case nativeui.CursorResizeNS:
		id = idcSizeNS
	case nativeui.CursorNotAllowed:
		id = idcNo
	case nativeui.CursorMove:
		id = 32646 // IDC_SIZEALL
	case nativeui.CursorCross:
		id = 32515 // IDC_CROSS
	}
	return call(pLoadCursorW, 0, id)
}

func (w *Window) ClipboardText() (string, bool) {
	if call(pOpenClipboard, w.hwnd) == 0 {
		return "", false
	}
	defer call(pCloseClipboard)
	h := call(pGetClipboardData, cfUnicodeText)
	if h == 0 {
		return "", false
	}
	p := call(pGlobalLock, h)
	if p == 0 {
		return "", false
	}
	defer call(pGlobalUnlock, h)
	var n int
	for *(*uint16)(unsafe.Add(ptrOf(p), 2*n)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(ptrOf(p)), n)), true
}

func (w *Window) SetClipboardText(s string) bool {
	u := syscall.StringToUTF16(s)
	if call(pOpenClipboard, w.hwnd) == 0 {
		return false
	}
	defer call(pCloseClipboard)
	call(pEmptyClipboard)
	h := call(pGlobalAlloc, gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	p := call(pGlobalLock, h)
	if p == 0 {
		call(pGlobalFree, h)
		return false
	}
	copy(unsafe.Slice((*uint16)(ptrOf(p)), len(u)), u)
	call(pGlobalUnlock, h)
	if call(pSetClipboardData, cfUnicodeText, h) == 0 {
		call(pGlobalFree, h)
		return false
	}
	return true
}

func (w *Window) After(d time.Duration, fn func()) func() {
	id := w.nextTimer
	w.nextTimer++
	w.timers[id] = fn
	ms := d.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	call(pSetTimer, w.hwnd, id, uintptr(ms), 0)
	return func() {
		if _, ok := w.timers[id]; ok {
			delete(w.timers, id)
			call(pKillTimer, w.hwnd, id)
		}
	}
}

func (w *Window) Measurer() nativeui.Canvas { return w.measure }

func (w *Window) Close() { call(pPostMessageW, w.hwnd, wmClose, 0, 0) }

// Back buffer.

func (w *Window) ensureBack(cw, ch int32) {
	if cw < 1 {
		cw = 1
	}
	if ch < 1 {
		ch = 1
	}
	if w.back.dc != 0 && w.back.w == cw && w.back.h == ch {
		return
	}
	w.freeBack()
	w.back.dc = call(pCreateCompatibleDC, 0)
	bi := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: cw, Height: -ch, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	w.back.bmp = call(pCreateDIBSection, w.back.dc, ptr(&bi), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	w.back.old = call(pSelectObject, w.back.dc, w.back.bmp)
	w.back.bits, w.back.w, w.back.h = bits, cw, ch
}

func (w *Window) freeBack() {
	if w.back.dc == 0 {
		return
	}
	call(pSelectObject, w.back.dc, w.back.old)
	call(pDeleteObject, w.back.bmp)
	call(pDeleteDC, w.back.dc)
	w.back.dc, w.back.bmp, w.back.bits = 0, 0, nil
}

func (w *Window) onPaint() {
	var ps paintStruct
	hdc := call(pBeginPaint, w.hwnd, ptr(&ps))
	defer call(pEndPaint, w.hwnd, ptr(&ps))
	var cr rect
	call(pGetClientRect, w.hwnd, ptr(&cr))
	w.ensureBack(cr.Right, cr.Bottom)
	c := w.paint
	if c.dc != w.back.dc {
		// Fonts belong to no DC, but metrics were read on the old one: keep them.
		c.dc = w.back.dc
	}
	c.bits, c.w, c.h = w.back.bits, w.back.w, w.back.h
	c.begin()
	w.UI.Layout()
	w.UI.Paint(c)
	c.end()
	call(pBitBlt, hdc, 0, 0, uintptr(w.back.w), uintptr(w.back.h), w.back.dc, 0, 0, srcCopy)
}

// Input.

func mods() nativeui.Mods {
	var m nativeui.Mods
	if int16(call(pGetKeyState, vkShift)) < 0 {
		m |= nativeui.ModShift
	}
	if int16(call(pGetKeyState, vkControl)) < 0 {
		m |= nativeui.ModCtrl
	}
	if int16(call(pGetKeyState, vkMenu)) < 0 {
		m |= nativeui.ModAlt
	}
	return m
}

func (w *Window) pos(lp uintptr) nativeui.Point {
	x, y := int16(lp&0xFFFF), int16((lp>>16)&0xFFFF)
	return nativeui.Point{X: float64(x) / w.scale, Y: float64(y) / w.scale}
}

func (w *Window) mouseDown(button int, p nativeui.Point) {
	now := time.Now()
	lc := &w.lastClick
	if lc.button == button && now.Sub(lc.at) <= time.Duration(call(pGetDoubleClickTime))*time.Millisecond &&
		math.Abs(p.X-lc.pos.X) <= 4 && math.Abs(p.Y-lc.pos.Y) <= 4 {
		lc.count++
	} else {
		lc.count = 1
	}
	lc.at, lc.pos, lc.button = now, p, button
	if w.buttons == 0 {
		call(pSetCapture, w.hwnd)
	}
	w.buttons |= 1 << button
	w.UI.Dispatch(&nativeui.Event{Kind: nativeui.MouseDown, Pos: p, Button: button, Clicks: lc.count, Mods: mods(), Time: now})
}

func (w *Window) mouseUp(button int, p nativeui.Point) {
	w.buttons &^= 1 << button
	if w.buttons == 0 {
		call(pReleaseCapture)
	}
	w.UI.Dispatch(&nativeui.Event{Kind: nativeui.MouseUp, Pos: p, Button: button, Clicks: w.lastClick.count, Mods: mods(), Time: time.Now()})
}

// ReleasePointer lets the mouse capture go, so a modal loop such as OLE's
// DoDragDrop can take the gesture over.
func (w *Window) ReleasePointer() { call(pReleaseCapture) }

// EndPointer ends the interface's own press after another loop took the
// gesture: the release went there, so every held button gets its MouseUp
// at the pointer's position.
func (w *Window) EndPointer() {
	var pt struct{ X, Y int32 }
	call(pGetCursorPos, ptr(&pt))
	call(pScreenToClient, w.hwnd, ptr(&pt))
	p := nativeui.Point{X: float64(pt.X) / w.scale, Y: float64(pt.Y) / w.scale}
	for b := 1; b <= 3; b++ {
		if w.buttons&(1<<b) != 0 {
			w.buttons &^= 1 << b
			w.UI.Dispatch(&nativeui.Event{Kind: nativeui.MouseUp, Pos: p, Button: b, Mods: mods(), Time: time.Now()})
		}
	}
	w.buttons = 0
	w.Invalidate()
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	windowsMu.Lock()
	w := windowsBy[hwnd]
	if w == nil && creating != nil {
		w = creating
		w.hwnd = hwnd
		windowsBy[hwnd] = w
	}
	windowsMu.Unlock()
	if w == nil {
		return call(pDefWindowProcW, hwnd, uintptr(m), wp, lp)
	}
	switch m {
	case wmPaint:
		w.onPaint()
		return 0
	case wmEraseBkgnd:
		return 1
	case wmSize:
		cw, ch := float64(lp&0xFFFF), float64((lp>>16)&0xFFFF)
		w.UI.Resize(nativeui.Size{W: cw / w.scale, H: ch / w.scale})
		w.Invalidate()
		return 0
	case wmDpiChanged:
		w.setDPI(uint32(wp & 0xFFFF))
		r := (*rect)(ptrOf(lp))
		call(pSetWindowPos, hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoZOrder|swpNoActivate)
		w.Invalidate()
		return 0
	case wmGetMinMaxInfo:
		if w.opts.MinWidth > 0 && w.hwnd != 0 {
			mm := (*minMaxInfo)(ptrOf(lp))
			var cr, wr rect
			call(pGetClientRect, hwnd, ptr(&cr))
			getWindowRect(hwnd, &wr)
			fw := (wr.Right - wr.Left) - (cr.Right - cr.Left)
			fh := (wr.Bottom - wr.Top) - (cr.Bottom - cr.Top)
			mm.MinTrackSize = point{int32(math.Round(w.opts.MinWidth*w.scale)) + fw, int32(math.Round(w.opts.MinHeight*w.scale)) + fh}
		}
		return 0
	case wmSetCursor:
		if lp&0xFFFF == htClient {
			call(pSetCursor, cursorHandle(w.cursor))
			return 1
		}
	case wmMouseMove:
		if !w.tracking {
			t := trackMouseEvent{Size: uint32(unsafe.Sizeof(trackMouseEvent{})), Flags: tmeLeave, Track: hwnd}
			call(pTrackMouseEvent, ptr(&t))
			w.tracking = true
		}
		w.UI.Dispatch(&nativeui.Event{Kind: nativeui.MouseMove, Pos: w.pos(lp), Mods: mods(), Time: time.Now()})
		return 0
	case wmMouseLeave:
		w.tracking = false
		if w.buttons == 0 {
			w.UI.Dispatch(&nativeui.Event{Kind: nativeui.MouseLeave})
		}
		return 0
	case wmLButtonDown, wmLButtonDbl:
		w.mouseDown(nativeui.ButtonLeft, w.pos(lp))
		return 0
	case wmRButtonDown:
		w.mouseDown(nativeui.ButtonRight, w.pos(lp))
		return 0
	case wmMButtonDown:
		w.mouseDown(nativeui.ButtonMiddle, w.pos(lp))
		return 0
	case wmLButtonUp:
		w.mouseUp(nativeui.ButtonLeft, w.pos(lp))
		return 0
	case wmRButtonUp:
		w.mouseUp(nativeui.ButtonRight, w.pos(lp))
		return 0
	case wmMButtonUp:
		w.mouseUp(nativeui.ButtonMiddle, w.pos(lp))
		return 0
	case wmMouseWheel:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		call(pScreenToClient, hwnd, ptr(&pt))
		delta := float64(int16((wp>>16)&0xFFFF)) / 120
		w.UI.Dispatch(&nativeui.Event{Kind: nativeui.MouseWheel, Pos: nativeui.Point{X: float64(pt.X) / w.scale, Y: float64(pt.Y) / w.scale}, Wheel: delta, Mods: mods()})
		return 0
	case wmKeyDown, wmSysKeyDown:
		w.UI.Dispatch(&nativeui.Event{Kind: nativeui.KeyDown, Key: nativeui.Key(wp), Mods: mods(), Time: time.Now()})
		if m == wmSysKeyDown && (wp == 0x73 /* F4 */ || wp == 0x20) {
			break // Alt+F4 and the system menu keep their Windows meaning.
		}
		return 0
	case wmKeyUp, wmSysKeyUp:
		w.UI.Dispatch(&nativeui.Event{Kind: nativeui.KeyUp, Key: nativeui.Key(wp), Mods: mods()})
		if m == wmSysKeyUp {
			break
		}
		return 0
	case wmChar:
		u := uint16(wp)
		switch {
		case u >= 0xD800 && u < 0xDC00:
			w.highSurrogate = u
			return 0
		case u >= 0xDC00 && u < 0xE000:
			if w.highSurrogate != 0 {
				r := (rune(w.highSurrogate)-0xD800)<<10 + (rune(u) - 0xDC00) + 0x10000
				w.highSurrogate = 0
				w.UI.Dispatch(&nativeui.Event{Kind: nativeui.Char, Rune: r, Mods: mods()})
			}
			return 0
		case u < 32 || u == 127:
			return 0 // control characters arrive as KeyDown
		}
		w.UI.Dispatch(&nativeui.Event{Kind: nativeui.Char, Rune: rune(u), Mods: mods()})
		return 0
	case wmSetFocus, wmKillFocus:
		w.Invalidate()
		return 0
	case wmTimer:
		if fn, ok := w.timers[wp]; ok {
			delete(w.timers, wp)
			call(pKillTimer, hwnd, wp)
			fn()
			w.Invalidate()
		}
		return 0
	case wmApp:
		w.runPosted()
		return 0
	case wmClose:
		if w.opts.OnClose == nil || w.opts.OnClose() {
			call(pDestroyWindow, hwnd)
		}
		return 0
	case wmDestroy:
		w.freeBack()
		w.paint.dropFonts()
		w.measure.dropFonts()
		windowsMu.Lock()
		delete(windowsBy, hwnd)
		windowsMu.Unlock()
		call(pPostQuitMessage, 0)
		return 0
	}
	return call(pDefWindowProcW, hwnd, uintptr(m), wp, lp)
}

// Raise restores a minimized window and asks Windows to bring it to the
// front (the owner engine allowed this process first; otherwise Windows
// flashes the taskbar button instead).
func (w *Window) Raise() {
	if r, _, _ := pIsIconic.Call(w.hwnd); r != 0 {
		call(pShowWindow, w.hwnd, 9) // SW_RESTORE
	}
	call(pSetForegroundWindow, w.hwnd)
}
