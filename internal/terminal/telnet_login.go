package terminal

import (
	"bytes"
	"strings"
	"time"
)

// telnetLogin answers a device's first username and password prompts from a
// saved credential (owner request, v1.21.102). The application resolves the
// credential only for an approved Telnet destination; this type sees the
// secret only for the first minute of the connection, answers each prompt at
// most once, never echoes the password locally, and forgets both values once
// the password was sent, the window ends or the transport closes.
type telnetLogin struct {
	username []byte
	password []byte
	enter    []byte
	deadline time.Time
	line     []byte // displayed text since the last line break, at most telnetLoginLine bytes
	sentUser bool
	seq      uint64 // output reads seen, so a settled prompt is the latest output
}

const (
	telnetLoginWindow = time.Minute
	telnetLoginLine   = 160
	telnetLoginSettle = 250 * time.Millisecond
)

func newTelnetLogin(req ConnectRequest, now time.Time) *telnetLogin {
	if req.CredentialID == "" || req.Password == "" {
		return nil
	}
	enter := []byte("\r")
	switch req.LineEnding {
	case "lf":
		enter = []byte("\n")
	case "crlf":
		enter = []byte("\r\n")
	}
	return &telnetLogin{username: []byte(req.Username), password: []byte(req.Password), enter: enter, deadline: now.Add(telnetLoginWindow)}
}

func (l *telnetLogin) clear() {
	if l == nil {
		return
	}
	clear(l.username)
	clear(l.password)
	l.username, l.password, l.line = nil, nil, nil
}

// telnetLoginAnswer is what to send for a prompt: the text (with its Enter)
// and whether the terminal may show it as a local echo.
type telnetLoginAnswer struct {
	text []byte
	echo bool
}

// observe takes displayed output and reports whether the current line now
// looks like a prompt. The transport answers only after the output has been
// quiet for telnetLoginSettle, so a banner line that merely starts like a
// prompt ("Last login: ...") arriving in two reads is never answered.
func (l *telnetLogin) observe(output []byte) bool {
	if l == nil || l.password == nil {
		return false
	}
	l.seq++
	for _, b := range output {
		if b == '\n' || b == '\r' {
			l.line = l.line[:0]
			continue
		}
		if len(l.line) >= telnetLoginLine {
			copy(l.line, l.line[1:])
			l.line = l.line[:len(l.line)-1]
		}
		l.line = append(l.line, b)
	}
	return telnetPromptKind(l.line) != ""
}

// answer returns what to send for the prompt the current line shows, and
// done when the login has nothing left to do (the caller then clears it).
func (l *telnetLogin) answer(now time.Time) (answer *telnetLoginAnswer, done bool) {
	if l == nil || l.password == nil || now.After(l.deadline) {
		return nil, true
	}
	switch telnetPromptKind(l.line) {
	case "password":
		l.line = l.line[:0]
		text := append(append([]byte(nil), l.password...), l.enter...)
		return &telnetLoginAnswer{text: text}, true
	case "username":
		l.line = l.line[:0]
		if l.sentUser || len(l.username) == 0 {
			// Asked again (a rejected login) or nothing to answer: leave the
			// rest to the user rather than repeat a failing login.
			return nil, true
		}
		l.sentUser = true
		text := append(append([]byte(nil), l.username...), l.enter...)
		return &telnetLoginAnswer{text: text, echo: true}, false
	}
	return nil, false
}

// telnetPromptKind recognizes the usual prompts conservatively: the current
// line, without escape sequences and surrounding spaces, must be one of the
// known labels, optionally after one word such as a host name ("switch
// login:", "operator's password:"). "Last login: ..." is never a prompt.
func telnetPromptKind(line []byte) string {
	text := string(bytes.ToLower(bytes.Trim(stripTerminalEscapes(line), " \t\x00")))
	match := func(labels ...string) bool {
		for _, label := range labels {
			if text == label {
				return true
			}
			if prefix, ok := strings.CutSuffix(text, " "+label); ok && prefix != "" && !strings.ContainsAny(prefix, " \t") && prefix != "last" {
				return true
			}
		}
		return false
	}
	switch {
	case match("password:", "passcode:"):
		return "password"
	case match("login:", "username:", "user name:", "user:", "login name:"):
		return "username"
	}
	return ""
}

// stripTerminalEscapes removes CSI and two-byte ESC sequences so a coloured
// or cursor-positioned prompt is read as its text.
func stripTerminalEscapes(in []byte) []byte {
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); i++ {
		b := in[i]
		if b != 0x1b {
			if b >= 0x20 || b == '\t' {
				out = append(out, b)
			}
			continue
		}
		if i+1 < len(in) && in[i+1] == '[' {
			i += 2
			for i < len(in) && (in[i] < 0x40 || in[i] > 0x7e) {
				i++
			}
			continue
		}
		i++
	}
	return out
}
