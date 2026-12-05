//go:build windows

package main

import (
	"context"

	"networktoolkit/internal/desktop"
	"networktoolkit/internal/model"
	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/win32"
)

// nativeWindowChosen reports NETWORK_TOOLKIT_WINDOW=native: the main window
// opens the native interface (no WebView2, no browser). Opt-in until every
// page is rebuilt; the web interface stays the default and the fallback.
func nativeWindowChosen(title string) bool {
	return windowModeChoice() == "native" && title == appName
}

// runNativeWindow runs the native main window until it closes. It talks to
// this engine over the same routes and token as the page.
func runNativeWindow(ctx context.Context, url, sessionToken string, stop context.CancelFunc) error {
	if index, err := web.ReadFile("web/index.html"); err == nil {
		_ = nativeui.LoadIcons(index)
	}
	win32.EnableDPIAwareness()
	shell := app.NewShell(engine.New(url, sessionToken), model.Version)
	dark := true
	var window *win32.Window
	shell.OnTheme = func() {
		dark = !dark
		name := "light"
		if dark {
			name = "dark"
		}
		window.UI.SetTheme(nativeui.ThemeNamed(name))
		window.SetDark(dark)
	}
	shell.OnQuit = func() {
		if window != nil {
			window.Close()
		}
	}
	return win32.Run(win32.Options{
		Title: appName, Width: 1280, Height: 800, MinWidth: 960, MinHeight: 600,
		Dark: dark, IconResource: desktop.IconToolkit,
		OnClose: func() bool { stop(); return true },
		Ready: func(w *win32.Window) {
			window = w
			shell.SetPost(w.Post)
			w.UI.Shortcut = shell.Shortcut
			shell.SetExplorerDrag(func() (string, error) {
				outcome, err := desktop.RunExplorerDrag(ctx, w.HWND(), url, sessionToken, w.ReleasePointer)
				if outcome != "" {
					w.EndPointer()
				}
				return outcome, err
			})
			go func() { <-ctx.Done(); w.Post(w.Close) }()
		},
	}, nativeui.ThemeNamed("dark"), shell)
}
