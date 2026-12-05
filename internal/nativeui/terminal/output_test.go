package terminal

import (
	"strings"
	"testing"

	"networktoolkit/internal/macros"
	"networktoolkit/internal/nativeui/term"
)

// The vectors of scripts/terminal-pager.test.cjs.
const (
	aruba    = "-- MORE --, next page: Space, next line: Enter, quit: q"
	procurve = "-- MORE --, next page: Space, next line: Enter, quit: Control-C"
)

func TestPagerPromptsAndEverySplit(t *testing.T) {
	for _, c := range []struct{ prompt, key string }{
		{aruba, "space"}, {procurve, "space"}, {"--More--", "space"}, {"<--- More --->", "space"},
		{"---(more 42%)---", "space"}, {"---- More ----", "space"}, {"More:", "space"},
		{"Press Enter for more", "enter"}, {"Press Return for next line", "enter"},
		{"[Press space to continue, 'q' to quit.]", "space"},
		{"--More--, next page: Space, next line: Return key, quit: Control-c", "space"},
		{"--More-- or (q)uit", "space"}, {"More: <space>,  Quit: q or CTRL+Z, One line: <return> ", "space"},
		{"Press <SPACE> to continue or <Q> to quit:", "space"},
		{"-- MORE --, next page: Space, next line: Enter, quit: Ctrl+C", "space"}, {"<---- More ---->", "space"},
	} {
		if m := matchPagerLine(c.prompt); m == nil || m.key != c.key {
			t.Errorf("%q: %v", c.prompt, m)
		}
		wire := []byte("界 status\r\n\x1b[7m" + c.prompt + "\x1b[0m")
		for split := 0; split <= len(wire); split++ {
			p := newPagerRecognizer()
			p.feed(wire[:split])
			if m := p.feed(wire[split:]); m == nil || m.key != c.key {
				t.Fatalf("%q split %d", c.prompt, split)
			}
		}
	}
	for _, text := range []string{"there is more output", "show more", "more", "More information:", "Configuration description --More--",
		"Are you sure? [yes/no]", "Delete startup configuration? [confirm]", "Press Enter to continue", "Press space to continue",
		"Press Enter to confirm", "--More-- [yes/no]", aruba + " [y/n]", "Configuration --More-- or (q)uit now",
		"More: <space>, Quit: q, One line: <return> [y/n]", "Press <SPACE> to continue or <Q> to quit: really?"} {
		if newPagerRecognizer().feed([]byte(text)) != nil {
			t.Errorf("trap %q matched", text)
		}
	}
}

func TestPagerRecognizerRows(t *testing.T) {
	p := newPagerRecognizer()
	p.feed([]byte("\x1b[40;1H" + procurve + "\x1b[12;1H"))
	if p.current() != nil {
		t.Fatal("another row must start a new line")
	}
	p.feed([]byte("\x1b[40;1H" + procurve))
	if p.current() == nil {
		t.Fatal("prompt not seen")
	}
	p.feed([]byte("\x1b[12;5Hstatus"))
	if p.current() != nil {
		t.Fatal("moved away")
	}
	q := newPagerRecognizer()
	q.feed([]byte(strings.Repeat("x", 100000) + aruba))
	if q.current() != nil {
		t.Fatal("overflow line matched")
	}
	q.feed([]byte("\r\n" + aruba))
	if q.current() == nil {
		t.Fatal("new line not seen")
	}
	r := newPagerRecognizer()
	r.feed([]byte(strings.Repeat("stale status", 8) + "\r\x1b["))
	r.feed([]byte("2K" + aruba))
	if r.current() == nil {
		t.Fatal("erased line")
	}
	r.consume()
	r.feed([]byte(strings.Repeat("\b", len(aruba))))
	if r.ready() {
		t.Fatal("same episode")
	}
	r.feed([]byte(strings.Repeat(" ", len(aruba)) + "\rSECOND PAGE\r\n--Mo"))
	r.feed([]byte("re--"))
	if !r.ready() {
		t.Fatal("next page not ready")
	}
}

// pagerWorkspace runs the automatic key on demand.
func pagerWorkspace(t *testing.T) (*Workspace, *session, func()) {
	w, _ := testWorkspace(t)
	var due []func()
	old := pagerDelay
	pagerDelay = func(_ *Workspace, fn func()) func() {
		i := len(due)
		due = append(due, fn)
		return func() { due[i] = nil }
	}
	t.Cleanup(func() { pagerDelay = old })
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "one", Type: "telnet", Host: "192.0.2.7", State: "connected"}}})
	tick := func() {
		run := due
		due = nil
		for _, fn := range run {
			if fn != nil {
				fn()
			}
		}
	}
	return w, w.sessions["one"], tick
}

func sent(s *session) []string {
	var out []string
	for _, c := range s.input.chunks {
		if c.origin == "pager" {
			out = append(out, string(c.data))
		}
	}
	return out
}

func feed(w *Workspace, text string) {
	seq := w.dv.feedAfter + 1
	w.apply(&Batch{Next: seq, Events: []Event{{Seq: seq, SessionID: "one", Type: "output", Data: []byte(text)}}})
}

func TestAutoPagerAnswersOncePerPrompt(t *testing.T) {
	w, s, tick := pagerWorkspace(t)
	feed(w, "-- MORE --")
	feed(w, ", next page: Space, next line: Enter, quit: ")
	tick()
	if len(sent(s)) != 0 {
		t.Fatal("answered a prompt still arriving")
	}
	feed(w, "q")
	tick()
	if got := sent(s); len(got) != 1 || got[0] != " " {
		t.Fatalf("sent %q", got)
	}
	// ProCurve parks the cursor on the prompt row: the same episode.
	feed(w, "port D2 is now on-line\r\n\x1b[40;1H\x1b[2K"+procurve+"\x1b[40;1H")
	tick()
	feed(w, "\x1b[40;1H")
	tick()
	feed(w, "\x1b[40;1H"+procurve+"\x1b[40;1H")
	tick()
	feed(w, "\x1b[40;1H\x1b[2Kport D3 is now on-line\r\n\x1b[40;1H"+procurve+"\x1b[40;1H")
	tick()
	if got := sent(s); len(got) != 3 {
		t.Fatalf("pages answered %d", len(got))
	}
	// A key the user types at the prompt answers it; it is no command.
	feed(w, "\r\n"+aruba)
	w.send(s, "q", "user")
	tick()
	if len(sent(s)) != 3 || len(s.out.hist) != 0 {
		t.Fatalf("user answer: %d sent, %d blocks", len(sent(s)), len(s.out.hist))
	}
	// Off for this session, or Enter as the key.
	s.out.prefs.autoPager = boolp(false)
	feed(w, "\r\n"+aruba)
	tick()
	if len(sent(s)) != 3 {
		t.Fatal("answered with Auto pager off")
	}
	s.out.prefs.autoPager, s.out.prefs.pagerKey = boolp(true), "enter"
	feed(w, "\r\nnext\r\n"+aruba)
	tick()
	if got := sent(s); len(got) != 4 || got[3] != "\r" {
		t.Fatalf("enter key: %q", got)
	}
}

func typeLine(w *Workspace, s *session, text string) {
	for _, r := range text {
		w.send(s, string(r), "user")
		feed(w, string(r))
	}
	w.send(s, "\r", "user")
}

func TestLastCommandAndBatchOutput(t *testing.T) {
	w, s, _ := pagerWorkspace(t)
	feed(w, "switch# ")
	typeLine(w, s, "show version")
	feed(w, "\r\nVersion 1.0\r\n"+aruba)
	feed(w, "\r\x1b[2KUptime 3 days\r\n\r\nswitch# ")
	b := s.out.current()
	if b == nil || b.kind != "command" {
		t.Fatal("no command block")
	}
	if got := b.output(s.view.Emu, false).text; got != "Version 1.0\nUptime 3 days" {
		t.Fatalf("output %q", got)
	}
	if got := b.output(s.view.Emu, true).text; got != "switch# show version\nVersion 1.0\nUptime 3 days" {
		t.Fatalf("with commands %q", got)
	}
	r := b.screen(s.view.Emu, false)
	if r == nil || r.text != "Version 1.0\nUptime 3 days" {
		t.Fatalf("screen %+v", r)
	}
	// A paste is a batch; its echoes after a prompt are left out.
	s.out.prefs.pasteReview = boolp(false)
	w.paste(s, "show clock\nshow users\n")
	if s.out.current().kind != "paste" {
		t.Fatal("paste is not the chosen block")
	}
	feed(w, "show clock\r\n10:00\r\nswitch# show users\r\nadmin\r\nswitch# ")
	if got := s.out.current().output(s.view.Emu, false).text; got != "10:00\nadmin" {
		t.Fatalf("batch %q", got)
	}
	s.out.choice = "last-command"
	if got := s.out.current().output(s.view.Emu, false).text; got != "Version 1.0\nUptime 3 days" {
		t.Fatalf("closed command %q", got)
	}
}

func TestArchiveKeepsOutputPastTheScrollback(t *testing.T) {
	w, s, _ := pagerWorkspace(t)
	s.view.Emu.SetOptions(term.Options{Scrollback: 50})
	feed(w, "host$ ")
	typeLine(w, s, "seq 500")
	var want []string
	var b strings.Builder
	b.WriteString("\r\n")
	for i := 1; i <= 500; i++ {
		v := strings.Repeat("n", i%7) + string(rune('0'+i%10))
		want = append(want, v)
		b.WriteString(v + "\r\n")
	}
	b.WriteString("host$ ")
	feed(w, b.String())
	blk := s.out.current()
	if blk.screen(s.view.Emu, false) != nil {
		t.Fatal("start should have left the console")
	}
	if got := blk.output(s.view.Emu, false).text; got != strings.Join(want, "\n") {
		t.Fatalf("archive lost lines: %d of %d", strings.Count(got, "\n")+1, len(want))
	}
}

func TestPacedCaptureOutput(t *testing.T) {
	steps := []macros.PasteCaptureStep{
		{Index: 1, Command: "show clock", Output: "\r\nswitch# show clock\r\n10:00\r\n\r\n" + aruba + "\r\n\r\nmore\r\nswitch# "},
		{Index: 2, Command: "  configure", Output: "switch(config)# "},
	}
	if got := pacedOutput(steps, false); got != "10:00\nmore" {
		t.Fatalf("paced %q", got)
	}
	if got := pacedOutput(steps, true); got != "show clock\n10:00\nmore\n  configure" {
		t.Fatalf("paced with commands %q", got)
	}
}
