package terminal

// Per-session output blocks (terminal-extras.js and
// terminal-output-archive.js): Last command and Last batch, their archive,
// Select output, Copy output, the jumps, Auto pager and the session's own
// console-bar switches. History is transient and never saved.

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"networktoolkit/internal/macros"
	"networktoolkit/internal/nativeui/term"
)

const (
	maxOutputHistory = 50
	// archiveLimit bounds the text one block's archive keeps; past it the
	// start is kept and the result says it was shortened.
	archiveLimit = 32 << 20
)

// Cleanup keeps its narrower conventional prompt rule. Only the bracket-only
// ESXi form reuses the paced-paste grammar and byte bound; ordinary
// bracketed output never becomes a prompt just because it ends with ']'.
var (
	idlePromptRx  = regexp.MustCompile(`^[\w.@:/()~\[\] -]{0,150}[#>$%]\s*$`)
	esxiTailRx    = regexp.MustCompile(`\][ ]*$`)
	echoPrefixRx  = regexp.MustCompile(`^[^\r\n]{1,160}[#>$%]\s*$`)
	cursorKeysRx  = regexp.MustCompile(`^\x1b(?:\[(?:[ABCDHF]|[1-8](?:;\d+)?[~ABCDHF])|O[ABCDHF])$`)
	followKeysRx  = regexp.MustCompile(`^\x1b(?:\[(?:[ABCDHF]|[1-8](?:;\d+)?[~ABCDHF])|O[ABCDHF]|\[200~)`)
	pagerAnswerRx = regexp.MustCompile(`^[ \r\nqQ\x03]+$`)
)

func esxiPrompt(text string) bool {
	return strings.HasPrefix(text, "[") && esxiTailRx.MatchString(text) && !strings.ContainsAny(text, "\r\n") && isPacedPrompt(text)
}

func idlePrompt(text string) bool { return idlePromptRx.MatchString(text) || esxiPrompt(text) }

// echoOf reports whether a line is the prompt-prefixed echo of cmd. A bare
// line that repeats a command cannot be told apart from real output.
func echoOf(line, cmd string) bool {
	t := strings.TrimSpace(line)
	at := len(t) - len(cmd)
	if cmd == "" || at <= 0 || !strings.HasSuffix(t, cmd) {
		return false
	}
	prefix := t[:at]
	return echoPrefixRx.MatchString(prefix) || esxiPrompt(prefix)
}

// outBlock is one command or batch.
type outBlock struct {
	id   string
	kind string // "command" or "paste"
	// start and end are markers in the console (end is the next block's
	// boundary once closed).
	start, end *term.Marker
	closed     bool
	// firstEcho: the block's first line is the typed command.
	firstEcho bool
	expected  []string
	arch      *archive
	// paced is a finished paced run's own capture (it wins over the screen).
	paced []macros.PasteCaptureStep
}

// sessionPrefs are the console bar's switches for one session; nil follows
// Terminal settings.
type sessionPrefs struct {
	autoPager, autoScroll, pasteReview, include *bool
	pagerKey                                    string
}

type outState struct {
	hist         []*outBlock
	choice       string
	draft        *term.Marker
	pendingPaste *outBlock
	active       *outBlock
	pager        *pagerRecognizer
	pagerCancel  func()
	prefs        sessionPrefs
}

func newOutState() *outState { return &outState{choice: "last-command", pager: newPagerRecognizer()} }

func blockID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "block-" + time.Now().Format("150405.000") + "-" + hex.EncodeToString(b[:])
}

// ---- effective preferences ----

type effPrefs struct {
	autoPager, autoScroll, pasteReview, include bool
	pagerKey                                    string
}

func (w *Workspace) prefs(s *session) effPrefs {
	in := w.interaction()
	p := effPrefs{in.AutoPager, true, in.PasteReview, in.PasteIncludeCommands, in.PagerKey}
	if s == nil || s.out == nil {
		return p
	}
	sp := s.out.prefs
	for _, v := range []struct {
		src *bool
		dst *bool
	}{{sp.autoPager, &p.autoPager}, {sp.autoScroll, &p.autoScroll}, {sp.pasteReview, &p.pasteReview}, {sp.include, &p.include}} {
		if v.src != nil {
			*v.dst = *v.src
		}
	}
	if sp.pagerKey != "" {
		p.pagerKey = sp.pagerKey
	}
	if !oneOf(p.pagerKey, "auto", "space", "enter") {
		p.pagerKey = "auto"
	}
	return p
}

func boolp(v bool) *bool { return &v }

// setFollow is Auto scroll for one session.
func (w *Workspace) setFollow(s *session, on bool) {
	if s == nil {
		return
	}
	s.out.prefs.autoScroll = boolp(on)
	s.view.NoFollow = !on
	if on {
		s.view.ScrollToBottom()
	}
}

// ---- reading the console ----

// lineText is one row's text: a row continued on the next keeps its
// trailing blanks, without the padding a wide glyph left at its end.
func lineText(l, next *term.Line) string {
	if l == nil {
		return ""
	}
	if next == nil || !next.Wrapped {
		return l.String()
	}
	n := len(l.Cells)
	if n > 0 {
		last := l.Cells[n-1]
		if last.Width == 1 && (last.Ch == 0 || last.Ch == ' ') && len(next.Cells) > 0 && next.Cells[0].Width == 2 {
			n--
		}
	}
	return l.Text(0, n)
}

// logLine is one logical line (wrapped rows joined) of absolute rows.
type logLine struct {
	start, end int
	text       string
}

func emuLine(e *term.Emulator, abs int) *term.Line { return e.Line(abs - e.Trimmed()) }

func cursorAbs(e *term.Emulator) int {
	_, rows := e.Size()
	_, y := e.Cursor()
	return e.Trimmed() + e.Lines() - rows + y
}

func logicalAt(e *term.Emulator, row int) logLine {
	first, last := e.Trimmed(), e.Trimmed()+e.Lines()-1
	start, end := row, row
	for start > first && emuLine(e, start) != nil && emuLine(e, start).Wrapped {
		start--
	}
	for end < last && emuLine(e, end+1) != nil && emuLine(e, end+1).Wrapped {
		end++
	}
	var b strings.Builder
	for y := start; y <= end; y++ {
		b.WriteString(lineText(emuLine(e, y), emuLine(e, y+1)))
	}
	return logLine{start, end, b.String()}
}

// promptBoundary keeps a prompt that already wrapped whole on the input side;
// it never rewinds over unrelated output.
func promptBoundary(e *term.Emulator) int {
	row := cursorAbs(e)
	if e.AltScreen() {
		return row
	}
	if l := logicalAt(e, row); idlePrompt(l.text) {
		return l.start
	}
	return row
}

// inputLine is the cursor's logical line padded to the cursor.
func inputLine(e *term.Emulator) string {
	row := cursorAbs(e)
	l := logicalAt(e, row)
	if l.end == row {
		x, _ := e.Cursor()
		cur := emuLine(e, row)
		if cur != nil {
			before := cur.Text(0, x)
			tail := lineText(cur, emuLine(e, row+1))
			if n := len([]rune(before)) - len([]rune(tail)); n > 0 {
				l.text += strings.Repeat(" ", n)
			}
		}
	}
	return l.text
}

// rowsBetween joins rows [from, to] into logical lines.
func rowsBetween(e *term.Emulator, from, to int) []logLine {
	var out []logLine
	last := e.Trimmed() + e.Lines() - 1
	to = min(to, last)
	for y := max(from, e.Trimmed()); y <= to; y++ {
		l := emuLine(e, y)
		text := lineText(l, emuLine(e, y+1))
		if l.Wrapped && len(out) > 0 {
			out[len(out)-1].text += text
			out[len(out)-1].end = y
		} else {
			out = append(out, logLine{y, y, text})
		}
	}
	return out
}

// echoLines marks the block's echoes: the typed command, then each pasted
// command in order where it follows a prompt.
func (b *outBlock) echoLines(lines []string) map[int]bool {
	echo := map[int]bool{}
	if b.firstEcho && len(lines) > 0 {
		echo[0] = true
	}
	next := 0
	for i, line := range lines {
		if next >= len(b.expected) {
			break
		}
		if echo[i] {
			continue
		}
		if echoOf(line, b.expected[next]) {
			echo[i] = true
			next++
		}
	}
	return echo
}

// keep applies Include commands, drops pager prompts and the boundary
// prompts, and returns the indexes of the lines that are output.
func (b *outBlock) keep(lines []string, include, closed bool) []int {
	echo := b.echoLines(lines)
	var kept []int
	for i, line := range lines {
		if matchPagerLine(line) != nil {
			continue
		}
		if !include && (echo[i] || i == 0 && idlePrompt(line)) {
			continue
		}
		kept = append(kept, i)
	}
	if !closed && len(kept) > 0 && idlePrompt(lines[kept[len(kept)-1]]) {
		kept = kept[:len(kept)-1]
	}
	for len(kept) > 0 && strings.TrimSpace(lines[kept[len(kept)-1]]) == "" {
		kept = kept[:len(kept)-1]
	}
	return kept
}

// screenRange is the block's output still in the console.
type screenRange struct {
	start, end int
	lines      []logLine
	text       string
}

func (b *outBlock) screen(e *term.Emulator, include bool) *screenRange {
	if e.AltScreen() || b.start == nil || !b.start.Live() {
		return nil
	}
	start := b.start.Line()
	end := cursorAbs(e)
	if b.closed {
		end = -1
		if b.end.Live() {
			end = b.end.Line() - 1
		}
	}
	r := &screenRange{start: start, end: end}
	if end < start {
		return r
	}
	all := rowsBetween(e, start, end)
	texts := make([]string, len(all))
	for i, l := range all {
		texts[i] = l.text
	}
	var parts []string
	for _, i := range b.keep(texts, include, b.closed) {
		r.lines = append(r.lines, all[i])
		parts = append(parts, all[i].text)
	}
	r.text = strings.Join(parts, "\n")
	return r
}

// output is the block's text: a paced run's capture, the archive, or the
// console.
type outText struct {
	text      string
	truncated bool
}

func (b *outBlock) output(e *term.Emulator, include bool) *outText {
	if b == nil {
		return nil
	}
	if b.paced != nil {
		return &outText{text: pacedOutput(b.paced, include)}
	}
	if b.arch != nil {
		return b.arch.read(b, include)
	}
	if r := b.screen(e, include); r != nil {
		return &outText{text: r.text}
	}
	return nil
}

func (b *outBlock) available(e *term.Emulator) bool {
	t := b.output(e, true)
	return t != nil && t.text != ""
}

// pacedOutput: a paced step has one known command and its own output. The
// submitted text is the command line; only the first matching echo is
// left out, and a pager prompt's blank residue goes with it.
func pacedOutput(steps []macros.PasteCaptureStep, include bool) string {
	var parts []string
	for _, step := range steps {
		cmd := strings.TrimSpace(step.Command)
		lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(step.Output, "\r\n", "\n"), "\r", "\n"), "\n")
		var shown []string
		started, afterPager := false, false
		for _, line := range lines {
			if matchPagerLine(line) != nil {
				afterPager = true
				if n := len(shown); n > 0 && strings.TrimSpace(shown[n-1]) == "" {
					shown = shown[:n-1]
				}
				continue
			}
			if afterPager && strings.TrimSpace(line) == "" {
				continue
			}
			afterPager = false
			if !started {
				if strings.TrimSpace(line) == "" || idlePrompt(line) {
					continue
				}
				started = true
				printed := strings.TrimRight(line, " \t")
				if cmd != "" && (strings.TrimSpace(printed) == cmd || echoOf(printed, cmd)) {
					continue
				}
			}
			shown = append(shown, line)
		}
		trim := func() {
			for len(shown) > 0 && strings.TrimSpace(shown[len(shown)-1]) == "" {
				shown = shown[:len(shown)-1]
			}
		}
		trim()
		if n := len(shown); n > 0 && idlePrompt(shown[n-1]) {
			shown = shown[:n-1]
		}
		trim()
		if include {
			parts = append(parts, step.Command)
		}
		if len(shown) > 0 {
			parts = append(parts, strings.Join(shown, "\n"))
		}
	}
	return strings.Join(parts, "\n")
}

// ---- the archive ----

// archive keeps a block's whole output apart from the console's scrollback:
// a shadow screen parses it, and rows leaving that screen are sealed into
// text before they could be dropped.
type archive struct {
	emu       *term.Emulator
	sealed    strings.Builder
	tail      string
	closed    bool
	truncated bool
}

func newArchive(cols, rows int, seed string) *archive {
	a := &archive{emu: term.New(max(cols, 2), max(rows, 1), term.Options{Scrollback: archiveChunk + 64})}
	a.feed([]byte(strings.ReplaceAll(seed, "\n", "\r\n")))
	return a
}

// archiveChunk bounds one parser write, so no line leaves the shadow
// screen's scrollback before it is sealed (a byte ends at most one line).
const archiveChunk = 4096

func (a *archive) feed(b []byte) {
	for len(b) > 0 && a.emu != nil {
		n := min(len(b), archiveChunk)
		a.emu.Write(b[:n])
		a.seal()
		b = b[n:]
	}
}

func (a *archive) seal() {
	e := a.emu
	_, rows := e.Size()
	n := e.Lines() - rows
	if n <= 0 {
		return
	}
	for i := 0; i < n; i++ {
		l, next := e.Line(i), e.Line(i+1)
		if a.sealed.Len() < archiveLimit {
			a.sealed.WriteString(lineText(l, next))
			if next == nil || !next.Wrapped {
				a.sealed.WriteByte('\n')
			}
		} else {
			a.truncated = true
		}
	}
	e.ClearScrollback()
}

// screenText is the shadow screen from its top through row end.
func (a *archive) screenText(end int) string {
	e := a.emu
	top := e.Trimmed()
	var parts []string
	for _, l := range rowsBetween(e, top, end) {
		parts = append(parts, l.text)
	}
	return strings.Join(parts, "\n")
}

func (a *archive) close() {
	if a.emu == nil {
		return
	}
	a.seal()
	a.tail = a.screenText(promptBoundary(a.emu) - 1)
	a.closed = true
	a.emu = nil
}

func (a *archive) read(b *outBlock, include bool) *outText {
	tail := a.tail
	if a.emu != nil {
		tail = a.screenText(cursorAbs(a.emu))
	}
	lines := strings.Split(a.sealed.String()+tail, "\n")
	var out []string
	for _, i := range b.keep(lines, include, a.closed) {
		out = append(out, lines[i])
	}
	return &outText{text: strings.Join(out, "\n"), truncated: a.truncated}
}

// ---- recording ----

func (o *outState) add(e *term.Emulator, kind string, start *term.Marker, expected []string) *outBlock {
	b := &outBlock{id: blockID(), kind: kind, start: start, expected: expected}
	o.hist = append(o.hist, b)
	for len(o.hist) > maxOutputHistory {
		o.hist[0].dispose()
		o.hist = o.hist[1:]
	}
	if kind == "paste" {
		o.choice = "last-paste"
	} else {
		o.choice = "last-command"
	}
	return b
}

func (b *outBlock) dispose() {
	b.start.Dispose()
	b.end.Dispose()
	b.arch = nil
}

func boundaryMarker(e *term.Emulator) *term.Marker { return e.Mark(promptBoundary(e)) }

// finalize closes the latest block at the current prompt.
func (o *outState) finalize(e *term.Emulator) {
	if len(o.hist) == 0 {
		return
	}
	b := o.hist[len(o.hist)-1]
	if b.closed {
		return
	}
	b.end, b.closed = boundaryMarker(e), true
	if b.arch != nil {
		b.arch.close()
	}
	if o.active == b {
		o.active = nil
	}
}

func (o *outState) begin(e *term.Emulator, b *outBlock, seed string) {
	cols, rows := e.Size()
	b.arch = newArchive(cols, rows, seed)
	o.active = b
}

// notePaste starts a batch block for a paste (or answers a pager).
func (o *outState) notePaste(e *term.Emulator, text string) {
	if e.AltScreen() || text == "" {
		return
	}
	if o.pager.current() != nil && pagerAnswerRx.MatchString(text) {
		o.consumePager()
		return
	}
	o.draft.Dispose()
	o.draft = nil
	o.finalize(e)
	var expected []string
	for _, l := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			expected = append(expected, l)
		}
	}
	b := o.add(e, "paste", boundaryMarker(e), expected)
	o.begin(e, b, inputLine(e))
	o.pendingPaste = nil
	if !strings.ContainsAny(text, "\r\n") {
		o.pendingPaste = b
	}
}

// noteInput follows typed keys: the first key of a command starts it at
// the prompt, Enter makes it a block. Pager answers, mouse and focus
// reports and terminal replies are not commands.
func (o *outState) noteInput(e *term.Emulator, data string) {
	if e.AltScreen() || data == "" {
		return
	}
	if o.pager.current() != nil {
		o.consumePager()
		return
	}
	if strings.HasPrefix(data, "\x1b") && !cursorKeysRx.MatchString(data) {
		return
	}
	switch data {
	case "\x03", "\x04", "\x1a":
		o.draft.Dispose()
		o.draft, o.pendingPaste = nil, nil
		return
	case "\x11", "\x13", "\t":
		return
	}
	enter := strings.ContainsAny(data, "\r\n")
	if o.pendingPaste != nil {
		if enter {
			o.pendingPaste = nil
		}
		return
	}
	if o.draft == nil {
		if data == "\b" || data == "\x7f" {
			return
		}
		o.finalize(e)
		o.draft = boundaryMarker(e)
	}
	if enter {
		b := o.add(e, "command", o.draft, nil)
		b.firstEcho = true
		o.begin(e, b, inputLine(e))
		o.draft = nil
	}
}

// observe takes the session's output for the archive and the pager.
func (o *outState) observe(b []byte) {
	if o.active != nil && o.active.arch != nil {
		o.active.arch.feed(b)
	}
	o.pager.feed(b)
}

func (o *outState) consumePager() {
	if o.pagerCancel != nil {
		o.pagerCancel()
		o.pagerCancel = nil
	}
	o.pager.consume()
}

func (o *outState) clear() {
	if o.pagerCancel != nil {
		o.pagerCancel()
		o.pagerCancel = nil
	}
	o.pager.reset()
	for _, b := range o.hist {
		b.dispose()
	}
	o.hist, o.active, o.pendingPaste = nil, nil, nil
	o.draft.Dispose()
	o.draft = nil
}

// current is the chosen block.
func (o *outState) current() *outBlock {
	for i := len(o.hist) - 1; i >= 0; i-- {
		b := o.hist[i]
		switch o.choice {
		case "last-command":
			if b.kind == "command" {
				return b
			}
		case "last-paste":
			if b.kind == "paste" {
				return b
			}
		default:
			if b.id == o.choice {
				return b
			}
		}
	}
	return nil
}

// selectedKind is the Last command / Last batch switch's state.
func (o *outState) selectedKind() string {
	if o.choice == "last-paste" {
		return "last-paste"
	}
	if b := o.current(); b != nil && b.kind == "paste" {
		return "last-paste"
	}
	return "last-command"
}

// completePaced records a finished paced run as a batch, and its last
// command as a command block.
func (o *outState) completePaced(steps []macros.PasteCaptureStep) {
	var keep []macros.PasteCaptureStep
	for _, s := range steps {
		if s.Index > 0 {
			keep = append(keep, s)
		}
	}
	if len(keep) == 0 {
		return
	}
	batch := &outBlock{id: blockID(), kind: "paste", closed: true, paced: keep}
	o.hist = append(o.hist, batch)
	for i := len(keep) - 1; i >= 0; i-- {
		if strings.TrimSpace(keep[i].Command) != "" {
			o.hist = append(o.hist, &outBlock{id: blockID(), kind: "command", closed: true, paced: keep[i : i+1]})
			break
		}
	}
	for len(o.hist) > maxOutputHistory {
		o.hist[0].dispose()
		o.hist = o.hist[1:]
	}
}

// step moves through the batches (the console bar's batch arrows).
func (o *outState) step(delta int) *outBlock {
	var list []*outBlock
	for _, b := range o.hist {
		if b.kind == "paste" {
			list = append(list, b)
		}
	}
	if len(list) == 0 {
		return nil
	}
	sel := o.current()
	if sel == nil || sel.kind != "paste" {
		sel = list[len(list)-1]
	}
	at := 0
	for i, b := range list {
		if b == sel {
			at = i
		}
	}
	at = max(0, min(len(list)-1, at+delta))
	o.choice = list[at].id
	return list[at]
}
