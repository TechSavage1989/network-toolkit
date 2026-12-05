package editor

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"

	"networktoolkit/internal/nativeui/prettier"
	"networktoolkit/internal/nativeui/syntax"
)

// Indent document (indentCode of editor-language-worker.js) for the brace
// languages: each line is indented by the braces open before it, plus one
// level inside an open ( or [; strings, comments and preprocessor lines
// keep their text. Format document for JSON, HTML, CSS, JavaScript and the
// other formatter languages runs the page's Prettier bundles natively
// (package prettier).

var preprocessorLine = regexp.MustCompile(`^\s*#`)

// indentLimit is the page's limit for formatting (250,000 characters).
const indentLimit = 250000

func indentCode(text, lang string, width int, useTabs bool) (string, error) {
	spans, err := syntax.Highlight(text, lang)
	if err != nil {
		return "", err
	}
	u := utf16.Encode([]rune(text))
	mask := append([]uint16(nil), u...)
	var ranges [][2]int
	for _, s := range spans {
		if s.Kind != "comment" && s.Kind != "string" {
			continue
		}
		if n := len(ranges); n > 0 && ranges[n-1][1] == s.From {
			ranges[n-1][1] = s.To
		} else {
			ranges = append(ranges, [2]int{s.From, s.To})
		}
		for i := s.From; i < s.To && i < len(mask); i++ {
			if mask[i] != '\n' {
				mask[i] = ' '
			}
		}
	}
	lines := strings.Split(text, "\n")
	code := strings.Split(string(utf16.Decode(mask)), "\n")
	out := make([]string, 0, len(lines))
	curly, round, square, offset, ri := 0, 0, 0, 0, 0
	for i, line := range lines {
		trim := strings.TrimSpace(code[i])
		leading := trim[:len(trim)-len(strings.TrimLeft(trim, "}])"))]
		closed := strings.Count(leading, "}")
		for ri < len(ranges) && ranges[ri][1] <= offset {
			ri++
		}
		inLiteral := ri < len(ranges) && offset > ranges[ri][0] && offset < ranges[ri][1]
		pre := preprocessorLine.MatchString(line) && lang != "powershell"
		continuation := round > 0 && !strings.Contains(leading, ")") || square > 0 && !strings.Contains(leading, "]")
		level := max(0, curly-closed)
		if continuation {
			level++
		}
		prefix := strings.Repeat(" ", min(512, level*width))
		if useTabs {
			prefix = strings.Repeat("\t", level)
		}
		if strings.TrimSpace(line) == "" || inLiteral || pre {
			out = append(out, line)
		} else {
			out = append(out, prefix+strings.TrimLeftFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == 0xfeff }))
		}
		for _, ch := range code[i] {
			switch ch {
			case '{':
				curly++
			case '}':
				curly--
			case '(':
				round++
			case ')':
				round--
			case '[':
				square++
			case ']':
				square--
			}
			if curly < 0 || round < 0 || square < 0 {
				return "", errors.New("Unbalanced delimiters. Indentation was not changed.")
			}
		}
		offset += len(utf16.Encode([]rune(line))) + 1
	}
	if curly != 0 || round != 0 || square != 0 {
		return "", errors.New("Complete the open delimiters before indenting the document.")
	}
	return strings.Join(out, "\n"), nil
}

// formatAvailable is the Format button's rule (syncLanguageControls): a
// formatter or brace indenting, for a document the page would hold itself.
func (e *Editor) formatAvailable(d *Document) bool {
	return d != nil && !d.Loading && !d.Binary && !d.locked && !d.frozen && !d.formatting && e.cmp == nil &&
		formatKind(e.languageOf(d)) != "" && d.Units() <= indentLimit && d.Lines() <= memoryLines
}

// formatDocument is formatDocument() of the page: Prettier for the
// formatter languages, Indent document for the brace languages.
func (e *Editor) formatDocument(d *Document) {
	if d != nil && formatKind(e.languageOf(d)) == "format" {
		e.prettierDocument(d)
		return
	}
	e.indentDocument(d)
}

// formatWith is the formatter (a variable for tests).
var formatWith = prettier.Format

// prettierDocument formats the whole document off the window thread and
// applies the result as one edit, unless the document changed meanwhile.
func (e *Editor) prettierDocument(d *Document) {
	if !e.formatAvailable(d) {
		e.setMessage("Automatic formatting is unavailable for this language.", false)
		return
	}
	lang := e.languageOf(d)
	parser := formatParsers[lang]
	width, tabs := e.view.TabSize, e.view.Indent == "\t"
	if width != 2 && width != 4 && width != 8 {
		width = 4
	}
	units, rev := d.Units(), d.rev
	d.formatting = true
	e.setMessage("Formatting document...", false)
	e.refresh()
	finish := func(msg string, bad bool) {
		d.formatting = false
		if e.active == d {
			if msg != "" {
				e.setMessage(msg, bad)
			}
			e.refresh()
		}
	}
	d.ReadRange(0, units, func(text string, err error) {
		if err != nil {
			finish("Cannot format: "+err.Error(), true)
			return
		}
		go func() {
			out, err := formatWith(text, parser, width, tabs)
			e.post(func() {
				switch {
				case err != nil:
					finish("Cannot format: "+err.Error(), true)
				case d.Units() != units || d.rev != rev || e.languageOf(d) != lang || e.active != d:
					finish("Document changed while formatting. Run the formatter again.", false)
				case out == text:
					finish("Document formatted.", false)
				default:
					caret := d.Caret
					d.ReplaceOffsets(0, units, out, func() {
						line := min(caret.Line, max(0, d.Lines()-1))
						d.Ensure(line, 1)
						finish("Document formatted.", false)
					})
				}
			})
		}()
	})
}

// memoryLines is the page's memoryEditorLines: longer documents are
// disk-backed in the page, where Format is unavailable.
const memoryLines = 4000

// indentDocument runs Indent document as one edit.
func (e *Editor) indentDocument(d *Document) {
	if !e.formatAvailable(d) {
		e.setMessage("Automatic formatting is unavailable for this language.", false)
		return
	}
	lang := e.languageOf(d)
	width, tabs := e.view.TabSize, e.view.Indent == "\t"
	units, caret := d.Units(), d.Caret
	e.setMessage("Indenting code...", false)
	d.ReadRange(0, units, func(text string, err error) {
		if err == nil && d.Units() != units {
			err = errors.New("Document changed while formatting. Run the formatter again.")
		}
		var out string
		if err == nil {
			out, err = indentCode(text, lang, width, tabs)
		}
		if err != nil {
			e.setMessage("Cannot format: "+err.Error(), true)
			return
		}
		if out == text {
			e.setMessage("Code indentation updated.", false)
			return
		}
		d.ReplaceOffsets(0, units, out, func() {
			line := min(caret.Line, max(0, d.Lines()-1))
			d.Ensure(line, 1)
			e.setMessage("Code indentation updated.", false)
			e.refresh()
		})
	})
}
