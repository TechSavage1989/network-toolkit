package nativeui

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// This file is the colour logic of web/assets/color-picker.js
// (NetworkToolkitColorPicker): parsing, HSV, contrast, advisories, the
// preset palettes and the recent/saved colour preferences.

// ColorLimits are the most recent and saved colours kept (LIMITS).
var ColorLimits = struct{ Recent, Saved int }{12, 24}

// ColorPaletteNames is the preset palettes' order in the picker.
var ColorPaletteNames = []string{"Toolkit dark", "Toolkit light", "Terminal"}

// ColorPalettes are the picker's preset palettes (PALETTES).
var ColorPalettes = map[string][]string{
	"Toolkit dark":  {"#6eabff", "#25d0c5", "#5dd6a0", "#f4c56b", "#ff8790", "#c3b3fa", "#e6edf8", "#0d1119"},
	"Toolkit light": {"#1765c5", "#07867e", "#147c52", "#936000", "#c33244", "#7545a0", "#182638", "#ffffff"},
	"Terminal":      {"#82b6ff", "#8bdac0", "#c3b3fa", "#f2b9d0", "#facf92", "#9fcaec", "#e6edf8", "#151d29"},
}

// ParsedColor is a colour the picker accepts, with its two spellings.
type ParsedColor struct {
	R, G, B, A uint8
	HasAlpha   bool
	Hex        string // #rrggbb or #rrggbbaa
	RGB        string // rgb(r, g, b) or rgba(r, g, b, a)
}

// Color returns the parsed colour.
func (p ParsedColor) Color() Color { return Color{p.R, p.G, p.B, p.A} }

var (
	hexColorRe  = regexp.MustCompile(`(?i)^#[\da-f]{6}(?:[\da-f]{2})?$`)
	rgbColorRe  = regexp.MustCompile(`(?i)^(rgb|rgba)\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})(?:\s*,\s*((?:0(?:\.\d{1,5})?|1(?:\.0{1,5})?|\.\d{1,5})))?\s*\)$`)
	savedColorR = regexp.MustCompile(`(?i)^#[\da-f]{6}(?:[\da-f]{2})?$`)
)

// ParseColor reads #rrggbb, #rrggbbaa, rgb() and rgba() as parse() does;
// alpha forms only with allowAlpha.
func ParseColor(value string, allowAlpha bool) (ParsedColor, bool) {
	if len(value) > 80 {
		return ParsedColor{}, false
	}
	text := strings.TrimSpace(value)
	var ch [4]int
	hasAlpha := false
	if hexColorRe.MatchString(text) {
		hasAlpha = len(text) == 9
		if hasAlpha && !allowAlpha {
			return ParsedColor{}, false
		}
		for i := 0; i < 3; i++ {
			v, _ := strconv.ParseUint(text[1+2*i:3+2*i], 16, 8)
			ch[i] = int(v)
		}
		ch[3] = 255
		if hasAlpha {
			v, _ := strconv.ParseUint(text[7:9], 16, 8)
			ch[3] = int(v)
		}
	} else {
		m := rgbColorRe.FindStringSubmatch(text)
		if m == nil {
			return ParsedColor{}, false
		}
		hasAlpha = strings.EqualFold(m[1], "rgba")
		if hasAlpha != (m[5] != "") || (hasAlpha && !allowAlpha) {
			return ParsedColor{}, false
		}
		for i := 0; i < 3; i++ {
			ch[i], _ = strconv.Atoi(m[2+i])
		}
		ch[3] = 255
		if hasAlpha {
			a, _ := strconv.ParseFloat(m[5], 64)
			ch[3] = int(math.Round(a * 255))
		}
		for _, n := range ch {
			if n < 0 || n > 255 {
				return ParsedColor{}, false
			}
		}
	}
	p := ParsedColor{R: uint8(ch[0]), G: uint8(ch[1]), B: uint8(ch[2]), A: uint8(ch[3]), HasAlpha: hasAlpha}
	n := 3
	if hasAlpha {
		n = 4
	}
	var b strings.Builder
	b.WriteByte('#')
	for _, v := range ch[:n] {
		b.WriteString(hex2(v))
	}
	p.Hex = b.String()
	if hasAlpha {
		a := strconv.FormatFloat(math.Round(float64(ch[3])/255*1e5)/1e5, 'f', -1, 64)
		p.RGB = "rgba(" + strconv.Itoa(ch[0]) + ", " + strconv.Itoa(ch[1]) + ", " + strconv.Itoa(ch[2]) + ", " + a + ")"
	} else {
		p.RGB = "rgb(" + strconv.Itoa(ch[0]) + ", " + strconv.Itoa(ch[1]) + ", " + strconv.Itoa(ch[2]) + ")"
	}
	return p, true
}

func hex2(v int) string {
	const d = "0123456789abcdef"
	return string([]byte{d[v>>4&15], d[v&15]})
}

// HSV is hue 0..360, saturation and value 0..100.
type HSV struct{ H, S, V float64 }

// RGBToHSV is rgbToHSV.
func RGBToHSV(c ParsedColor) HSV {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	d := mx - mn
	h := 0.0
	if d != 0 {
		switch mx {
		case r:
			h = math.Mod((g-b)/d, 6)
		case g:
			h = (b-r)/d + 2
		default:
			h = (r-g)/d + 4
		}
	}
	s := 0.0
	if mx != 0 {
		s = d / mx * 100
	}
	return HSV{math.Mod(h*60+360, 360), s, mx * 100}
}

// HSVToHex is hsvToHex; alpha < 0 leaves the alpha out.
func HSVToHex(h, s, v, alpha float64) string {
	h = math.Mod(math.Mod(h, 360)+360, 360)
	s = clamp(s, 0, 100) / 100
	v = clamp(v, 0, 100) / 100
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := v - c
	seg := [6][3]float64{{c, x, 0}, {x, c, 0}, {0, c, x}, {0, x, c}, {x, 0, c}, {c, 0, x}}[int(math.Floor(h/60))%6]
	out := "#"
	for _, n := range seg {
		out += hex2(int(math.Round((n + m) * 255)))
	}
	if alpha >= 0 {
		out += hex2(int(clamp(math.Round(alpha), 0, 255)))
	}
	return out
}

// ContrastRatio is the WCAG ratio of two opaque colours; ok is false when
// either does not parse.
func ContrastRatio(a, b string) (float64, bool) {
	lum := func(v string) (float64, bool) {
		c, ok := ParseColor(v, false)
		if !ok {
			return 0, false
		}
		sum := 0.0
		for i, n := range []uint8{c.R, c.G, c.B} {
			f := float64(n) / 255
			if f <= 0.04045 {
				f /= 12.92
			} else {
				f = math.Pow((f+0.055)/1.055, 2.4)
			}
			sum += f * []float64{0.2126, 0.7152, 0.0722}[i]
		}
		return sum, true
	}
	la, ok1 := lum(a)
	lb, ok2 := lum(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05), true
}

// SemanticColor is one named colour the picked one should stay apart from.
type SemanticColor struct{ Label, Value string }

// ColorAdvisories is advisories(): low contrast against background and
// closeness to the semantic colours.
func ColorAdvisories(color string, allowAlpha bool, background string, semantic []SemanticColor) []string {
	var out []string
	cand, ok := ParseColor(color, allowAlpha)
	if !ok {
		return nil
	}
	if r, ok := ContrastRatio(cand.Hex, background); ok && r < 4.5 {
		out = append(out, "Low text contrast against the supplied background ("+strconv.FormatFloat(r, 'f', 2, 64)+":1). Keep a readable foreground/background pair.")
	}
	for _, s := range semantic {
		peer, ok := ParseColor(s.Value, false)
		if !ok || cand.HasAlpha {
			continue
		}
		d := math.Hypot(math.Hypot(float64(cand.R)-float64(peer.R), float64(cand.G)-float64(peer.G)), float64(cand.B)-float64(peer.B))
		if d < 55 {
			label := []rune(s.Label)
			if len(label) > 60 {
				label = label[:60]
			}
			out = append(out, "This color is close to "+string(label)+". Keep warning, error and success colors distinct; retain their text labels.")
		}
	}
	return out
}

// ColorPrefs is the colorPickerPreferences state key.
type ColorPrefs struct {
	Recent []string `json:"recent"`
	Saved  []string `json:"saved"`
}

// NormalizeColorPrefs is normalizePreferences: lower-case #hex only, no
// repeats, at most the limits.
func NormalizeColorPrefs(p ColorPrefs) ColorPrefs {
	clean := func(in []string, limit int) []string {
		out := []string{}
		if len(in) > 256 {
			in = in[:256]
		}
		for _, item := range in {
			if !savedColorR.MatchString(item) {
				continue
			}
			c := strings.ToLower(item)
			if !containsString(out, c) {
				out = append(out, c)
			}
			if len(out) == limit {
				break
			}
		}
		return out
	}
	return ColorPrefs{Recent: clean(p.Recent, ColorLimits.Recent), Saved: clean(p.Saved, ColorLimits.Saved)}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ColorPickerConfig is configure(): where the picker reads and keeps its
// recent and saved colours. appstate sets it for each window.
type ColorPickerConfig struct {
	GetPrefs func() ColorPrefs
	SetPrefs func(ColorPrefs) error
}

var colorConfig ColorPickerConfig

// ConfigureColorPicker sets where the picker keeps its preferences.
func ConfigureColorPicker(c ColorPickerConfig) { colorConfig = c }

func colorPrefs() ColorPrefs {
	if colorConfig.GetPrefs == nil {
		return ColorPrefs{Recent: []string{}, Saved: []string{}}
	}
	return NormalizeColorPrefs(colorConfig.GetPrefs())
}
