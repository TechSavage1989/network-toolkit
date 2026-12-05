package nativeui

// Theme holds the web interface's design tokens (the :root and
// [data-theme="light"] custom properties at the top of web/index.html).
// theme_test.go reads index.html and fails when they drift apart.
type Theme struct {
	Name                                  string
	Bg, Side, Panel, Panel2, Input, Hover Color
	Border, Line                          Color
	Text, Muted, Faint                    Color
	Accent, Accent2, AccentBg             Color
	Good, Warn, Bad                       Color
	// PrimaryText is .btn.primary's text colour (#071a31 dark, #fff light).
	PrimaryText Color
	// Backdrop is .modal-backdrop's colour.
	Backdrop Color
	Radius   float64
	Sans     string
	Mono     string
}

// Dark is the default theme.
var Dark = Theme{
	Name: "dark",
	Bg:   Hex("#0d1119"), Side: Hex("#101620"), Panel: Hex("#151d29"), Panel2: Hex("#192334"),
	Input: Hex("#0f1724"), Hover: Hex("#1e2b3f"), Border: Hex("#273348"), Line: Hex("#202c3e"),
	Text: Hex("#e6edf8"), Muted: Hex("#99a9bf"), Faint: Hex("#71839e"),
	Accent: Hex("#6eabff"), Accent2: Hex("#25d0c5"), AccentBg: Hex("#172d49"),
	Good: Hex("#5dd6a0"), Warn: Hex("#f4c56b"), Bad: Hex("#ff8790"),
	PrimaryText: Hex("#071a31"), Backdrop: Hex("#0207119e"),
	Radius: 12, Sans: "Segoe UI", Mono: "Consolas",
}

// Light is [data-theme="light"].
var Light = Theme{
	Name: "light",
	Bg:   Hex("#eef2f7"), Side: Hex("#f8fafc"), Panel: Hex("#ffffff"), Panel2: Hex("#f3f6fa"),
	Input: Hex("#f8fafc"), Hover: Hex("#e8eef7"), Border: Hex("#d4dce8"), Line: Hex("#e3e8f0"),
	Text: Hex("#182638"), Muted: Hex("#52657d"), Faint: Hex("#6d7d93"),
	Accent: Hex("#1765c5"), Accent2: Hex("#07867e"), AccentBg: Hex("#e9f2ff"),
	Good: Hex("#147c52"), Warn: Hex("#936000"), Bad: Hex("#c33244"),
	PrimaryText: Hex("#ffffff"), Backdrop: Hex("#0207119e"),
	Radius: 12, Sans: "Segoe UI", Mono: "Consolas",
}

// ThemeNamed returns Light for "light" and Dark otherwise, as the page does.
func ThemeNamed(name string) Theme {
	if name == "light" {
		return Light
	}
	return Dark
}

// Font sizes and weights the stylesheet uses (body is 13px Segoe UI, 1.5 line height).
const (
	WeightNormal   = 400
	WeightMedium   = 550
	WeightSemibold = 600
	WeightBold     = 650
	WeightHeavy    = 700
)

// Font describes a font the canvas draws with.
type Font struct {
	Family string
	Size   float64 // CSS pixels
	Weight int
	Italic bool
	// Stretch scales the glyphs horizontally (0 or 1 is normal): the
	// Document Map squeezes its 3-4 px text to about 0.55.
	Stretch float64
}

// WidthScale is Stretch with 0 read as 1.
func (f Font) WidthScale() float64 {
	if f.Stretch <= 0 {
		return 1
	}
	return f.Stretch
}

// Sans returns the theme's interface font at size and weight.
func (t Theme) SansFont(size float64, weight int) Font {
	return Font{Family: t.Sans, Size: size, Weight: weight}
}

// MonoFont returns the theme's monospace font.
func (t Theme) MonoFont(size float64, weight int) Font {
	return Font{Family: t.Mono, Size: size, Weight: weight}
}

// LineHeight is the CSS line box for a font at line-height 1.5.
func LineHeight(f Font) float64 { return f.Size * 1.5 }
