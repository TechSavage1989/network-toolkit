package tools

import (
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// xbtn is a .btn whose size the diagnostic workspace sets exactly (the web
// page's many .btn.small variants: test tabs, panel tabs, chips, run).
type xbtn struct {
	ui.Node
	Text, Icon string
	Size       float64 // font size
	Weight     int
	PadH, H    float64
	R          float64
	IconSz     float64
	Gap        float64
	// Kind: "ghost", "primary", "default", "danger", "tab" (selected panel
	// tab), "chip".
	Kind     string
	Selected bool
	// Dot draws a 6 px status dot after the text.
	Dot      func(x *ui.Ctx) ui.Color
	Muted    bool
	OnClick  func()
	IconOnly bool
	MinW     float64
	// Left starts the content at the left padding (justify-content:flex-start).
	Left bool
}

func newXbtn(text, icon, kind string, size, padH, h float64, onClick func()) *xbtn {
	b := &xbtn{Text: text, Icon: icon, Kind: kind, Size: size, Weight: ui.WeightSemibold, PadH: padH, H: h, R: 6, Gap: 7, OnClick: onClick}
	b.IconSz = 16
	b.Focusable, b.Cursor, b.Label = true, ui.CursorHand, text
	return b
}

func (b *xbtn) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(b.Size, b.Weight) }

func (b *xbtn) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	w := 2*b.PadH + 2
	if b.Icon != "" {
		w += b.IconSz
	}
	if b.Text != "" && !b.IconOnly {
		if b.Icon != "" {
			w += b.Gap
		}
		w += x.Measure(b.font(x), b.Text).W
	}
	if b.Dot != nil {
		w += b.Gap + 6
	}
	if b.IconOnly {
		w = math.Max(w, b.H)
	}
	return ui.Size{W: math.Max(math.Ceil(w), b.MinW), H: b.H}
}

func (b *xbtn) Layout(_ *ui.Ctx, r ui.Rect) { b.Bounds = r }

func (b *xbtn) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	hover := x.Hovered(b) && !b.Disabled
	var bg, border, fg ui.Color
	switch b.Kind {
	case "primary":
		bg, border, fg = t.Accent, t.Accent, t.PrimaryText
		if hover {
			bg, border = bg.Brightness(1.08), border.Brightness(1.08)
		}
	case "tab":
		bg, border, fg = ui.Transparent, ui.Transparent, t.Muted
		if b.Selected {
			bg, fg = t.AccentBg, t.Accent
		} else if hover {
			bg, fg = t.Hover, t.Text
		}
	case "seg":
		// .he-tabs button: no border, muted; the selected one on accentBg.
		bg, border, fg = ui.Transparent, ui.Transparent, t.Muted
		if b.Selected {
			bg, fg = t.AccentBg, t.Accent
		}
	case "link":
		// .he-name: plain text that underlines on hover.
		bg, border, fg = ui.Transparent, ui.Transparent, t.Text
	case "issue", "issue-bad":
		// .he-issue: a full-width left-aligned row.
		bg, border, fg = ui.Transparent, ui.Transparent, t.Warn
		if b.Kind == "issue-bad" {
			fg = t.Bad
		}
		if hover {
			bg = t.Hover
		}
	case "chip":
		bg, border, fg = t.Panel2, t.Border, t.Muted
		if hover {
			bg, fg = t.Hover, t.Text
		}
	default:
		bg, border, fg = ui.Transparent, t.Border, t.Text
		if b.Kind == "default" {
			bg = t.Panel2
		}
		if b.Kind == "danger" || b.Kind == "ghost-bad" {
			fg = t.Bad
		}
		if b.Muted {
			fg = t.Muted
		}
		if b.Kind == "iconbtn" {
			bg, fg = t.Panel, t.Muted
		}
		if b.Selected && b.Kind != "nav" {
			bg, border, fg = t.AccentBg, t.Accent, t.Accent
		}
		if hover {
			bg, border = t.Hover, t.Faint
			if b.Kind == "iconbtn" {
				fg = t.Text
			}
		}
	}
	if b.Disabled {
		bg, border, fg = bg.WithAlpha(0.45), border.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	r := b.Bounds
	c.FillRoundRect(r, b.R, bg)
	if border.A > 0 {
		c.StrokeRoundRect(r, b.R, 1, border)
	}
	f := b.font(x)
	content := 0.0
	if b.Icon != "" {
		content += b.IconSz
	}
	tw := 0.0
	if b.Text != "" && !b.IconOnly {
		tw = c.MeasureText(f, b.Text).W
		if b.Icon != "" {
			content += b.Gap
		}
		content += tw
	}
	if b.Dot != nil {
		content += b.Gap + 6
	}
	px := r.X + math.Max(b.PadH+1, (r.W-content)/2)
	left := b.Left || b.Kind == "link" || b.Kind == "issue" || b.Kind == "issue-bad"
	if left {
		px = r.X + b.PadH
	}
	if b.Icon != "" {
		drawIcon(c, b.Icon, ui.Rect{X: px, Y: r.Y + (r.H-b.IconSz)/2, W: b.IconSz, H: b.IconSz}, fg)
		px += b.IconSz + b.Gap
	}
	if tw > 0 {
		ui.TextCentered(c, f, fg, px, r, ui.TextFits(c, f, b.Text, r.X+r.W-b.PadH-px))
		if b.Kind == "link" && hover {
			c.FillRect(ui.Rect{X: px, Y: r.Y + r.H/2 + f.Size*0.6, W: math.Min(tw, r.X+r.W-px), H: 1}, fg)
		}
		px += tw
	}
	if b.Dot != nil {
		c.FillRoundRect(ui.Rect{X: px + b.Gap, Y: r.Y + (r.H-6)/2, W: 6, H: 6}, 3, b.Dot(x))
	}
	if b.Kind == "nav" && b.Selected {
		// .ux-settings-nav button[aria-pressed=true]: outline 1px currentColor.
		c.StrokeRoundRect(ui.Rect{X: r.X - 3, Y: r.Y - 3, W: r.W + 6, H: r.H + 6}, b.R+3, 1, fg)
	}
	if x.FocusVisible(b) {
		c.StrokeRoundRect(ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}, b.R+2, 2, t.Accent)
	}
}

func (b *xbtn) Event(x *ui.Ctx, e *ui.Event) bool {
	if b.Disabled {
		return e.Kind == ui.MouseDown || e.Kind == ui.MouseMove
	}
	switch e.Kind {
	case ui.MouseMove, ui.MouseDown:
		return true
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && b.Bounds.Contains(e.Pos) && b.OnClick != nil {
			b.OnClick()
		}
		return true
	case ui.KeyDown:
		if (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && b.OnClick != nil {
			b.OnClick()
			return true
		}
	}
	return false
}

// Panel visibility arrows (panel-controls.js paths).
const (
	arrowLeft  = "M15 5l-7 7 7 7"
	arrowRight = "M9 5l7 7-7 7"
	arrowUp    = "M5 15l7-7 7 7"
	arrowDown  = "M5 9l7 7 7-7"
)

// drawIcon draws a named icon, or raw path data (starting with M).
func drawIcon(c ui.Canvas, name string, r ui.Rect, col ui.Color) {
	if strings.HasPrefix(name, "M") {
		ui.DrawIcon(c, name, r, col, 1.8)
		return
	}
	ui.Icon(c, name, r, col)
}
