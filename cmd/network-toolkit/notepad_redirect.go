package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// editorDefaultAppsURI opens Windows Settings > Apps > Default apps at this
// copy's registered Text Editor, so the user can make it the default for text
// files. Setting a default is always the user's choice in Windows; the app
// only opens the page. Windows versions that do not know the registeredAppUser
// page fall back to the general Default apps page (notepad_redirect_windows.go).
const editorDefaultAppsURI = "ms-settings:defaultapps?registeredAppUser=Network%20Toolkit%20Text%20Editor"

// openEditorDefaultApps opens the page above (Windows only).
var openEditorDefaultApps = func(context.Context) error {
	return errors.New("Default apps are available in Windows.")
}

// Replace Windows Notepad with this copy's Text Editor, modelled on how the
// "Notepad Replacer" app and Notepad++'s own option work: a per-machine Image
// File Execution Options (IFEO) "Debugger" value on notepad.exe that points at
// this program with the --notepad-shim switch. Windows then launches
//
//	"<program>" --notepad-shim <the notepad.exe command line that was run>
//
// instead of Notepad, and the shim opens the file (if any) in the Text Editor.
// Setting and removing the value write HKEY_LOCAL_MACHINE, so they need
// administrator approval and run in a dedicated elevated one-shot
// (--notepad-redirect=set|remove, notepad_redirect_windows.go). Reading the
// value needs no elevation. The App settings > Editor section offers the
// toggle and its reversal; the separate "set as the Windows default for text
// files" button opens Windows Default apps and is unrelated to this redirect.
//
// Safety, so the redirect can never be a way to run code as another user and
// never reads to an endpoint security tool as a program hijack:
//   - The value is written only when it points at this copy's own program in a
//     folder that only this user, SYSTEM, Administrators and TrustedInstaller
//     can change (editorRegWritableByOthers), and whose path holds no "%"
//     (Explorer would expand %1/%L inside the program path). The elevated
//     one-shot re-checks this itself and never trusts the caller.
//   - Removal only ever deletes a value that still points at a Network Toolkit
//     program; a debugger another tool configured is never touched.
//   - Setting is refused while a foreign debugger is present, so an existing
//     debugger is never overwritten.
//
// Known limit (true of every Notepad-replacement tool): IFEO matches the image
// name notepad.exe, so it catches the classic Notepad in System32/SysWOW64 but
// not the Windows 11 Store "Notepad" app launched directly from its tile.
const (
	notepadRedirectShimFlag = "notepad-shim"
	notepadRedirectFlag     = "notepad-redirect"

	// The per-machine IFEO key for the classic Notepad image, and the value
	// Windows reads as the launcher to run in its place.
	notepadIFEOKey       = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\notepad.exe`
	notepadDebuggerValue = "Debugger"

	notepadRedirectPath = "/api/windows-integration/notepad-redirect"
)

// notepadRedirectStatus is reported to the page and drives the toggle.
type notepadRedirectStatus struct {
	// Supported is true on Windows only.
	Supported bool `json:"supported"`
	// Active is true when any Debugger value is set on notepad.exe.
	Active bool `json:"active"`
	// Managed is true when the active value points at a Network Toolkit
	// program with the shim switch (this copy or another copy).
	Managed bool `json:"managed"`
	// Here is true when the active value points at exactly this copy.
	Here bool `json:"here"`
	// Foreign is true when an active value points at something that is not a
	// Network Toolkit program; the redirect is then left alone.
	Foreign bool `json:"foreign"`
	// Target is the active Debugger value, shown so the user can see what a
	// foreign or another-copy redirect points at.
	Target string `json:"target,omitempty"`
	// CanSet and CanRemove say which actions the page offers.
	CanSet    bool `json:"canSet"`
	CanRemove bool `json:"canRemove"`
	// Reason explains why the redirect cannot be set, when CanSet is false.
	Reason string `json:"reason,omitempty"`
	// Error is a read failure (the value could not be read).
	Error string `json:"error,omitempty"`
}

var (
	errNotepadRedirectUnsupported = errors.New("Replacing Notepad is available in the Windows program.")
	errNotepadRedirectForeign     = errors.New("Another program is already set as Notepad's debugger. Remove it first; Network Toolkit will not overwrite it.")
	errNotepadRedirectUnsafe      = errors.New("This copy's folder can be changed by other users, so it is refused as Notepad's replacement. Install the full version, or move this copy somewhere only administrators can change.")
	errNotepadRedirectPercent     = errors.New("This copy's path contains a \"%\", which Windows would expand, so it is refused as Notepad's replacement.")
	errNotepadRedirectDeclined    = errors.New("The Windows administrator prompt was cancelled. Notepad was not changed.")
	errNotepadRedirectNothing     = errors.New("There is nothing for this program to remove: Notepad is not redirected to Network Toolkit.")
)

// notepadRedirectCommand is the Debugger value for a program at exe: the
// quoted program path and the shim switch, nothing else.
func notepadRedirectCommand(exe string) string {
	return `"` + exe + `" --` + notepadRedirectShimFlag
}

// notepadDebuggerProgram returns the program a Debugger value starts: the
// first token, unquoted. "" when the value is empty.
func notepadDebuggerProgram(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if value[0] == '"' {
		if end := strings.IndexByte(value[1:], '"'); end >= 0 {
			return value[1 : 1+end]
		}
		return value[1:]
	}
	if space := strings.IndexByte(value, ' '); space >= 0 {
		return value[:space]
	}
	return value
}

// notepadDebuggerIsNetworkToolkit reports whether a Debugger value starts one
// of this app's programs with the shim switch. The program base name must be
// Network_Toolkit.exe or one of the separate programs, and the value must
// carry --notepad-shim, so a plain debugger set at one of these programs by
// something else is never taken as ours.
func notepadDebuggerIsNetworkToolkit(value string) bool {
	if !strings.Contains(strings.ToLower(value), "--"+notepadRedirectShimFlag) {
		return false
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(notepadDebuggerProgram(value), `\`, `/`)))
	switch base {
	case strings.ToLower(editorRegAppFile), strings.ToLower(editorProgramWindows), strings.ToLower(terminalProgramWindows):
		return true
	}
	return false
}

// buildNotepadRedirectStatus turns a read Debugger value and this copy's
// path-safety check into the status the page uses. writableReason is the
// non-empty description editorRegWritableByOthers returns when the folder is
// not safe, or "" when it is; percent is whether exe holds a "%". It is pure
// so the classification is tested without the registry.
func buildNotepadRedirectStatus(exe, debugger, writableReason string, percent bool) notepadRedirectStatus {
	s := notepadRedirectStatus{Supported: true, Target: strings.TrimSpace(debugger)}
	s.Active = s.Target != ""
	expected := notepadRedirectCommand(exe)
	s.Here = strings.EqualFold(s.Target, expected)
	s.Managed = s.Here || notepadDebuggerIsNetworkToolkit(s.Target)
	s.Foreign = s.Active && !s.Managed
	s.CanRemove = s.Managed
	switch {
	case s.Foreign:
		s.Reason = "Another program is already set as Notepad's replacement: " + s.Target
	case s.Here:
		s.Reason = "This copy already replaces Notepad."
	case percent:
		s.Reason = errNotepadRedirectPercent.Error()
	case writableReason != "":
		s.Reason = "This copy's folder can be changed by " + writableReason + ", so it is refused as Notepad's replacement."
	default:
		s.CanSet = true
	}
	return s
}

// notepadShimFile finds the file Windows wants Notepad to open from the tokens
// that follow --notepad-shim. IFEO appends Notepad's whole command line, whose
// first token is the notepad.exe image; the file is the first token after it
// that is not a switch (Notepad's /A, /W, /P, /PT). "" opens an empty editor.
func notepadShimFile(tokens []string) string {
	if len(tokens) > 0 {
		tokens = tokens[1:] // drop the notepad.exe image token
	}
	for _, t := range tokens {
		if t == "" || strings.HasPrefix(t, "/") || strings.HasPrefix(t, "-") {
			continue
		}
		return t
	}
	return ""
}

// notepadShimArgs rewrites a --notepad-shim invocation into the standalone
// Text Editor open it stands for: --editor-standalone, with --open-file when
// Notepad was asked to open a file. The Terminal edition opens no files.
func notepadShimArgs(tokens []string, edition string) ([]string, error) {
	if edition == "terminal" {
		return nil, errors.New("The Terminal does not open Notepad files.")
	}
	argv := []string{"--" + standaloneEditorMode}
	if file := notepadShimFile(tokens); file != "" {
		argv = append(argv, "--open-file="+file)
	}
	return argv, nil
}

// Platform hooks (notepad_redirect_windows.go; stubbed elsewhere).
var (
	// notepadRedirectRead reads the current state for exe. No elevation.
	notepadRedirectRead = func(string) (notepadRedirectStatus, error) {
		return notepadRedirectStatus{}, nil
	}
	// notepadRedirectApply runs the elevated one-shot for "set" or "remove".
	notepadRedirectApply = func(string, string) error {
		return errNotepadRedirectUnsupported
	}
)

// handleNotepadRedirect serves the status (GET) and the set/remove actions
// (POST {action}). Every change happens on a POST from the page and raises
// the Windows administrator prompt; nothing here runs at startup.
func (a *application) handleNotepadRedirect(w http.ResponseWriter, r *http.Request, exe string) {
	if r.Method == http.MethodGet {
		status, err := notepadRedirectRead(exe)
		if err != nil {
			status.Error = err.Error()
		}
		jsonResponse(w, http.StatusOK, map[string]any{"notepad": status})
		return
	}
	if r.Method != http.MethodPost {
		methodError(w)
		return
	}
	var request struct {
		Action string `json:"action"`
	}
	if err := decodeBody(w, r, 1024, &request); err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.Action != "set" && request.Action != "remove" && request.Action != "default-apps" {
		jsonError(w, http.StatusBadRequest, "Choose set, remove or default-apps.")
		return
	}
	if request.Action == "default-apps" {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := openEditorDefaultApps(ctx); err != nil {
			jsonError(w, http.StatusServiceUnavailable, "Windows Default apps could not be opened: "+err.Error())
			return
		}
		jsonResponse(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	err := notepadRedirectApply(request.Action, exe)
	status, readErr := notepadRedirectRead(exe)
	if readErr != nil {
		status.Error = readErr.Error()
	}
	if err != nil {
		code := http.StatusServiceUnavailable
		switch {
		case errors.Is(err, errNotepadRedirectForeign), errors.Is(err, errNotepadRedirectUnsafe),
			errors.Is(err, errNotepadRedirectPercent), errors.Is(err, errNotepadRedirectNothing):
			code = http.StatusConflict
		}
		jsonResponse(w, code, map[string]any{"error": err.Error(), "notepad": status})
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"notepad": status})
}
