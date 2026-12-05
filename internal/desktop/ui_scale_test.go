package desktop

import (
	"math"
	"strings"
	"testing"
)

func TestAutoUIScale(t *testing.T) {
	for _, c := range []struct {
		width, height, want float64
	}{
		{1920, 1040, 1}, // 1080p at 100% with a taskbar
		{2560, 1400, 1}, // larger displays never zoom in
		{1600, 900, 1},
		{1536, 824, 1}, // 1920×1080 at 125%
		{1366, 728, 1}, // 1366×768 with a taskbar
		{1280, 760, 1}, // 1280×800 with a taskbar: crisp, as MobaXterm
		{1280, 720, 1}, // the reference size
		{1280, 680, .9},
		{1024, 728, .8},
		{800, 560, .75}, // never under 75%
		{0, 800, 1},
		{math.NaN(), 800, 1},
		{math.Inf(1), 800, 1},
	} {
		if got := autoUIScale(c.width, c.height); got != c.want {
			t.Errorf("autoUIScale(%v, %v) = %v, want %v", c.width, c.height, got, c.want)
		}
	}
}

func TestChosenUIScale(t *testing.T) {
	for _, c := range []struct {
		env        string
		page, want float64
	}{
		{"", 0, .8},      // automatic
		{"", .9, .9},     // the user's choice
		{"", 1.25, 1.25}, // larger than 100% is allowed
		{"", .1, .8},     // out of range: automatic
		{"", 7, .8},      // out of range: automatic
		{"1", .9, 1},     // the environment wins
		{" 0.75 ", 1, .75},
		{"zero", .9, .9}, // an unusable override is ignored
		{"9", 0, .8},
	} {
		if got := chosenUIScale(c.env, c.page, .8); got != c.want {
			t.Errorf("chosenUIScale(%q, %v) = %v, want %v", c.env, c.page, got, c.want)
		}
	}
}

func TestParseUIScaleResult(t *testing.T) {
	for result, want := range map[string]float64{"0.8": .8, "1": 1, "0": 0, "null": 0, `"0.8"`: 0, "": 0, "NaN": 0, "3": 0, "1.25": 1.25} {
		if got := parseUIScaleResult(result); got != want {
			t.Errorf("parseUIScaleResult(%q) = %v, want %v", result, got, want)
		}
	}
}

func TestUIScaleScriptOnlyReadsTheChoiceAndPublishesTheZoom(t *testing.T) {
	script := uiScaleScript(.8)
	for _, part := range []string{"window.__networkToolkitUiZoom=0.8", "networktoolkit-ui-zoom", "window.__networkToolkitUiScale"} {
		if !strings.Contains(script, part) {
			t.Errorf("script %q lacks %q", script, part)
		}
	}
	if strings.Contains(uiScaleScript(1), "1e") || !strings.Contains(uiScaleScript(1), "!==1)") {
		t.Errorf("unexpected number format: %s", uiScaleScript(1))
	}
}

func TestBrowserScale(t *testing.T) {
	for _, c := range []struct {
		name                         string
		monitor, width, height, page float64
		env                          string
		want                         BrowserScale
	}{
		{"1080p at 100%", 1, 1920, 1040, 0, "", BrowserScale{Zoom: 1, Width: 1280, Height: 860}},
		{"1280×800 at 100%", 1, 1280, 760, 0, "", BrowserScale{Zoom: 1, Width: 1280, Height: 760, Maximize: true}},
		{"1080p at 125%", 1.25, 1920, 1030, 0, "", BrowserScale{Zoom: 1, Width: 1280, Height: 824, Maximize: true}},
		{"1024×768 at 100%", 1, 1024, 728, 0, "", BrowserScale{DeviceScale: .8, Zoom: .8, Width: 1280, Height: 910, Maximize: true}},
		{"chosen 100% on a small display", 1, 1280, 760, 1, "", BrowserScale{Zoom: 1, Width: 1280, Height: 760, Maximize: true}},
		{"chosen 80% on a large display", 1, 2560, 1400, .8, "", BrowserScale{DeviceScale: .8, Zoom: .8, Width: 1600, Height: 1075}},
		{"environment wins", 1, 1280, 760, .8, "1", BrowserScale{Zoom: 1, Width: 1280, Height: 760, Maximize: true}},
		{"unreadable display", 0, 0, 0, 0, "", BrowserScale{Zoom: 1, Width: 1280, Height: 860}},
		{"unreadable display, chosen 80%", 1, 0, 0, .8, "", BrowserScale{DeviceScale: .8, Zoom: .8, Width: 1600, Height: 1075}},
	} {
		if got := browserScale(c.monitor, c.width, c.height, c.page, c.env); got != c.want {
			t.Errorf("%s: browserScale = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestParseUIScaleChoice(t *testing.T) {
	for choice, want := range map[string]float64{"auto": 0, "": 0, "65": .65, "100": 1, "125": 1.25, "10": 0, "x": 0, "0.8": 0, "500": 0} {
		if got := ParseUIScaleChoice(choice); got != want {
			t.Errorf("ParseUIScaleChoice(%q) = %v, want %v", choice, got, want)
		}
	}
}
