//go:build windows

package main

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Exit codes of the elevated one-shot (--notepad-redirect=set|remove), read by
// notepadRedirectApply in the asking process.
const (
	notepadRedirectExitDone     = 0 // the change was made (or was already so)
	notepadRedirectExitFailed   = 2 // generic failure (includes access denied)
	notepadRedirectExitForeign  = 3 // a foreign debugger is present; nothing done
	notepadRedirectExitLocation = 7 // this copy's location is refused
	notepadRedirectExitNothing  = 6 // nothing of ours to remove
)

var (
	notepadRegKernel    = syscall.NewLazyDLL(filepath.Join(localSystemDirectory, "kernel32.dll"))
	notepadRegGetExit   = notepadRegKernel.NewProc("GetExitCodeProcess")
	notepadRegShell     = syscall.NewLazyDLL(filepath.Join(localSystemDirectory, "shell32.dll"))
	notepadRegShellExec = notepadRegShell.NewProc("ShellExecuteExW")
	notepadRegOle       = syscall.NewLazyDLL(filepath.Join(localSystemDirectory, "ole32.dll"))
	notepadRegAdvapi    = syscall.NewLazyDLL(filepath.Join(localSystemDirectory, "advapi32.dll"))
	notepadRegCreateKey = notepadRegAdvapi.NewProc("RegCreateKeyExW")
	notepadRegSetValue  = notepadRegAdvapi.NewProc("RegSetValueExW")
	notepadRegDeleteVal = notepadRegAdvapi.NewProc("RegDeleteValueW")
	notepadRegDeleteKey = notepadRegAdvapi.NewProc("RegDeleteKeyW")
	notepadRegQueryInfo = notepadRegAdvapi.NewProc("RegQueryInfoKeyW")
)

// Launch the elevated one-shot and wait, for the main (asking) process.
var notepadRedirectLaunch = func(exe string, args []string) (syscall.Handle, error) {
	if localSystemDirectoryError != nil {
		return 0, localSystemDirectoryError
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	status, _, _ := notepadRegOle.NewProc("CoInitializeEx").Call(0, 2|4)
	if int32(status) < 0 {
		return 0, errors.New("Windows could not initialize administrator approval.")
	}
	defer notepadRegOle.NewProc("CoUninitialize").Call()
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = syscall.EscapeArg(arg)
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	parameters, err := syscall.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return 0, err
	}
	directory, _ := syscall.UTF16PtrFromString(filepath.Dir(exe))
	// SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI, hidden.
	info := externalShellExecuteInfo{Mask: 0x40 | 0x100 | 0x400, Verb: verb, File: file, Parameters: parameters, Directory: directory, Show: 0}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, callErr := notepadRegShellExec.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	if ok == 0 || info.Process == 0 {
		if info.Process != 0 {
			syscall.CloseHandle(info.Process)
		}
		if callErr == syscall.Errno(1223) {
			return 0, errNotepadRedirectDeclined
		}
		if callErr == syscall.Errno(0) {
			return 0, errors.New("Windows did not start the administrator helper.")
		}
		return 0, callErr
	}
	return info.Process, nil
}

func init() {
	notepadRedirectRead = notepadRedirectReadWindows
	notepadRedirectApply = notepadRedirectApplyWindows
	openEditorDefaultApps = func(ctx context.Context) error {
		if err := shellExecuteWindowsOpen(ctx, editorDefaultAppsURI, nil); err == nil {
			return nil
		}
		return shellExecuteWindowsOpen(ctx, "ms-settings:defaultapps", nil)
	}
}

// notepadRedirectReadWindows reads the Debugger value (no elevation) and this
// copy's path safety, and classifies them.
func notepadRedirectReadWindows(exe string) (notepadRedirectStatus, error) {
	value, _, err := notepadRegReadString(notepadIFEOKey, notepadDebuggerValue)
	if err != nil {
		return notepadRedirectStatus{Supported: true}, errors.New("Notepad's settings could not be read: " + err.Error())
	}
	writableReason := ""
	if value == "" || strings.EqualFold(value, notepadRedirectCommand(exe)) || !notepadDebuggerIsNetworkToolkit(value) {
		// Only the safety of this copy matters when it could be set.
		if reason, e := editorRegWritableByOthers(exe); e == nil {
			writableReason = reason
		} else {
			writableReason = "an unknown account (the folder's permissions could not be read)"
		}
	}
	return buildNotepadRedirectStatus(exe, value, writableReason, strings.Contains(exe, "%")), nil
}

// notepadRedirectApplyWindows launches the elevated one-shot and maps its exit
// code to an error.
func notepadRedirectApplyWindows(action, exe string) error {
	process, err := notepadRedirectLaunch(exe, []string{"--" + notepadRedirectFlag + "=" + action})
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(process)
	if _, e := syscall.WaitForSingleObject(process, 120000); e != nil {
		return errors.New("The administrator helper did not finish.")
	}
	var code uint32
	if ok, _, callErr := notepadRegGetExit.Call(uintptr(process), uintptr(unsafe.Pointer(&code))); ok == 0 {
		if callErr == syscall.Errno(0) {
			return errors.New("The administrator helper's result could not be read.")
		}
		return callErr
	}
	switch int(code) {
	case notepadRedirectExitDone:
		return nil
	case notepadRedirectExitForeign:
		return errNotepadRedirectForeign
	case notepadRedirectExitLocation:
		return errNotepadRedirectUnsafe
	case notepadRedirectExitNothing:
		return errNotepadRedirectNothing
	}
	return errors.New("The change to Notepad could not be made. Make sure you approved the administrator prompt and try again.")
}

// runNotepadRedirectCommand is the elevated one-shot. It re-reads its own
// program path and re-checks every safety rule itself, never trusting the
// process that launched it, writes HKLM and exits with a code. It opens no
// window, settings or data folder.
func runNotepadRedirectCommand(action string) int {
	exe, err := windowsIntegrationExecutable()
	if err != nil || !filepath.IsAbs(exe) {
		return notepadRedirectExitFailed
	}
	current, _, err := notepadRegReadString(notepadIFEOKey, notepadDebuggerValue)
	if err != nil {
		return notepadRedirectExitFailed
	}
	foreign := current != "" && !notepadDebuggerIsNetworkToolkit(current)
	switch action {
	case "set":
		if strings.Contains(exe, "%") {
			return notepadRedirectExitLocation
		}
		if reason, e := editorRegWritableByOthers(exe); e != nil || reason != "" {
			return notepadRedirectExitLocation
		}
		if foreign {
			return notepadRedirectExitForeign
		}
		if strings.EqualFold(current, notepadRedirectCommand(exe)) {
			return notepadRedirectExitDone // already so
		}
		if err := notepadRegSetString(notepadIFEOKey, notepadDebuggerValue, notepadRedirectCommand(exe)); err != nil {
			return notepadRedirectExitFailed
		}
		return notepadRedirectExitDone
	case "remove":
		if current == "" {
			return notepadRedirectExitNothing
		}
		if foreign {
			return notepadRedirectExitForeign // never touch another tool's debugger
		}
		if err := notepadRegDeleteValue(notepadIFEOKey, notepadDebuggerValue); err != nil {
			return notepadRedirectExitFailed
		}
		notepadRegDeleteEmptyKey(notepadIFEOKey)
		return notepadRedirectExitDone
	}
	return notepadRedirectExitFailed
}

func notepadRegUTF16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return nil
	}
	return p
}

// notepadRegReadString reads a REG_SZ/REG_EXPAND_SZ value from HKLM. A missing
// key or value reads as "". Read access to the IFEO key is granted to standard
// users, so this needs no elevation.
func notepadRegReadString(path, name string) (string, bool, error) {
	p := notepadRegUTF16(path)
	if p == nil {
		return "", false, errors.New("invalid registry path")
	}
	var key syscall.Handle
	err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, p, 0, syscall.KEY_QUERY_VALUE, &key)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer syscall.RegCloseKey(key)
	n := notepadRegUTF16(name)
	var kind, size uint32
	err = syscall.RegQueryValueEx(key, n, nil, &kind, nil, &size)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ {
		return "", true, nil
	}
	if size == 0 || size > 64<<10 {
		return "", true, nil
	}
	buffer := make([]uint16, (size+1)/2)
	if err = syscall.RegQueryValueEx(key, n, nil, &kind, (*byte)(unsafe.Pointer(&buffer[0])), &size); err != nil {
		return "", false, err
	}
	return syscall.UTF16ToString(buffer), true, nil
}

func notepadRegSetString(path, name, value string) error {
	p := notepadRegUTF16(path)
	if p == nil {
		return errors.New("invalid registry path")
	}
	var key syscall.Handle
	// KEY_SET_VALUE | KEY_QUERY_VALUE; create the notepad.exe subkey if absent.
	r, _, _ := notepadRegCreateKey.Call(uintptr(syscall.HKEY_LOCAL_MACHINE), uintptr(unsafe.Pointer(p)), 0, 0, 0, 0x2|0x1, 0, uintptr(unsafe.Pointer(&key)), 0)
	if r != 0 {
		return syscall.Errno(r)
	}
	defer syscall.RegCloseKey(key)
	units := syscall.StringToUTF16(value)
	data := make([]byte, len(units)*2)
	for i, u := range units {
		data[i*2] = byte(u)
		data[i*2+1] = byte(u >> 8)
	}
	r, _, _ = notepadRegSetValue.Call(uintptr(key), uintptr(unsafe.Pointer(notepadRegUTF16(name))), 0, uintptr(syscall.REG_SZ), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func notepadRegDeleteValue(path, name string) error {
	p := notepadRegUTF16(path)
	if p == nil {
		return errors.New("invalid registry path")
	}
	var key syscall.Handle
	err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, p, 0, syscall.KEY_SET_VALUE, &key)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return err
	}
	defer syscall.RegCloseKey(key)
	r, _, _ := notepadRegDeleteVal.Call(uintptr(key), uintptr(unsafe.Pointer(notepadRegUTF16(name))))
	if r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(r)
	}
	return nil
}

// notepadRegDeleteEmptyKey removes the notepad.exe IFEO subkey only when it
// has no values and no subkeys left, so a key that held only our Debugger is
// cleaned up but one another tool also uses is left in place. Best effort.
func notepadRegDeleteEmptyKey(path string) {
	p := notepadRegUTF16(path)
	if p == nil {
		return
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, p, 0, syscall.KEY_QUERY_VALUE|syscall.KEY_ENUMERATE_SUB_KEYS, &key) != nil {
		return
	}
	var subkeys, values uint32
	r, _, _ := notepadRegQueryInfo.Call(uintptr(key), 0, 0, 0, uintptr(unsafe.Pointer(&subkeys)), 0, 0, uintptr(unsafe.Pointer(&values)), 0, 0, 0, 0)
	syscall.RegCloseKey(key)
	if r != 0 || subkeys != 0 || values != 0 {
		return
	}
	notepadRegDeleteKey.Call(uintptr(syscall.HKEY_LOCAL_MACHINE), uintptr(unsafe.Pointer(p)))
}
