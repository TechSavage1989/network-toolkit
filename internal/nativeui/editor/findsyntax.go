package editor

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The Find window's search modes (MODES, MODE_LABEL and MODE_HELP of
// editor-find.js).
var findModes = [][2]string{{"normal", "Normal"}, {"extended", "Extended (\\n, \\r, \\t, \\0, \\x…)"}, {"regex", "Regular expression"}}

var modeLabel = map[string]string{"normal": "Normal", "extended": "Extended", "regex": "Regular expression"}

var modeHelp = map[string]string{
	"normal":   "Normal: finds the text exactly as typed.",
	"extended": "Extended: like Normal, but \\n, \\r, \\t, \\xNN and \\uNNNN in Find what and Replace with stand for a line break, a tab and other characters. Find & and replace with \\n to start a new line at every &.",
	"regex":    "Regular expression: Find what is a regular expression; ^ and $ match at the start and end of each line. Replace with can use $1, ${name} and $& for the text of groups, and \\n and \\t for a line break and a tab.",
}

// quickSearch is one entry of the Quick menu: it only fills Find what,
// Replace with and the Search Mode.
type quickSearch struct {
	Group     string    `json:"group"`
	Label     string    `json:"label"`
	Title     string    `json:"title"`
	Find      string    `json:"find"`
	Replace   *string   `json:"replace"`
	Mode      string    `json:"mode"`
	MatchCase bool      `json:"matchCase"`
	Example   [2]string `json:"example"`
}

// quickJSON is the list between // QUICK-BEGIN and // QUICK-END of
// web/assets/editor-find.js (TestQuickSearchesMatchThePage keeps them equal).
const quickJSON = `[
 {"group":"Replace","label":"Each & on a new line","title":"name=value&name=value → one pair per line","find":"&","replace":"\\n","mode":"extended","example":["a=1&b=2","a=1\nb=2"]},
 {"group":"Replace","label":"Each comma on a new line","title":"a,b,c → one item per line","find":",","replace":"\\n","mode":"extended","example":["a,b,c","a\nb\nc"]},
 {"group":"Replace","label":"Each semicolon on a new line","title":"a;b;c → one item per line","find":";","replace":"\\n","mode":"extended","example":["a;b;c","a\nb\nc"]},
 {"group":"Replace","label":"Each space on a new line","title":"One word per line: a b  c → a, b and c on three lines","find":"[ \\t]+","replace":"\\n","mode":"regex","example":["a b  c","a\nb\nc"]},
 {"group":"Replace","label":"Join lines with &","title":"Lines a=1 and b=2 → a=1&b=2 (empty lines between lines are left out; a final line break stays)","find":"\\n+([^\\n])","replace":"&$1","mode":"regex","example":["a=1\nb=2\n\nc=3\n","a=1&b=2&c=3\n"]},
 {"group":"Replace","label":"Join lines with a comma","title":"Lines a, b and c → a,b,c (empty lines between lines are left out; a final line break stays)","find":"\\n+([^\\n])","replace":",$1","mode":"regex","example":["a\nb\nc\n","a,b,c\n"]},
 {"group":"Replace","label":"Tabs to commas","title":"Tab-separated a⇥b → a,b","find":"\\t","replace":",","mode":"extended","example":["a\tb","a,b"]},
 {"group":"Replace","label":"Remove spaces at line ends","title":"Deletes spaces and tabs before each line break","find":"[ \\t]+$","replace":"","mode":"regex","example":["a  \nb\t","a\nb"]},
 {"group":"Replace","label":"Remove spaces at line starts","title":"Deletes the indentation of each line","find":"^[ \\t]+","replace":"","mode":"regex","example":["  a\n\tb","a\nb"]},
 {"group":"Replace","label":"Several spaces to one","title":"a   b → a b","find":" {2,}","replace":" ","mode":"regex","example":["a   b","a b"]},
 {"group":"Replace","label":"Backslashes to slashes","title":"C:\\temp\\a → C:/temp/a","find":"\\","replace":"/","mode":"normal","example":["C:\\temp\\a","C:/temp/a"]},
 {"group":"Find","label":"IPv4 addresses","title":"Finds 192.0.2.10 and other dotted addresses","find":"\\b(?:\\d{1,3}\\.){3}\\d{1,3}\\b","mode":"regex","example":["host 192.0.2.10 up","192.0.2.10"]},
 {"group":"Find","label":"MAC addresses","title":"Finds 00:1a:2b:3c:4d:5e, 00-1A-2B-3C-4D-5E and 001a.2b3c.4d5e","find":"\\b(?:[0-9A-Fa-f]{2}(?:[:-][0-9A-Fa-f]{2}){5}|[0-9A-Fa-f]{4}\\.[0-9A-Fa-f]{4}\\.[0-9A-Fa-f]{4})\\b","mode":"regex","example":["mac 001a.2b3c.4d5e","001a.2b3c.4d5e"]},
 {"group":"Find","label":"Email addresses","title":"Finds name@example.com","find":"[\\w.+-]+@[\\w-]+(?:\\.[\\w-]+)+","mode":"regex","example":["to: ops@example.com.","ops@example.com"]},
 {"group":"Find","label":"Web addresses","title":"Finds http:// and https:// links up to the next space","find":"https?://[^\\s\"'<>]+","mode":"regex","example":["see https://example.com/a now","https://example.com/a"]},
 {"group":"Find","label":"Spaces at line ends","title":"Finds the spaces and tabs before a line break","find":"[ \\t]+$","mode":"regex","example":["a  \nb","  "]},
 {"group":"Find","label":"Tabs","title":"Finds every tab character","find":"\\t","mode":"extended","example":["a\tb","\t"]},
 {"group":"Find","label":"Characters outside ASCII","title":"Finds letters such as é, symbols and invisible characters such as a no-break space","find":"[^\\x00-\\x7F]","mode":"regex","matchCase":true,"example":["Kelvin \u212a café","\u212a"]},
 {"group":"Find","label":"Empty lines","title":"Finds lines that hold nothing","find":"^$","mode":"regex","example":["a\n\nb",""]}
]
`

var quickSearches = func() []quickSearch {
	var out []quickSearch
	if err := json.Unmarshal([]byte(quickJSON), &out); err != nil {
		panic(err)
	}
	return out
}()

// decodeExtended reads the Extended mode's escapes (decodeExtended of
// editor-text-tools.js): \n, \r (and \r\n) as a line break, \t, \\, \xNN and
// \uNNNN; NUL is refused, code 13 is a line break.
func decodeExtended(text string) (string, error) {
	r := []rune(text)
	var b strings.Builder
	hex := func(s []rune, n int) (int, bool) {
		if len(s) < n {
			return 0, false
		}
		v, err := strconv.ParseUint(string(s[:n]), 16, 32)
		return int(v), err == nil
	}
	for i := 0; i < len(r); i++ {
		c := r[i]
		if c != '\\' || i+1 >= len(r) {
			b.WriteRune(c)
			continue
		}
		switch n := r[i+1]; {
		case n == 'n':
			b.WriteByte('\n')
			i++
		case n == 'r':
			b.WriteByte('\n')
			i++
			if i+2 < len(r) && r[i+1] == '\\' && r[i+2] == 'n' {
				i += 2
			}
		case n == 't':
			b.WriteByte('\t')
			i++
		case n == '\\':
			b.WriteByte('\\')
			i++
		case n == '0':
			return "", fmt.Errorf("\\0 stands for a NUL character, which no text in the editor holds.")
		case n == 'x' || n == 'u':
			size := 2
			if n == 'u' {
				size = 4
			}
			v, ok := hex(r[i+2:], size)
			if !ok {
				b.WriteRune(c)
				continue
			}
			if v == 0 {
				if n == 'x' {
					return "", fmt.Errorf("\\x00 stands for a NUL character, which no text in the editor holds.")
				}
				return "", fmt.Errorf("\\u0000 stands for a NUL character, which no text in the editor holds.")
			}
			if v == 13 {
				v = '\n'
			}
			b.WriteRune(rune(v))
			i += 1 + size
		default:
			b.WriteRune(c)
		}
	}
	return b.String(), nil
}

// token is a part of a pattern and what it means.
type token struct {
	from, to int
	meaning  string
}

var (
	reHexX     = regexp.MustCompile(`^\\x(\{[0-9a-fA-F]+\}|[0-9a-fA-F]{2})`)
	reClass    = regexp.MustCompile(`^\\[pP](\{[^}]*\}|[A-Za-z])`)
	reNamed    = regexp.MustCompile(`^\(\?P?<([A-Za-z_][A-Za-z0-9_]*)>`)
	reLook     = regexp.MustCompile(`^\(\?[=!]|^\(\?<[=!]`)
	reFlags    = regexp.MustCompile(`^\(\?([imsU-]+)(\)|:)`)
	reRepeat   = regexp.MustCompile(`^\{(\d+)(,(\d*))?\}(\?)?`)
	reGroupNum = regexp.MustCompile(`^\$(\d{1,2})`)
	reGroupNam = regexp.MustCompile(`^\$\{(\w+)\}`)
	reEscRep   = regexp.MustCompile(`^\\([ntr\\$])`)
	reExtX     = regexp.MustCompile(`^\\x([0-9a-fA-F]{2})`)
	reExtU     = regexp.MustCompile(`^\\u([0-9a-fA-F]{4})`)
	reExtEsc   = regexp.MustCompile(`^\\([nrt0\\])`)
)

func quoted(s string) string { return "the character “" + s + "”" }

// regexTokens splits a regular expression into its parts (regexTokens).
func regexTokens(pattern string) []token {
	p := []rune(pattern)
	var out []token
	groups := 0
	rest := func(i int) string { return string(p[i:]) }
	runes := func(s string) int { return len([]rune(s)) }
	for i := 0; i < len(p); {
		c := p[i]
		end := i + 1
		meaning := quoted(string(c))
		switch c {
		case '\\':
			end = min(len(p), i+2)
			named := map[rune]string{'d': "a digit 0–9", 'D': "any character but a digit", 'w': "a letter, digit or _", 'W': "any character but a letter, digit or _", 's': "a space, tab or line break", 'S': "any character but a space, tab or line break", 'b': "the edge of a word", 'B': "not the edge of a word", 'A': "the start of the document", 'z': "the end of the document", 'n': "a line break", 't': "a tab", 'r': "a carriage return (the editor keeps line breaks as \\n)", 'f': "a form feed", 'v': "a vertical tab"}
			if i+1 >= len(p) {
				meaning = "a lone \\ at the end: write \\\\ for a backslash"
				break
			}
			n := p[i+1]
			switch {
			case named[n] != "":
				meaning = named[n]
			case n == 'x':
				if m := reHexX.FindStringSubmatch(rest(i)); m != nil {
					end = i + runes(m[0])
					meaning = "the character with hex code " + strings.Trim(m[1], "{}")
				} else {
					meaning = "\\x needs a hex code: \\x41 or \\x{263a}"
				}
			case n == 'u':
				meaning = "\\uNNNN is not supported in a regular expression: use \\x{NNNN}"
			case n >= '1' && n <= '9':
				meaning = "backreferences such as \\" + string(n) + " are not supported: use $" + string(n) + " in Replace with"
			case n == 'p' || n == 'P':
				m := reClass.FindStringSubmatch(rest(i))
				name := ""
				if m != nil {
					end = i + runes(m[0])
					name = strings.Trim(m[1], "{}")
				}
				if n == 'P' {
					meaning = "a character not in the Unicode class " + name
				} else {
					meaning = "a character in the Unicode class " + name
				}
			default:
				meaning = "the character “" + string(n) + "” itself"
			}
		case '[':
			j := i + 1
			negate := j < len(p) && p[j] == '^'
			if negate {
				j++
			}
			if j < len(p) && p[j] == ']' {
				j++
			}
			for j < len(p) && p[j] != ']' {
				if p[j] == '\\' {
					j++
				}
				j++
			}
			end = min(len(p), j+1)
			bodyFrom := i + 1
			if negate {
				bodyFrom++
			}
			body := string(p[min(bodyFrom, len(p)):min(j, len(p))])
			switch {
			case j >= len(p):
				meaning = "a [ without its closing ]"
			default:
				meaning = "one of "
				if negate {
					meaning = "one character that is not "
				}
				if strings.Contains(body, "-") {
					meaning += "the characters and ranges "
				}
				meaning += "“" + body + "”"
			}
		case '(':
			r := rest(i)
			if m := reNamed.FindStringSubmatch(r); m != nil {
				groups++
				end = i + runes(m[0])
				meaning = "starts group " + strconv.Itoa(groups) + ", named “" + m[1] + "”: ${" + m[1] + "} in Replace with"
			} else if reLook.MatchString(r) {
				end = i + 3
				if len(r) > 2 && r[2] == '<' {
					end = i + 4
				}
				meaning = "lookahead and lookbehind are not supported"
			} else if strings.HasPrefix(r, "(?:") {
				end = i + 3
				meaning = "starts a group that is not kept"
			} else if m := reFlags.FindStringSubmatch(r); m != nil {
				end = i + runes(m[0])
				meaning = "a group with: "
				if m[2] == ")" {
					meaning = "from here on: "
				}
				switch {
				case strings.Contains(m[1], "i"):
					meaning += "case is ignored"
				case strings.Contains(m[1], "s"):
					meaning += ". matches line breaks"
				case strings.Contains(m[1], "m"):
					meaning += "^ and $ match at lines"
				default:
					meaning += "these flags"
				}
			} else {
				groups++
				meaning = "starts group " + strconv.Itoa(groups) + ": $" + strconv.Itoa(groups) + " in Replace with"
			}
		case ')':
			meaning = "ends a group"
		case '|':
			meaning = "or: the part before, or the part after"
		case '.':
			meaning = "any character but a line break"
		case '^':
			meaning = "the start of a line"
		case '$':
			meaning = "the end of a line"
		case '*', '+', '?':
			lazy := i+1 < len(p) && p[i+1] == '?'
			if lazy {
				end = i + 2
			}
			meaning = map[rune]string{'*': "the item before, any number of times (also none)", '+': "the item before, once or more", '?': "the item before is optional"}[c]
			if lazy {
				meaning += ", as few as possible"
			}
		case '{':
			if m := reRepeat.FindStringSubmatch(rest(i)); m != nil {
				end = i + runes(m[0])
				switch {
				case m[2] == "":
					meaning = "the item before, exactly " + m[1] + " times"
				case m[3] == "":
					meaning = "the item before, " + m[1] + " or more times"
				default:
					meaning = "the item before, " + m[1] + " to " + m[3] + " times"
				}
				if m[4] != "" {
					meaning += ", as few as possible"
				}
			}
		}
		out = append(out, token{i, end, meaning})
		i = end
	}
	return out
}

// templateTokens splits a regular expression's Replace with (templateTokens).
func templateTokens(text string) []token {
	p := []rune(text)
	var out []token
	for i := 0; i < len(p); {
		r := string(p[i:])
		var t token
		if m := reGroupNum.FindStringSubmatch(r); m != nil {
			t = token{i, i + len(m[0]), "the text of group " + m[1]}
			if m[1] == "0" {
				t.meaning = "the whole match"
			}
		} else if m := reGroupNam.FindStringSubmatch(r); m != nil {
			t = token{i, i + len([]rune(m[0])), "the text of the group " + m[1]}
		} else if strings.HasPrefix(r, "$&") {
			t = token{i, i + 2, "the whole match"}
		} else if strings.HasPrefix(r, "$$") {
			t = token{i, i + 2, "a dollar sign"}
		} else if m := reEscRep.FindStringSubmatch(r); m != nil {
			t = token{i, i + 2, map[string]string{"n": "a line break", "t": "a tab", "r": "a line break", "\\": "a backslash", "$": "a dollar sign"}[m[1]]}
		} else {
			t = token{i, i + 1, quoted(string(p[i]))}
		}
		out = append(out, t)
		i = t.to
	}
	return out
}

// extendedTokens splits an Extended mode field (extendedTokens).
func extendedTokens(text string) []token {
	p := []rune(text)
	var out []token
	for i := 0; i < len(p); {
		r := string(p[i:])
		var t token
		if m := reExtX.FindStringSubmatch(r); m != nil {
			t = token{i, i + 4, "the character with hex code " + m[1]}
			if m[1] == "00" {
				t.meaning = "\\x00 is a NUL character, which no text can hold"
			}
		} else if m := reExtU.FindStringSubmatch(r); m != nil {
			t = token{i, i + 6, "the character with hex code " + m[1]}
			if m[1] == "0000" {
				t.meaning = "\\u0000 is a NUL character, which no text can hold"
			}
		} else if m := reExtEsc.FindStringSubmatch(r); m != nil {
			t = token{i, i + 2, map[string]string{"n": "a line break", "r": "a line break (the editor keeps one \\n per line)", "t": "a tab", "0": "\\0 is a NUL character, which no text can hold", "\\": "a backslash"}[m[1]]}
		} else {
			t = token{i, i + 1, quoted(string(p[i]))}
		}
		out = append(out, t)
		i = t.to
	}
	return out
}

// explain is the meaning of what is at the caret (or just before it).
func explain(text string, caret int, mode, field string) string {
	if text == "" || mode == "normal" {
		return ""
	}
	var tokens []token
	switch {
	case mode == "extended":
		tokens = extendedTokens(text)
	case field == "replace":
		tokens = templateTokens(text)
	default:
		tokens = regexTokens(text)
	}
	if len(tokens) == 0 {
		return ""
	}
	pick := tokens[len(tokens)-1]
	found := false
	for _, t := range tokens {
		if caret > t.from && caret <= t.to {
			pick, found = t, true
			break
		}
	}
	if !found {
		for _, t := range tokens {
			if t.from == caret {
				pick = t
				break
			}
		}
	}
	p := []rune(text)
	return string(p[pick.from:min(pick.to, len(p))]) + " — " + pick.meaning
}

// guideRow is one row of the syntax guide: the token, what a click inserts
// (‸ marks the caret), its meaning and an example.
type guideRow struct{ token, insert, meaning, example string }

var findGuide = map[string][]guideRow{
	"extended": {
		{`\n`, `\n`, "a line break", `a\nb finds “a” and “b” on two lines`},
		{`\r`, `\r`, `a line break too (the editor keeps one \n per line)`, `a\rb is the same as a\nb`},
		{`\t`, `\t`, "a tab", `\tvlan finds an indented “vlan”`},
		{`\\`, `\\`, "a backslash", `C:\\temp finds “C:\temp”`},
		{`\xNN`, `\x‸`, "the character with hex code NN", `\x41 finds “A”`},
		{`\uNNNN`, `\u‸`, "the character with hex code NNNN", `\u00e9 finds “é”`},
	},
	"regex": {
		{".", ".", "any character but a line break (any character with . matches newline)", "v.an finds “vlan”"},
		{`\d  \D`, `\d`, "a digit 0–9 / any other character", `\d+ finds “192” in “port 192”`},
		{`\w  \W`, `\w`, "a letter, digit or _ / any other character", `\w+ finds “ge0” in “ge0/1”`},
		{`\s  \S`, `\s`, "a space, tab or line break / any other character", `a\s+b finds “a   b”`},
		{`\b`, `\b`, "the edge of a word", `\bvlan\b finds “vlan” but not “vlans”`},
		{"^  $", "^", "the start / end of a line (of each line, also with . matches newline)", "^end$ finds a line that is only “end”"},
		{"*", "*", "the item before, any number of times (also none)", "ab*c finds “ac” and “abbc”"},
		{"+", "+", "the item before, once or more", `\d+ finds “10” and “4094”`},
		{"?", "?", "the item before, optional; after a repeat: as few as possible", "colou?r finds “color” and “colour”; <.+?> finds one tag"},
		{"{n}  {n,m}", "{‸}", "the item before, exactly n / n to m times", `\d{1,3} finds “192”`},
		{"[abc]", "[‸]", "one of the characters listed", "[ab]c finds “ac” and “bc”"},
		{"[^abc]", "[^‸]", "one character that is not listed", "[^0-9] finds “x” in “x1”"},
		{"[a-z]", "[a-z]", "one character in a range", "[0-9a-f]+ finds “1f” in “0x1f”"},
		{"( )", "(‸)", "a group: repeats as one item, and is kept as $1, $2…", "(ab)+ finds “abab”"},
		{"(?: )", "(?:‸)", "a group that is not kept", `(?:ge|xe)-\d finds “ge-0”`},
		{"(?<name> )", "(?<‸>)", "a group kept under a name, for ${name} in Replace with", `(?<port>\d+) keeps “22” as ${port}`},
		{"|", "|", "or: the part before, or the part after", "ssh|telnet finds either"},
		{`\`, `\`, "takes the next character as it is", `192\.0 finds “192.0”, not “19210”`},
		{"(?i)", "(?i)", "from here on, upper and lower case are the same", "(?i)vlan finds “VLAN”"},
	},
	"replace": {
		{"$1", "$1", "the text of group 1 (up to $99)", `(\w+)=(\w+) → $2=$1 turns “a=b” into “b=a”`},
		{"${name}", "${‸}", "the text of a named group", "${port}"},
		{"$&  $0", "$&", "the whole match", "[$&] puts it in brackets"},
		{"$$", "$$", "a dollar sign", "$$1 writes “$1”"},
		{`\n`, `\n`, "a line break", `&→\n starts a line at each &`},
		{`\t`, `\t`, "a tab", `\t$1 indents the group`},
	},
}

const notSupported = `Not supported (the search says so): lookahead and lookbehind (?= (?! (?<= (?<!, backreferences such as \1 in Find what (use $1 in Replace with), \uNNNN in a regular expression (use \x{NNNN}), possessive repeats such as ++ and atomic groups (?>…).`
