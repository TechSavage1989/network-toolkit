//go:build windows

package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// The Open and Save As pickers are the Windows common dialogs, owned by the
// active window (the editor's) so they are modal to it.

var (
	comdlg32          = syscall.NewLazyDLL("comdlg32.dll")
	pGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	pGetSaveFileNameW = comdlg32.NewProc("GetSaveFileNameW")
	pCommDlgError     = comdlg32.NewProc("CommDlgExtendedError")
	pGetActiveWindow  = syscall.NewLazyDLL("user32.dll").NewProc("GetActiveWindow")
)

type openFileName struct {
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
	ofnExplorer        = 0x00080000
	ofnDontAddToRecent = 0x02000000
)

func utf16z(s string) *uint16 {
	b := utf16.Encode([]rune(s + "\x00"))
	return &b[0]
}

func runPicker(save bool, suggest string) (string, error) {
	buf := make([]uint16, 32768)
	if suggest != "" {
		copy(buf, utf16.Encode([]rune(suggest)))
	}
	filter := utf16.Encode([]rune("All files (*.*)\x00*.*\x00Text files (*.txt)\x00*.txt\x00\x00"))
	owner, _, _ := pGetActiveWindow.Call()
	o := openFileName{Owner: owner, Filter: &filter[0], FilterIndex: 1, File: &buf[0], MaxFile: uint32(len(buf)), Flags: ofnExplorer | ofnHideReadOnly | ofnNoChangeDir | ofnPathMustExist}
	o.Size = uint32(unsafe.Sizeof(o))
	proc := pGetOpenFileNameW
	if save {
		o.Flags |= ofnOverwritePrompt
		o.Title = utf16z("Save as")
		if dir := filepath.Dir(suggest); suggest != "" && filepath.IsAbs(suggest) {
			o.InitialDir = utf16z(dir)
			name := utf16.Encode([]rune(filepath.Base(suggest)))
			clear(buf)
			copy(buf, name)
		}
		proc = pGetSaveFileNameW
	} else {
		o.Flags |= ofnFileMustExist
		o.Title = utf16z("Open file")
	}
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&o)))
	if ok == 0 {
		code, _, _ := pCommDlgError.Call()
		if code == 0 {
			return "", errCancelled
		}
		return "", fmt.Errorf("the file picker failed (0x%x)", code)
	}
	path := syscall.UTF16ToString(buf)
	if path == "" {
		return "", errors.New("no file was chosen")
	}
	return path, nil
}

func openFileDialog() (string, error)               { return runPicker(false, "") }
func saveFileDialog(suggest string) (string, error) { return runPicker(true, suggest) }
