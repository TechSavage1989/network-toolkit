//go:build windows

package desktop

import (
	"math"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	windowScaleTimer    = 1005
	windowScaleInterval = 1000 // ms between reads of the page's chosen size
)

// ZoomFactor reads ICoreWebView2Controller::get_ZoomFactor (slot 7).
func (w *WebView) ZoomFactor() (float64, bool) {
	if w == nil || w.closed || w.controller == 0 {
		return 0, false
	}
	var value float64
	if failed(comCall(w.controller, 7, uintptr(unsafe.Pointer(&value)))) {
		return 0, false
	}
	return value, true
}

// SetZoomFactor calls ICoreWebView2Controller::put_ZoomFactor (slot 8). The
// user's own zoom keys stay disabled (IsZoomControlEnabled is off).
func (w *WebView) SetZoomFactor(value float64) bool {
	if w == nil || w.closed || w.controller == 0 || !validUIScale(value) {
		return false
	}
	return controllerSetZoom(w.controller, value)
}

// ReadUIScale runs uiScaleScript and passes the page's chosen size (0 for
// automatic) to done on the UI thread. Like ProbeStartup it reads one value
// and adds no host object or message bridge.
func (w *WebView) ReadUIScale(applied float64, done func(float64)) bool {
	if w == nil || w.closed || w.core == 0 || done == nil || w.cfg.Post == nil {
		return false
	}
	script := utf16String(uiScaleScript(applied))
	handler := newCOMHandler(iidScriptCompleted, func(result, jsonResult uintptr) uintptr {
		if w.closed {
			return hresultOK
		}
		text := ""
		if !failed(result) && jsonResult != 0 {
			// Copy the borrowed UTF-16 JSON (a short number) before posting.
			buffer := make([]rune, 0, 24)
			for i := 0; i < 24; i++ {
				c := *(*uint16)(unsafe.Add(unsafe.Pointer(jsonResult), i*2))
				if c == 0 {
					break
				}
				buffer = append(buffer, rune(c))
			}
			text = string(buffer)
		}
		value := parseUIScaleResult(text)
		w.cfg.Post(func() {
			if !w.closed {
				done(value)
			}
		})
		return hresultOK
	})
	hr := comCall(w.core, 29, uintptr(unsafe.Pointer(script)), handler.pointer())
	handler.release()
	runtime.KeepAlive(script)
	return !failed(hr)
}

// monitorLogicalSize is the work area of the window's monitor in DIPs.
func (w *hostWindow) monitorLogicalSize() (float64, float64) {
	bounds := w.state.Bounds
	if w.hwnd != 0 {
		var actual Rect
		if ok, _, _ := wndGetWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&actual))); ok != 0 && validRect(actual) {
			bounds = actual
		}
	}
	work := workAreaFor(bounds)
	dpi := float64(w.scale(96))
	if dpi <= 0 {
		dpi = 96
	}
	return float64(work.Right-work.Left) * 96 / dpi, float64(work.Bottom-work.Top) * 96 / dpi
}

// applyUIScale sets the zoom for the page's choice (w.uiScalePage) or the
// monitor's automatic size, only when the controller's zoom differs.
func (w *hostWindow) applyUIScale() {
	if w.view == nil || w.view.closed || w.isClosing() {
		return
	}
	width, height := w.monitorLogicalSize()
	target := chosenUIScale(os.Getenv(UIScaleEnvironment), w.uiScalePage, autoUIScale(width, height))
	if current, ok := w.view.ZoomFactor(); ok && math.Abs(current-target) < 0.001 {
		w.uiScaleApplied = target
		return
	}
	if w.view.SetZoomFactor(target) {
		w.uiScaleApplied = target
	}
}

// startUIScale applies the automatic size and starts reading the page's
// choice once the interface is shown.
func (w *hostWindow) startUIScale() {
	w.applyUIScale()
	if w.scaleTimer == 0 && w.hwnd != 0 {
		w.scaleTimer, _, _ = wndSetTimer.Call(w.hwnd, windowScaleTimer, windowScaleInterval, 0)
	}
	w.readUIScale()
}

func (w *hostWindow) readUIScale() {
	if w.uiScaleReading || w.view == nil || w.isClosing() {
		return
	}
	w.uiScaleReading = w.view.ReadUIScale(w.uiScaleApplied, func(value float64) {
		w.uiScaleReading = false
		if w.isClosing() {
			return
		}
		before := w.uiScaleApplied
		w.uiScalePage = value
		w.applyUIScale()
		if w.uiScaleApplied != before {
			w.readUIScale() // tell the page the new zoom now
		}
	})
}

var (
	scaleMonitorFromPoint = wndUser32.NewProc("MonitorFromPoint")
	scaleShcore           = syscall.NewLazyDLL("shcore.dll")
	scaleGetDpiForMonitor = scaleShcore.NewProc("GetDpiForMonitor")
)

// BrowserWindowScale chooses how an Edge or Chrome app window opens on the
// primary monitor (where the browser places a new window): the page's saved
// choice (0 = automatic) or the automatic size for that monitor's work area,
// as browserScale describes. The process is per-monitor DPI aware (app
// manifest), so the work area is in physical pixels.
func BrowserWindowScale(page float64) BrowserScale {
	monitorScale, width, height := 1.0, 0.0, 0.0
	monitor, _, _ := scaleMonitorFromPoint.Call(0, 1) // (0,0), MONITOR_DEFAULTTOPRIMARY
	if monitor != 0 {
		info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ok, _, _ := wndGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 && validRect(info.Work) {
			width, height = float64(info.Work.Right-info.Work.Left), float64(info.Work.Bottom-info.Work.Top)
		}
		var dpiX, dpiY uint32
		if scaleGetDpiForMonitor.Find() == nil {
			if hr, _, _ := scaleGetDpiForMonitor.Call(monitor, 0, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY))); hr == 0 && dpiX > 0 {
				monitorScale = float64(dpiX) / 96 // MDT_EFFECTIVE_DPI
			}
		}
	}
	return browserScale(monitorScale, width, height, page, os.Getenv(UIScaleEnvironment))
}
