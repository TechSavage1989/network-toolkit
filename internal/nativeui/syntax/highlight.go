package syntax

import (
	"errors"
	"unicode/utf8"
)

// tokenKind is the worker's tokenKind: the class (nt-ed-<kind>) a Prism
// token type or alias is painted with.
var tokenKind = map[string]string{
	"comment": "comment", "prolog": "comment", "doctype": "comment", "cdata": "string", "string": "string", "char": "string",
	"template-string": "string", "raw-string": "string", "regex": "string", "attr-value": "string", "url": "string",
	"keyword": "keyword", "boolean": "keyword", "builtin": "keyword", "tag": "keyword", "important": "keyword",
	"number": "number", "property": "property", "attr-name": "property", "variable": "variable", "parameter": "property",
	"function": "function", "class-name": "type", "namespace": "type", "operator": "operator", "punctuation": "punctuation",
	"selector": "property", "constant": "number", "symbol": "number", "deleted": "comment", "inserted": "string", "title": "keyword",
}

// Span is a run of text painted as Kind; From and To are UTF-16 offsets
// (the page's string offsets).
type Span struct {
	From, To int
	Kind     string
}

// MaxText is the worker's limit for Prism languages (250,000 characters).
const MaxText = 250000

// ErrTooLarge is the worker's refusal of a longer text.
var ErrTooLarge = errors.New("Language tools support documents up to 250,000 characters.")

// Supported reports whether a language has a Prism grammar.
func Supported(language string) bool {
	g, err := data()
	if err != nil {
		return false
	}
	_, ok := g.languages[language]
	return ok
}

// Highlight colours text as the worker's render(tokenize(text, language))
// does: each run takes the kind of the innermost token that has one.
// Runs without a kind are left out.
func Highlight(text, language string) ([]Span, error) {
	if n := utf16Len(text); n > MaxText {
		return nil, ErrTooLarge
	}
	g, err := data()
	if err != nil {
		return nil, err
	}
	gid, ok := g.languages[language]
	if !ok {
		return nil, nil
	}
	runes := []rune(text)
	t := &tokenizer{g: g}
	items := t.tokenize(runes, gid)
	if t.err != nil {
		return nil, t.err
	}
	var out []Span
	at := 0
	var walk func(items []Item, kind string)
	walk = func(items []Item, kind string) {
		for _, it := range items {
			if it.Token == nil {
				n := units(it.Text)
				if kind != "" {
					out = appendSpan(out, Span{at, at + n, kind})
				}
				at += n
				continue
			}
			k := tokenKind[it.Token.Type]
			if k == "" {
				for _, a := range it.Token.Alias {
					if k = tokenKind[a]; k != "" {
						break
					}
				}
			}
			if k == "" {
				k = kind
			}
			if it.Token.Children != nil {
				walk(it.Token.Children, k)
				continue
			}
			n := units(it.Token.Text)
			if k != "" {
				out = appendSpan(out, Span{at, at + n, k})
			}
			at += n
		}
	}
	walk(items, "")
	return out, nil
}

func appendSpan(out []Span, s Span) []Span {
	if s.To <= s.From {
		return out
	}
	if n := len(out); n > 0 && out[n-1].Kind == s.Kind && out[n-1].To == s.From {
		out[n-1].To = s.To
		return out
	}
	return append(out, s)
}

func units(r []rune) int {
	n := 0
	for _, c := range r {
		if c >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func utf16Len(s string) int {
	n := 0
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}
