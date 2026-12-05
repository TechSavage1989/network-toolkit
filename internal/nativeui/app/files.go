package app

// Exported file dialogs for pages in other packages (the Terminal's .msyn
// import and export). They run the same dialog as the capture page.

// FileFilter is one "Label (*.ext)" choice of a file dialog.
type FileFilter struct{ Label, Pattern string }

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
