package nativeui

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The expected values come from web/assets/color-picker.js run in node.
func TestColorParsingMatchesThePage(t *testing.T) {
	cases := []struct {
		in         string
		alpha      bool
		ok         bool
		hex, rgb   string
		r, g, b, a uint8
	}{
		{"#6EABFF", false, true, "#6eabff", "rgb(110, 171, 255)", 110, 171, 255, 255},
		{"#6eabff80", true, true, "#6eabff80", "rgba(110, 171, 255, 0.50196)", 110, 171, 255, 128},
		{"#6eabff80", false, false, "", "", 0, 0, 0, 0},
		{"rgb(1, 2, 3)", false, true, "#010203", "rgb(1, 2, 3)", 1, 2, 3, 255},
		{"rgba(10,20,30,0.5)", true, true, "#0a141e80", "rgba(10, 20, 30, 0.50196)", 10, 20, 30, 128},
		{"rgba(10,20,30,.333)", true, true, "#0a141e55", "rgba(10, 20, 30, 0.33333)", 10, 20, 30, 85},
		{"rgba(10,20,30,.5)", false, false, "", "", 0, 0, 0, 0},
		{"rgb(256,0,0)", true, false, "", "", 0, 0, 0, 0},
		{"#abc", true, false, "", "", 0, 0, 0, 0},
	}
	for _, c := range cases {
		p, ok := ParseColor(c.in, c.alpha)
		if ok != c.ok {
			t.Fatalf("%s: ok %v", c.in, ok)
		}
		if ok && (p.Hex != c.hex || p.RGB != c.rgb || p.R != c.r || p.G != c.g || p.B != c.b || p.A != c.a) {
			t.Fatalf("%s: %+v", c.in, p)
		}
	}
	p, _ := ParseColor("#6eabff", false)
	h := RGBToHSV(p)
	if strconv.FormatFloat(h.H, 'f', 6, 64) != "214.758621" || strconv.FormatFloat(h.S, 'f', 6, 64) != "56.862745" || h.V != 100 {
		t.Fatalf("hsv %+v", h)
	}
	if HSVToHex(215, 57, 100, -1) != "#6eaaff" || HSVToHex(359.5, 100, 50, 128) != "#80000180" {
		t.Fatal("hsvToHex differs from the page")
	}
	if r, _ := ContrastRatio("#ffffff", "#151d29"); strconv.FormatFloat(r, 'f', 6, 64) != "16.940253" {
		t.Fatalf("contrast %v", r)
	}
	adv := ColorAdvisories("#202a38", false, "#151d29", []SemanticColor{{"Error", "#ff8790"}, {"Bg", "#1e2838"}})
	want := []string{
		"Low text contrast against the supplied background (1.17:1). Keep a readable foreground/background pair.",
		"This color is close to Bg. Keep warning, error and success colors distinct; retain their text labels.",
	}
	if !reflect.DeepEqual(adv, want) {
		t.Fatalf("advisories %q", adv)
	}
	n := NormalizeColorPrefs(ColorPrefs{Recent: []string{"#AABBCC", "#aabbcc", "red", "#11223344"}})
	if !reflect.DeepEqual(n, ColorPrefs{Recent: []string{"#aabbcc", "#11223344"}, Saved: []string{}}) {
		t.Fatalf("normalize %+v", n)
	}
}

func TestColorButtonPicksPreviewsAppliesAndKeepsColors(t *testing.T) {
	var prefs ColorPrefs
	ConfigureColorPicker(ColorPickerConfig{GetPrefs: func() ColorPrefs { return prefs }, SetPrefs: func(p ColorPrefs) error { prefs = p; return nil }})
	defer ConfigureColorPicker(ColorPickerConfig{})
	applied, previews := "", []string{}
	b := NewColorButton("#6eabff", "accent", func(v string) { applied = v })
	b.Options.OnPreview = func(v string, _ bool) { previews = append(previews, v) }
	b.Options.DefaultValue = "#25d0c5"
	u, h := newTestUI(VBox(0, b))
	u.Layout()
	u.SetFocus(b)
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	p := activePicker
	if p == nil || len(u.Overlays()) != 1 || u.Focus() != p.fields["hex"] {
		t.Fatal("Enter did not open the picker with the HEX field focused")
	}
	u.Layout()
	// Typing a bad value disables Apply and says why.
	for _, r := range "zz" {
		u.Dispatch(&Event{Kind: Char, Rune: r})
	}
	if !p.applyBtn.Disabled || !strings.HasPrefix(p.errLabel.Text, "Use #RRGGBB or rgb") {
		t.Fatalf("invalid input accepted: %q", p.errLabel.Text)
	}
	p.fields["hex"].SetValue("")
	for _, r := range "#112233" {
		u.Dispatch(&Event{Kind: Char, Rune: r})
	}
	if p.Draft() != "#112233" || p.applyBtn.Disabled || p.fields["rgb"].Value != "rgb(17, 34, 51)" {
		t.Fatalf("draft %s rgb %q", p.Draft(), p.fields["rgb"].Value)
	}
	if previews[len(previews)-1] != "#112233" {
		t.Fatal("no preview")
	}
	// Hue slider moves the draft; the plane follows the pointer.
	u.Layout()
	p.sliders["h"].set(0)
	if !strings.HasPrefix(p.Draft(), "#33") {
		t.Fatalf("hue 0 gave %s", p.Draft())
	}
	pl := p.plane.Bounds
	u.Dispatch(&Event{Kind: MouseDown, Pos: Point{pl.Right() - 1, pl.Y + 1}, Button: ButtonLeft, Clicks: 1})
	u.Dispatch(&Event{Kind: MouseUp, Pos: Point{pl.Right() - 1, pl.Y + 1}, Button: ButtonLeft})
	if p.Draft() != "#ff0000" && p.Draft() != "#fe0101" && !strings.HasPrefix(p.Draft(), "#f") {
		t.Fatalf("plane corner gave %s", p.Draft())
	}
	// Copy, save, reset.
	p.copy("hex")
	if h.clip != p.Draft() {
		t.Fatal("copy")
	}
	p.saveDraft()
	if len(p.prefs.Saved) != 1 || prefs.Saved != nil {
		t.Fatal("save must stay a draft until Apply")
	}
	p.change("#25d0c5", nil, false, true)
	p.apply()
	if applied != "#25d0c5" || b.Value != "#25d0c5" || len(u.Overlays()) != 0 || u.Focus() != b {
		t.Fatalf("apply %q %q overlays %d", applied, b.Value, len(u.Overlays()))
	}
	if len(prefs.Saved) != 1 || prefs.Recent[0] != "#25d0c5" {
		t.Fatalf("prefs %+v", prefs)
	}
	// Escape cancels and reports the initial colour.
	cancelled := ""
	b.Options.OnCancel = func(v string) { cancelled = v }
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEscape})
	if cancelled != "#25d0c5" || activePicker != nil || len(u.Overlays()) != 0 {
		t.Fatal("Escape did not cancel")
	}
	// Painting the open picker works on the recording canvas.
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	u.Layout()
	u.Paint(h.c)
	CloseColorPicker()
}

func TestSelectShowsOptionGroups(t *testing.T) {
	chosen := ""
	sel := NewSelect([]Option{
		{Value: "auto", Text: "Automatic"},
		{Value: "cisco", Text: "Cisco", Group: "Keyword rule sets"},
		{Value: "aruba", Text: "Aruba", Group: "Keyword rule sets"},
		{Value: "moba", Text: "Imported", Group: "Imported"},
	}, "auto", func(v string) { chosen = v })
	u, h := newTestUI(VBox(0, sel))
	u.Layout()
	u.SetFocus(sel)
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyF4})
	m := u.Overlays()[0].Widget.(*Menu)
	var heads []string
	for _, it := range m.Items {
		if it.Header {
			heads = append(heads, it.Text)
		}
	}
	if !reflect.DeepEqual(heads, []string{"Keyword rule sets", "Imported"}) || len(m.Items) != 6 {
		t.Fatalf("items %+v", m.Items)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyArrowDown}) // skips the header
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	if chosen != "cisco" {
		t.Fatalf("chose %q", chosen)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyF4})
	u.Layout()
	u.Paint(h.c)
	m = u.Overlays()[0].Widget.(*Menu)
	if r := m.rows()[1]; m.indexAt(Point{r.X + 5, r.Y + 5}) != -1 {
		t.Fatal("a group header can be chosen")
	}
}

func TestDisclosureOpensAndCloses(t *testing.T) {
	body := Text("Device colors", 11, WeightNormal, ToneMuted)
	d := NewDisclosure("Customize colors", false, body)
	toggles := 0
	d.OnToggle = func(bool) { toggles++ }
	after := Text("after", 11, WeightNormal, ToneMuted)
	u, _ := newTestUI(VBox(0, d, after))
	u.Layout()
	closedY := after.Bounds.Y
	if !body.Hidden {
		t.Fatal("closed body shown")
	}
	hb := d.head.Bounds
	u.Dispatch(&Event{Kind: MouseDown, Pos: Point{hb.X + 4, hb.Y + 4}, Button: ButtonLeft, Clicks: 1})
	u.Dispatch(&Event{Kind: MouseUp, Pos: Point{hb.X + 4, hb.Y + 4}, Button: ButtonLeft})
	u.Layout()
	if !d.Open || body.Hidden || after.Bounds.Y <= closedY || toggles != 1 {
		t.Fatal("click did not open the section")
	}
	u.SetFocus(d.head)
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	u.Layout()
	if d.Open || after.Bounds.Y != closedY || toggles != 2 {
		t.Fatal("Enter did not close the section")
	}
}

func TestSliderKeysAndDrag(t *testing.T) {
	got := -1.0
	s := NewSlider(0, 100, 50, func(v float64) { got = v })
	u, _ := newTestUI(VBox(0, s))
	u.Layout()
	u.SetFocus(s)
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyArrowRight})
	if got != 51 {
		t.Fatal(got)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnd})
	if got != 100 {
		t.Fatal(got)
	}
	r := s.Bounds
	u.Dispatch(&Event{Kind: MouseDown, Pos: Point{r.X, r.Y + 5}, Button: ButtonLeft, Clicks: 1})
	if got != 0 {
		t.Fatal(got)
	}
	u.Dispatch(&Event{Kind: MouseMove, Pos: Point{r.X + r.W/2, r.Y + 50}})
	u.Dispatch(&Event{Kind: MouseUp, Pos: Point{r.X + r.W/2, r.Y + 50}, Button: ButtonLeft})
	if got != 50 {
		t.Fatal(got)
	}
}

func TestFocusIsVisibleOnlyAfterTheKeyboard(t *testing.T) {
	a := NewButton("A", "", BtnDefault, nil)
	b := NewButton("B", "", BtnDefault, nil)
	u, _ := newTestUI(HBox(8, a, b))
	u.Layout()
	x := &u.Ctx
	u.Dispatch(&Event{Kind: MouseDown, Pos: Point{a.Bounds.X + 2, a.Bounds.Y + 2}, Button: ButtonLeft, Clicks: 1})
	u.Dispatch(&Event{Kind: MouseUp, Pos: Point{a.Bounds.X + 2, a.Bounds.Y + 2}, Button: ButtonLeft})
	if !x.Focused(a) || x.FocusVisible(a) {
		t.Fatal("a click showed the focus ring")
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: 0x10}) // Shift alone
	if x.FocusVisible(a) {
		t.Fatal("Shift alone made focus visible")
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyTab})
	if !x.FocusVisible(b) {
		t.Fatal("Tab did not show the focus ring")
	}
	u.Dispatch(&Event{Kind: MouseDown, Pos: Point{a.Bounds.X + 2, a.Bounds.Y + 2}, Button: ButtonLeft, Clicks: 1})
	if x.FocusVisible(a) {
		t.Fatal("a click after Tab kept the ring")
	}
}

func TestFontStretchNarrowsText(t *testing.T) {
	f := Dark.SansFont(4, WeightNormal)
	if f.WidthScale() != 1 {
		t.Fatal("default stretch")
	}
	f.Stretch = 0.55
	if f.WidthScale() != 0.55 || f == Dark.SansFont(4, WeightNormal) {
		t.Fatal("stretch is not part of the font")
	}
}

func TestPasswordFieldKeepsNoCopies(t *testing.T) {
	f := NewTextField("", nil)
	f.Password = true
	u, h := newTestUI(VBox(0, f))
	u.Layout()
	u.SetFocus(f)
	for _, r := range "s3cret" {
		u.Dispatch(&Event{Kind: Char, Rune: r})
	}
	h.clip = ""
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyA, Mods: ModCtrl})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyC, Mods: ModCtrl})
	if h.clip != "" || len(f.undo) != 0 {
		t.Fatal("a password was copied or kept in the undo history")
	}
	plain := NewTextField("", nil)
	u2, _ := newTestUI(VBox(0, plain))
	u2.Layout()
	u2.SetFocus(plain)
	u2.Dispatch(&Event{Kind: Char, Rune: 'a'})
	plain.SetValue("")
	u2.Dispatch(&Event{Kind: KeyDown, Key: KeyZ, Mods: ModCtrl})
	if plain.Value != "" {
		t.Fatal("Ctrl+Z brought back text that SetValue replaced")
	}
}
