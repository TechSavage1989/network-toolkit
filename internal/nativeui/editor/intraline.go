package editor

import (
	"unicode"
	"unicode/utf16"
)

// intralineRanges is NTKEditorAlignmentModel.intralineRanges: the changed
// characters of two versions of a line, in UTF-16 columns. Whole words and
// identifiers are aligned inside the changed middle, so a letter two
// unrelated words share does not split the mark; the work is bounded by
// 40,000 cells, past which the whole changed middle is marked.
func intralineRanges(left, right []uint16) (l, r [][2]int64) {
	prefix, suffix := commonEdges(left, right, 0, 0, len(left), len(right))
	le, re := len(left)-suffix, len(right)-suffix
	fallback := func() ([][2]int64, [][2]int64) { return span(prefix, le), span(prefix, re) }
	cells := (le - prefix) * (re - prefix)
	if cells == 0 || cells > 40000 {
		return fallback()
	}
	a, b := compareParts(left, prefix, le), compareParts(right, prefix, re)
	w := len(b) + 1
	table := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i].text == b[j].text {
				table[i*w+j] = int32(a[i].n) + table[(i+1)*w+j+1]
			} else {
				table[i*w+j] = max(table[(i+1)*w+j], table[i*w+j+1])
			}
		}
	}
	ls, rs := prefix, prefix
	appendChanges := func(lStop, rStop int) {
		p, s := commonEdges(left, right, ls, rs, lStop, rStop)
		lf, rf := ls+p, rs+p
		lt, rt := lStop-s, rStop-s
		if lt-lf == rt-rf && lt-lf > 2 {
			oldR, newR := codePoints(left[lf:lt]), codePoints(right[rf:rt])
			if len(oldR) == len(newR) {
				same := 0
				for i := range oldR {
					if oldR[i] == newR[i] {
						same++
					}
				}
				if same*3 >= len(oldR)*2 {
					lo, ro := lf, rf
					for i := range oldR {
						nl, nr := lo+utf16.RuneLen(oldR[i]), ro+utf16.RuneLen(newR[i])
						if oldR[i] != newR[i] {
							l = appendSpan(l, lo, nl)
							r = appendSpan(r, ro, nr)
						}
						lo, ro = nl, nr
					}
					return
				}
			}
		}
		l = appendSpan(l, lf, lt)
		r = appendSpan(r, rf, rt)
	}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i].text == b[j].text {
			appendChanges(a[i].from, b[j].from)
			ls, rs = a[i].from+a[i].n, b[j].from+b[j].n
			i++
			j++
			continue
		}
		skipL, skipR := table[(i+1)*w+j], table[i*w+j+1]
		if skipL > skipR || skipL == skipR && a[i].text < b[j].text {
			i++
		} else {
			j++
		}
	}
	appendChanges(le, re)
	return l, r
}

func span(from, to int) [][2]int64 {
	if from < to {
		return [][2]int64{{int64(from), int64(to)}}
	}
	return nil
}

func appendSpan(s [][2]int64, from, to int) [][2]int64 {
	if n := len(s); n > 0 && s[n-1][1] == int64(from) {
		s[n-1][1] = int64(to)
		return s
	}
	if from < to {
		s = append(s, [2]int64{int64(from), int64(to)})
	}
	return s
}

func isHigh(u uint16) bool { return u >= 0xD800 && u <= 0xDBFF }
func isLow(u uint16) bool  { return u >= 0xDC00 && u <= 0xDFFF }

func splitsPair(t []uint16, at int) bool {
	return at > 0 && at < len(t) && isHigh(t[at-1]) && isLow(t[at])
}

func commonEdges(left, right []uint16, ls, rs, le, re int) (prefix, suffix int) {
	n := min(le-ls, re-rs)
	for prefix < n && left[ls+prefix] == right[rs+prefix] {
		prefix++
	}
	if splitsPair(left, ls+prefix) || splitsPair(right, rs+prefix) {
		prefix--
	}
	for suffix < n-prefix && left[le-suffix-1] == right[re-suffix-1] {
		suffix++
	}
	if splitsPair(left, le-suffix) || splitsPair(right, re-suffix) {
		suffix--
	}
	return
}

func codePoints(t []uint16) []rune { return utf16.Decode(t) }

type textPart struct {
	text string
	from int // UTF-16 offset
	n    int // UTF-16 length
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.Is(unicode.M, r) || unicode.IsNumber(r) || r == '_'
}

// compareParts splits t[from:to] like /[\p{L}\p{M}\p{N}_]+(?:[.-][\p{L}\p{M}\p{N}_]+)*|\s+|./su.
func compareParts(t []uint16, from, to int) []textPart {
	rs := utf16.Decode(t[from:to])
	var out []textPart
	at := from
	for i := 0; i < len(rs); {
		j := i + 1
		switch {
		case wordRune(rs[i]):
			for j < len(rs) && wordRune(rs[j]) {
				j++
			}
			for j+1 < len(rs) && (rs[j] == '.' || rs[j] == '-') && wordRune(rs[j+1]) {
				j++
				for j < len(rs) && wordRune(rs[j]) {
					j++
				}
			}
		case unicode.IsSpace(rs[i]):
			for j < len(rs) && unicode.IsSpace(rs[j]) {
				j++
			}
		}
		s := string(rs[i:j])
		n := 0
		for _, r := range rs[i:j] {
			n += utf16.RuneLen(r)
		}
		out = append(out, textPart{text: s, from: at, n: n})
		at += n
		i = j
	}
	return out
}

func toU16(s string) []uint16 { return utf16.Encode([]rune(s)) }
