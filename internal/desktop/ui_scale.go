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
	// 100%. Smaller work areas zoom out in steps of uiScaleStep.
	uiScaleReferenceWidth  = 1600
	uiScaleReferenceHeight = 900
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
// size in logical pixels: 100% from 1600×900, then the largest 5% step that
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
