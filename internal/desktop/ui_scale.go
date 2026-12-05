package desktop

import (
	"math"
	"strconv"
	"strings"
)

// Interface size (owner request, 2026-12-02: "on low resolution displays, the
// UI elements are far too large. the UI must be able to scale down
// proportionally on low res displays to allow room for the functional
// content"). The native window zooms the whole page through the WebView2
// controller's ZoomFactor, the same zoom as a browser's Ctrl+minus: layout,
// pointer coordinates, canvases and the terminal stay consistent because the
// page simply sees a larger CSS viewport and a smaller devicePixelRatio.
const (
	// A monitor work area of at least this many logical pixels (DIPs) gets
	// 100%. Smaller work areas zoom out in steps of uiScaleStep. A 1280×800
	// display keeps 100%, as MobaXterm's Autodetect does: 65% was unreadable
	// (owner, v1.21.108: "i basically cant read this on a 1280x 800 screen")
	// and the owner's bar is "clarity at least as good as the likes of
	// mobaxterm" there. Shrinking text below 100% blurs it, most of all over
	// remote desktop tools that scale the screen again. (On v1.21.95 100% felt
	// "way too big" because the Edge window was 860 px tall on an 800 px
	// screen; it is now sized to the work area and maximized.)
	uiScaleReferenceWidth  = 1280
	uiScaleReferenceHeight = 720
	// Automatic never goes below this, so text stays readable.
	uiScaleAutoMin = 0.75
	uiScaleStep    = 0.05
	// A chosen size outside these bounds is ignored (automatic is used).
	uiScaleMin = 0.5
	uiScaleMax = 2
	// UIScaleEnvironment forces one size for every window (hosted checks
	// compare layouts with older builds at fixed sizes).
	UIScaleEnvironment = "NETWORK_TOOLKIT_UI_SCALE"
)

// autoUIScale returns the automatic zoom for a monitor work area of the given
// size in logical pixels: 100% from 1280×720, then the largest 5% step that
// fits the smaller ratio, never under 75%.
func autoUIScale(width, height float64) float64 {
	if !(width > 0) || !(height > 0) || math.IsInf(width, 0) || math.IsInf(height, 0) {
		return 1
	}
	ratio := math.Min(width/uiScaleReferenceWidth, height/uiScaleReferenceHeight)
	if ratio >= 1 {
		return 1
	}
	steps := math.Floor(ratio/uiScaleStep + 1e-9)
	return math.Max(steps*5/100, uiScaleAutoMin) // steps of uiScaleStep, exact in decimal
}

// validUIScale reports whether value is a size the user may choose.
func validUIScale(value float64) bool {
	return !math.IsNaN(value) && value >= uiScaleMin && value <= uiScaleMax
}

// chosenUIScale resolves the zoom to apply: the environment override, else the
// page's choice (0 = automatic), else the automatic size.
func chosenUIScale(environment string, page, auto float64) float64 {
	if value, err := strconv.ParseFloat(strings.TrimSpace(environment), 64); err == nil && validUIScale(value) {
		return value
	}
	if validUIScale(page) {
		return page
	}
	return auto
}

// parseUIScaleResult reads the JSON number the page's script returned. Any
// other result (a string, null, an error) means automatic.
func parseUIScaleResult(result string) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(result), 64)
	if err != nil || !validUIScale(value) {
		return 0
	}
	return value
}

// uiScaleScript reads the page's chosen size (window.__networkToolkitUiScale,
// a number; anything else is automatic) and tells the page the zoom in use
// (window.__networkToolkitUiZoom plus a "networktoolkit-ui-zoom" event) so
// its settings can show what Automatic chose. It exposes nothing else.
func uiScaleScript(applied float64) string {
	value := strconv.FormatFloat(applied, 'f', -1, 64)
	return "(()=>{if(window.__networkToolkitUiZoom!==" + value + "){window.__networkToolkitUiZoom=" + value +
		";try{window.dispatchEvent(new Event('networktoolkit-ui-zoom'))}catch{}}" +
		"const v=window.__networkToolkitUiScale;return typeof v==='number'&&isFinite(v)?v:0})()"
}

// BrowserScale is how an Edge or Chrome app window opens (Windows without the
// WebView2 Runtime, such as Windows Server): the browser cannot be zoomed by
// the host once it runs, so the size is chosen at launch with
// --force-device-scale-factor and a window size in the scaled pixels.
type BrowserScale struct {
	// DeviceScale is the monitor's own scale times Zoom; 0 when Zoom is 1
	// (the browser keeps the monitor's scale and gets no switch).
	DeviceScale float64
	Zoom        float64
	// Width and Height are the window size in the scaled pixels.
	Width, Height int
	// Maximize: the default window would nearly fill the work area anyway.
	Maximize bool
}

const (
	browserWindowWidth  = 1280
	browserWindowHeight = 860
)

// browserScale chooses the launch size for a work area of the given size in
// physical pixels on a monitor with the given scale (1 = 96 DPI), with the
// page's saved choice (0 = automatic) and the environment override.
func browserScale(monitorScale, workWidth, workHeight, page float64, environment string) BrowserScale {
	if !(monitorScale > 0) || math.IsInf(monitorScale, 0) {
		monitorScale = 1
	}
	auto := 1.0 // a work area that could not be read: no automatic zoom
	if !(workWidth > 0) || !(workHeight > 0) || math.IsInf(workWidth, 0) || math.IsInf(workHeight, 0) {
		workWidth, workHeight = math.Inf(1), math.Inf(1)
	} else {
		auto = autoUIScale(workWidth/monitorScale, workHeight/monitorScale)
	}
	zoom := chosenUIScale(environment, page, auto)
	out := BrowserScale{Zoom: zoom}
	scale := monitorScale
	if math.Abs(zoom-1) >= 0.001 {
		scale = monitorScale * zoom
		out.DeviceScale = math.Round(scale*10000) / 10000
	}
	physicalWidth := math.Min(browserWindowWidth*monitorScale, workWidth)
	physicalHeight := math.Min(browserWindowHeight*monitorScale, workHeight)
	out.Maximize = browserWindowWidth*monitorScale >= workWidth*0.9 || browserWindowHeight*monitorScale >= workHeight*0.9
	out.Width = int(math.Round(physicalWidth / scale))
	out.Height = int(math.Round(physicalHeight / scale))
	return out
}

// ParseUIScaleChoice reads the page's saved choice ("auto", or a percentage
// such as "65") as a zoom, 0 for automatic or anything unusable.
func ParseUIScaleChoice(choice string) float64 {
	choice = strings.TrimSpace(choice)
	if choice == "" || choice == "auto" {
		return 0
	}
	percent, err := strconv.Atoi(choice)
	if err != nil {
		return 0
	}
	value := float64(percent) / 100
	if !validUIScale(value) {
		return 0
	}
	return value
}
