package editor

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// Text tools (editor-text-tools.js). Every tool except Toggle comment,
// Duplicate lines and Format document runs in the engine
// (internal/texttools through tool-start, tool-status and tool-cancel on
// the document's buffer route), over the selection or the whole document,
// as one undo step, with progress and Cancel. A decoder that stops at a
// character it does not decode changes nothing; when the text before it
// decodes on its own, a bar offers Decode the part before it.

type toolGroup struct{ id, label, icon, desc string }

var toolGroups = []toolGroup{
	{"lines", "Lines", "comment", "Split, join, sort, trim and clean up lines."},
	{"encode", "Encode / decode", "textCase", `Decode and encode Base64, URL escapes, hex, HTML entities and escapes such as \n.`},
	{"format", "Format", "format", "Lay out JSON and XML; change letter case and tabs."},
}

// textTool is one entry of TOOLS. Descriptions keep the page's backticks
// around examples; withExamples shows them without, their spaces
// non-breaking.
type textTool struct {
	id, group             string
	page                  bool
	engine                string
	lines                 bool
	label, desc, shortcut string
	ask                   string
	done, same, partial   string
}

var textTools = []textTool{
	{id: "comment", group: "lines", page: true, label: "Toggle comment", desc: "Adds or removes the language’s comment mark: `x = 1 → # x = 1`.", shortcut: "Ctrl+/"},
	{id: "duplicate", group: "lines", page: true, label: "Duplicate lines", desc: "Copies the current or selected lines below them: `a → a, a`.", shortcut: "Ctrl+D"},
	{id: "split", group: "lines", engine: "split", label: "Split at text…", desc: "Starts a new line where the text appears, removing it: `a&b&c → three lines`.", shortcut: "Ctrl+Shift+L", ask: "split", done: "Split {scope} at {n} place(s).", same: "The text to split at does not occur in {scope}."},
	{id: "join", group: "lines", engine: "join", lines: true, label: "Join lines…", desc: "Joins the selected lines with the text you choose: `a, b, c → a b c`.", shortcut: "Ctrl+J", ask: "join", done: "Joined {scope} into one line ({n} line break(s) replaced).", same: "There is only one line to join in {scope}."},
	{id: "sort-asc", group: "lines", engine: "sort-asc", lines: true, label: "Sort A→Z", desc: "Sorts lines A to Z, ignoring case, numbers by value: `b, a10, a2 → a2, a10, b`.", done: "Sorted {scope} A→Z ({n} lines).", same: "The lines of {scope} are already in A→Z order."},
	{id: "sort-desc", group: "lines", engine: "sort-desc", lines: true, label: "Sort Z→A", desc: "Sorts lines Z to A, ignoring case, numbers by value: `a2, b, a10 → b, a10, a2`.", done: "Sorted {scope} Z→A ({n} lines).", same: "The lines of {scope} are already in Z→A order."},
	{id: "dedupe", group: "lines", engine: "dedupe", lines: true, label: "Remove duplicate lines", desc: "Removes lines that repeat an earlier line exactly; the first one stays: `a, b, a → a, b`.", done: "Removed {n} duplicate line(s) from {scope}.", same: "{Scope} has no duplicate lines."},
	{id: "remove-empty", group: "lines", engine: "remove-empty", lines: true, label: "Remove empty lines", desc: "Removes lines that are empty or hold only spaces and tabs: `a, (empty), b → a, b`.", done: "Removed {n} empty line(s) from {scope}.", same: "{Scope} has no empty lines."},
	{id: "trim-trailing", group: "lines", engine: "trim-trailing", lines: true, label: "Trim trailing spaces", desc: "Removes spaces and tabs at the end of each line: `\"a  \" → \"a\"`.", done: "Trimmed trailing spaces in {scope} ({n} line(s) changed).", same: "{Scope} has no trailing spaces."},
	{id: "trim-both", group: "lines", engine: "trim-both", lines: true, label: "Trim leading and trailing spaces", desc: "Removes spaces and tabs at both ends of each line: `\"  a  \" → \"a\"`.", done: "Trimmed spaces in {scope} ({n} line(s) changed).", same: "{Scope} has no spaces to trim at the start or end of a line."},
	{id: "reverse", group: "lines", engine: "reverse", lines: true, label: "Reverse line order", desc: "Puts the lines in the opposite order: `a, b, c → c, b, a`.", done: "Reversed the order of {scope} ({n} lines).", same: "{Scope} has only one line."},
	{id: "base64-decode", group: "encode", engine: "base64-decode", label: "Base64 decode", desc: "`aGVsbG8= → hello`; spaces and line breaks in the Base64 are ignored.", shortcut: "Ctrl+Shift+B", done: "Decoded {scope} from Base64.", same: "Decoding changed nothing in {scope}.", partial: "Decoded the part before {where} from Base64; the text from there on is unchanged."},
	{id: "base64-encode", group: "encode", engine: "base64-encode", label: "Base64 encode", desc: "Writes the text as Base64 on one line: `hello → aGVsbG8=`.", done: "Encoded {scope} as Base64.", same: "There is nothing to encode in {scope}."},
	{id: "url-decode", group: "encode", engine: "url-decode", label: "URL decode", desc: "`%20 → space`, `%3A → colon (:)`; a + stays a plus sign.", done: "Decoded {n} URL escape(s) in {scope}.", same: "{Scope} has no %XX escapes."},
	{id: "url-decode-form", group: "encode", engine: "url-decode-form", label: "URL decode form data", desc: "Like URL decode, but a + is a space, as in web forms: `a+b%21 → a b!`", done: "Decoded {n} URL escape(s) in {scope}.", same: "{Scope} has no %XX escapes or plus signs."},
	{id: "url-encode", group: "encode", engine: "url-encode", label: "URL encode", desc: "Writes every character except letters, digits and - _ . ~ as %XX: `a b → a%20b`.", done: "URL-encoded {n} character(s) in {scope}.", same: "{Scope} has nothing that needs URL encoding."},
	{id: "hex-decode", group: "encode", engine: "hex-decode", label: "Hex to text", desc: "`68 69 → hi`; spaces, colons, dashes, commas and 0x between the digit pairs are ignored.", done: "Decoded {scope} from hex.", same: "Decoding changed nothing in {scope}.", partial: "Decoded the part before {where} from hex; the text from there on is unchanged."},
	{id: "hex-encode", group: "encode", engine: "hex-encode", label: "Text to hex", desc: "Writes the UTF-8 bytes of the text as pairs of hex digits: `hi → 6869`.", done: "Encoded {scope} as hex.", same: "There is nothing to encode in {scope}."},
	{id: "html-decode", group: "encode", engine: "html-decode", label: "HTML entities decode", desc: "`&lt;b&gt; → <b>`, `&amp; → &`, `&#233; → é`; other text stays as it is.", done: "Decoded {n} HTML entit(ies) in {scope}.", same: "{Scope} has no HTML entities."},
	{id: "html-encode", group: "encode", engine: "html-encode", label: "HTML entities encode", desc: "Writes & < > \" and ' as HTML entities: `<b> → &lt;b&gt;`.", done: "Encoded {n} character(s) of {scope} as HTML entities.", same: "{Scope} has no characters that need HTML entities."},
	{id: "unescape", group: "encode", engine: "unescape", label: `Unescape \n \t \" \\`, desc: "`\\n → line break`, `\\t → tab`, `\\\" → \"`, `\\\\ → \\`, `\\x41 → A`; other text stays as it is.", done: "Unescaped {n} sequence(s) in {scope}.", same: "{Scope} has no escape sequences."},
	{id: "escape", group: "encode", engine: "escape", label: `Escape \n \t \" \\`, desc: "`Line break → \\n`, `tab → \\t`, `\" → \\\"`, `\\ → \\\\`; other control characters → \\xNN.", done: "Escaped {n} character(s) in {scope}.", same: "{Scope} has nothing to escape."},
	{id: "format", group: "format", page: true, label: "Format document", desc: "Lays out the document by its language’s rules: JSON, XML, HTML, CSS, JavaScript.", shortcut: "Ctrl+Shift+F"},
	{id: "json-pretty", group: "format", engine: "json-pretty", label: "Pretty-print JSON", desc: "One JSON member or item per line, indented: `{\"a\":1} → three lines`.", done: "Formatted {scope} as indented JSON.", same: "{Scope} is already indented JSON."},
	{id: "json-minify", group: "format", engine: "json-minify", label: "Minify JSON", desc: "Removes the white space between JSON values: `{ \"a\": 1 } → {\"a\":1}`.", done: "Minified the JSON of {scope}.", same: "The JSON of {scope} is already minified."},
	{id: "xml-pretty", group: "format", engine: "xml-pretty", label: "Pretty-print XML", desc: "One XML element per line, indented: `<a><b/></a> → three lines`.", done: "Formatted {scope} as indented XML.", same: "{Scope} is already indented XML."},
	{id: "xml-minify", group: "format", engine: "xml-minify", label: "Minify XML", desc: "Removes the white space between XML tags: `<a> <b/> </a> → <a><b/></a>`.", done: "Minified the XML of {scope}.", same: "The XML of {scope} has no white space between tags."},
	{id: "tabs-to-spaces", group: "format", engine: "tabs-to-spaces", lines: true, label: "Tabs to spaces", desc: "Replaces tabs with spaces to the next tab stop: `with 4, a tab → 4 spaces`.", done: "Replaced {n} tab(s) in {scope} with spaces.", same: "{Scope} has no tabs."},
	{id: "spaces-to-tabs", group: "format", engine: "spaces-to-tabs", lines: true, label: "Leading spaces to tabs", desc: "Turns indenting spaces into tabs, one per indent: `with 4, 8 spaces → 2 tabs`.", done: "Indented {scope} with tabs ({n} line(s) changed).", same: "{Scope} has no indentation to change."},
	{id: "upper", group: "format", engine: "upper", label: "UPPERCASE", desc: "Changes letters to capital letters: `Hello → HELLO`.", shortcut: "Ctrl+Shift+U", done: "Changed {scope} to UPPERCASE.", same: "{Scope} is already UPPERCASE."},
	{id: "lower", group: "format", engine: "lower", label: "lowercase", desc: "Changes letters to small letters: `Hello → hello`.", shortcut: "Ctrl+U", done: "Changed {scope} to lowercase.", same: "{Scope} is already lowercase."},
	{id: "title", group: "format", engine: "title", label: "Title Case", desc: "Starts every word with a capital letter and makes the rest small: `hello wORLD → Hello World`.", done: "Changed {scope} to Title Case.", same: "{Scope} is already in Title Case."},
}

var exampleRe = regexp.MustCompile("`([^`]*)`")

// withExamples drops the backticks and makes an example's spaces
// non-breaking, so the menus never break an example across lines.
func withExamples(s string) string {
	return exampleRe.ReplaceAllStringFunc(s, func(m string) string {
		return strings.ReplaceAll(m[1:len(m)-1], " ", " ")
	})
}

func toolByID(id string) *textTool {
	for i := range textTools {
		if textTools[i].id == id {
			return &textTools[i]
		}
	}
	return nil
}

func scopeText(scope string, lines bool) string {
	switch {
	case scope == "document":
		return "the whole document"
	case lines:
		return "the selected lines"
	}
	return "the selection"
}

// groupDigits writes n with thousands separators (toLocaleString).
func groupDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

func toolMessage(template, scope string, lines bool, count int64, where string) string {
	w := scopeText(scope, lines)
	r := strings.NewReplacer("{Scope}", strings.ToUpper(w[:1])+w[1:], "{scope}", w, "{n}", groupDigits(count), "{where}", where)
	return r.Replace(template)
}

// ---- Language rules of the page tools (editor-languages.js) ----

var hashComment = map[string]bool{}
var braceLanguages = map[string]bool{}

// formatParsers is the page's parsers table: language id → Prettier parser.
var formatParsers = map[string]string{
	"javascript": "babel", "jsx": "babel", "typescript": "typescript", "tsx": "typescript",
	"json": "json", "jsonc": "jsonc", "json5": "json5", "html": "html", "vue": "vue",
	"css": "css", "scss": "scss", "less": "less", "markdown": "markdown", "yaml": "yaml", "graphql": "graphql",
}

func init() {
	for _, id := range strings.Fields("powershell python bash ruby perl yaml toml ini r nim julia docker makefile cmake hcl nginx apacheconf network properties systemd git ignore editorconfig gherkin elixir graphql nix") {
		hashComment[id] = true
	}
	for _, id := range strings.Fields("c cpp csharp java objectivec powershell go rust swift d kotlin scala groovy hcl bicep") {
		braceLanguages[id] = true
	}
}

func in(id string, list ...string) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

// commentStyle is the comment mark of a language: open and, for block
// comments, close; nil when the language has none.
func commentStyle(id string) []string {
	switch {
	case strings.HasPrefix(id, "network-"):
		if id == "network-panos-xml" {
			return []string{"<!--", "-->"}
		}
		return nil
	case in(id, "html", "xml", "markup", "vue"):
		return []string{"<!--", "-->"}
	case in(id, "css", "scss", "less", "jsonc"):
		return []string{"/*", "*/"}
	case in(id, "sql", "plsql", "lua", "haskell", "ada"):
		return []string{"--"}
	case id == "batch":
		return []string{"REM"}
	case in(id, "visual-basic", "vbnet"):
		return []string{"'"}
	case in(id, "lisp", "scheme", "clojure", "racket", "nasm", "armasm"):
		return []string{";"}
	case hashComment[id]:
		return []string{"#"}
	case in(id, "text", "json", "jsonlines"):
		return nil
	}
	return []string{"//"}
}

// formatKind is "format" (a formatter), "indent" (brace indenting) or "".
func formatKind(id string) string {
	switch {
	case formatParsers[id] != "":
		return "format"
	case braceLanguages[id]:
		return "indent"
	}
	return ""
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

// toggleComment comments every non-blank line, or uncomments them all when
// every one already is (toggleComment in the page). ok is false when the
// language has no comment syntax.
func toggleComment(text, id string) (string, bool) {
	style := commentStyle(id)
	if style == nil {
		return "", false
	}
	lines := strings.Split(text, "\n")
	open := regexp.QuoteMeta(style[0])
	if len(style) == 2 {
		re := regexp.MustCompile(`^(\s*)` + open + ` ?([\s\S]*?) ?` + regexp.QuoteMeta(style[1]) + `(\s*)$`)
		all := true
		for _, l := range lines {
			if !isBlank(l) && !re.MatchString(l) {
				all = false
			}
		}
		for i, l := range lines {
			if isBlank(l) {
				continue
			}
			if all {
				lines[i] = re.ReplaceAllString(l, "${1}${2}${3}")
			} else {
				indent := l[:len(l)-len(strings.TrimLeft(l, " \t\r\n\f\v"))]
				lines[i] = indent + style[0] + " " + l[len(indent):] + " " + style[1]
			}
		}
		return strings.Join(lines, "\n"), true
	}
	re := regexp.MustCompile(`(?i)^(\s*)` + open + `(?: |$)`)
	all := true
	for _, l := range lines {
		if !isBlank(l) && !re.MatchString(l) {
			all = false
		}
	}
	for i, l := range lines {
		if isBlank(l) {
			continue
		}
		if all {
			lines[i] = re.ReplaceAllString(l, "${1}")
		} else {
			indent := l[:len(l)-len(strings.TrimLeft(l, " \t\r\n\f\v"))]
			lines[i] = indent + style[0] + " " + l[len(indent):]
		}
	}
	return strings.Join(lines, "\n"), true
}

// ---- Running ----

// ToolPartial is a decoder's stop: the range before it that decodes.
type ToolPartial struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Line   int64  `json:"line"`
	Column int64  `json:"column"`
	Scope  string `json:"scope"`
}

// ToolState is the answer of tool-status.
type ToolState struct {
	State    string       `json:"state"`
	Progress float64      `json:"progress"`
	Error    string       `json:"error"`
	Partial  *ToolPartial `json:"partial"`
	Metadata *Metadata    `json:"metadata"`
	Changed  bool         `json:"changed"`
	Count    int64        `json:"count"`
	From     int64        `json:"from"`
	To       int64        `json:"to"`
	Scope    string       `json:"scope"`
}

// ToolOptions is texttools.Options.
type ToolOptions struct {
	Separator     string `json:"separator"`
	KeepSeparator bool   `json:"keepSeparator"`
	Indent        int    `json:"indent"`
}

const toolPoll = 120 * time.Millisecond

// toolRun is the text tool running now.
type toolRun struct {
	d         *Document
	t         *textTool
	job       string
	cancelled bool
}

// toolOffer is a pending Decode the part before it.
type toolOffer struct {
	d            *Document
	seq          uint64
	t            *textTool
	from, to     int64
	scope, where string
	err          string
}

// toolsState belongs to the editor: the running tool, the offer and the
// bar above the text (.nt-editor-tool-bar).
type toolsState struct {
	running  *toolRun
	offer    *toolOffer
	wrap     *ui.Box
	bar      *ui.Box
	barText  *ui.Label
	progress *progressBar
	cancel   *ui.Button
	decode   *ui.Button
	menu     *cascade
}

// progressBar is the bar's <progress>: 160 px (at least 80) by 8 px in the
// accent colour.
type progressBar struct {
	ui.Node
	value float64
}

func (p *progressBar) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 160, H: 8} }
func (p *progressBar) Layout(_ *ui.Ctx, r ui.Rect)      { p.Bounds = r }
func (p *progressBar) Event(*ui.Ctx, *ui.Event) bool    { return false }
func (p *progressBar) Paint(x *ui.Ctx, c ui.Canvas) {
	r := p.Bounds
	c.FillRoundRect(r, 4, x.Theme.Input)
	c.StrokeRoundRect(r, 4, 1, x.Theme.Border)
	if w := r.W * math.Max(0, math.Min(1, p.value)); w > 0 {
		c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: math.Max(w, 4), H: r.H}, 4, x.Theme.Accent)
	}
}

func (e *Editor) buildToolBar() {
	s := &e.tools
	s.barText = &ui.Label{Size: 11, Tone: ui.ToneText, Wrap: true}
	s.barText.Grow, s.barText.Shrink = 1, true
	s.progress = &progressBar{}
	s.progress.Shrink = true
	s.cancel = ui.NewButton("Cancel", "", ui.BtnGhost, func() { e.cancelTool() })
	s.cancel.Small, s.cancel.Tooltip = true, "Stop the tool. Nothing is changed."
	s.decode = ui.NewButton("Decode the part before it", "", ui.BtnPrimary, func() { e.decodeBefore() })
	s.decode.Small = true
	s.bar = &ui.Box{Axis: ui.AxisRow, Gap: 8, Align: ui.AlignCenter}
	s.bar.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.AccentBg, Border: x.Theme.Accent, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 12)}
	}
	// The bar's margin (4px 8px).
	s.wrap = &ui.Box{Node: ui.Node{Children: []ui.Widget{s.bar}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	s.wrap.Hidden = true
	s.wrap.StyleFn = func(*ui.Ctx) ui.Style { return ui.Style{Padding: ui.Sym(4, 8)} }
}

func (e *Editor) showToolBar(kind string) {
	s := &e.tools
	switch kind {
	case "progress":
		s.bar.Children = []ui.Widget{s.barText, s.progress, s.cancel}
		s.bar.Label = "Text tool progress"
	case "partial":
		s.bar.Children = []ui.Widget{s.barText, s.decode}
		s.bar.Label = s.offer.t.label + " stopped"
		s.decode.Tooltip = "Decodes " + scopeText(s.offer.scope, false) + " from its start up to " + s.offer.where + ". That character and everything after it stay as they are; Undo (Ctrl+Z) takes it back."
	default:
		s.bar.Children = nil
	}
	s.wrap.Hidden = kind == ""
	e.relayout()
}

func (e *Editor) updateProgress(label string, v float64) {
	s := &e.tools
	pct := int(math.Round(100 * math.Max(0, math.Min(1, v))))
	s.barText.Text = strings.TrimSuffix(label, "…") + "… " + strconv.Itoa(pct) + "%"
	s.progress.value = float64(pct) / 100
	e.invalidate()
}

// toolEnabled is the menu's rule for a tool on the active document.
func (e *Editor) toolEnabled(t *textTool) bool {
	d := e.active
	editable := d != nil && !d.Loading && !d.Binary && !d.locked
	switch t.id {
	case "format":
		return e.formatAvailable(d)
	case "comment", "duplicate":
		return editable
	}
	return editable && d.Units() > 0
}

func (e *Editor) toolItems() []cascadeItem {
	d := e.active
	kind := ""
	if d != nil {
		kind = formatKind(e.languageOf(d))
	}
	var out []cascadeItem
	for _, g := range toolGroups {
		var sub []cascadeItem
		for i := range textTools {
			t := &textTools[i]
			if t.group != g.id {
				continue
			}
			label := t.label
			if t.id == "format" && kind == "indent" {
				label = "Indent document"
			}
			id := t.id
			sub = append(sub, cascadeItem{Label: label, Icon: g.icon, Desc: withExamples(t.desc), Shortcut: t.shortcut, Disabled: !e.toolEnabled(t), Action: func() { e.runTool(id) }})
		}
		out = append(out, cascadeItem{Label: g.label, Icon: g.icon, Desc: g.desc, Sub: sub})
	}
	return out
}

// openTools is the toolbar's Tools button: the tool groups under it, with
// their descriptions. A second click closes the menu.
func (e *Editor) openTools() {
	x := e.x
	if x == nil || x.UI == nil {
		return
	}
	if e.tools.menu != nil {
		e.tools.menu.close()
		return
	}
	b := e.buttons["tools"]
	b.expanded = true
	r := b.Bounds
	e.tools.menu = openCascade(x, ui.Point{X: r.X, Y: r.Bottom() + 2}, e.toolItems(), "Text tools", true, 320, func() {
		b.expanded = false
		e.tools.menu = nil
		e.view.focus(x)
	})
}

func (e *Editor) indentOption() int {
	n, _ := strconv.Atoi(e.indent.Value)
	return n
}

// toolBlocked says why no tool may run on d now.
func (e *Editor) toolBlocked(d *Document) string {
	if e.tools.running != nil {
		return "Wait for the running text tool to finish, or cancel it."
	}
	if s := e.find.writeBlocked(d); s != "" {
		return s
	}
	return ""
}

// runTool runs a tool by id (menus and shortcuts).
func (e *Editor) runTool(id string) {
	t := toolByID(id)
	if t == nil {
		return
	}
	e.dropOffer()
	d := e.active
	if d == nil {
		e.setMessage("Open or create a document first.", false)
		return
	}
	if t.page {
		e.pageTool(d, t)
		return
	}
	if s := e.toolBlocked(d); s != "" {
		e.setMessage(s, true)
		return
	}
	e.toolOptions(t, func(o ToolOptions) {
		if e.active != d {
			return
		}
		from, to, ok := e.view.selectionOffsets()
		if !ok {
			from, to = 0, 0
		}
		e.startTool(d, t, o, from, to, nil)
	})
}

// toolOptions asks Split's and Join's question first.
func (e *Editor) toolOptions(t *textTool, done func(ToolOptions)) {
	o := ToolOptions{Indent: e.indentOption()}
	switch t.ask {
	case "split":
		e.ask(askOptions{title: "Split at text", message: "Every place this text appears ends a line, and the text itself is removed: a&b&c becomes three lines. Type it exactly; it is not a regular expression.", value: "&", input: true, accept: "Split",
			check: "Keep the separator at the end of each line",
			validate: func(v string) string {
				if v == "" {
					return "Enter the text to split at."
				}
				return ""
			}, checked: func(on bool) { o.KeepSeparator = on }}, func(v string) {
			o.Separator = v
			done(o)
		})
	case "join":
		e.ask(askOptions{title: "Join lines", message: "This text goes between the joined lines. Leave it empty to join them directly.", value: " ", input: true, accept: "Join"}, func(v string) {
			o.Separator = v
			done(o)
		})
	default:
		done(o)
	}
}

// startTool runs t in the engine over [from, to) of d (the selection;
// empty for the whole document). part is set for Decode the part before it.
func (e *Editor) startTool(d *Document, t *textTool, o ToolOptions, from, to int64, part *toolOffer) {
	run := &toolRun{d: d, t: t}
	e.tools.running = run
	d.locked = true
	e.showToolBar("progress")
	e.updateProgress(t.label, 0)
	e.refresh()
	var offer *toolOffer
	finish := func(msg string, bad bool) {
		e.tools.running = nil
		d.locked = false
		e.showToolBar("")
		if e.active == d && msg != "" {
			e.setMessage(msg, bad)
		}
		if offer != nil && e.active == d {
			offer.seq = d.seq
			e.tools.offer = offer
			e.barTextFor(offer)
		}
		e.refresh()
	}
	var start struct {
		Job string `json:"job"`
	}
	d.call(Request{Action: "tool-start", Tool: t.engine, Options: &o, From: from, To: to}, &start, func(err error) {
		if err != nil {
			finish(err.Error(), true)
			return
		}
		run.job = start.Job
		if run.cancelled {
			d.call(Request{Action: "tool-cancel", Job: run.job}, nil, func(error) {})
		}
		var poll func()
		poll = func() {
			var st ToolState
			d.call(Request{Action: "tool-status", Job: run.job}, &st, func(err error) {
				switch {
				case err != nil:
					finish(err.Error(), true)
				case st.State == "running":
					e.updateProgress(t.label, st.Progress)
					e.after(toolPoll, poll)
				case st.State == "failed":
					if p := st.Partial; part == nil && p != nil && p.To > p.From {
						scope := "selection"
						if p.Scope == "document" {
							scope = "document"
						}
						offer = &toolOffer{d: d, t: t, from: p.From, to: p.To, scope: scope, where: "line " + strconv.FormatInt(p.Line, 10) + ", column " + strconv.FormatInt(p.Column, 10), err: st.Error}
					}
					finish(st.Error, !strings.Contains(st.Error, "cancelled"))
				case !st.Changed:
					same := t.same
					if same == "" {
						same = "The tool would not change {scope}."
					}
					finish(toolMessage(same, st.Scope, t.lines, 0, ""), false)
				default:
					msg := toolMessage(t.done, st.Scope, t.lines, st.Count, "")
					if part != nil {
						msg = toolMessage(t.partial, part.scope, t.lines, st.Count, part.where)
					}
					msg += " Undo (Ctrl+Z) takes it back."
					d.locked = false
					d.replaced(st.Metadata, func() {
						e.selectOffsets(d, st.From, st.To, -1, nil)
						finish(msg, false)
					})
				}
			})
		}
		poll()
	})
}

// after runs f on the window thread after d.
func (e *Editor) after(d time.Duration, f func()) {
	if x := e.x; x != nil && x.Host != nil {
		x.Host.After(d, f)
		return
	}
	go func() { time.Sleep(d); e.post(f) }()
}

func (e *Editor) cancelTool() {
	r := e.tools.running
	if r == nil || r.cancelled {
		return
	}
	r.cancelled = true
	if r.job != "" {
		r.d.call(Request{Action: "tool-cancel", Job: r.job}, nil, func(error) {})
	}
}

// ---- Decode the part before it ----

func (e *Editor) barTextFor(o *toolOffer) {
	e.tools.barText.Text = o.err
	e.showToolBar("partial")
}

func (e *Editor) dropOffer() {
	if e.tools.offer != nil {
		e.tools.offer = nil
		if e.tools.running == nil {
			e.showToolBar("")
		}
	}
}

// checkOffer drops the offer once its document changed or another tab shows.
func (e *Editor) checkOffer() {
	o := e.tools.offer
	if o != nil && (e.active != o.d || o.d.seq != o.seq) {
		e.dropOffer()
	}
}

func (e *Editor) decodeBefore() {
	o := e.tools.offer
	d := e.active
	e.dropOffer()
	if e.x != nil {
		e.view.focus(e.x)
	}
	if o == nil {
		return
	}
	if d != o.d || d.seq != o.seq {
		e.setMessage("The document changed after "+o.t.label+" stopped. Nothing was changed; run it again.", true)
		return
	}
	if s := e.toolBlocked(d); s != "" {
		e.setMessage(s, true)
		return
	}
	e.startTool(d, o.t, ToolOptions{Indent: e.indentOption()}, o.from, o.to, o)
}

// ---- Page tools: Toggle comment and Duplicate lines ----

func (e *Editor) pageTool(d *Document, t *textTool) {
	if t.id == "format" {
		e.formatDocument(d)
		return
	}
	if s := e.toolBlocked(d); s != "" {
		e.setMessage(s, true)
		return
	}
	from, to, ok := e.view.selectionOffsets()
	if !ok {
		return
	}
	lang := e.languageOf(d)
	if t.id == "comment" && commentStyle(lang) == nil {
		e.setMessage("This language does not define comment syntax.", false)
		return
	}
	// Whole lines: from the start of the first to the end of the last
	// (without its line break), as linesAction in the page.
	last := to
	if to > from {
		last = to - 1
	}
	var first, end Window
	d.call(Request{Action: "window", Start: from, Limit: 2, Align: true}, &first, func(err error) {
		if err != nil {
			e.setMessage(err.Error(), true)
			return
		}
		d.call(Request{Action: "window", Start: last, Limit: 2, Align: true}, &end, func(err error) {
			if err != nil {
				e.setMessage(err.Error(), true)
				return
			}
			start := first.Start - first.Column
			stop := end.Start - end.Column + end.LineUnits
			if stop-start > 1<<20 {
				e.setMessage("Select fewer lines: "+t.label+" works on up to 1 MB at once.", true)
				return
			}
			d.ReadRange(start, stop, func(text string, err error) {
				if err != nil || e.active != d {
					if err != nil {
						e.setMessage(err.Error(), true)
					}
					return
				}
				next := text
				switch t.id {
				case "comment":
					next, _ = toggleComment(text, lang)
				case "duplicate":
					next = text + "\n" + text
				}
				d.ReplaceOffsets(start, stop, next, func() {
					e.selectOffsets(d, start, start+u16len(next), -1, nil)
				})
				e.refresh()
			})
		})
	})
}

// toolShortcut runs a tool's shortcut; false when the key is none.
func (e *Editor) toolShortcut(ev *ui.Event) bool {
	shift := ev.Shift()
	id := ""
	switch {
	case ev.Key == 0xBF && !shift: // Ctrl+/
		id = "comment"
	case ev.Key == 'D' && !shift:
		id = "duplicate"
	case ev.Key == 'L' && shift:
		id = "split"
	case ev.Key == 'J' && !shift:
		id = "join"
	case ev.Key == 'B' && shift:
		id = "base64-decode"
	case ev.Key == 'F' && shift:
		id = "format"
	case ev.Key == 'U' && shift:
		id = "upper"
	case ev.Key == 'U' && !shift:
		id = "lower"
	}
	if id == "" {
		return false
	}
	e.runTool(id)
	return true
}
