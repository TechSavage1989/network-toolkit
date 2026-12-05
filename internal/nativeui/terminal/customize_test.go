package terminal

import (
	"os"
	"path/filepath"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func testWorkspace(t *testing.T) (*Workspace, *ui.UI) {
	t.Helper()
	nativeuitest.LoadIcons(t)
	s := app.NewShell(nil, "0.0.0")
	p := &queuedPoster{}
	s.SetPost(p.post)
	t.Cleanup(p.drain)
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), s)
	u.Resize(ui.Size{W: 1280, H: 800})
	s.Show("terminal")
	u.Layout()
	var w *Workspace
	ui.Walk(s, func(x ui.Widget) bool {
		if ws, ok := x.(*Workspace); ok {
			w = ws
		}
		return w == nil
	})
	return w, u
}

// TestCustomizeRuleSets follows terminal-syntax-ui.js: duplicate, edit,
// switches, delete (armed first), import and Use.
func TestCustomizeRuleSets(t *testing.T) {
	w, _ := testWorkspace(t)
	w.openSyntaxCustomize("network")
	c := w.custom
	if c == nil || c.universal || !c.builtIn {
		t.Fatal("network page not open")
	}
	c.duplicate()
	p := w.syntaxPrefs()
	if len(p.Custom) != 1 || c.builtIn || c.set.ID != p.Custom[0].ID || p.Custom[0].Name != "Network configuration (Cisco and others) (copy)" {
		t.Fatalf("duplicate: %+v", p.Custom)
	}
	id := c.set.ID
	c.set.Rules["red"] = "boom"
	c.set.Regex = false
	c.persist()
	if got := w.syntaxPrefs().Find(id); got == nil || got.Rules["red"] != "boom" {
		t.Fatalf("persist: %+v", got)
	}
	c.setSlot("red", false)
	if !w.syntaxPrefs().IsOff(id, "red") {
		t.Fatal("switch not saved")
	}
	c.setOff(nil)
	if w.syntaxPrefs().IsOff(id, "red") {
		t.Fatal("Turn all colors on")
	}
	c.choose()
	if w.syntaxPrefs().Active != id || w.currentProfile() != id {
		t.Fatal("Use this rule set")
	}
	c.remove()
	if w.syntaxPrefs().Find(id) == nil || !c.deleteArmed {
		t.Fatal("delete must ask first")
	}
	c.remove()
	p = w.syntaxPrefs()
	if p.Find(id) != nil || p.Active != "smart" || c.set.ID != "standard" {
		t.Fatalf("delete: %+v", p)
	}
	path := filepath.Join(t.TempDir(), "my_rules.msyn")
	if err := os.WriteFile(path, []byte("[CustomSyntax]\r\nName=Custom: x\r\nRed=fail,error\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := w.importMsyn(path)
	if err != nil {
		t.Fatal(err)
	}
	set := w.syntaxPrefs().Find(got)
	if set == nil || set.Name != "my rules" || set.Rules["red"] == "" {
		t.Fatalf("import: %+v", set)
	}
	if again, _ := w.importMsyn(path); w.syntaxPrefs().Find(again).Name != "my rules 2" {
		t.Fatal("imported names must be unique")
	}
	c.d.Close()
	if w.custom != nil {
		t.Fatal("closed dialog still tracked")
	}
}
