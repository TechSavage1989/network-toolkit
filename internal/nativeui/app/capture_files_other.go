//go:build !windows

package app

// fileDialog has no native dialog outside Windows (the Linux edition keeps
// the web screen); tests replace it through testFileDialog.
func fileDialog(s *Shell, save bool, title, suggested string, filters []fileFilter, ext string, done func(string)) {
	if testFileDialog != nil {
		if path := testFileDialog(save, suggested); path != "" {
			done(path)
		}
	}
}
