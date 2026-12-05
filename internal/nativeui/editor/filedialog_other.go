//go:build !windows

package editor

import "errors"

var errNoPicker = errors.New("File pickers are available in the Windows edition.")

func openFileDialog() (string, error)       { return "", errNoPicker }
func saveFileDialog(string) (string, error) { return "", errNoPicker }
