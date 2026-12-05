//go:build windows

package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	capComdlg        = syscall.NewLazyDLL("comdlg32.dll")
	capGetOpenName   = capComdlg.NewProc("GetOpenFileNameW")
	capGetSaveName   = capComdlg.NewProc("GetSaveFileNameW")
	capUser32        = syscall.NewLazyDLL("user32.dll")
	capForegroundWnd = capUser32.NewProc("GetForegroundWindow")
)

// capOpenFilename is OPENFILENAMEW for Win64 (see desktop/save_dialog_windows.go).
type capOpenFilename struct {
	Size            uint32
	Owner           uintptr
	Instance        uintptr
	Filter          *uint16
	CustomFilter    *uint16
	MaxCustomFilter uint32
	FilterIndex     uint32
	File            *uint16
	MaxFile         uint32
	FileTitle       *uint16
	MaxFileTitle    uint32
	InitialDir      *uint16
	Title           *uint16
	Flags           uint32
	FileOffset      uint16
	FileExtension   uint16
	DefaultExt      *uint16
	CustomData      uintptr
	Hook            uintptr
	TemplateName    *uint16
	Reserved        uintptr
	ReservedWord    uint32
	FlagsEx         uint32
}

const (
	ofnOverwritePrompt = 0x00000002
	ofnHideReadOnly    = 0x00000004
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnNoReadOnlyRet   = 0x00008000
	ofnExplorer        = 0x00080000
	ofnDontAddRecent   = 0x02000000
)

// fileDialog runs the common dialog on its own locked thread, owned by the
// window in front (the app's, since the user just clicked in it), so the
// window keeps painting while it is open.
func fileDialog(s *Shell, save bool, title, suggested string, filters []fileFilter, ext string, done func(string)) {
	// Tests answer the dialog themselves: a real one would wait for a person
	// and, for Open, move the working directory (OFN_NOCHANGEDIR does not
	// apply to GetOpenFileName).
	if testFileDialog != nil {
		if path := testFileDialog(save, suggested); path != "" {
			done(path)
		}
		return
	}
	var spec []rune
	for _, f := range filters {
		spec = append(spec, []rune(f.label+"\x00"+f.pattern+"\x00")...)
	}
	spec = append(spec, 0)
	owner, _, _ := capForegroundWnd.Call()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		filter := utf16.Encode(spec)
		buffer := make([]uint16, 32768)
		if save {
			name, _ := syscall.UTF16FromString(suggested)
			copy(buffer, name)
		}
		t, _ := syscall.UTF16PtrFromString(title)
		d := capOpenFilename{Size: uint32(unsafe.Sizeof(capOpenFilename{})), Owner: owner, Filter: &filter[0], FilterIndex: 1,
			File: &buffer[0], MaxFile: uint32(len(buffer)), Title: t,
			Flags: ofnHideReadOnly | ofnNoChangeDir | ofnPathMustExist | ofnExplorer | ofnDontAddRecent}
		if ext != "" {
			d.DefaultExt, _ = syscall.UTF16PtrFromString(ext)
		}
		proc := capGetOpenName
		if save {
			proc = capGetSaveName
			d.Flags |= ofnOverwritePrompt | ofnNoReadOnlyRet
		} else {
			d.Flags |= ofnFileMustExist
		}
		// GetOpenFileName moves the working directory to the chosen folder
		// whatever OFN_NOCHANGEDIR says; the engine shares this process, so
		// put it back.
		wd, wdErr := os.Getwd()
		ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&d)))
		if wdErr == nil {
			if cur, err := os.Getwd(); err != nil || cur != wd {
				_ = os.Chdir(wd)
			}
		}
		runtime.KeepAlive(filter)
		runtime.KeepAlive(buffer)
		path := ""
		if ok != 0 {
			path = syscall.UTF16ToString(buffer)
			if checkDialogPath(path) != nil {
				path = ""
			}
		}
		if path != "" {
			s.Post(func() { done(path) })
		}
	}()
}

// checkDialogPath refuses device namespaces and alternate data streams.
func checkDialogPath(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("not an absolute path")
	}
	volume := filepath.VolumeName(path)
	if strings.HasPrefix(path, `\\.\`) || strings.HasPrefix(path, `\\?\`) || strings.Contains(path[len(volume):], ":") {
		return errors.New("not a regular file path")
	}
	return nil
}
