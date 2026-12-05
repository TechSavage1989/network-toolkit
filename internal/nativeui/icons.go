package nativeui

import (
	"fmt"
	"strings"
)

// Icons maps the web interface's icon names (the `const paths={…}` table in
// web/index.html) to SVG path data. LoadIcons fills it from the embedded page
// at start, so the native screen draws exactly the page's icons.
var Icons = map[string]string{}

// LoadIcons reads `const paths={name:'d',…}` from the page source.
func LoadIcons(index []byte) error {
	m, err := ParseIconTable(string(index))
	if err != nil {
		return err
	}
	Icons = m
	return nil
}

// ParseIconTable extracts the icon table from index.html's source.
func ParseIconTable(src string) (map[string]string, error) {
	const marker = "const paths={"
	i := strings.Index(src, marker)
	if i < 0 {
		return nil, fmt.Errorf("nativeui: icon table not found")
	}
	s := src[i+len(marker):]
	out := map[string]string{}
	for {
		s = strings.TrimLeft(s, " \n\t,")
		if strings.HasPrefix(s, "}") {
			return out, nil
		}
		colon := strings.IndexByte(s, ':')
		if colon < 0 {
			return nil, fmt.Errorf("nativeui: icon table: missing ':'")
		}
		key := strings.Trim(strings.TrimSpace(s[:colon]), `'"`)
		s = s[colon+1:]
		if len(s) == 0 || (s[0] != '\'' && s[0] != '"') {
			return nil, fmt.Errorf("nativeui: icon %q: quoted path expected", key)
		}
		q := s[0]
		end := strings.IndexByte(s[1:], q)
		if end < 0 {
			return nil, fmt.Errorf("nativeui: icon %q: unterminated path", key)
		}
		out[key] = s[1 : 1+end]
		s = s[2+end:]
	}
}

// Icon draws the named icon; an unknown name draws nothing.
func Icon(c Canvas, name string, r Rect, col Color) {
	if d, ok := Icons[name]; ok {
		DrawIcon(c, d, r, col, IconStroke)
	}
}
