package nativeui

import (
	"fmt"
	"strconv"
	"strings"
)

// Color is a straight (not premultiplied) RGBA colour.
type Color struct{ R, G, B, A uint8 }

// Transparent is no colour at all.
var Transparent = Color{}

// Hex parses CSS hex colours: #rgb, #rgba, #rrggbb and #rrggbbaa. It panics on
// a malformed literal because every caller passes a constant from the theme.
func Hex(s string) Color {
	c, err := ParseHex(s)
	if err != nil {
		panic(err)
	}
	return c
}

// ParseHex is Hex that returns an error instead of panicking.
func ParseHex(s string) (Color, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 || len(h) == 4 {
		var b strings.Builder
		for _, r := range h {
			b.WriteRune(r)
			b.WriteRune(r)
		}
		h = b.String()
	}
	if len(h) != 6 && len(h) != 8 {
		return Color{}, fmt.Errorf("nativeui: bad colour %q", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return Color{}, fmt.Errorf("nativeui: bad colour %q", s)
	}
	if len(h) == 6 {
		return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
	}
	return Color{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
}

// String returns #rrggbb or #rrggbbaa.
func (c Color) String() string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

// Mix is CSS color-mix(in srgb, c p%, o): p of c and 1-p of o, alpha included.
// color-mix with "transparent" as o is Mix(c, p, Transparent).
func Mix(c Color, p float64, o Color) Color {
	p = clamp(p, 0, 1)
	// CSS mixes premultiplied values, then divides by the result's alpha.
	ca, oa := float64(c.A)/255, float64(o.A)/255
	a := ca*p + oa*(1-p)
	if a <= 0 {
		return Transparent
	}
	ch := func(x, y uint8) uint8 {
		v := (float64(x)*ca*p + float64(y)*oa*(1-p)) / a
		return uint8(clamp(v+0.5, 0, 255))
	}
	return Color{ch(c.R, o.R), ch(c.G, o.G), ch(c.B, o.B), uint8(clamp(a*255+0.5, 0, 255))}
}

// Over composites c onto an opaque background (source-over).
func (c Color) Over(bg Color) Color {
	a := float64(c.A) / 255
	ch := func(x, y uint8) uint8 { return uint8(clamp(float64(x)*a+float64(y)*(1-a)+0.5, 0, 255)) }
	return Color{ch(c.R, bg.R), ch(c.G, bg.G), ch(c.B, bg.B), 255}
}

// WithAlpha returns c with its alpha multiplied by a (0..1), as CSS opacity does.
func (c Color) WithAlpha(a float64) Color {
	c.A = uint8(clamp(float64(c.A)*a+0.5, 0, 255))
	return c
}

// Brightness is CSS filter:brightness(f) on an opaque colour.
func (c Color) Brightness(f float64) Color {
	ch := func(x uint8) uint8 { return uint8(clamp(float64(x)*f+0.5, 0, 255)) }
	return Color{ch(c.R), ch(c.G), ch(c.B), c.A}
}
