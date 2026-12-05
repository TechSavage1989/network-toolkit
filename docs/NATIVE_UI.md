# Native interface

Owner decision (2026-12-05): the whole app gets a native Windows interface that does not need WebView2 or Edge, replicates the current visual and functional design exactly, and ships in one release. The web interface stays as the fallback for one release; the Linux edition keeps it.

Since 1.21.113 the Windows main window opens the native interface by default, and popped-out Terminal and Text Editor windows follow it. **App settings → Appearance → Interface → Classic** (shared key `interfaceMode`, read at start by `nativeInterfaceChosen`) opens the previous web interface at the next start; `NETWORK_TOOLKIT_WINDOW=webview2` or `browser` forces it, and if the native window cannot open the web window opens instead. The separate Terminal and Text Editor programs follow the same choice (the standalone Terminal's Send to Text Editor is not native yet). Hosted Checks set `NETWORK_TOOLKIT_WINDOW=webview2` so the WebView2 checks keep covering the Classic interface; `TestNativeMainWindow` starts the default.

## Structure
- `internal/nativeui`: platform-neutral controls drawn on a `Canvas`, replicating the CSS of `web/index.html` (theme tokens, `.btn`, `.iconbtn`, inputs, `.select`, menus, `.tabs`, tables, `.modal`, `.notice`, `.panel`, scrolling, tooltips). Layout is a flex `Box`. Icons are the page's own `const paths` table, parsed at start. Tests use a recording canvas and run on Linux.
- `internal/nativeui/win32`: the Windows host. Shapes with GDI+ (antialiased), text with GDI ClearType, into a back buffer; per-monitor DPI; clipboard; timers; `Window.Post` runs work from other goroutines on the window thread. Only System32 DLLs, nothing new to ship.
- `internal/nativeui/engine`: the link to the engine. It sends the page's own `/api/` requests with the session token, so every check the engine makes applies unchanged. Never add a native-only route that skips a check.
- `internal/nativeui/app`: the main window (sidebar, page heading, footer). Pages are registered with `app.Register(id, Page{...})` from each area's own file, so parallel work never edits one table.
- `cmd/network-toolkit/native_window_windows.go`: starts it.

## Rules
- Match the web page pixel for pixel at 100% (sizes, padding, colours, fonts, states, keyboard). Read the CSS and the page's JavaScript before building a page; the behaviour rules in AGENTS.md apply to the native page too (toggles, dialogs, stray clicks, confirmations, consent).
- UI code runs on the window thread only. Engine calls run in goroutines and come back with `Window.Post` (through the host) before touching widgets.
- Never hold all rows or all text in widgets: tables and text views are virtualized.

## Parallel work (one area each, pull requests into `claude/project-thread-1as608`)
1. Terminal: sessions, xterm-compatible emulator and renderer, connection form, saved and recent connections, sidebars, settings, paste review, SFTP sidebar, detached windows.
2. Text Editor: editor view over the engine's disk buffers and page-held text, tabs, Find window, Document Map and List, comparison, tools, sessions.
3. Packet capture.
4. File Transfer, Test a target and Test a website, SMTP, Network discovery, Wake on LAN, Local network, Network utilities, Overview, Saved targets, Reports, settings and update dialogs.
