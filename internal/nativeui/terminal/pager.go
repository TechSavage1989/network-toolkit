package terminal

// Auto pager (terminal-extras.js matchPagerLine, createPagerRecognizer).

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const pagerMarker = `(?:-{2,}\s*More\s*-{2,}|<-{2,}\s*More\s*-{2,}>|\(more\)|More:)`

// pagerHelp is the vendor help after the marker: ArubaOS-Switch/ProCurve,
// AOS-CX, ICX/FastIron, Comware.
const pagerHelp = `(?:,?\s*next\s+page:\s*(?:Space|<space>)(?:\s+key)?,\s*next\s+line:\s*(?:Enter|Return|<cr>)(?:\s+key)?,\s*quit:\s*(?:q|Esc|Control-C|Ctrl-C|Ctrl\+C|\^C)|\s+or\s+\(q\)uit|\s*\(q\)uit)?`

var (
	pagerSpace = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^` + pagerMarker + pagerHelp + `$`),
		regexp.MustCompile(`(?i)^---\(more(?:\s+\d{1,3}%)?\)---$`),
		regexp.MustCompile(`(?i)^--More--\(\d{1,3}%\)$`),
		// Cisco Small Business / SG.
		regexp.MustCompile(`(?i)^More:\s*<space>\s*,\s*Quit:\s*q(?:\s+or\s+CTRL\+Z)?\s*,\s*One\s+line:\s*<return>$`),
		regexp.MustCompile(`(?i)^\[?Press\s+(?:the\s+)?space(?:bar)?\s+(?:to\s+continue,?\s*['"]?q['"]?\s+to\s+quit\.?|for\s+(?:the\s+)?(?:next\s+)?page)\]?$`),
		// ExtremeXOS.
		regexp.MustCompile(`(?i)^Press\s+<SPACE>\s+to\s+continue\s+or\s+<Q>\s+to\s+quit:?$`),
	}
	pagerEnter = regexp.MustCompile(`(?i)^Press\s+(?:Enter|Return)\s+(?:for\s+more|for\s+(?:the\s+)?next\s+(?:page|line))$`)
)

// pagerMatch is a recognized pager prompt and the key that continues it.
type pagerMatch struct{ key, signature string }

// matchPagerLine matches whole visible pager lines, never prose suffixes or
// confirmation prompts: a bare "Press Enter to continue" is not paging.
func matchPagerLine(text string) *pagerMatch {
	line := strings.TrimSpace(text)
	if line == "" || utf8.RuneCountInString(line) > 512 {
		return nil
	}
	for _, rx := range pagerSpace {
		if rx.MatchString(line) {
			return &pagerMatch{"space", line}
		}
	}
	if pagerEnter.MatchString(line) {
		return &pagerMatch{"enter", line}
	}
	return nil
}

// pagerRecognizer is a small visible-line parser, not a second terminal: it
// only recognizes bounded pager lines, handling split UTF-8, CSI/OSC, CR
// overwrite and backspace.
type pagerRecognizer struct {
	cells    []rune
	column   int
	row      int // screen row a cursor position set, -1 unknown
	state    string
	seq      []rune
	overflow bool
	epoch    int
	used     int
	rewrite  bool
	utf      []byte
}

func newPagerRecognizer() *pagerRecognizer {
	return &pagerRecognizer{row: -1, state: "text", used: -1}
}

func (p *pagerRecognizer) resetLine() {
	p.cells, p.column, p.row, p.overflow, p.rewrite = p.cells[:0], 0, -1, false, false
	p.epoch++
}

// place: a cursor position on the line's own row (ProCurve parks the cursor
// at column 1 of its -- MORE -- row with ESC[<row>;1H) moves within the line
// like CR; another row starts a new line. An unknown row keeps the line.
func (p *pagerRecognizer) place(target, col int) {
	if p.row != -1 && p.row != target {
		p.resetLine()
	} else {
		p.rewrite = true
	}
	p.row = target
	p.column = max(0, min(4096, col))
}

func (p *pagerRecognizer) csi(final rune) {
	var values []int
	for _, part := range strings.Split(string(p.seq), ";") {
		n := 0
		for _, c := range part {
			if c < '0' || c > '9' {
				n = 0
				break
			}
			n = n*10 + int(c-'0')
			if n > 1<<20 {
				n = 1 << 20
			}
		}
		values = append(values, n)
	}
	v0 := values[0]
	n := v0
	if n == 0 {
		n = 1
	}
	v1 := 0
	if len(values) > 1 {
		v1 = values[1]
	}
	switch {
	case final == 'K':
		before := strings.TrimRight(string(p.cells), " ")
		switch v0 {
		case 2:
			p.cells, p.overflow = p.cells[:0], false
		case 1:
			for i := 0; i <= p.column && i < len(p.cells); i++ {
				p.cells[i] = ' '
			}
		default:
			if p.column < len(p.cells) {
				p.cells = p.cells[:p.column]
			}
		}
		if strings.TrimRight(string(p.cells), " ") != before {
			p.epoch++
		}
		p.rewrite = false
	case final == 'J':
		p.resetLine()
	case final == 'G' || final == '`':
		p.column = max(0, n-1)
	case final == 'D':
		p.column = max(0, p.column-n)
	case final == 'C':
		p.column = min(4096, p.column+n)
	case final == 'H' || final == 'f':
		row := v0
		if row == 0 {
			row = 1
		}
		col := v1
		if col == 0 {
			col = 1
		}
		p.place(row, col-1)
	case final == 'd':
		p.place(n, p.column)
	case strings.ContainsRune("mhlcn", final):
		// SGR, private modes and reports change no visible pager characters.
	default:
		p.resetLine()
	}
}

func (p *pagerRecognizer) feed(b []byte) *pagerMatch {
	data := append(p.utf, b...)
	p.utf = nil
	for len(data) > 0 {
		if !utf8.FullRune(data) {
			p.utf = append([]byte(nil), data...)
			break
		}
		c, size := utf8.DecodeRune(data)
		data = data[size:]
		p.char(c)
	}
	return p.current()
}

func (p *pagerRecognizer) char(c rune) {
	switch p.state {
	case "osc", "string":
		if c == 0x9c || c == 0x07 && p.state == "osc" {
			p.state = "text"
		} else if c == 0x1b {
			p.state += "-escape"
		}
		return
	case "osc-escape", "string-escape":
		if c == '\\' {
			p.state = "text"
		} else {
			p.state = strings.TrimSuffix(p.state, "-escape")
		}
		return
	case "escape":
		switch {
		case c == '[':
			p.state, p.seq = "csi", p.seq[:0]
		case c == ']':
			p.state = "osc"
		case strings.ContainsRune("P_^X", c):
			p.state = "string"
		case strings.ContainsRune("()*+-./", c):
			p.state = "charset"
		default:
			p.state = "text"
			if c == 'c' || c == 'D' || c == 'E' {
				p.resetLine()
			}
		}
		return
	case "charset":
		p.state = "text"
		return
	case "csi":
		if c >= '@' && c <= '~' {
			p.csi(c)
			p.state, p.seq = "text", p.seq[:0]
		} else if len(p.seq) < 128 {
			p.seq = append(p.seq, c)
		} else {
			p.state = "text"
			p.resetLine()
			p.overflow = true
		}
		return
	}
	switch {
	case c == 0x1b:
		p.state = "escape"
	case c == 0x9b:
		p.state, p.seq = "csi", p.seq[:0]
	case c == 0x9d:
		p.state = "osc"
	case c == 0x90:
		p.state = "string"
	case c == '\r':
		p.column, p.rewrite = 0, true
	case c == '\n':
		p.resetLine()
	case c == '\b' || c == 0x7f:
		p.column, p.rewrite = max(0, p.column-1), true
	case c == '\t':
		p.column = min(4096, (p.column/8+1)*8)
	case c < ' ' || c == 0x9c:
	case p.column >= 4096:
		p.overflow = true
	default:
		if p.rewrite && p.used == p.epoch && (p.column >= len(p.cells) || p.cells[p.column] != c) {
			p.epoch++
			p.rewrite = false
		}
		for len(p.cells) < p.column {
			p.cells = append(p.cells, ' ')
		}
		if p.column < len(p.cells) {
			p.cells[p.column] = c
		} else {
			p.cells = append(p.cells, c)
		}
		p.column++
	}
}

func (p *pagerRecognizer) current() *pagerMatch {
	if p.overflow || p.state != "text" {
		return nil
	}
	return matchPagerLine(string(p.cells))
}

func (p *pagerRecognizer) consume()    { p.used = p.epoch }
func (p *pagerRecognizer) ready() bool { return p.used != p.epoch && p.current() != nil }
func (p *pagerRecognizer) reset() {
	p.resetLine()
	p.state, p.seq, p.utf = "text", p.seq[:0], nil
}
