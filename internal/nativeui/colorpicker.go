package nativeui

import (
	"math"
	"strconv"
)

// ColorButton is .ntk-color-trigger (buttonHTML): a colour chip and its
// hex code that opens the colour picker. Apply sets Value and calls
// OnApply; the options' OnPreview and OnCancel pass through.
type ColorButton struct {
	Node
	Value string
	// Compact is the 28 px trigger of the syntax and prompt rows
	// (padding 4px 7px, gap 6px).
	Compact bool
	// Underline draws the chip as a 3 px underline (.is-underline).
	Underline bool
	// Options is what the picker opens with; Title defaults to
	// "Choose color" and Value is always the button's.
	Options ColorPickerOptions
}

// NewColorButton makes a trigger for value; label names the setting
// ("Choose <label>" is its accessible name and tooltip).
func NewColorButton(value, label string, onApply func(string)) *ColorButton {
	b := &ColorButton{}
	b.Focusable, b.Cursor = true, CursorHand
	b.SetValue(value)
	b.Label, b.Tooltip = "Choose "+label, "Choose "+label
	if onApply != nil {
		b.Options.OnApply = func(v string, _ bool) { onApply(v) }
	}
	return b
}

// SetValue changes the shown colour without calling anything (syncButton).
func (b *ColorButton) SetValue(v string) {
	if p, ok := ParseColor(v, true); ok {
		b.Value = p.Hex
	} else if b.Value == "" {
		b.Value = "#6eabff"
	}
}

func (b *ColorButton) metrics() (padV, padH, gap float64) {
	if b.Compact {
		return 4, 7, 6
	}
	return 6, 9, 9
}

func (b *ColorButton) Measure(x *Ctx, _ Size) Size {
	padV, padH, gap := b.metrics()
	f := x.Theme.MonoFont(11, WeightNormal)
	w := 2 + 2*padH + 30 + gap + x.Measure(f, b.Value).W
	h := 2 + 2*padV + 24
	return measureFixed(&b.Node, Size{math.Ceil(w), math.Max(h, 34)})
}

func (b *ColorButton) Layout(_ *Ctx, r Rect) { b.Bounds = r }

func (b *ColorButton) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	r := b.Bounds
	_, padH, gap := b.metrics()
	c.FillRoundRect(r, 7, t.Input)
	border := t.Border
	if x.Hovered(b) && !b.Disabled {
		border = t.Faint
	}
	c.StrokeRoundRect(r, 7, 1, border)
	chip := Rect{r.X + 1 + padH, r.Y + (r.H-24)/2, 30, 24}
	col := Hex(b.Value)
	if b.Underline {
		c.FillRect(Rect{chip.X, chip.Bottom() - 3, chip.W, 3}, col)
	} else {
		PaintSwatch(x, c, chip, 5, col)
	}
	f := t.MonoFont(11, WeightNormal)
	tx := chip.Right() + gap
	TextCentered(c, f, t.Text, tx, r, TextFits(c, f, b.Value, r.Right()-1-padH-tx))
	if x.FocusVisible(b) {
		c.StrokeRoundRect(r.Inset(Uniform(-3)), 10, 2, t.Text)
	}
}

func (b *ColorButton) open(x *Ctx) {
	o := b.Options
	o.Value = b.Value
	apply := o.OnApply
	o.OnApply = func(v string, reset bool) {
		b.Value = v
		if apply != nil {
			apply(v, reset)
		}
	}
	o.restore = b
	OpenColorPicker(x, o)
}

func (b *ColorButton) Event(x *Ctx, e *Event) bool {
	if b.Disabled {
		return false
	}
	switch e.Kind {
	case MouseDown:
		return e.Button == ButtonLeft
	case MouseUp:
		if e.Button == ButtonLeft && b.Bounds.Contains(e.Pos) {
			b.open(x)
		}
		return true
	case KeyDown:
		if e.Key == KeyEnter || e.Key == KeySpace {
			b.open(x)
			return true
		}
	}
	return false
}

// PaintSwatch draws .ntk-color-chip/.ntk-color-swatch: the colour over a
// 12 px checkerboard (seen through a translucent colour) with a border.
func PaintSwatch(x *Ctx, c Canvas, r Rect, rad float64, col Color) {
	t := x.Theme
	if col.A < 255 {
		c.FillRoundRect(r, rad, Hex("#ffffff"))
		c.PushClip(r.Inset(Uniform(1)))
		for yy, row := r.Y, 0; yy < r.Bottom(); yy, row = yy+6, row+1 {
			for xx, k := r.X, row; xx < r.Right(); xx, k = xx+6, k+1 {
				if k%2 == 0 {
					c.FillRect(Rect{xx, yy, 6, 6}, Hex("#cccccc"))
				}
			}
		}
		c.PopClip()
	}
	c.FillRoundRect(r, rad, col)
	c.StrokeRoundRect(r, rad, 1, t.Border)
}

// ColorPickerOptions is open()'s options.
type ColorPickerOptions struct {
	Title        string
	Value        string
	DefaultValue string
	AllowAlpha   bool
	// Background and Semantic feed the advisories.
	Background string
	Semantic   []SemanticColor
	OnPreview  func(hex string, reset bool)
	OnApply    func(hex string, reset bool)
	OnCancel   func(initial string)
	restore    Widget
}

// ColorPicker is the open picker (.ntk-color-dialog).
type ColorPicker struct {
	*Dialog
	opt        ColorPickerOptions
	initial    ParsedColor
	def        ParsedColor
	hasDef     bool
	draft      ParsedColor
	hsv        HSV
	reset      bool
	invalid    bool
	closed     bool
	prefs      ColorPrefs
	initSaved  []string
	palette    string
	fields     map[string]*TextField
	sliders    map[string]*Slider
	outputs    map[string]*Label
	plane      *colorPlane
	preview    *swatchChip
	previewHex *Label
	errLabel   *Label
	advice     *Label
	status     *Label
	presets    *Box
	recent     *Box
	saved      *Box
	saveBtn    *Button
	copyBtns   []*Button
	applyBtn   *Button
	x          *Ctx
}

var activePicker *ColorPicker

// CloseColorPicker cancels the open picker, if any (cancel()).
func CloseColorPicker() {
	if activePicker != nil {
		activePicker.finish(false)
	}
}

// OpenColorPicker opens the picker; it returns nil (and opens nothing) when
// Value is not a colour the options allow.
func OpenColorPicker(x *Ctx, opt ColorPickerOptions) *ColorPicker {
	CloseColorPicker()
	initial, ok := ParseColor(opt.Value, opt.AllowAlpha)
	if !ok {
		return nil
	}
	p := &ColorPicker{opt: opt, initial: initial, draft: initial, hsv: RGBToHSV(initial), x: x,
		fields: map[string]*TextField{}, sliders: map[string]*Slider{}, outputs: map[string]*Label{}, palette: ColorPaletteNames[0]}
	p.def, p.hasDef = ParseColor(opt.DefaultValue, opt.AllowAlpha)
	p.prefs = colorPrefs()
	p.initSaved = append([]string(nil), p.prefs.Saved...)
	title := opt.Title
	if title == "" {
		title = "Choose color"
	}
	p.Dialog = NewDialog(title, p.body(), p.footer()...)
	p.Dialog.Width, p.Dialog.HeadH, p.Dialog.TitleSize, p.Dialog.PadX = 570, 56, 15, 17
	p.Dialog.SetPadding(Sym(15, 17), Sym(13, 17))
	resetBtn := NewButton("Reset to default", "", BtnGhost, func() {
		if p.hasDef {
			p.change(p.def.Hex, nil, false, true)
		}
	})
	resetBtn.Disabled = !p.hasDef
	p.Dialog.SetFootStart(resetBtn)
	p.Dialog.foot.Gap = 10
	p.Dialog.OnClose = func() { p.finish(false) }
	activePicker = p
	p.Dialog.Show(x)
	p.sync(nil)
	p.syncPalettes()
	x.Focus(p.fields["hex"])
	p.fields["hex"].SelectAll()
	return p
}

// Draft is the colour the picker shows now.
func (p *ColorPicker) Draft() string { return p.draft.Hex }

func (p *ColorPicker) footer() []Widget {
	cancel := NewButton("Cancel", "", BtnGhost, func() { p.finish(false) })
	p.applyBtn = NewButton("Apply", "", BtnInverse, func() { p.apply() })
	return []Widget{cancel, p.applyBtn}
}

func smallLabel(s string) *Label { return &Label{Text: s, Size: 10, Tone: ToneMuted} }

func (p *ColorPicker) body() Widget {
	allow := p.opt.AllowAlpha
	// Current and Preview.
	box := func(label string, chip Widget, code *Label) Widget {
		b := VBox(5, smallLabel(label), HBox(9, chip, code))
		b.StyleFn = func(x *Ctx) Style {
			return Style{Border: x.Theme.Border, BorderW: 1, Radius: 8, Padding: Uniform(10)}
		}
		return b
	}
	p.preview = &swatchChip{}
	p.preview.FixedW, p.preview.FixedH = 30, 24
	p.previewHex = &Label{Text: p.draft.Hex, Size: 11, Mono: true}
	orig := &swatchChip{col: p.initial.Color()}
	orig.FixedW, orig.FixedH = 30, 24
	previewRow := &fracRow{Fr: []float64{1, 1}, Gap: 12}
	previewRow.Children = []Widget{
		box("Current", orig, &Label{Text: p.initial.Hex, Size: 11, Mono: true}),
		box("Preview", p.preview, p.previewHex),
	}

	// Plane and sliders.
	p.plane = &colorPlane{p: p}
	p.plane.Cursor = CursorCross
	channels := [][3]string{{"h", "Hue", "359"}, {"s", "Saturation", "100"}, {"v", "Brightness", "100"}}
	if allow {
		channels = append(channels, [3]string{"a", "Opacity", "100"})
	}
	sliders := VBox(5)
	for _, ch := range channels {
		key := ch[0]
		mx, _ := strconv.ParseFloat(ch[2], 64)
		out := smallLabel("")
		p.outputs[key] = out
		lbl := smallLabel(ch[1])
		lbl.Grow = 1
		s := NewSlider(0, mx, 0, func(v float64) { p.channel(key, v) })
		s.Label = ch[1]
		p.sliders[key] = s
		group := VBox(0, HBox(4, lbl, out), s)
		group.Grow = 1
		sliders.Children = append(sliders.Children, group)
	}
	visual := &fracRow{Fr: []float64{1, 1}, Gap: 15, MinH: 160}
	visual.Children = []Widget{p.plane, sliders}

	// HEX and RGB fields with Copy.
	values := &fracRow{Fr: []float64{1, 1.35}, Gap: 9}
	for _, kind := range [][2]string{{"hex", "HEX"}, {"rgb", "RGB"}} {
		k, label := kind[0], kind[1]
		if allow {
			label = map[string]string{"hex": "HEX / HEX alpha", "rgb": "RGB / RGBA"}[k]
		}
		f := NewTextField("", nil)
		f.Mono, f.FontSize, f.Pad, f.Height, f.Label = true, 11, 7, 32, label
		f.OnChange = func(v string) { p.change(v, f, false, false) }
		f.Grow, f.Shrink = 1, true
		p.fields[k] = f
		cp := NewButton("Copy", "", BtnDefault, func() { p.copy(k) })
		cp.Small, cp.Label = true, "Copy "+label
		p.copyBtns = append(p.copyBtns, cp)
		values.Children = append(values.Children, VBox(4, smallLabel(label), HBox(5, f, cp)))
	}

	p.errLabel = &Label{Size: 11, Tone: ToneBad, Wrap: true}
	p.advice = &Label{Size: 11, Tone: ToneWarn, Wrap: true}
	p.status = &Label{Size: 11, Tone: ToneText, Wrap: true}

	opts := make([]Option, len(ColorPaletteNames))
	for i, n := range ColorPaletteNames {
		opts[i] = Option{Value: n, Text: n}
	}
	pal := NewSelect(opts, p.palette, func(v string) { p.palette = v; p.syncPalettes() })
	pal.Small, pal.Label = true, "Preset palette"
	palLabel := Text("Preset palette", 11, WeightNormal, ToneText)
	palLabel.Grow = 1
	palRow := HBox(10, palLabel, pal)

	newSwatches := func() *Box { b := HBox(8); b.Wrap = true; return b }
	p.presets, p.recent, p.saved = newSwatches(), newSwatches(), newSwatches()
	h3 := func(s string) *Label { return Text(s, 11, WeightBold, ToneText) }
	p.saveBtn = NewButton("Save preview color", "", BtnGhost, func() { p.saveDraft() })
	p.saveBtn.Small = true
	savedHead := HBox(8, h3("Saved colors"), Spacer(), p.saveBtn)

	hint := "Preview does not save settings. Apply keeps this color and palette edits; Cancel discards them."
	if allow {
		hint += " Opacity is supported by this setting."
	} else {
		hint += " This setting uses opaque colors only."
	}
	return VBox(12,
		previewRow, visual, values, p.errLabel, p.advice, palRow, p.presets,
		VBox(6, h3("Recent colors"), p.recent),
		VBox(7, savedHead, p.saved),
		&Label{Text: hint, Size: 10, Tone: ToneMuted, Wrap: true},
		p.status,
	)
}

func (p *ColorPicker) setStatus(s string) {
	p.status.Text = s
	p.status.Hidden = s == ""
	p.x.Invalidate()
}

func (p *ColorPicker) validation(msg string) {
	p.invalid = msg != ""
	p.errLabel.Text = msg
	p.errLabel.Hidden = msg == ""
	for _, f := range p.fields {
		f.Invalid = p.invalid
	}
	for _, b := range append([]*Button{p.applyBtn, p.saveBtn}, p.copyBtns...) {
		b.Disabled = p.invalid
	}
}

func (p *ColorPicker) sync(keep *TextField) {
	p.preview.col = p.draft.Color()
	p.previewHex.Text = p.draft.Hex
	for k, f := range p.fields {
		if f != keep {
			if k == "hex" {
				f.SetValue(p.draft.Hex)
			} else {
				f.SetValue(p.draft.RGB)
			}
		}
	}
	vals := map[string]float64{"h": p.hsv.H, "s": p.hsv.S, "v": p.hsv.V, "a": float64(p.draft.A) / 255 * 100}
	for k, s := range p.sliders {
		s.Value = math.Round(vals[k])
		suffix := "%"
		if k == "h" {
			suffix = "°"
		}
		p.outputs[k].Text = strconv.Itoa(int(math.Round(vals[k]))) + suffix
	}
	adv := ColorAdvisories(p.draft.Hex, p.opt.AllowAlpha, p.opt.Background, p.opt.Semantic)
	p.advice.Text = ""
	for i, a := range adv {
		if i > 0 {
			p.advice.Text += " "
		}
		p.advice.Text += a
	}
	p.advice.Hidden = p.advice.Text == ""
	p.errLabel.Hidden = p.errLabel.Text == ""
	p.status.Hidden = p.status.Text == ""
	p.x.Invalidate()
}

func (p *ColorPicker) change(value string, keep *TextField, fromHSV, isReset bool) bool {
	c, ok := ParseColor(value, p.opt.AllowAlpha)
	if !ok {
		if p.opt.AllowAlpha {
			p.validation("Use #RRGGBB, #RRGGBBAA, rgb(0–255, 0–255, 0–255) or rgba(..., 0–1).")
		} else {
			p.validation("Use #RRGGBB or rgb(0–255, 0–255, 0–255). Transparency is not supported.")
		}
		p.x.Invalidate()
		return false
	}
	p.draft, p.reset = c, isReset
	if !fromHSV {
		p.hsv = RGBToHSV(c)
	}
	p.validation("")
	p.sync(keep)
	if p.opt.OnPreview != nil {
		p.opt.OnPreview(c.Hex, p.reset)
	}
	return true
}

func (p *ColorPicker) alpha() float64 {
	if p.opt.AllowAlpha {
		return float64(p.draft.A)
	}
	return -1
}

func (p *ColorPicker) channel(key string, v float64) {
	a := p.alpha()
	switch key {
	case "h":
		p.hsv.H = v
	case "s":
		p.hsv.S = v
	case "v":
		p.hsv.V = v
	case "a":
		a = v / 100 * 255
	}
	p.change(HSVToHex(p.hsv.H, p.hsv.S, p.hsv.V, a), nil, true, false)
}

func (p *ColorPicker) syncPalettes() {
	p.fillSwatches(p.presets, ColorPalettes[p.palette], false)
	p.fillSwatches(p.recent, p.prefs.Recent, false)
	p.fillSwatches(p.saved, p.prefs.Saved, true)
	p.x.Invalidate()
}

func (p *ColorPicker) fillSwatches(box *Box, colors []string, removable bool) {
	box.Children = nil
	for _, v := range colors {
		pc, ok := ParseColor(v, p.opt.AllowAlpha)
		if !ok {
			continue
		}
		hex := pc.Hex
		sw := &swatchButton{onClick: func() { p.change(hex, nil, false, false) }}
		sw.col = pc.Color()
		sw.FixedW, sw.FixedH, sw.Focusable, sw.Cursor = 32, 29, true, CursorHand
		sw.Label, sw.Tooltip = "Use "+hex, "Use "+hex
		item := Widget(sw)
		if removable {
			rm := &removeButton{onClick: func() { p.removeSaved(hex) }}
			rm.FixedW, rm.FixedH, rm.Focusable, rm.Cursor = 21, 27, true, CursorHand
			rm.Label, rm.Tooltip = "Remove saved "+hex, "Remove saved "+hex
			item = HBox(2, sw, rm)
		}
		box.Children = append(box.Children, item)
	}
	if len(box.Children) == 0 {
		msg := "None yet."
		if len(colors) > 0 {
			msg = "No opaque colors available for this setting."
		}
		box.Children = []Widget{&Label{Text: msg, Size: 10, Tone: ToneMuted}}
	}
}

func (p *ColorPicker) removeSaved(hex string) {
	out := []string{}
	for _, c := range p.prefs.Saved {
		if c != hex {
			out = append(out, c)
		}
	}
	p.prefs.Saved = out
	p.syncPalettes()
	p.x.Focus(p.saveBtn)
	p.setStatus("Saved color removed from this draft. Apply to keep the change.")
}

func (p *ColorPicker) saveDraft() {
	if p.invalid {
		return
	}
	if containsString(p.prefs.Saved, p.draft.Hex) {
		p.setStatus("This color is already saved.")
		return
	}
	if len(p.prefs.Saved) >= ColorLimits.Saved {
		p.setStatus("Saved palette is full (24 colors). Remove one before adding another.")
		return
	}
	p.prefs.Saved = append(p.prefs.Saved, p.draft.Hex)
	p.syncPalettes()
	p.setStatus("Color added to this draft palette. Apply to save it.")
}

func (p *ColorPicker) copy(kind string) {
	if p.invalid {
		return
	}
	v := p.draft.Hex
	if kind == "rgb" {
		v = p.draft.RGB
	}
	name := map[string]string{"hex": "HEX", "rgb": "RGB"}[kind]
	if p.x.Host != nil && p.x.Host.SetClipboardText(v) {
		p.setStatus("Copied " + name + " color.")
		return
	}
	f := p.fields[kind]
	p.x.Focus(f)
	f.SelectAll()
	p.setStatus("Copy is unavailable. The value is selected for manual copying.")
}

// apply merges the draft palette into the latest preferences, as Apply does:
// colours removed here are removed, added ones appended, the draft goes to
// the front of the recent colours.
func (p *ColorPicker) apply() {
	if p.invalid || p.closed {
		return
	}
	latest := colorPrefs()
	var removed, added []string
	for _, c := range p.initSaved {
		if !containsString(p.prefs.Saved, c) {
			removed = append(removed, c)
		}
	}
	for _, c := range p.prefs.Saved {
		if !containsString(p.initSaved, c) {
			added = append(added, c)
		}
	}
	merged := []string{}
	for _, c := range latest.Saved {
		if !containsString(removed, c) {
			merged = append(merged, c)
		}
	}
	for _, c := range added {
		if !containsString(merged, c) {
			merged = append(merged, c)
		}
	}
	if len(merged) > ColorLimits.Saved {
		p.setStatus("The saved palette changed elsewhere and is now full. Cancel and reopen to review it.")
		return
	}
	recent := []string{p.draft.Hex}
	for _, c := range latest.Recent {
		if c != p.draft.Hex {
			recent = append(recent, c)
		}
	}
	if len(recent) > ColorLimits.Recent {
		recent = recent[:ColorLimits.Recent]
	}
	p.prefs = ColorPrefs{Recent: recent, Saved: merged}
	if colorConfig.SetPrefs != nil {
		if err := colorConfig.SetPrefs(NormalizeColorPrefs(p.prefs)); err != nil {
			p.setStatus("Could not save the color palette. Your preview has not been applied.")
			return
		}
	}
	p.finish(true)
}

func (p *ColorPicker) finish(applied bool) {
	if p.closed {
		return
	}
	p.closed = true
	if activePicker == p {
		activePicker = nil
	}
	p.Dialog.OnClose = nil
	p.Dialog.Close()
	if applied {
		if p.opt.OnApply != nil {
			p.opt.OnApply(p.draft.Hex, p.reset)
		}
	} else if p.opt.OnCancel != nil {
		p.opt.OnCancel(p.initial.Hex)
	}
	if p.opt.restore != nil {
		p.x.Focus(p.opt.restore)
	}
	p.x.Invalidate()
}

// colorPlane is .ntk-color-plane: saturation across, brightness up, for
// the current hue, with the round position marker.
type colorPlane struct {
	Node
	p    *ColorPicker
	drag bool
}

func (c *colorPlane) Measure(_ *Ctx, avail Size) Size {
	w := 200.0
	if !math.IsInf(avail.W, 1) && avail.W > 0 {
		w = avail.W
	}
	return Size{w, 160}
}
func (c *colorPlane) Layout(_ *Ctx, r Rect) { c.Bounds = r }

func (c *colorPlane) Paint(x *Ctx, cv Canvas) {
	r := c.Bounds
	hsv := c.p.hsv
	hue := Hex(HSVToHex(hsv.H, 100, 100, -1))
	cv.FillRoundRect(r, 7, hue)
	in := r.Inset(Uniform(1))
	cv.PushClip(in)
	// linear-gradient(to right, #fff, hue) under linear-gradient(to top,
	// #000, transparent): white fading out across, black fading in down,
	// drawn as 1 px strips.
	for xx := 0.0; xx < in.W; xx++ {
		a := 1 - (xx+0.5)/in.W
		cv.FillRect(Rect{in.X + xx, in.Y, 1, in.H}, Color{255, 255, 255, uint8(clamp(a*255+0.5, 0, 255))})
	}
	for yy := 0.0; yy < in.H; yy++ {
		a := (yy + 0.5) / in.H
		cv.FillRect(Rect{in.X, in.Y + yy, in.W, 1}, Color{0, 0, 0, uint8(clamp(a*255+0.5, 0, 255))})
	}
	cv.PopClip()
	cv.StrokeRoundRect(r, 7, 1, x.Theme.Border)
	px, py := r.X+r.W*hsv.S/100, r.Y+r.H*(1-hsv.V/100)
	m := Rect{px - 6, py - 6, 12, 12}
	cv.StrokeRoundRect(m.Inset(Uniform(-1)), 7, 1, Hex("#000000"))
	cv.StrokeRoundRect(m, 6, 2, Hex("#ffffff"))
}

func (c *colorPlane) point(pos Point) {
	r := c.Bounds
	c.p.hsv.S = clamp((pos.X-r.X)/math.Max(1, r.W)*100, 0, 100)
	c.p.hsv.V = clamp(100-(pos.Y-r.Y)/math.Max(1, r.H)*100, 0, 100)
	c.p.change(HSVToHex(c.p.hsv.H, c.p.hsv.S, c.p.hsv.V, c.p.alpha()), nil, true, false)
}

func (c *colorPlane) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseDown:
		if e.Button != ButtonLeft {
			return false
		}
		c.drag = true
		x.Capture(c)
		c.point(e.Pos)
		return true
	case MouseMove:
		if c.drag {
			c.point(e.Pos)
			return true
		}
	case MouseUp:
		if c.drag {
			c.drag = false
			return true
		}
	}
	return false
}

type swatchChip struct {
	Node
	col Color
}

func (s *swatchChip) Measure(*Ctx, Size) Size { return Size{s.FixedW, s.FixedH} }
func (s *swatchChip) Layout(_ *Ctx, r Rect)   { s.Bounds = r }
func (s *swatchChip) Paint(x *Ctx, c Canvas)  { PaintSwatch(x, c, s.Bounds, 5, s.col) }
func (s *swatchChip) Event(*Ctx, *Event) bool { return false }

type swatchButton struct {
	swatchChip
	onClick func()
}

func (s *swatchButton) Paint(x *Ctx, c Canvas) {
	PaintSwatch(x, c, s.Bounds, 5, s.col)
	if x.FocusVisible(s) {
		c.StrokeRoundRect(s.Bounds.Inset(Uniform(-3)), 8, 2, x.Theme.Text)
	}
}

func (s *swatchButton) Event(x *Ctx, e *Event) bool {
	return (&Button{OnClick: s.onClick, Node: s.Node}).Event(x, e)
}

type removeButton struct {
	Node
	onClick func()
}

func (b *removeButton) Measure(*Ctx, Size) Size { return Size{b.FixedW, b.FixedH} }
func (b *removeButton) Layout(_ *Ctx, r Rect)   { b.Bounds = r }
func (b *removeButton) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	c.FillRoundRect(b.Bounds, 4, t.Panel2)
	c.StrokeRoundRect(b.Bounds, 4, 1, t.Border)
	f := t.SansFont(13, WeightNormal)
	w := c.MeasureText(f, "×").W
	TextCentered(c, f, t.Text, b.Bounds.X+(b.Bounds.W-w)/2, b.Bounds, "×")
	if x.FocusVisible(b) {
		c.StrokeRoundRect(b.Bounds.Inset(Uniform(-3)), 7, 2, t.Text)
	}
}
func (b *removeButton) Event(x *Ctx, e *Event) bool {
	return (&Button{OnClick: b.onClick, Node: b.Node}).Event(x, e)
}

// fracRow lays its children side by side in fr shares of the width
// (grid-template-columns: 1fr 1fr), as tall as the tallest (stretch).
type fracRow struct {
	Node
	Fr   []float64
	Gap  float64
	MinH float64
}

func (f *fracRow) widths(w float64) []float64 {
	total := 0.0
	for _, v := range f.Fr {
		total += v
	}
	free := w - f.Gap*float64(len(f.Children)-1)
	out := make([]float64, len(f.Children))
	for i := range out {
		fr := 1.0
		if i < len(f.Fr) {
			fr = f.Fr[i]
		}
		out[i] = math.Max(0, free*fr/total)
	}
	return out
}

func (f *fracRow) Measure(x *Ctx, avail Size) Size {
	w := avail.W
	if math.IsInf(w, 1) {
		w = 500
	}
	h := f.MinH
	for i, c := range f.Children {
		h = math.Max(h, MeasureOf(x, c, Size{f.widths(w)[i], math.Inf(1)}).H)
	}
	return Size{w, h}
}

func (f *fracRow) Layout(x *Ctx, r Rect) {
	f.Bounds = r
	px := r.X
	for i, w := range f.widths(r.W) {
		f.Children[i].Layout(x, Rect{px, r.Y, w, r.H})
		px += w + f.Gap
	}
}

func (f *fracRow) Paint(x *Ctx, c Canvas)  { PaintChildren(x, c, &f.Node) }
func (f *fracRow) Event(*Ctx, *Event) bool { return false }
