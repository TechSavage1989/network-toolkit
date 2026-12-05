package editor

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Offsets and columns are UTF-16 code units, as the engine counts them.

// u16len is the length of s in UTF-16 units.
func u16len(s string) int64 {
	n := int64(0)
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// byteAt returns the byte index of UTF-16 column col in s (clamped; a column
// inside a surrogate pair moves back to the pair's start).
func byteAt(s string, col int64) int {
	if col <= 0 {
		return 0
	}
	n := int64(0)
	for i, r := range s {
		w := int64(1)
		if r >= 0x10000 {
			w = 2
		}
		if n+w > col {
			return i
		}
		n += w
	}
	return len(s)
}

// colAt is the UTF-16 column of byte index i in s.
func colAt(s string, i int) int64 { return u16len(s[:i]) }

// prevCol and nextCol step one character left or right.
func prevCol(s string, col int64) int64 {
	i := byteAt(s, col)
	if i == 0 {
		return 0
	}
	_, w := utf8.DecodeLastRuneInString(s[:i])
	return colAt(s, i-w)
}

func nextCol(s string, col int64) int64 {
	i := byteAt(s, col)
	if i >= len(s) {
		return u16len(s)
	}
	_, w := utf8.DecodeRuneInString(s[i:])
	return colAt(s, i+w)
}

func isWordRune(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127 && r != 0xA0
}

// wordLeft and wordRight move as Ctrl+Left and Ctrl+Right do in a textarea.
func wordLeft(s string, col int64) int64 {
	rs := []rune(s[:byteAt(s, col)])
	i := len(rs)
	for i > 0 && rs[i-1] == ' ' || i > 0 && rs[i-1] == '\t' {
		i--
	}
	if i > 0 && isWordRune(rs[i-1]) {
		for i > 0 && isWordRune(rs[i-1]) {
			i--
		}
	} else if i > 0 {
		for i > 0 && !isWordRune(rs[i-1]) && rs[i-1] != ' ' && rs[i-1] != '\t' {
			i--
		}
	}
	return u16len(string(rs[:i]))
}

func wordRight(s string, col int64) int64 {
	b := byteAt(s, col)
	rs := []rune(s[b:])
	i := 0
	if i < len(rs) && isWordRune(rs[i]) {
		for i < len(rs) && isWordRune(rs[i]) {
			i++
		}
	} else {
		for i < len(rs) && !isWordRune(rs[i]) && rs[i] != ' ' && rs[i] != '\t' {
			i++
		}
	}
	for i < len(rs) && (rs[i] == ' ' || rs[i] == '\t') {
		i++
	}
	return col + u16len(string(rs[:i]))
}

// wordAt returns the word around col (a double click's selection).
func wordAt(s string, col int64) (int64, int64) {
	rs := []rune(s)
	b := len([]rune(s[:byteAt(s, col)]))
	if len(rs) == 0 {
		return 0, 0
	}
	if b >= len(rs) {
		b = len(rs) - 1
	}
	kind := func(r rune) int {
		switch {
		case isWordRune(r):
			return 0
		case r == ' ' || r == '\t':
			return 1
		}
		return 2
	}
	k := kind(rs[b])
	from, to := b, b+1
	for from > 0 && kind(rs[from-1]) == k {
		from--
	}
	for to < len(rs) && kind(rs[to]) == k {
		to++
	}
	return u16len(string(rs[:from])), u16len(string(rs[:to]))
}

// expandTabs renders s with tab stops every tab columns (CSS tab-size),
// returning the shown text.
func expandTabs(s string, tab int) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := tab - col%tab
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// normalizeNewlines turns CRLF and CR into LF, as the engine's buffer holds them.
func normalizeNewlines(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// utf16Units encodes s (for tests and slicing by units).
func utf16Units(s string) []uint16 { return utf16.Encode([]rune(s)) }

// utf16Decode turns UTF-16 units back into characters.
func utf16Decode(u []uint16) []rune { return utf16.Decode(u) }
