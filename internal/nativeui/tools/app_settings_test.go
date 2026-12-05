package tools

import (
	"os"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestMain(m *testing.M) {
	// The update scheduler's timers would outlive each test's window.
	autoUpdates = false
	os.Exit(m.Run())
}

func settingsRoutes() map[string]any {
	r := overviewRoutes()
	r["/api/storage"] = map[string]any{"rootDir": `C:\Tools\Network Toolkit\Data`, "workspaceDir": `C:\Tools\Network Toolkit\Data`, "defaultDir": `C:\Users\example\AppData\Local\Network Toolkit`}
	r["/api/vendors/status"] = map[string]any{"source": "IEEE MA-L", "sourceDate": "2026-11-01", "entries": 38412, "bundled": true}
	r["/api/updates/status"] = map[string]any{"currentVersion": "1.21.110", "supported": true, "channel": "stable", "hasUpdate": true,
		"executable": map[string]any{"currentPath": `C:\Tools\Network Toolkit\Network_Toolkit.exe`},
		"latest":     map[string]any{"version": "1.21.111", "notes": "## What's new\n- Pages open faster.\n- **Clearer** update steps.\n## Additional details\n- Engine timing fixes."}}
	return r
}

func TestAppSettingsDialog(t *testing.T) {
	cases := []struct {
		name, section string
		words         []string
	}{
		{"settings-general", "general", []string{"Search settings", "Default report label", "App data location", "Current data folder",
			`C:\Tools\Network Toolkit\Data`, "Apply for next launch", "Delete data and close", "Vendor database", "Bundled database", "38,412", "Update database"}},
		{"settings-appearance", "appearance", []string{"Choose a neutral dark or light interface.", "App accent color", "Default", "Timestamps", "Clock format", "Preview:"}},
		{"settings-updates", "updates", []string{"Automatic update checks", "Beta updates (opt in)", "Installed version: 1.21.110", "Check for updates",
			"Latest release: 1.21.111 (Stable)", "What's new", "Pages open faster.", "Clearer update steps.", "Additional details", "Download update",
			"Import a downloaded update instead"}},
		{"settings-transfers", "transfers", []string{"Protocol-specific transfer preferences", "Open SFTP preferences", "Open TFTP preferences"}},
		{"settings-confirmations", "confirmations", []string{"Stop the app", "Quit app"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			h := newSVGHarness(t, fakeEngine(t, settingsRoutes()))
			e := envOf(h.shell)
			h.shell.Show("overview")
			h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() && e.app.Jobs.Online() })
			e.openAppSettings(c.section)
			defer func() {
				if openSettings != nil {
					openSettings.dlg.Close()
				}
				delete(updaters, e)
			}()
			var missing []string
			defer func() {
				if t.Failed() {
					t.Logf("missing %q", missing)
				}
			}()
			h.pump(func() bool {
				p := h.painted()
				missing = nil
				for _, w := range c.words {
					if !strings.Contains(p, w) {
						missing = append(missing, w)
					}
				}
				return len(missing) == 0
			})
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, c.name)
		})
	}
}

func TestSettingsSearchFiltersSections(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil })
	e.openAppSettings("")
	defer openSettings.dlg.Close()
	openSettings.search.SetValue("vendor")
	openSettings.filter()
	for key, sec := range openSettings.sections {
		if want := key != "general"; sec.Hidden != want {
			t.Errorf("section %s hidden=%v", key, sec.Hidden)
		}
	}
}

func TestReleaseNotesParse(t *testing.T) {
	h, full := parseReleaseNotes("# Network Toolkit 1.2.3\n## What's new\n- One.\n- Two `code`.\n## Additional details\n- Tech.", "1.2.3")
	if strings.Join(h, "|") != "One.|Two code." || full != "• Tech." {
		t.Fatalf("%q %q", h, full)
	}
	h, full = parseReleaseNotes("- a\n- b\n- c\n- d\n- e\n\nMore text.", "1")
	if len(h) != 4 || full != "• e\nMore text." {
		t.Fatalf("%q %q", h, full)
	}
}

func TestCommandPaletteAndHelp(t *testing.T) {
	nativeuitest.LoadIcons(t)
	h := newSVGHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil })
	h.shell.OnSearch()
	h.pump(func() bool { return strings.Contains(h.painted(), "Arrow keys to choose") })
	openPalette.input.SetValue("trace")
	e.renderPalette()
	h.pump(func() bool {
		p := h.painted()
		return strings.Contains(p, "Trace route") && strings.Contains(p, "Diagnose")
	})
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "palette-search")
	ran := ""
	openPalette.items[0].Run = func() { ran = "yes" }
	e.runCommand(openPalette.items[0])
	if ran != "yes" || openPalette != nil {
		t.Fatalf("command did not run or palette stayed open")
	}
	h.shell.OnHelp()
	h.pump(func() bool { return strings.Contains(h.painted(), "Open this help sheet") })
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "palette-help")
	openPalette.dlg.Close()
}
