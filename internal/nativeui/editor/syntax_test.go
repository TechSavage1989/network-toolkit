package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

const iosSample = `version 17.12
hostname LAB-SW
service timestamps log datetime msec
!
interface GigabitEthernet1/0/1
 description uplink to "core"
 switchport mode access
 switchport access vlan 20
 ip address 192.0.2.1 255.255.255.0
!
line vty 0 4
username admin secret 5 $1$abcdefgh
`

// has reports text drawn in a colour (#rrggbb).
func has(svg, hex string) bool {
	c := ui.Hex(hex)
	return strings.Contains(svg, fmt.Sprintf(`fill="rgba(%d,%d,%d,1.000)" xml:space`, c.R, c.G, c.B))
}

func hasFill(svg, hex string) bool {
	c := ui.Hex(hex)
	return strings.Contains(svg, fmt.Sprintf(`fill="rgba(%d,%d,%d,1.000)"`, c.R, c.G, c.B))
}

func openText(t *testing.T, e *Editor, l *loop, name, text string) *Document {
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	e.OpenPath(path)
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && e.active.HasLine(0) })
	return e.active
}

// paintSyntax paints, lets the colouring pause pass and waits for it.
func paintSyntax(t *testing.T, e *Editor, u *ui.UI, l *loop, h *nativeuitest.Host) string {
	t.Helper()
	u.Layout()
	nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	h.Fire()
	l.pump(t, func() bool { return e.syntaxWin.doc != nil && !e.syntaxWin.pending })
	return nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
}

func TestSyntaxColoursANetworkConfiguration(t *testing.T) {
	e, u, l, _, h := newTestEditor(t, ui.Dark)
	h.Timers = true
	d := openText(t, e, l, "core.cfg", iosSample)
	if got := e.language.Options[0].Text; got != "Auto (Cisco IOS / IOS-XE config)" {
		t.Fatalf("Auto label %q", got)
	}
	svg := paintSyntax(t, e, u, l, h)
	// Keywords in the auto palette's dark keyword colour, comments, numbers.
	for _, colour := range []string{"#91b7ff", "#83b69d", "#b69ce8", "#e3b978", "#78d7dc"} {
		if !has(svg, colour) {
			t.Errorf("no text in %s", colour)
		}
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "syntax-ios-dark")
	// Choosing Plain text removes the colours.
	e.language.OnChange("text")
	if d.Language != "text" || e.view.Syntax(&u.Ctx, d, 0, 5) != nil {
		t.Fatal("Plain text still coloured")
	}
	// Highlight off removes them too.
	e.language.OnChange("")
	e.syntax.OnChange(false)
	if e.view.Syntax(&u.Ctx, d, 0, 5) != nil {
		t.Fatal("Highlight off still coloured")
	}
}

func TestSyntaxColoursCodeInEveryPalette(t *testing.T) {
	e, u, l, _, h := newTestEditor(t, ui.Light)
	h.Timers = true
	openText(t, e, l, "app.js", "// made-up\nconst host = '192.0.2.4';\nfunction ping(n) { return n + 1; }\n")
	if got := e.language.Options[0].Text; got != "Auto (JavaScript)" {
		t.Fatalf("Auto label %q", got)
	}
	svg := paintSyntax(t, e, u, l, h)
	if !has(svg, "#315ca9") || !has(svg, "#49816b") {
		t.Fatal("light auto colours missing")
	}
	e.palette.OnChange("forest")
	svg = nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	if !hasFill(svg, "#1f322b") || !has(svg, "#a5cde2") {
		t.Fatal("forest palette not applied")
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "syntax-js-forest")
}
