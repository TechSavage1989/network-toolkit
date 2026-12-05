package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"networktoolkit/internal/desktop"
)

// A browser window shows the interface where there is no native window: the
// Linux edition always, and Windows when the Microsoft Edge WebView2 Runtime
// is not installed (owner decision after v1.21.72: Windows Server does not get
// the runtime, even with Edge installed). The page is opened through a one-time
// launch link (browserLaunchGate), so only that window receives the token.

// appLaunchGate is set by main when the interface opens in a browser window.
var appLaunchGate *browserLaunchGate

func setAppLaunchGate(g *browserLaunchGate) { appLaunchGate = g }

// appLaunchURL turns the app's address into a fresh one-time launch link.
func appLaunchURL(base string) string {
	if appLaunchGate == nil {
		return base
	}
	return strings.TrimSuffix(base, "/") + appLaunchGate.Ticket()
}

// The page polls the engine about every 2 seconds while open. After the
// window process exits, a page that is still polling lives in another browser
// process; a closed window goes quiet.
const pageQuietAfterExit = 8 * time.Second

func pageStillOpen(ctx context.Context, exited time.Time, wait time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
	}
	return time.Unix(0, lastPageRequest.Load()).After(exited.Add(wait / 4))
}

// appBrowserArgs opens the local interface in its own Chromium-family profile.
// Keep this policy shared by the Windows fallback and the Linux app window.
// The suppression switches are documented by GoogleChrome/chrome-launcher in
// docs/chrome-flags-for-tools.md. They leave browser security, explicit file
// dialogs, clipboard permission and unsaved-work close protection enabled.
// Do not use headless-only popup switches or blanket permission denial here.
func appBrowserArgs(url, profile string) []string {
	return []string{
		"--app=" + url,
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--disable-extensions",
		"--disable-component-extensions-with-background-pages",
		"--disable-default-apps",
		"--disable-background-mode",
		"--disable-notifications",
		"--disable-features=Translate",
		"--window-size=1280,860",
	}
}

// windowsBrowserArgs keeps the existing Windows app-window launch and profile,
// opened at the interface size chosen for it (browserScaleArgs).
func windowsBrowserArgs(url, profile string, scale desktop.BrowserScale) []string {
	return browserScaleArgs(append(appBrowserArgs(url, profile), "--new-window"), scale)
}

// browserScaleArgs applies the interface size to an app window's launch
// (owner report on v1.21.95: on Windows Server, which opens the interface in
// Edge or Chrome, it stayed "way too big"). A browser cannot be zoomed by the
// host once it runs, so the whole window, page and browser frame, is scaled
// with --force-device-scale-factor (Chromium's display switch, the scale the
// monitor's own setting would give), and the window size is given in those
// scaled pixels. A size of 100% adds no switch.
func browserScaleArgs(args []string, scale desktop.BrowserScale) []string {
	out := make([]string, 0, len(args)+2)
	for _, arg := range args {
		if strings.HasPrefix(arg, "--window-size=") && scale.Width > 0 && scale.Height > 0 {
			arg = "--window-size=" + strconv.Itoa(scale.Width) + "," + strconv.Itoa(scale.Height)
		}
		out = append(out, arg)
	}
	if scale.DeviceScale > 0 {
		out = append(out, "--force-device-scale-factor="+strconv.FormatFloat(scale.DeviceScale, 'f', -1, 64))
	}
	if scale.Maximize {
		out = append(out, "--start-maximized")
	}
	return out
}

// appUIScaleChoice reads the saved Interface size (0 = automatic) for a
// browser window's launch; main sets it with the launch gate.
var appUIScaleChoice func() float64

// appBrowserZoom is the zoom the browser window opened with, in thousandths
// (0 = none), reported by /api/status as uiZoom so the page can say what
// Automatic chose.
var appBrowserZoom atomic.Int64

func setAppBrowserZoom(zoom float64) { appBrowserZoom.Store(int64(math.Round(zoom * 1000))) }

func browserUIZoom() float64 { return float64(appBrowserZoom.Load()) / 1000 }

// nativeInterfaceChosen decides, once at start, whether the Windows main
// window opens the native interface: NETWORK_TOOLKIT_WINDOW wins, otherwise
// the saved interfaceMode ("classic" opens today's web interface). A missing
// or unreadable settings file is the native interface.
func (a *application) nativeInterfaceChosen() bool {
	switch windowModeChoice() {
	case "native":
		return true
	case "browser", "webview2":
		return false
	}
	settings, err := readRootSettings(a.sharedSettingsPath())
	if err != nil || settings == nil || settings.members == nil {
		return true
	}
	var mode string
	if json.Unmarshal(settings.members["interfaceMode"], &mode) != nil {
		return true
	}
	return mode != "classic"
}

// savedUIScale reads the page's saved Interface size from the shared settings
// file. A missing or unreadable file or value is automatic.
func (a *application) savedUIScale() float64 {
	settings, err := readRootSettings(a.sharedSettingsPath())
	if err != nil || settings == nil || settings.members == nil {
		return 0
	}
	var choice string
	if json.Unmarshal(settings.members["uiScale"], &choice) != nil {
		return 0
	}
	return desktop.ParseUIScaleChoice(choice)
}

// windowModeChoice reads NETWORK_TOOLKIT_WINDOW: "browser" opens a browser
// window even with WebView2 installed, "webview2" never does, "native" opens
// the native main window (internal/nativeui, in progress); anything else
// leaves the choice to what is installed.
func windowModeChoice() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("NETWORK_TOOLKIT_WINDOW"))) {
	case "browser":
		return "browser"
	case "webview2":
		return "webview2"
	case "native":
		return "native"
	}
	return ""
}

// useBrowserWindow decides, once at start, how a Windows window opens.
func useBrowserWindow(runtimeInstalled func() bool, browserFound func() bool) bool {
	switch windowModeChoice() {
	case "webview2":
		return false
	case "browser":
		return browserFound()
	}
	return !runtimeInstalled() && browserFound()
}
