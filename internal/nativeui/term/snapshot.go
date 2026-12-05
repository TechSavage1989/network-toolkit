package term

// Snapshots move a live terminal's display between windows (Detach and
// Reattach), as terminal-state.js does for xterm.js: Capture is read-only,
// Restore validates everything first and only then replaces the display.
// A snapshot holds terminal output: keep it in memory, never save it.
//
// The engine carries a snapshot as `data` (text, at most 8 MiB) and
// `emulator` (a JSON object, at most 256 KiB). Data holds the cells of
// every line of the normal screen (scrollback first) and then the
// alternate screen; the JSON holds cursors, modes and line counts.

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SnapshotFormat names this encoding; Restore refuses any other.
const SnapshotFormat = "ntk-native-term/1"

// Snapshot limits (the engine's transfer limits).
const (
	MaxSnapshotData  = 8 * 1024 * 1024
	MaxSnapshotState = 256 * 1024
)

type snapCursor struct {
	Valid    bool   `json:"valid,omitempty"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Attr     [3]int `json:"attr"`
	Origin   bool   `json:"origin,omitempty"`
	WrapNext bool   `json:"wrapNext,omitempty"`
	Charsets string `json:"charsets,omitempty"`
	GL       int    `json:"gl,omitempty"`
	AutoWrap bool   `json:"autoWrap,omitempty"`
}

type snapBuffer struct {
	Lines    int        `json:"lines"`
	X        int        `json:"x"`
	Y        int        `json:"y"`
	WrapNext bool       `json:"wrapNext,omitempty"`
	Top      int        `json:"top"`
	Bottom   int        `json:"bottom"`
	Saved    snapCursor `json:"saved"`
}

type snapState struct {
	Format         string     `json:"format"`
	Cols           int        `json:"cols"`
	Rows           int        `json:"rows"`
	Main           snapBuffer `json:"main"`
	Alt            snapBuffer `json:"alt"`
	Alternate      bool       `json:"alternate,omitempty"`
	Attr           [3]int     `json:"attr"`
	AutoWrap       bool       `json:"autoWrap"`
	Origin         bool       `json:"origin,omitempty"`
	Insert         bool       `json:"insert,omitempty"`
	Newline        bool       `json:"newline,omitempty"`
	CursorVisible  bool       `json:"cursorVisible"`
	AppCursorKeys  bool       `json:"appCursorKeys,omitempty"`
	AppKeypad      bool       `json:"appKeypad,omitempty"`
	BracketedPaste bool       `json:"bracketedPaste,omitempty"`
	ReverseVideo   bool       `json:"reverseVideo,omitempty"`
	Mouse          int        `json:"mouse,omitempty"`
	MouseSGR       bool       `json:"mouseSgr,omitempty"`
	FocusEvents    bool       `json:"focusEvents,omitempty"`
	CursorBlink    bool       `json:"cursorBlink,omitempty"`
	CursorShape    int        `json:"cursorShape,omitempty"`
	Charsets       string     `json:"charsets"`
	GL             int        `json:"gl,omitempty"`
	Tabs           []int      `json:"tabs"`
	Title          string     `json:"title,omitempty"`
}

func packAttr(a Attr) [3]int { return [3]int{int(a.FG), int(a.BG), int(a.Flags)} }

func unpackAttr(v [3]int) (Attr, bool) {
	ok := validColor(v[0]) && validColor(v[1]) && v[2] >= 0 && v[2] <= 0xffff
	return Attr{FG: Color(v[0]), BG: Color(v[1]), Flags: uint16(v[2])}, ok
}

func validColor(v int) bool {
	if v < 0 || v > int(colorKind|0xffffff) {
		return false
	}
	switch Color(v) & colorKind {
	case 0:
		return v == 0
	case colorIndexed:
		return v&0xffff00 == 0
	case colorRGB:
		return true
	}
	return false
}

func cursorOf(c savedCursor) snapCursor {
	return snapCursor{Valid: c.valid, X: c.x, Y: c.y, Attr: packAttr(c.attr), Origin: c.origin, WrapNext: c.wrapNext, Charsets: string(c.charsets[:]), GL: c.gl, AutoWrap: c.autoWrap}
}

// encodeLine appends one line: 'W' (wraps from the line above) or 'L',
// then the cells; ESC starts an attribute change ("\x1b<fg>,<bg>,<flags>m",
// hex), an empty cell ("\x1bz") or combining characters ("\x1bc...\x1b.").
// A wide character's placeholder is implied.
func encodeLine(b *strings.Builder, l *Line) {
	if l.Wrapped {
		b.WriteByte('W')
	} else {
		b.WriteByte('L')
	}
	cur := Attr{}
	for i, c := range l.Cells {
		if c.Width == 0 && c.Ch == 0 && i > 0 && l.Cells[i-1].Width == 2 {
			continue
		}
		if c.Attr != cur {
			cur = c.Attr
			b.WriteByte(0x1b)
			b.WriteString(strconv.FormatUint(uint64(cur.FG), 16))
			b.WriteByte(',')
			b.WriteString(strconv.FormatUint(uint64(cur.BG), 16))
			b.WriteByte(',')
			b.WriteString(strconv.FormatUint(uint64(cur.Flags), 16))
			b.WriteByte('m')
		}
		switch {
		case c.Ch == 0 || c.Ch < 0x20 || c.Ch == 0x7f || !utf8.ValidRune(c.Ch):
			b.WriteString("\x1bz")
		case c.Width == 2:
			b.WriteByte(0x1b)
			b.WriteByte('w')
			b.WriteRune(c.Ch)
		default:
			b.WriteRune(c.Ch)
		}
		if comb := l.Combining(i); comb != "" {
			b.WriteString("\x1bc")
			b.WriteString(comb)
			b.WriteString("\x1b.")
		}
	}
	b.WriteByte('\n')
}

// Capture returns the display's data and state; at most maxData bytes of
// data (0 means MaxSnapshotData): older scrollback lines are left out to
// fit.
func (e *Emulator) Capture(maxData int) (data string, state json.RawMessage, err error) {
	if maxData <= 0 || maxData > MaxSnapshotData {
		maxData = MaxSnapshotData
	}
	enc := func(lines []*Line) []string {
		out := make([]string, len(lines))
		var b strings.Builder
		for i, l := range lines {
			b.Reset()
			encodeLine(&b, l)
			out[i] = b.String()
		}
		return out
	}
	mainLines, altLines := enc(e.main.lines), enc(e.alt.lines)
	size := 0
	for _, s := range altLines {
		size += len(s)
	}
	first := len(mainLines)
	for first > 0 && size+len(mainLines[first-1]) <= maxData {
		first--
		size += len(mainLines[first])
	}
	if len(mainLines)-first < e.rows {
		return "", nil, errors.New("The terminal screen is too large to move.")
	}
	st := snapState{Format: SnapshotFormat, Cols: e.cols, Rows: e.rows,
		Main:      snapBuffer{Lines: len(mainLines) - first, X: e.main.x, Y: e.main.y, WrapNext: e.main.wrapNext, Top: e.main.top, Bottom: e.main.bottom, Saved: cursorOf(e.main.saved)},
		Alt:       snapBuffer{Lines: len(altLines), X: e.alt.x, Y: e.alt.y, WrapNext: e.alt.wrapNext, Top: e.alt.top, Bottom: e.alt.bottom, Saved: cursorOf(e.alt.saved)},
		Alternate: e.cur == e.alt, Attr: packAttr(e.attr), AutoWrap: e.autoWrap, Origin: e.origin, Insert: e.insert, Newline: e.newline,
		CursorVisible: e.CursorVisible, AppCursorKeys: e.AppCursorKeys, AppKeypad: e.AppKeypad, BracketedPaste: e.BracketedPaste,
		ReverseVideo: e.ReverseVideo, Mouse: int(e.Mouse), MouseSGR: e.MouseSGR, FocusEvents: e.FocusEvents, CursorBlink: e.CursorBlink,
		CursorShape: e.CursorShape, Charsets: string(e.charsets[:]), GL: e.gl, Tabs: []int{}, Title: e.title}
	for i, t := range e.tabs {
		if t {
			st.Tabs = append(st.Tabs, i)
		}
	}
	var b strings.Builder
	b.Grow(size)
	for _, s := range mainLines[first:] {
		b.WriteString(s)
	}
	for _, s := range altLines {
		b.WriteString(s)
	}
	raw, err := json.Marshal(st)
	if err != nil || len(raw) > MaxSnapshotState {
		return "", nil, errors.New("The terminal display state is too large to move.")
	}
	return b.String(), raw, nil
}

var errSnapshot = errors.New("The terminal display state is incompatible.")

func decodeLine(s string, cols int) (*Line, error) {
	if s == "" || (s[0] != 'W' && s[0] != 'L') {
		return nil, errSnapshot
	}
	l := &Line{Cells: make([]Cell, 0, cols), Wrapped: s[0] == 'W'}
	cur := Attr{}
	for i := 1; i < len(s); {
		if s[i] == 0x1b {
			if i+1 >= len(s) {
				return nil, errSnapshot
			}
			switch s[i+1] {
			case 'z':
				l.Cells = append(l.Cells, Cell{Ch: 0, Width: 1, Attr: cur})
				i += 2
				continue
			case 'w':
				r, n := utf8.DecodeRuneInString(s[i+2:])
				if r == utf8.RuneError && n <= 1 {
					return nil, errSnapshot
				}
				l.Cells = append(l.Cells, Cell{Ch: r, Width: 2, Attr: cur}, Cell{Width: 0, Attr: cur})
				i += 2 + n
				continue
			case 'c':
				end := strings.Index(s[i+2:], "\x1b.")
				if end < 0 || len(l.Cells) == 0 || end > 128 {
					return nil, errSnapshot
				}
				col := len(l.Cells) - 1
				if l.Cells[col].Width == 0 && col > 0 {
					col--
				}
				if l.comb == nil {
					l.comb = map[int]string{}
				}
				l.comb[col] = s[i+2 : i+2+end]
				i += 2 + end + 2
				continue
			}
			end := strings.IndexByte(s[i+1:], 'm')
			if end < 0 || end > 40 {
				return nil, errSnapshot
			}
			parts := strings.Split(s[i+1:i+1+end], ",")
			if len(parts) != 3 {
				return nil, errSnapshot
			}
			var v [3]int
			for k, p := range parts {
				n, err := strconv.ParseUint(p, 16, 32)
				if err != nil {
					return nil, errSnapshot
				}
				v[k] = int(n)
			}
			a, ok := unpackAttr(v)
			if !ok {
				return nil, errSnapshot
			}
			cur = a
			i += 1 + end + 1
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n <= 1 || r < 0x20 || r == 0x7f {
			return nil, errSnapshot
		}
		l.Cells = append(l.Cells, Cell{Ch: r, Width: 1, Attr: cur})
		i += n
		if len(l.Cells) > cols+1 {
			return nil, errSnapshot
		}
	}
	if len(l.Cells) != cols {
		return nil, errSnapshot
	}
	return l, nil
}

func restoreCursor(c snapCursor, cols, rows int) (savedCursor, bool) {
	a, ok := unpackAttr(c.Attr)
	if !ok || c.X < 0 || c.X > cols || c.Y < 0 || c.Y >= rows || c.GL < 0 || c.GL > 3 || (c.Charsets != "" && len(c.Charsets) != 4) {
		return savedCursor{}, false
	}
	sc := savedCursor{valid: c.Valid, x: c.X, y: c.Y, attr: a, origin: c.Origin, wrapNext: c.WrapNext, gl: c.GL, autoWrap: c.AutoWrap}
	sc.charsets = [4]byte{'B', 'B', 'B', 'B'}
	copy(sc.charsets[:], c.Charsets)
	return sc, true
}

// Restore replaces the display with a captured one. Nothing changes when
// the snapshot is not valid. Options (scrollback, line handling) stay this
// emulator's own; the size becomes the snapshot's until the next Resize.
func (e *Emulator) Restore(data string, state json.RawMessage) error {
	if len(data) > MaxSnapshotData || len(state) > MaxSnapshotState || !utf8.ValidString(data) {
		return errSnapshot
	}
	var st snapState
	if json.Unmarshal(state, &st) != nil || st.Format != SnapshotFormat {
		return errSnapshot
	}
	cols, rows := st.Cols, st.Rows
	if cols < 2 || cols > 500 || rows < 1 || rows > 300 || st.Main.Lines < rows || st.Alt.Lines != rows || len(st.Charsets) != 4 || st.GL < 0 || st.GL > 3 || st.Mouse < int(MouseOff) || st.Mouse > int(MouseAny) || st.CursorShape < 0 || st.CursorShape > 6 || len(st.Tabs) > cols || len(st.Title) > 4096 {
		return errSnapshot
	}
	text := strings.TrimSuffix(data, "\n")
	parts := strings.Split(text, "\n")
	if data == "" || len(parts) != st.Main.Lines+st.Alt.Lines {
		return errSnapshot
	}
	lines := make([]*Line, len(parts))
	for i, p := range parts {
		l, err := decodeLine(p, cols)
		if err != nil {
			return err
		}
		lines[i] = l
	}
	build := func(sb snapBuffer, ls []*Line, scrollback int) (*buffer, bool) {
		saved, ok := restoreCursor(sb.Saved, cols, rows)
		if !ok || sb.X < 0 || sb.X > cols || sb.Y < 0 || sb.Y >= rows || sb.Top < 0 || sb.Bottom >= rows || sb.Top > sb.Bottom {
			return nil, false
		}
		return &buffer{lines: ls, x: sb.X, y: sb.Y, wrapNext: sb.WrapNext, saved: saved, top: sb.Top, bottom: sb.Bottom, scrollback: scrollback}, true
	}
	main, ok1 := build(st.Main, lines[:st.Main.Lines], e.opts.Scrollback)
	alt, ok2 := build(st.Alt, lines[st.Main.Lines:], 0)
	attr, ok3 := unpackAttr(st.Attr)
	if !ok1 || !ok2 || !ok3 {
		return errSnapshot
	}
	tabs := make([]bool, cols)
	for _, t := range st.Tabs {
		if t < 0 || t >= cols {
			return errSnapshot
		}
		tabs[t] = true
	}
	// Valid: replace the display. Markers of the old display end.
	for _, b := range []*buffer{e.main, e.alt} {
		for _, m := range b.markers {
			m.disposed = true
		}
	}
	e.cols, e.rows = cols, rows
	e.main, e.alt = main, alt
	e.cur = main
	if st.Alternate {
		e.cur = alt
	}
	e.trim(e.main)
	e.attr = attr
	e.autoWrap, e.origin, e.insert, e.newline = st.AutoWrap, st.Origin, st.Insert, st.Newline
	e.CursorVisible, e.AppCursorKeys, e.AppKeypad, e.BracketedPaste = st.CursorVisible, st.AppCursorKeys, st.AppKeypad, st.BracketedPaste
	e.ReverseVideo, e.Mouse, e.MouseSGR, e.FocusEvents = st.ReverseVideo, MouseMode(st.Mouse), st.MouseSGR, st.FocusEvents
	e.CursorBlink, e.CursorShape = st.CursorBlink, st.CursorShape
	copy(e.charsets[:], st.Charsets)
	e.gl = st.GL
	e.tabs = tabs
	e.title = st.Title
	e.state, e.params, e.subs, e.inter, e.osc, e.utf = stGround, e.params[:0], e.subs[:0], e.inter[:0], e.osc[:0], e.utf[:0]
	e.Changed++
	return nil
}
