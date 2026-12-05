package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// The golden files are report-export.js's own output for testdata/report.json
// (UTC, 12-hour clock): node with globalThis.state.resultTimePreferences set,
// then toHTML and toText. Regenerate them when report-export.js changes.
func TestReportExportMatchesThePage(t *testing.T) {
	raw, err := os.ReadFile("testdata/report.json")
	if err != nil {
		t.Fatal(err)
	}
	report, err := parseOrdered(raw)
	if err != nil {
		t.Fatal(err)
	}
	hours := "12"
	dir := "testdata/report.golden"
	if d := os.Getenv("REPORT_GOLDEN_24"); d != "" {
		hours, dir = "24", d+"/report.golden"
	}
	setTimePreferences(map[string]any{"zoneMode": "utc", "hourFormat": hours})
	defer setTimePreferences(nil)
	for _, c := range []struct {
		file string
		got  string
	}{{dir + ".html", reportHTML(report)}, {dir + ".txt", reportText(report)}} {
		want, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		if c.got != string(want) {
			w := string(want)
			i := 0
			for i < len(w) && i < len(c.got) && w[i] == c.got[i] {
				i++
			}
			lo := i - 120
			if lo < 0 {
				lo = 0
			}
			t.Errorf("%s differs at byte %d:\nwant …%s\n got …%s", c.file, i, clipDiff(w[lo:], 300), clipDiff(c.got[lo:], 300))
		}
	}
}

func clipDiff(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.ReplaceAll(s, "\r", `\r`)
}

// findButton looks through the page and its overlays for a button.
func findButton(h *harness, text string) *ui.Button {
	var found *ui.Button
	var walk func(w ui.Widget)
	walk = func(w ui.Widget) {
		if b, ok := w.(*ui.Button); ok && b.Text == text && found == nil {
			found = b
		}
		if c, ok := w.(*exportChoice); ok && c.Button.Text == text && found == nil {
			found = c.Button
		}
		for _, c := range w.Base().Children {
			walk(c)
		}
	}
	for _, o := range h.ui.Overlays() {
		walk(o.Widget)
	}
	walk(h.shell)
	return found
}

func TestReportsExportAndImport(t *testing.T) {
	r := overviewRoutes()
	job := map[string]any{"id": "000000000000000000000001", "tool": "ping", "target": "192.0.2.10", "status": "completed",
		"started": "2026-12-05T10:00:00Z", "finished": "2026-12-05T10:00:05Z", "result": map[string]any{"summary": "4 of 4 replies", "data": map[string]any{"avgMs": 1.5}},
		"events": []any{map[string]any{"time": "2026-12-05T10:00:01Z", "level": "info", "message": "Reply from 192.0.2.10"}}}
	r["/api/jobs/000000000000000000000001"] = job
	r["/api/state"] = map[string]any{"reportLabel": "=Lab check"}
	h := newHarness(t, fakeEngine(t, r))
	dir := t.TempDir()
	var asked []string
	app.SetTestFileDialog(func(save bool, suggested string) string {
		asked = append(asked, suggested)
		if !save {
			return filepath.Join(dir, "in.json")
		}
		return filepath.Join(dir, "out"+filepath.Ext(suggested))
	})
	defer app.SetTestFileDialog(nil)
	h.shell.Show("reports")
	h.pump(func() bool { return strings.Contains(h.painted(), "192.0.2.10") })
	// The file name comes from the saved report label: wait until /api/state
	// has loaded it, or Export may fall back to the default name.
	h.pump(func() bool { return envOf(h.shell).app.State.String("reportLabel", "") != "" })
	for _, c := range []struct{ button, file, want string }{
		{"HTML report", "out.html", "<h2>Ping</h2>"},
		{"TXT list", "out.txt", "Summary: 4 of 4 replies\r\n"},
		{"CSV data", "out.csv", "\"\t=Lab check\""},
		{"JSON report", "out.json", `"summary": "4 of 4 replies"`},
	} {
		findButton(h, "Export").OnClick()
		h.ui.Layout()
		b := findButton(h, c.button)
		if b == nil {
			t.Fatalf("no %s choice", c.button)
		}
		b.OnClick()
		path := filepath.Join(dir, c.file)
		// The export writes in the background: wait for the whole file, not
		// only for it to exist.
		var data []byte
		h.pump(func() bool { data, _ = os.ReadFile(path); return strings.Contains(string(data), c.want) })
		for _, o := range h.ui.Overlays() {
			if d, ok := o.Widget.(*ui.Dialog); ok {
				d.Close()
			}
		}
	}
	if !strings.HasPrefix(asked[0], "Lab_check_") {
		t.Errorf("suggested name %q", asked[0])
	}

	// Import the JSON just written: member order is kept for a new export.
	data, _ := os.ReadFile(filepath.Join(dir, "out.json"))
	if err := os.WriteFile(filepath.Join(dir, "in.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := readReport(filepath.Join(dir, "in.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rep.rawJobs[0]), `"finished":"2026-12-05T10:00:05Z","id":"000000000000000000000001"`) {
		t.Errorf("order changed: %s", rep.rawJobs[0])
	}
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{"jobs":[{"tool":"ping"}]}`), 0o600)
	if _, err := readReport(bad); err == nil || err.Error() != "The report contains invalid diagnostic entries." {
		t.Errorf("bad report: %v", err)
	}
	_ = os.WriteFile(bad, []byte(`{"jobs":[null]}`), 0o600)
	if _, err := readReport(bad); err == nil {
		t.Error("null job accepted")
	}
}
