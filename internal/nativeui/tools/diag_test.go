package tools

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// diagJobs are the README screenshot jobs (scripts/readme-screenshots.browser.cjs
// data): synthetic, documentation addresses only.
func diagJobs(t *testing.T) map[string]map[string]any {
	b, err := os.ReadFile("testdata/diag-jobs.json")
	if err != nil {
		t.Fatal(err)
	}
	var jobs map[string]map[string]any
	if err := json.Unmarshal(b, &jobs); err != nil {
		t.Fatal(err)
	}
	return jobs
}

func diagRoutes(job map[string]any) map[string]any {
	r := overviewRoutes()
	brief := map[string]any{}
	for k, v := range job {
		if k != "events" && k != "result" {
			brief[k] = v
		}
	}
	tool := job["tool"].(string)
	r["/api/jobs"] = []any{brief}
	r["/api/jobs/"+job["id"].(string)] = job
	r["/api/state"] = map[string]any{
		"resultTimePreferences": map[string]any{"hourFormat": "12", "zoneMode": "utc"},
		"target":                job["target"],
		"forms":                 map[string]any{tool: job["options"]},
		"networkRange":          job["target"],
	}
	return r
}

func TestDiagnosticResultsShowEachTool(t *testing.T) {
	nativeuitest.LoadIcons(t)
	jobs := diagJobs(t)
	want := map[string][]string{
		"dns":      {"DNS lookup results", "Resolved IP addresses", "192.0.2.10, 192.0.2.11, 2001:db8::10", "Resolver", "192.0.2.53", "9 of 9 records include a resolver-reported TTL", "mail.example.com"},
		"tcp":      {"Checked", "Open", "SSH", "No response before the timeout"},
		"trace":    {"Destination reached.", "gateway.example.com", "Hop"},
		"ping":     {"Total elapsed", "Received", "Response time"},
		"http":     {"HTTP status", "200"},
		"tls":      {"Certificate validation passed."},
		"smtp":     {"TCP connection", "STARTTLS"},
		"monitor":  {"595"},
		"discover": {"Network discovery", "responded", "hosts finished", "printer-2f.example.com", "Device details", "Copy details"},
	}
	discoverSelected["readme-discover|2026-11-02T09:00:00.000Z"] = "readme-discover|192.0.2.10"
	for name, words := range want {
		t.Run(name, func(t *testing.T) {
			job := jobs[name]
			tool := job["tool"].(string)
			h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
			diagPanelViews[tool] = "results"
			defer delete(diagPanelViews, tool)
			h.shell.Show(tool)
			h.pump(func() bool {
				p := h.painted()
				for _, w := range words {
					if !strings.Contains(p, w) {
						return false
					}
				}
				return true
			})
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "diag-"+name)
			diagPanelViews[tool] = "configuration"
			h.ui.Layout()
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "diag-"+name+"-config")
		})
	}
}

func newSVGHarness(t *testing.T, e *engine.Client) *harness {
	h := newHarness(t, e)
	h.ui = ui.NewUI(ui.Dark, nativeuitest.NewHost(), h.shell)
	h.ui.Resize(ui.Size{W: 1280, H: 800})
	return h
}
