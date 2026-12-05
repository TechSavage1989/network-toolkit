package syntax

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"sync"
)

// prism.json.gz is written by `node scripts/prism-grammars.cjs web/assets`:
// every grammar the language worker registers, with shared grammars,
// patterns and expressions stored once.
//
//go:embed prism.json.gz
var prismData []byte

type grammarData struct {
	Prism     string            `json:"prism"`
	Languages map[string]int    `json:"languages"`
	Grammars  [][][2]any        `json:"-"`
	RawG      []json.RawMessage `json:"grammars"`
	Patterns  []patternData     `json:"patterns"`
	Regexes   [][2]string       `json:"regexes"`
	Editor    struct {
		Languages   [][2]string       `json:"languages"`
		ByExtension [][2]string       `json:"byExtension"`
		Filenames   map[string]string `json:"filenames"`
	} `json:"editor"`
}

type patternData struct {
	R      int             `json:"r"`
	LB     int             `json:"lb"`
	G      int             `json:"g"`
	A      json.RawMessage `json:"a"`
	Inside *int            `json:"in"`
}

type rule struct {
	name     string
	patterns []int
}

type pattern struct {
	re         int
	lookbehind bool
	greedy     bool
	alias      []string
	inside     int // -1: none
}

type grammars struct {
	languages map[string]int
	rules     [][]rule
	patterns  []pattern
	sources   [][2]string
	list      []Language
	labels    map[string]string
	byExt     map[string]string
	filenames map[string]string
	mu        sync.Mutex
	compiled  []*regex
	bad       []bool
}

var (
	loadOnce sync.Once
	loaded   *grammars
	loadErr  error
)

func data() (*grammars, error) {
	loadOnce.Do(func() { loaded, loadErr = parse(prismData) })
	return loaded, loadErr
}

func parse(gz []byte) (*grammars, error) {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var d grammarData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	g := &grammars{languages: d.Languages, sources: d.Regexes, byExt: map[string]string{}, filenames: d.Editor.Filenames, labels: map[string]string{}}
	for _, l := range d.Editor.Languages {
		g.list = append(g.list, Language{l[0], l[1]})
		g.labels[l[0]] = l[1]
	}
	for _, e := range d.Editor.ByExtension {
		g.byExt[e[0]] = e[1]
	}
	g.rules = make([][]rule, len(d.RawG))
	for i, rg := range d.RawG {
		var rows [][2]json.RawMessage
		if err := json.Unmarshal(rg, &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			var name string
			var ids []int
			if err := json.Unmarshal(row[0], &name); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(row[1], &ids); err != nil {
				return nil, err
			}
			g.rules[i] = append(g.rules[i], rule{name, ids})
		}
	}
	g.patterns = make([]pattern, len(d.Patterns))
	for i, p := range d.Patterns {
		q := pattern{re: p.R, lookbehind: p.LB != 0, greedy: p.G != 0, inside: -1}
		if p.Inside != nil {
			q.inside = *p.Inside
		}
		if len(p.A) > 0 {
			var one string
			if json.Unmarshal(p.A, &one) == nil {
				q.alias = []string{one}
			} else {
				_ = json.Unmarshal(p.A, &q.alias)
			}
		}
		g.patterns[i] = q
	}
	g.compiled = make([]*regex, len(d.Regexes))
	g.bad = make([]bool, len(d.Regexes))
	return g, nil
}

// expr compiles a grammar's expression once; nil when this engine cannot
// run it (that rule then matches nothing).
func (g *grammars) expr(i int) *regex {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.compiled[i] == nil && !g.bad[i] {
		re, err := compile(g.sources[i][0], g.sources[i][1])
		if err != nil {
			g.bad[i] = true
			return nil
		}
		g.compiled[i] = re
	}
	return g.compiled[i]
}

// Token is Prism's Token: a type, aliases and content (Text, or Children).
type Token struct {
	Type     string
	Alias    []string
	Text     []rune
	Children []Item
	Length   int
}

// Item is a piece of tokenized text: plain text or a token.
type Item struct {
	Text  []rune
	Token *Token
}

func (it Item) length() int {
	if it.Token != nil {
		return it.Token.Length
	}
	return len(it.Text)
}

// list is Prism's LinkedList.
type lnode struct {
	value      Item
	prev, next *lnode
}

type list struct {
	head, tail *lnode
	length     int
}

func newList() *list {
	l := &list{head: &lnode{}, tail: &lnode{}}
	l.head.next, l.tail.prev = l.tail, l.head
	return l
}

func (l *list) addAfter(n *lnode, v Item) *lnode {
	x := &lnode{value: v, prev: n, next: n.next}
	n.next.prev = x
	n.next = x
	l.length++
	return x
}

func (l *list) removeRange(n *lnode, count int) {
	next := n.next
	i := 0
	for ; i < count && next != l.tail; i++ {
		next = next.next
	}
	n.next = next
	next.prev = n
	l.length -= i
}

type rematch struct {
	cause string
	reach int
}

type tokenizer struct {
	g   *grammars
	err error
}

// tokenize is Prism.tokenize.
func (t *tokenizer) tokenize(text []rune, gid int) []Item {
	l := newList()
	l.addAfter(l.head, Item{Text: text})
	t.matchGrammar(text, l, gid, l.head, 0, nil)
	var out []Item
	for n := l.head.next; n != l.tail; n = n.next {
		out = append(out, n.value)
	}
	return out
}

func (t *tokenizer) exec(re *regex, pos int, text []rune, lookbehind bool) (from, to int, ok bool) {
	if t.err != nil {
		return 0, 0, false
	}
	s, e, gs, ge, ok, err := re.exec(text, pos)
	if err != nil {
		t.err = err
		return 0, 0, false
	}
	if ok && lookbehind && gs >= 0 && ge > gs {
		s += ge - gs
	}
	return s, e, ok
}

func (t *tokenizer) matchGrammar(text []rune, l *list, gid int, startNode *lnode, startPos int, re *rematch) {
	for _, r := range t.g.rules[gid] {
		for j, pid := range r.patterns {
			if re != nil && re.cause == causeOf(r.name, j) {
				return
			}
			p := t.g.patterns[pid]
			rx := t.g.expr(p.re)
			if rx == nil {
				continue
			}
			pos := startPos
			for cur := startNode.next; cur != l.tail; pos, cur = pos+cur.value.length(), cur.next {
				if re != nil && pos >= re.reach {
					break
				}
				if l.length > len(text) || t.err != nil {
					return
				}
				if cur.value.Token != nil {
					continue
				}
				str := cur.value.Text
				removeCount := 1
				var from, to int
				if p.greedy {
					var ok bool
					from, to, ok = t.exec(rx, pos, text, p.lookbehind)
					if !ok || from >= len(text) {
						break
					}
					pp := pos + cur.value.length()
					for from >= pp {
						cur = cur.next
						pp += cur.value.length()
					}
					pp -= cur.value.length()
					pos = pp
					if cur.value.Token != nil {
						continue
					}
					for k := cur; k != l.tail && (pp < to || k.value.Token == nil); k = k.next {
						removeCount++
						pp += k.value.length()
					}
					removeCount--
					str = text[pos:pp]
					from -= pos
					to -= pos
				} else {
					var ok bool
					from, to, ok = t.exec(rx, 0, str, p.lookbehind)
					if !ok {
						continue
					}
				}
				matched := str[from:to]
				before, after := str[:from], str[to:]
				reach := pos + len(str)
				if re != nil && reach > re.reach {
					re.reach = reach
				}
				removeFrom := cur.prev
				if len(before) > 0 {
					removeFrom = l.addAfter(removeFrom, Item{Text: before})
					pos += len(before)
				}
				l.removeRange(removeFrom, removeCount)
				tok := &Token{Type: r.name, Alias: p.alias, Length: len(matched)}
				if p.inside >= 0 {
					tok.Children = t.tokenize(matched, p.inside)
				} else {
					tok.Text = matched
				}
				cur = l.addAfter(removeFrom, Item{Token: tok})
				if len(after) > 0 {
					l.addAfter(cur, Item{Text: after})
				}
				if removeCount > 1 {
					nested := &rematch{cause: causeOf(r.name, j), reach: reach}
					t.matchGrammar(text, l, gid, cur.prev, pos, nested)
					if re != nil && nested.reach > re.reach {
						re.reach = nested.reach
					}
				}
			}
		}
	}
}

func causeOf(name string, j int) string {
	return name + "," + string(rune('0'+j%10)) + string(rune('0'+j/10))
}
