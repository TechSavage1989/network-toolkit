//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestNativeMainWindow starts the real app the way a user does, with no
// NETWORK_TOOLKIT_WINDOW: the main window must be the native interface (a
// top-level "Network Toolkit" window of the app's own process, no WebView2
// child), and it must keep running.
func TestNativeMainWindow(t *testing.T) {
	startNativeWindow(t, "Network Toolkit")
}

// TestNativeStandaloneEditorWindow starts the standalone Text Editor
// (--editor-standalone) the same way: its window is the native editor.
func TestNativeStandaloneEditorWindow(t *testing.T) {
	startNativeWindow(t, "Network Toolkit Text Editor", "--editor-standalone")
}

// TestNativeStandaloneTerminal starts the standalone Terminal (`--terminal`)
// the same way: its window must be the native interface too.
func TestNativeStandaloneTerminal(t *testing.T) {
	startNativeWindow(t, "Network Toolkit Terminal", "--terminal")
}

func startNativeWindow(t *testing.T, want string, args ...string) {
	if os.Getenv("NETWORK_TOOLKIT_NATIVE_MAIN_TEST") != "1" {
		t.Skip("set NETWORK_TOOLKIT_NATIVE_MAIN_TEST=1 to start the native main window")
	}
	work := t.TempDir()
	app := filepath.Join(work, "Network_Toolkit.exe")
	if out, err := exec.Command("go", "build", "-mod=vendor", "-o", app, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(app, append([]string{"--data-dir", filepath.Join(work, "data")}, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "NETWORK_TOOLKIT_WINDOW=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	logFile, err := os.Create(filepath.Join(work, "app.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Errorf("the app did not end after it was killed")
		}
	})
	appLog := func() string { data, _ := os.ReadFile(filepath.Join(work, "app.log")); return string(data) }

	user32 := syscall.NewLazyDLL("user32.dll")
	findWindow := user32.NewProc("FindWindowW")
	findChild := user32.NewProc("FindWindowExW")
	threadProcess := user32.NewProc("GetWindowThreadProcessId")
	visible := user32.NewProc("IsWindowVisible")
	title, _ := syscall.UTF16PtrFromString(want)
	var hwnd uintptr
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatalf("the app ended before its window opened\n%s", appLog())
		default:
		}
		h, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(title)))
		if h != 0 {
			var pid uint32
			threadProcess.Call(h, uintptr(unsafe.Pointer(&pid)))
			if int(pid) == cmd.Process.Pid {
				if v, _, _ := visible.Call(h); v != 0 {
					hwnd = h
					break
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if hwnd == 0 {
		t.Fatalf("no visible %q window of the app's process within 60 s\n%s", want, appLog())
	}
	// The WebView2 host puts its browser in a child window of this class; the
	// native interface draws itself and has none.
	webviewClass, _ := syscall.UTF16PtrFromString("Chrome_WidgetWin_0")
	if child, _, _ := findChild.Call(hwnd, 0, uintptr(unsafe.Pointer(webviewClass)), 0); child != 0 {
		t.Fatalf("the main window hosts WebView2; want the native interface\n%s", appLog())
	}
	select {
	case <-exited:
		t.Fatalf("the app ended after its window opened\n%s", appLog())
	case <-time.After(5 * time.Second):
	}
}
