//go:build !windows

package main

// Replacing Notepad is a Windows feature; the default platform hooks in
// notepad_redirect.go already report it as unsupported.

func runNotepadRedirectCommand(string) int { return 2 }
