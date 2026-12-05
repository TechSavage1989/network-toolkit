package app

// FileFilter is one entry of a file dialog's type list ("JSON report", "*.json").
type FileFilter struct{ Label, Pattern string }

func toFilters(in []FileFilter) []fileFilter {
	out := make([]fileFilter, len(in))
	for i, f := range in {
		out[i] = fileFilter{f.Label, f.Pattern}
	}
	return out
}

// OpenFile asks for a file to read; done runs on the window thread with the
// chosen path, and not at all when the user cancels.
func (s *Shell) OpenFile(title string, filters []FileFilter, done func(path string)) {
	fileDialog(s, false, title, "", toFilters(filters), "", done)
}

// SaveFile asks where to save; ext is added when the name has none. Windows
// asks before replacing an existing file.
func (s *Shell) SaveFile(title, suggested, ext string, filters []FileFilter, done func(path string)) {
	fileDialog(s, true, title, suggested, toFilters(filters), ext, done)
}

// SetTestFileDialog answers file dialogs in tests (non-Windows builds).
func SetTestFileDialog(fn func(save bool, suggested string) string) { testFileDialog = fn }

// Exported file dialogs for pages in other packages (the Terminal's .msyn
// import and export). They run the same dialog as the capture page.

// OpenFile asks for a file to open; done gets "" when the user cancels.
func OpenFile(s *Shell, title string, filters []FileFilter, done func(string)) {
	f := make([]fileFilter, len(filters))
	for i, v := range filters {
		f[i] = fileFilter{v.Label, v.Pattern}
	}
	fileDialog(s, false, title, "", f, "", done)
}

// SaveFile asks where to save a file of the given extension.
func SaveFile(s *Shell, title, suggested, label, ext string, done func(string)) {
	fileDialog(s, true, title, suggested, []fileFilter{{label, "*." + ext}}, ext, done)
}
