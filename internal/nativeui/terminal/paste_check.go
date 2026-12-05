package terminal

// Paste checks shared by the paste review and the command bar:
// terminal-interaction.js pasteStats, isPacedPastePrompt, pacedTextReason,
// pacedPasteReason and the paste-start guard, and terminal-paste-warnings.js
// check (MobaXterm-style warnings that never block or change a paste).

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"networktoolkit/internal/nativeui/syntax"
)

const maxPasteBytes = 1 << 20

type pasteStats struct {
	bytes, breaks, lines int
	trailing             bool
}

var lineBreaks = regexp.MustCompile(`\r\n|\r|\n`)

func statsOf(text string) pasteStats {
	n := len(lineBreaks.FindAllStringIndex(text, -1))
	return pasteStats{bytes: len(text), breaks: n, lines: n + 1, trailing: strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\r")}
}

func (s pasteStats) String() string {
	plural := func(n int, one, many string) string {
		if n == 1 {
			return strconv.Itoa(n) + " " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	out := plural(s.lines, "line", "lines") + " · " + plural(s.breaks, "line break", "line breaks") + " · " + groupDigits(uint64(s.bytes)) + " bytes"
	if s.trailing {
		out += " · Ends with a line break"
	}
	return out
}

// pacedPrompt is isPacedPastePrompt (kept equal to internal/macros/paste.go
// through scripts/fixtures/terminal-paced-prompts.json).
var pacedPrompt = regexp.MustCompile(`^(?:[^\r\n]{0,160}[#>$%][ \t]*|\[[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}@[A-Za-z0-9][A-Za-z0-9_.-]{0,99}:(?:~(?:/[A-Za-z0-9_ .+@()~/-]*)?|/[A-Za-z0-9_ .+@()~/-]*)\][ ]*)$`)

func isPacedPrompt(text string) bool { return len(text) <= 164 && pacedPrompt.MatchString(text) }

var pacedControls = regexp.MustCompile("[\x00-\x09\x0b\x0c\x0e-\x1f\x7f\u0080-\u009f]")

func pacedTextReason(text string, minimum int) string {
	if len(text) > 65536 {
		return "Paced paste supports up to 64 KiB; use raw paste or a smaller list."
	}
	if pacedControls.MatchString(text) {
		return "Control characters need raw paste; no commands have been changed."
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	if lines[len(lines)-1] != "" {
		return "End the last command with a line break, or use raw paste without adding Enter."
	}
	lines = lines[:len(lines)-1]
	if len(lines) < minimum || len(lines) > 1024 {
		return "Paced paste needs " + strconv.Itoa(minimum) + "–1,024 complete lines."
	}
	return ""
}

// pacedReason is pacedPasteReason for a console this window shows.
// generation is the session's automation target generation (0 when it is
// not a live target yet).
func (w *Workspace) pacedReason(s *session, text string, generation uint64, minimum int) string {
	if s == nil || generation == 0 {
		return "Waiting for this connection. Reopen paste review when it is ready."
	}
	e := s.view.Emu
	if s.info.Type != "ssh" && s.info.Type != "serial" || e.AltScreen() || e.BracketedPaste {
		return "Use raw paste for this terminal mode."
	}
	if s.input.Queued() > 0 || s.view.HasSelection() {
		return "Finish pending input/output and clear the selection first, or use raw paste."
	}
	x, y := e.Cursor()
	line := e.ScreenLine(y)
	before, after := "", ""
	if line != nil {
		before = line.Text(0, x)
		if x < line.Length() {
			after = line.Text(x, line.Length())
		}
	}
	if !isPacedPrompt(before) || strings.TrimSpace(after) != "" {
		return "Start at an empty command prompt, or use raw paste."
	}
	return pacedTextReason(text, minimum)
}

// pasteStart is the delivery state of a paced or command-bar send to one
// connection: pending while the request runs, uncertain when its answer was lost.
type pasteStart struct {
	generation         uint64
	pending, uncertain bool
}

type startRef struct {
	id         string
	generation uint64
}

func (w *Workspace) startState(refs []startRef) (pending, uncertain bool) {
	for _, r := range refs {
		if s := w.pasteStarts[r.id]; s != nil && s.generation == r.generation {
			pending = pending || s.pending
			uncertain = uncertain || s.uncertain
		}
	}
	return
}

func (w *Workspace) beginStart(refs []startRef) []*pasteStart {
	if len(refs) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if r.id == "" || r.generation == 0 || seen[r.id] {
			return nil
		}
		seen[r.id] = true
	}
	if p, u := w.startState(refs); p || u {
		return nil
	}
	if w.pasteStarts == nil {
		w.pasteStarts = map[string]*pasteStart{}
	}
	var out []*pasteStart
	for _, r := range refs {
		s := &pasteStart{generation: r.generation, pending: true}
		w.pasteStarts[r.id] = s
		out = append(out, s)
	}
	return out
}

func (w *Workspace) endStart(refs []startRef, handle []*pasteStart, uncertain bool) {
	for i, s := range handle {
		s.pending, s.uncertain = false, uncertain
		if !uncertain && w.pasteStarts[refs[i].id] == s {
			delete(w.pasteStarts, refs[i].id)
		}
	}
}

func (w *Workspace) resolveStart(refs []startRef) bool {
	if p, _ := w.startState(refs); p {
		return false
	}
	for _, r := range refs {
		if s := w.pasteStarts[r.id]; s != nil && s.generation == r.generation && s.uncertain {
			delete(w.pasteStarts, r.id)
		}
	}
	return true
}

// ---- paste warnings ----

type pasteWarning struct{ kind, key, message, sample string }

var warningKinds = []string{"homograph", "pipeToShell", "shellProfile", "systemArchive", "link"}

var (
	fetchRx       = `(?:curl|wget|fetch|iwr|irm|invoke-webrequest|invoke-restmethod)`
	interpreterRx = `(?:(?:ba|da|z|k|c|tc|fi|a)?sh|python[0-9.]*|perl|ruby|node|php|lua|iex|invoke-expression|powershell|pwsh)`
	endRx         = `(?=$|[\s;&|)"'])`
	warnPipe      = syntax.MustCompile(`\b`+fetchRx+`\b[^|;&\n]{0,2000}\|\s*(?:sudo\s+(?:-\S+\s+){0,4})?(?:env\s+)?(?:[\w/.-]{0,80}/)?`+interpreterRx+endRx, "i")
	warnSubst     = syntax.MustCompile(`\b`+interpreterRx+endRx+`[^\n]{0,200}(?:<\(|\$\(|`+"`"+`)\s*`+fetchRx+`\b`, "i")
	warnPS        = syntax.MustCompile(`\b(?:iex|invoke-expression)\b[^\n]{0,200}\b(?:downloadstring|iwr|irm|invoke-webrequest|invoke-restmethod)\b`, "i")
	warnProfile   = syntax.MustCompile(`(?:^|[\s"'=:/])(?:~\/|\$HOME\/|\$\{HOME\}\/|\/root\/|\/home\/[^/\s]+\/)?\.(?:bashrc|bash_profile|bash_login|profile|zshrc|zprofile|zshenv|zlogin|kshrc|cshrc|tcshrc|config\/fish\/config\.fish)\b|\/etc\/(?:profile(?:\.d\/\S*)?|bash\.bashrc|bashrc|zshrc|zsh\/zshrc|environment)\b|\$profile\b`, "i")
	warnWrites    = syntax.MustCompile(`>>?|\btee\b|\bsed\b[^\n]{0,200}\s-i|\b(?:add|set)-content\b|\bout-file\b|\b(?:cp|mv|install|ln)\s`, "i")
	warnExtract   = syntax.MustCompile(`\btar\b(?=[^\n]{0,2000}(?:\s-?[A-Za-z]{0,8}x[A-Za-z]{0,8}(?:\s|$)|--extract\b|--get\b))|\bunzip\b|\b7za?\s+x\b|\bexpand-archive\b|\bcpio\b[^\n]{0,200}\s-[a-z]{0,6}i`, "i")
	warnSystemDir = syntax.MustCompile(`(?:\s-C\s*|--directory[=\s]+|\s-d\s+|\s-o|-destinationpath\s+)["']?(?:\/(?:etc|usr|bin|sbin|lib|lib32|lib64|boot|sys|root)?(?=[/"'\s]|$)|[a-z]:\\(?:windows|program files)\b)`, "i")
	warnURL       = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>` + "`" + `]+`)
	warnURLHost   = regexp.MustCompile(`(?i)^https?://(?:[^@/\s]*@)?(\[[^\]]+\]|[^/:?#\s]+)`)
	shorteners    = map[string]bool{"bit.ly": true, "tinyurl.com": true, "t.co": true, "goo.gl": true, "ow.ly": true, "is.gd": true, "buff.ly": true, "rebrand.ly": true, "cutt.ly": true, "shorturl.at": true, "tiny.cc": true, "rb.gy": true, "t.ly": true, "s.id": true, "v.gd": true, "lnkd.in": true}
	internalV4    = regexp.MustCompile(`^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$`)
	ulaV6         = regexp.MustCompile(`^f[cd][0-9a-f]{0,2}:`)
	linkLocalV6   = regexp.MustCompile(`^fe[89ab][0-9a-f]?:`)
	internalName  = regexp.MustCompile(`\.(?:local|lan|internal|home\.arpa|localdomain)$`)
	wordSplit     = regexp.MustCompile(`[^\p{L}\p{N}_.-]+`)
)

func jsTest(re *syntax.Regexp, s string) bool {
	m, _ := re.Exec([]rune(s), 0, 2_000_000)
	return m != nil
}

func invisible(r rune) bool {
	return r == 0xad || r == 0x61c || r == 0x180e || r >= 0x200b && r <= 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2060 && r <= 0x2064 || r >= 0x2066 && r <= 0x2069 || r == 0xfeff
}
func typographic(r rune) bool {
	return r >= 0x2018 && r <= 0x201f || r == 0x2032 || r == 0x2033 || r >= 0x2010 && r <= 0x2015 || r == 0x2212 || r == 0xfe63 || r == 0xff0d
}
func lookalike(r rune) bool {
	return unicode.Is(unicode.Cyrillic, r) || unicode.Is(unicode.Greek, r) || unicode.Is(unicode.Armenian, r)
}
func hasRune(s string, f func(rune) bool) (rune, bool) {
	for _, r := range s {
		if f(r) {
			return r, true
		}
	}
	return 0, false
}

func warningSample(text string) string {
	v := []rune(strings.TrimFunc(text, jsSpaceRune))
	if len(v) > 60 {
		return string(v[:59]) + "…"
	}
	return string(v)
}

func jsSpaceRune(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func internalHost(host string) bool {
	h := strings.TrimSuffix(strings.Trim(strings.ToLower(host), "[]"), ".")
	if !strings.Contains(h, ".") && !strings.Contains(h, ":") {
		return true
	}
	if h == "localhost" || internalName.MatchString(h) {
		return true
	}
	if m := internalV4.FindStringSubmatch(h); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		return a == 10 || a == 127 || a == 192 && b == 168 || a == 172 && b >= 16 && b <= 31 || a == 169 && b == 254 || a == 100 && b >= 64 && b <= 127
	}
	return h == "::1" || ulaV6.MatchString(h) || linkLocalV6.MatchString(h)
}

// pasteWarnings is NetworkToolkitPasteWarnings.check with the user's switches.
func pasteWarnings(text string, enabled map[string]bool) []pasteWarning {
	if text == "" {
		return nil
	}
	on := func(k string) bool { v, ok := enabled[k]; return !ok || v }
	var found []pasteWarning
	keys := map[string]bool{}
	add := func(kind, key, message, sample string) {
		if on(kind) && !keys[key] {
			keys[key] = true
			found = append(found, pasteWarning{kind, key, message, warningSample(sample)})
		}
	}
	lines := lineBreaks.Split(text, -1)
	if len(lines) > 4000 {
		lines = lines[:4000]
	}
	for _, full := range lines {
		line := full
		if utf8.RuneCountInString(line) > 8192 {
			line = string([]rune(line)[:8192])
		}
		if on("homograph") {
			if r, ok := hasRune(line, invisible); ok {
				add("homograph", "invisible", fmt.Sprintf("Invisible or text-direction characters are hidden in the text (U+%04X).", r), "")
			}
			if _, ok := hasRune(line, typographic); ok {
				add("homograph", "typographic", "Typographic quotes or dashes (“ ” ‘ ’ – —) are not ordinary quotes or hyphens to a shell or device.", line)
			}
			if _, ok := hasRune(line, lookalike); ok {
				for _, word := range wordSplit.Split(line, -1) {
					_, latin := hasRune(word, func(r rune) bool { return unicode.Is(unicode.Latin, r) })
					_, other := hasRune(word, lookalike)
					if latin && other {
						add("homograph", "mixed", "“"+warningSample(word)+"” mixes Latin letters with look-alike Cyrillic, Greek or Armenian letters.", "")
						break
					}
				}
			}
		}
		if on("pipeToShell") && (jsTest(warnPipe, line) || jsTest(warnSubst, line) || jsTest(warnPS, line)) {
			add("pipeToShell", "pipe", "Downloads a script and runs it at once; it runs whatever the server sends.", line)
		}
		if on("shellProfile") && jsTest(warnProfile, line) && jsTest(warnWrites, line) {
			add("shellProfile", "profile", "Changes a shell startup file, which then runs every time a shell starts.", line)
		}
		if on("systemArchive") && jsTest(warnExtract, line) && jsTest(warnSystemDir, line) {
			add("systemArchive", "archive", "Extracts an archive into a system folder, which can replace system files.", line)
		}
		if on("link") {
			for _, url := range warnURL.FindAllString(line, -1) {
				host := ""
				if m := warnURLHost.FindStringSubmatch(url); m != nil {
					host = m[1]
				}
				if shorteners[strings.TrimPrefix(strings.ToLower(host), "www.")] {
					add("link", "short", "Shortened link: you cannot see where it leads.", url)
				} else if strings.HasPrefix(strings.ToLower(url), "http:") && !internalHost(host) {
					add("link", "http", "Plain HTTP link: what it sends or receives can be read or changed on the way.", url)
				}
			}
		}
		if len(found) >= 7 {
			break
		}
	}
	return found
}
