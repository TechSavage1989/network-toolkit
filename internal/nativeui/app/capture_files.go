package app

import "io"

type fileFilter struct{ label, pattern string }

// testFileDialog answers file dialogs in tests (non-Windows builds).
var testFileDialog func(save bool, suggested string) string

var exportLabels = map[string]string{"pcapng": "PCAPNG capture (*.pcapng)", "pcap": "PCAP capture (*.pcap)", "csv": "CSV summary (*.csv)", "json": "JSON report (*.json)", "txt": "Text summary (*.txt)"}

func openFileDialog(s *Shell, title string, filters []fileFilter, done func(string)) {
	fileDialog(s, false, title, "", filters, "", done)
}

func saveFileDialog(s *Shell, title, suggested, ext string, done func(string)) {
	label := exportLabels[ext]
	if label == "" {
		label = "*." + ext
	}
	fileDialog(s, true, title, suggested, []fileFilter{{label, "*." + ext}}, ext, done)
}

func ioCopy(w io.Writer, r io.Reader) (int64, error) { return io.Copy(w, r) }
