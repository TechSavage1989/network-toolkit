//go:build windows

// Package win32 hosts a nativeui interface in a Windows window. Shapes are
// drawn with GDI+ (antialiased), text with GDI and ClearType, into a
// back buffer that is copied to the window once per paint. It needs only
// what Windows 10 / Server 2016 ship: user32, gdi32, gdiplus and dwmapi.
package win32

import (
	"math"
	"path/filepath"
	"syscall"
	"unsafe"
)

// systemDLL loads a DLL from the System32 folder only, so a file of the same
// name beside the program can never be loaded instead.
func systemDLL(name string) *syscall.LazyDLL {
	buf := make([]uint16, 300)
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return syscall.NewLazyDLL(name)
	}
	return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(buf[:n]), name))
}

var (
	user32   = systemDLL("user32.dll")
	gdi32    = systemDLL("gdi32.dll")
	gdiplus  = systemDLL("gdiplus.dll")
	kernel32 = systemDLL("kernel32.dll")
	dwmapi   = systemDLL("dwmapi.dll")

	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pDestroyWindow           = user32.NewProc("DestroyWindow")
	pShowWindow              = user32.NewProc("ShowWindow")
	pUpdateWindow            = user32.NewProc("UpdateWindow")
	pGetMessageW             = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pPostMessageW            = user32.NewProc("PostMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pBeginPaint              = user32.NewProc("BeginPaint")
	pEndPaint                = user32.NewProc("EndPaint")
	pInvalidateRect          = user32.NewProc("InvalidateRect")
	pGetClientRect           = user32.NewProc("GetClientRect")
	pSetCapture              = user32.NewProc("SetCapture")
	pReleaseCapture          = user32.NewProc("ReleaseCapture")
	pTrackMouseEvent         = user32.NewProc("TrackMouseEvent")
	pLoadCursorW             = user32.NewProc("LoadCursorW")
	pSetCursor               = user32.NewProc("SetCursor")
	pSetTimer                = user32.NewProc("SetTimer")
	pKillTimer               = user32.NewProc("KillTimer")
	pGetKeyState             = user32.NewProc("GetKeyState")
	pScreenToClient          = user32.NewProc("ScreenToClient")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pGetDpiForWindow         = user32.NewProc("GetDpiForWindow")
	pSetWindowPos            = user32.NewProc("SetWindowPos")
	pOpenClipboard           = user32.NewProc("OpenClipboard")
	pCloseClipboard          = user32.NewProc("CloseClipboard")
	pEmptyClipboard          = user32.NewProc("EmptyClipboard")
	pGetClipboardData        = user32.NewProc("GetClipboardData")
	pSetClipboardData        = user32.NewProc("SetClipboardData")
	pGetDoubleClickTime      = user32.NewProc("GetDoubleClickTime")
	pSetWindowTextW          = user32.NewProc("SetWindowTextW")
	pLoadImageW              = user32.NewProc("LoadImageW")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pIsIconic                = user32.NewProc("IsIconic")
	pSetProcessDpiAwareCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	pGlobalAlloc             = kernel32.NewProc("GlobalAlloc")
	pGlobalLock              = kernel32.NewProc("GlobalLock")
	pGlobalUnlock            = kernel32.NewProc("GlobalUnlock")
	pGlobalFree              = kernel32.NewProc("GlobalFree")
	pDwmSetWindowAttribute   = dwmapi.NewProc("DwmSetWindowAttribute")
	pCreateCompatibleDC      = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection        = gdi32.NewProc("CreateDIBSection")
	pSelectObject            = gdi32.NewProc("SelectObject")
	pDeleteObject            = gdi32.NewProc("DeleteObject")
	pDeleteDC                = gdi32.NewProc("DeleteDC")
	pBitBlt                  = gdi32.NewProc("BitBlt")
	pCreateFontW             = gdi32.NewProc("CreateFontW")
	pSetTextColor            = gdi32.NewProc("SetTextColor")
	pSetBkMode               = gdi32.NewProc("SetBkMode")
	pExtTextOutW             = gdi32.NewProc("ExtTextOutW")
	pGetTextExtentPoint32W   = gdi32.NewProc("GetTextExtentPoint32W")
	pGetTextMetricsW         = gdi32.NewProc("GetTextMetricsW")
	pSaveDC                  = gdi32.NewProc("SaveDC")
	pRestoreDC               = gdi32.NewProc("RestoreDC")
	pIntersectClipRect       = gdi32.NewProc("IntersectClipRect")
	pGdiplusStartup          = gdiplus.NewProc("GdiplusStartup")
	pGdipCreateFromHDC       = gdiplus.NewProc("GdipCreateFromHDC")
	pGdipDeleteGraphics      = gdiplus.NewProc("GdipDeleteGraphics")
	pGdipSetSmoothingMode    = gdiplus.NewProc("GdipSetSmoothingMode")
	pGdipSetPixelOffsetMode  = gdiplus.NewProc("GdipSetPixelOffsetMode")
	pGdipCreateSolidFill     = gdiplus.NewProc("GdipCreateSolidFill")
	pGdipDeleteBrush         = gdiplus.NewProc("GdipDeleteBrush")
	pGdipFillRectangle       = gdiplus.NewProc("GdipFillRectangle")
	pGdipCreatePath          = gdiplus.NewProc("GdipCreatePath")
	pGdipDeletePath          = gdiplus.NewProc("GdipDeletePath")
	pGdipAddPathArc          = gdiplus.NewProc("GdipAddPathArc")
	pGdipAddPathLine2        = gdiplus.NewProc("GdipAddPathLine2")
	pGdipClosePathFigure     = gdiplus.NewProc("GdipClosePathFigure")
	pGdipStartPathFigure     = gdiplus.NewProc("GdipStartPathFigure")
	pGdipFillPath            = gdiplus.NewProc("GdipFillPath")
	pGdipDrawPath            = gdiplus.NewProc("GdipDrawPath")
	pGdipCreatePen1          = gdiplus.NewProc("GdipCreatePen1")
	pGdipDeletePen           = gdiplus.NewProc("GdipDeletePen")
	pGdipSetPenLineCap197819 = gdiplus.NewProc("GdipSetPenLineCap197819")
	pGdipSetPenLineJoin      = gdiplus.NewProc("GdipSetPenLineJoin")
	pGdipSetClipRect         = gdiplus.NewProc("GdipSetClipRect")
	pGdipResetClip           = gdiplus.NewProc("GdipResetClip")
	pGdipGetDC               = gdiplus.NewProc("GdipGetDC")
	pGdipReleaseDC           = gdiplus.NewProc("GdipReleaseDC")
)

// f32 passes a float to a flat API that takes a REAL (float32). On amd64 Go's
// Windows call path loads the first four arguments into XMM registers too,
// and stack arguments are read as their low 32 bits, so this is exact.
func f32(v float64) uintptr { return uintptr(math.Float32bits(float32(v))) }

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	private uint32
}

type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	reserved  [32]byte
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type textMetric struct {
	Height, Ascent, Descent, InternalLeading, ExternalLeading int32
	AveCharWidth, MaxCharWidth, Weight, Overhang              int32
	DigitizedAspectX, DigitizedAspectY                        int32
	FirstChar, LastChar, DefaultChar, BreakChar               uint16
	Italic, Underlined, StruckOut, PitchAndFamily, CharSet    byte
}

type minMaxInfo struct {
	Reserved, MaxSize, MaxPosition, MinTrackSize, MaxTrackSize point
}

type trackMouseEvent struct {
	Size      uint32
	Flags     uint32
	Track     uintptr
	HoverTime uint32
}

type gdiplusStartupInput struct {
	Version                  uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

type pointF struct{ X, Y float32 }

const (
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmKillFocus     = 0x0008
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmSetCursor     = 0x0020
	wmGetMinMaxInfo = 0x0024
	wmKeyDown       = 0x0100
	wmKeyUp         = 0x0101
	wmChar          = 0x0102
	wmSysKeyDown    = 0x0104
	wmSysKeyUp      = 0x0105
	wmTimer         = 0x0113
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmLButtonDbl    = 0x0203
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205
	wmMButtonDown   = 0x0207
	wmMButtonUp     = 0x0208
	wmMouseWheel    = 0x020A
	wmMouseLeave    = 0x02A3
	wmDpiChanged    = 0x02E0
	wmApp           = 0x8000

	wsOverlappedWindow = 0x00CF0000
	wsClipChildren     = 0x02000000
	cwUseDefault       = 0x80000000
	csDblClks          = 0x0008
	csHRedraw          = 0x0002
	csVRedraw          = 0x0001
	swShowNormal       = 1
	tmeLeave           = 0x00000002
	cfUnicodeText      = 13
	gmemMoveable       = 0x0002
	htClient           = 1
	vkShift            = 0x10
	vkControl          = 0x11
	vkMenu             = 0x12
	swpNoZOrder        = 0x0004
	swpNoActivate      = 0x0010

	idcArrow  = 32512
	idcIBeam  = 32513
	idcHand   = 32649
	idcSizeWE = 32644
	idcSizeNS = 32645
	idcNo     = 32648

	clearTypeQuality = 5
	transparentBk    = 1
	dibRGBColors     = 0
	srcCopy          = 0x00CC0020

	smoothingAntiAlias = 4
	pixelOffsetHalf    = 4
	unitPixel          = 2
	lineCapRound       = 2
	lineJoinRound      = 2
	combineReplace     = 0
	combineIntersect   = 1

	dwmwaUseImmersiveDarkMode = 20
)

func call(p *syscall.LazyProc, a ...uintptr) uintptr {
	r, _, _ := p.Call(a...)
	return r
}

func ptr[T any](v *T) uintptr { return uintptr(unsafe.Pointer(v)) }

// ptrOf turns an address Windows handed back (a locked global block, a
// message's lParam) into a pointer. The memory is not Go's, so it never moves.
func ptrOf(u uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&u)) }
