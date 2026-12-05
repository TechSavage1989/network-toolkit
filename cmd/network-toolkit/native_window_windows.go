//go:build windows

package main

import (
	"context"
	"strconv"
	"strings"

	"networktoolkit/internal/desktop"
	"networktoolkit/internal/model"
	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/win32"
)

// nativeWindowChosen reports NETWORK_TOOLKIT_WINDOW=native: the main window
// or the standalone Text Editor opens the native interface (no WebView2, no
// browser); the web interface stays the fallback.
func nativeWindowChosen(title string) bool {
	return windowModeChoice() == "native" && (title == appName || title == standaloneEditorTitle || title == appName+" Terminal")
}

// nativeViewChosen reports that a detached Terminal or Text Editor window
// opens natively (the owner engine runs the native interface, and its child
// inherits NETWORK_TOOLKIT_WINDOW).
func nativeViewChosen() bool { return windowModeChoice() == "native" }

type nativeWindowSpec struct {
	title         string
	icon          int
	width, height float64
	minW, minH    float64
	// activate raises the window when the owner engine says so (detached
	// windows; watchWindowActivation feeds it).
	activate <-chan struct{}
}

// runNativeWindow runs the native main window until it closes. It talks to
// this engine over the same routes and token as the page.
func runNativeWindow(ctx context.Context, url, sessionToken, title string, stop context.CancelFunc) error {
	loadNativeIcons()
	if title == appName+" Terminal" {
		// The standalone Terminal (`--terminal`, Network_Toolkit_Terminal.exe):
		// the Terminal page alone, over this engine's session token.
		shell := app.NewStandaloneShell(engine.New(url, sessionToken), model.Version, "terminal")
		return runNativeShell(ctx, url, sessionToken, stop, shell, nativeWindowSpec{
			title: title, icon: desktop.IconTerminal, width: 1024, height: 700, minW: 640, minH: 400,
		})
	}
	if title == standaloneEditorTitle {
		// The standalone Text Editor: the editor alone, at the detached
		// editor window's minimum size.
		shell := app.NewAppShell(engine.New(url, sessionToken), model.Version, app.AppEditor)
		return runNativeShell(ctx, url, sessionToken, stop, shell, nativeWindowSpec{
			title: title, icon: desktop.IconEditor, width: 1280, height: 800, minW: 640, minH: 400,
		})
	}
	shell := app.NewShell(engine.New(url, sessionToken), model.Version)
	return runNativeShell(ctx, url, sessionToken, stop, shell, nativeWindowSpec{
		title: appName, icon: desktop.IconToolkit, width: 1280, height: 800, minW: 960, minH: 600,
	})
}

// runNativeView runs a detached window (kind app.ViewTerminal or
// app.ViewEditor) against the owner engine at ownerHost with the view token:
// the owner allows that token only the view's own routes.
func runNativeView(ctx context.Context, kind, ownerHost, viewID, viewToken, title string, activate <-chan struct{}, stop context.CancelFunc) error {
	loadNativeIcons()
	url := "http://" + ownerHost
	shell := app.NewViewShell(engine.New(url, viewToken), model.Version, app.ViewInfo{Kind: kind, ID: viewID, Title: title})
	icon := desktop.IconTerminal
	if kind == app.ViewEditor {
		icon = desktop.IconEditor
	}
	return runNativeShell(ctx, url, viewToken, stop, shell, nativeWindowSpec{
		title: title, icon: icon, width: 1024, height: 700, minW: 640, minH: 400, activate: activate,
	})
}

func loadNativeIcons() {
	if index, err := web.ReadFile("web/index.html"); err == nil {
		_ = nativeui.LoadIcons(index)
	}
	win32.EnableDPIAwareness()
}

func runNativeShell(ctx context.Context, url, token string, stop context.CancelFunc, shell *app.Shell, spec nativeWindowSpec) error {
	var window *win32.Window
	var state *appstate.Store
	// The saved theme and accent (shared with the other apps of the data
	// folder) apply at start and whenever they change; the sidebar's theme
	// button saves the other theme.
	applyTheme := func() {
		if window == nil || state == nil {
			return
		}
		t := appstate.Theme(state)
		window.UI.SetTheme(t)
		window.SetDark(t.Name != "light")
	}
	shell.OnTheme = func() {
		if state == nil {
			return
		}
		next := "light"
		if appstate.ThemeName(state) == "light" {
			next = "dark"
		}
		_ = state.Set("theme", next)
		applyTheme()
	}
	// forced skips BeforeClose: the owner ended the view, the app is
	// stopping, or a page already asked (Shell.ForceClose).
	forced := false
	shell.OnQuit = func() {
		if window != nil {
			window.Close()
		}
	}
	shell.ForceClose = func() {
		forced = true
		if window != nil {
			window.Close()
		}
	}
	return win32.Run(win32.Options{
		Title: spec.title, Width: spec.width, Height: spec.height, MinWidth: spec.minW, MinHeight: spec.minH,
		Dark: true, IconResource: spec.icon,
		OnClose: func() bool {
			if !forced && ctx.Err() == nil && !shell.CanClose() {
				return false
			}
			stop()
			return true
		},
		Ready: func(w *win32.Window) {
			window = w
			shell.SetPost(w.Post)
			w.UI.Shortcut = shell.Shortcut
			state = appstate.Of(shell.Engine, shell.Post).State
			state.Subscribe("theme", applyTheme)
			state.Subscribe("accentColor", applyTheme)
			state.Subscribe("diagnosticColors", applyTheme)
			if state.Loaded() {
				applyTheme()
			}
			if port := enginePort(url); port > 0 {
				// Only editor windows (the main window holds one) take
				// a tab dropped with Alt.
				switch v := shell.View(); {
				case v == nil:
					w.SetTag(port, "")
				case v.Kind == app.ViewEditor:
					w.SetTag(port, v.ID)
				}
				shell.EnginePort = port
				shell.WindowAt = w.TagAt
			}
			shell.SetExplorerDrag(func() (string, error) {
				outcome, err := desktop.RunExplorerDrag(ctx, w.HWND(), url, token, w.ReleasePointer)
				if outcome != "" {
					w.EndPointer()
				}
				return outcome, err
			})
			if spec.activate != nil {
				go func() {
					for {
						select {
						case <-ctx.Done():
							return
						case <-spec.activate:
							w.Post(w.Raise)
						}
					}
				}()
			}
			go func() { <-ctx.Done(); w.Post(func() { forced = true; w.Close() }) }()
		},
	}, nativeui.ThemeNamed("dark"), shell)
}

// enginePort is the port of the engine at url ("http://127.0.0.1:port").
func enginePort(url string) int {
	i := strings.LastIndexByte(url, ':')
	if i < 0 {
		return 0
	}
	port, err := strconv.Atoi(strings.TrimRight(url[i+1:], "/"))
	if err != nil || port <= 0 || port > 65535 {
		return 0
	}
	return port
}
