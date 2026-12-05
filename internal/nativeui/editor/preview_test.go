package editor

import (
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// svgCanvas draws to SVG so a page can be looked at on Linux (rendered by a
// browser). Text widths are estimates; layout checks use them only roughly.
type svgCanvas struct {
	b     strings.Builder
	clips []ui.Rect
	id    int
}

func col(c ui.Color) string {
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", c.R, c.G, c.B, float64(c.A)/255)
}

func (s *svgCanvas) clipAttr() string {
	if len(s.clips) == 0 {
		return ""
	}
	return fmt.Sprintf(` clip-path="url(#c%d)"`, s.id)
}

func (s *svgCanvas) FillRect(r ui.Rect, c ui.Color) {
	fmt.Fprintf(&s.b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"%s/>`, r.X, r.Y, r.W, r.H, col(c), s.clipAttr())
}
func (s *svgCanvas) FillRoundRect(r ui.Rect, rad float64, c ui.Color) {
	fmt.Fprintf(&s.b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" fill="%s"%s/>`, r.X, r.Y, r.W, r.H, rad, col(c), s.clipAttr())
}
func (s *svgCanvas) StrokeRoundRect(r ui.Rect, rad, w float64, c ui.Color) {
	fmt.Fprintf(&s.b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" fill="none" stroke="%s" stroke-width="%.2f"%s/>`, r.X+w/2, r.Y+w/2, r.W-w, r.H-w, math.Max(0, rad-w/2), col(c), w, s.clipAttr())
}
func (s *svgCanvas) Line(a, b ui.Point, w float64, c ui.Color) {
	fmt.Fprintf(&s.b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="%.2f"%s/>`, a.X, a.Y, b.X, b.Y, col(c), w, s.clipAttr())
}
func pathD(lines [][]ui.Point, close bool) string {
	var d strings.Builder
	for _, l := range lines {
		for i, p := range l {
			if i == 0 {
				fmt.Fprintf(&d, "M%.2f %.2f", p.X, p.Y)
			} else {
				fmt.Fprintf(&d, "L%.2f %.2f", p.X, p.Y)
			}
		}
		if close {
			d.WriteString("Z")
		}
	}
	return d.String()
}
func (s *svgCanvas) StrokePath(l [][]ui.Point, w float64, c ui.Color) {
	fmt.Fprintf(&s.b, `<path d="%s" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"%s/>`, pathD(l, false), col(c), w, s.clipAttr())
}
func (s *svgCanvas) FillPath(l [][]ui.Point, c ui.Color) {
	fmt.Fprintf(&s.b, `<path d="%s" fill="%s"%s/>`, pathD(l, true), col(c), s.clipAttr())
}
func family(f ui.Font) string {
	if f.Family == "Consolas" {
		return `Consolas,'Cascadia Code',monospace`
	}
	return `'Segoe UI',system-ui,sans-serif`
}
func (s *svgCanvas) Text(f ui.Font, c ui.Color, x, y float64, t string) {
	fmt.Fprintf(&s.b, `<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" font-weight="%d" fill="%s" xml:space="preserve" dominant-baseline="central"%s>%s</text>`, x, y+ui.LineHeight(f)/2, family(f), f.Size, f.Weight, col(c), s.clipAttr(), html.EscapeString(t))
}
func (s *svgCanvas) MeasureText(f ui.Font, t string) ui.Size {
	per := 0.54
	if f.Family == "Consolas" {
		per = 0.602
	}
	if f.Weight >= 600 {
		per += 0.03
	}
	return ui.Size{W: float64(len([]rune(t))) * f.Size * per, H: ui.LineHeight(f)}
}
func (s *svgCanvas) PushClip(r ui.Rect) {
	if len(s.clips) > 0 {
		r = r.Intersect(s.clips[len(s.clips)-1])
	}
	s.clips = append(s.clips, r)
	s.id++
	fmt.Fprintf(&s.b, `<clipPath id="c%d"><rect x="%.2f" y="%.2f" width="%.2f" height="%.2f"/></clipPath>`, s.id, r.X, r.Y, r.W, r.H)
}
func (s *svgCanvas) PopClip() {
	s.clips = s.clips[:len(s.clips)-1]
	if len(s.clips) > 0 {
		r := s.clips[len(s.clips)-1]
		s.id++
		fmt.Fprintf(&s.b, `<clipPath id="c%d"><rect x="%.2f" y="%.2f" width="%.2f" height="%.2f"/></clipPath>`, s.id, r.X, r.Y, r.W, r.H)
	}
}

type previewHost struct {
	c    *svgCanvas
	clip string
}

func (h *previewHost) Invalidate()                        {}
func (h *previewHost) SetCursor(ui.Cursor)                {}
func (h *previewHost) ClipboardText() (string, bool)      { return h.clip, true }
func (h *previewHost) SetClipboardText(s string) bool     { h.clip = s; return true }
func (h *previewHost) After(time.Duration, func()) func() { return func() {} }
func (h *previewHost) Measurer() ui.Canvas                { return h.c }
func (h *previewHost) Close()                             {}

func loadIcons(t *testing.T) {
	b, err := os.ReadFile("../../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if err := ui.LoadIcons(b); err != nil {
		t.Fatal(err)
	}
}

// render paints u to an SVG file when NTK_PREVIEW names a folder.
func render(t *testing.T, u *ui.UI, size ui.Size, name string) {
	dir := os.Getenv("NTK_PREVIEW")
	if dir == "" {
		return
	}
	c := &svgCanvas{}
	u.Paint(c)
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f">%s</svg>`, size.W, size.H, c.b.String())
	if err := os.WriteFile(filepath.Join(dir, name+".svg"), []byte(svg), 0644); err != nil {
		t.Fatal(err)
	}
}
