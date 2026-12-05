package editor

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// The Find window (editor-find.js, owner request v1.21.55, modelled on
// Notepad++): a movable window inside the editor with the tabs Find, Replace
// and Mark. Every search runs in the engine on the document's buffer route,
// any size; long work (Count, Find All, Mark All, Copy Marked Text, Replace
// All) runs as a background job polled until it ends. Nothing here is saved
// but the window's transparency: the history lives in the engine's memory,
// marks and bookmarks only while their document is open.

const (
	findWindowW  = 590.0
	markPatterns = 16
	bookmarkMax  = 100000
	findPoll     = 90 * time.Millisecond
	typingPause  = 200 * time.Millisecond
)

// findOptions are the window's switches (opts of editor-find.js).
type findOptions struct {
	backward, word, matchCase, wrap, inSelection bool
	mode                                         string
	dotAll, bookmark, purge                      bool
}

// spot is a range of one document at one local revision (its seq).
type spot struct {
	d        *Document
	seq      uint64
	from, to int64
}

// markSearch is one Mark All of a document: painted by searching the part
// in view.
type markSearch struct {
	search Search
	within *[2]int64
}

// markCache holds the marks of the part of a document last painted.
type markCache struct {
	key     string
	pending string
	ranges  [][2]int64
}

// finder is the Find window and everything it keeps.
type finder struct {
	e   *Editor
	win *findWindow

	tab   string
	pos   *ui.Point // the window's place in the editor (nil: default)
	opts  findOptions
	trans struct {
		enabled bool
		mode    string // "blur" or "always"
		level   float64
	}
	history      map[string][]string
	historyAsked bool
	lastField    string
	problem      *patternProblem
	checkTicket  int
	checkCancel  func()
	typingCancel func()
	typingAt     *spot
	typingSeq    int

	scope     *spot
	lastFound *spot
	running   map[string]context.CancelFunc
	progress  string

	marks     map[*Document][]markSearch
	bookmarks map[*Document][]int64
	cache     map[*Document]*markCache
	markGen   int

	results *resultsPanel
}

type patternProblem struct {
	text  string
	error string
	at    int
}

func newFinder(e *Editor) *finder {
	f := &finder{e: e, tab: "find", history: map[string][]string{"find": nil, "replace": nil}, lastField: "find",
		running: map[string]context.CancelFunc{}, marks: map[*Document][]markSearch{}, bookmarks: map[*Document][]int64{}, cache: map[*Document]*markCache{}}
	f.opts = findOptions{wrap: true, mode: "normal"}
	f.trans.mode, f.trans.level = "blur", 70
	f.win = newFindWindow(f)
	f.win.Hidden = true
	f.results = newResultsPanel(f)
	return f
}

func count(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return count(n) + " " + one
	}
	return count(n) + " " + many
}

// ---- Engine calls ----

// call sends a Find action to the document's buffer route after every edit
// made before it, and gives the answer to done on the window thread.
func (d *Document) call(req Request, out any, done func(error)) {
	d.enqueue(func(ctx context.Context) func() {
		req.Lease = d.Lease
		req.Revision = d.rev
		err := d.backend.Buffer(ctx, d.UID, req, out)
		return func() { done(err) }
	})
}

// job starts a background search of d and polls it until it ends.
func (f *finder) job(d *Document, req Request, label string, done func(JobState, error)) {
	req.Action = "find-start"
	var start struct {
		Job      string `json:"job"`
		Revision uint64 `json:"revision"`
	}
	d.call(req, &start, func(err error) {
		if err != nil {
			done(JobState{}, err)
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		f.running[start.Job] = func() {
			cancel()
			go f.e.backend.Find(context.Background(), FindRequest{Action: "cancel", Job: start.Job}, nil)
		}
		f.showProgress(label + "… 0%")
		var poll func()
		finish := func(s JobState, err error) {
			delete(f.running, start.Job)
			f.showProgress("")
			s.Job = start.Job
			done(s, err)
		}
		poll = func() {
			go func() {
				var s JobState
				err := f.e.backend.Find(ctx, FindRequest{Action: "status", Job: start.Job}, &s)
				f.e.post(func() {
					if err == nil && ctx.Err() != nil {
						err = errorf("The search was cancelled.")
					}
					switch {
					case err != nil:
						finish(s, err)
					case s.State == "done":
						finish(s, nil)
					case s.State == "failed":
						msg := s.Error
						if msg == "" {
							msg = "The search failed."
						}
						finish(s, errorf("%s", msg))
					default:
						f.showProgress(label + "… " + strconv.Itoa(int(math.Round(100*math.Min(1, s.Progress)))) + "%")
						if x := f.e.x; x != nil && x.Host != nil {
							x.Host.After(findPoll, poll)
						} else {
							go func() { time.Sleep(findPoll); f.e.post(poll) }()
						}
					}
				})
			}()
		}
		poll()
	})
}

func errorf(format string, a ...any) error { return fmt.Errorf(format, a...) }

func (f *finder) release(id string) {
	if id != "" {
		go f.e.backend.Find(context.Background(), FindRequest{Action: "release", Job: id}, nil)
	}
}

func (f *finder) cancelAll() {
	for _, c := range f.running {
		c()
	}
}

// ---- The search of the window ----

type searchInput struct {
	raw    string
	search Search
}

func (f *finder) status(text string, bad bool) { f.statusEcho(text, bad, true) }

func (f *finder) statusEcho(text string, bad bool, echo bool) {
	f.win.setMessage(text, bad)
	if echo {
		f.e.setMessage(text, bad)
	}
	f.e.invalidate()
}

func (f *finder) showProgress(text string) {
	f.progress = text
	f.win.syncProgress()
	f.results.syncProgress()
	f.e.invalidate()
}

func (f *finder) search() *searchInput {
	raw := f.win.query.field.Value
	if raw == "" {
		f.status("Enter the text to find.", true)
		f.e.focusIn(f.win.query.field)
		return nil
	}
	text := raw
	if f.opts.mode == "extended" {
		var err error
		if text, err = decodeExtended(raw); err != nil {
			f.status(err.Error(), true)
			return nil
		}
	}
	if text == "" {
		f.status("Enter the text to find.", true)
		return nil
	}
	if u16len(text) > 4096 {
		f.status("Find what is too long (at most 4,096 characters).", true)
		return nil
	}
	regex := f.opts.mode == "regex"
	return &searchInput{raw: raw, search: Search{Query: text, Regex: regex, MatchCase: f.opts.matchCase, WholeWord: f.opts.word, DotAll: regex && f.opts.dotAll}}
}

func (f *finder) replacement() (raw, text string, err error) {
	raw = f.win.replace.field.Value
	if f.opts.mode != "extended" {
		return raw, raw, nil
	}
	text, err = decodeExtended(raw)
	return
}

func (f *finder) modeTag() string {
	tag := "[" + modeLabel[f.opts.mode]
	if f.opts.mode == "regex" && f.opts.dotAll {
		tag += ", . matches newline"
	}
	return tag + "]"
}

// selection is the active document's selection in offsets.
func (f *finder) selection(d *Document) (int64, int64) {
	if d != f.e.active {
		return 0, 0
	}
	a, b, ok := f.e.view.selectionOffsets()
	if !ok {
		return 0, 0
	}
	return a, b
}

// area is the searched range: In selection limits it to the selected text,
// kept while the selection is the match this window just selected in it.
func (f *finder) area(d *Document) (*[2]int64, string) {
	if !f.opts.inSelection || d == nil {
		return nil, ""
	}
	from, to := f.selection(d)
	s, l := f.scope, f.lastFound
	if s != nil && s.d == d && s.seq == d.seq && l != nil && l.d == d && l.seq == s.seq && from == l.from && to == l.to {
		return &[2]int64{s.from, s.to}, ""
	}
	if to > from {
		f.scope = &spot{d: d, seq: d.seq, from: from, to: to}
		return &[2]int64{from, to}, ""
	}
	return nil, "Select the text to search in first, or clear In selection."
}

func (f *finder) remember(list, value string) {
	if value == "" || u16len(value) > 4096 {
		return
	}
	out := []string{value}
	for _, v := range f.history[list] {
		if v != value && len(out) < 20 {
			out = append(out, v)
		}
	}
	f.history[list] = out
	go f.e.backend.Find(context.Background(), FindRequest{Action: "remember", List: list, Value: value}, nil)
}

func (f *finder) loadHistory() {
	if f.historyAsked {
		return
	}
	f.historyAsked = true
	go func() {
		var h map[string][]string
		err := f.e.backend.Find(context.Background(), FindRequest{Action: "history"}, &h)
		f.e.post(func() {
			if err != nil {
				f.historyAsked = false
				return
			}
			for _, list := range []string{"find", "replace"} {
				out := f.history[list]
				for _, v := range h[list] {
					if len(out) >= 20 {
						break
					}
					seen := false
					for _, o := range out {
						seen = seen || o == v
					}
					if !seen {
						out = append(out, v)
					}
				}
				f.history[list] = out
			}
		})
	}()
}

func (f *finder) readBlocked(d *Document) string {
	switch {
	case d == nil:
		return "Open or create a document first."
	case d.Loading:
		return "Wait until " + d.Name() + " has opened."
	}
	return ""
}

func (f *finder) writeBlocked(d *Document) string {
	if s := f.readBlocked(d); s != "" {
		return s
	}
	if d.Binary {
		return d.Name() + " is not a text file. It is shown read-only and is never written."
	}
	if d.locked {
		return "Wait for Replace All to finish."
	}
	return ""
}

// found records the match this window selected.
func (f *finder) found(d *Document, from, to int64) {
	f.lastFound = &spot{d: d, seq: d.seq, from: from, to: to}
}

// current is the match Find Next selected while it is still the selection.
func (f *finder) current(d *Document) *spot {
	l := f.lastFound
	if d == nil || l == nil || l.d != d || l.to <= l.from || l.seq != d.seq || d != f.e.active {
		return nil
	}
	if a, b := f.selection(d); a == l.from && b == l.to {
		return l
	}
	return nil
}

// ---- Find Next, search as you type and Count ----

func (f *finder) findNext(backwards bool, done func(bool)) {
	f.stopTyping()
	fail := func() {
		if done != nil {
			done(false)
		}
	}
	d := f.e.active
	if s := f.readBlocked(d); s != "" {
		f.status(s, true)
		fail()
		return
	}
	s := f.search()
	if s == nil {
		fail()
		return
	}
	within, problem := f.area(d)
	if problem != "" {
		f.status(problem, true)
		fail()
		return
	}
	f.remember("find", s.raw)
	from, to := f.selection(d)
	at := to
	if backwards {
		at = from
	}
	var m Match
	q := s.search
	d.call(Request{Action: "find", Search: &q, At: at, Within: within, Backwards: backwards, Wrap: f.opts.wrap}, &m, func(err error) {
		if err != nil {
			f.status(err.Error(), true)
			fail()
			return
		}
		if f.e.active != d {
			fail()
			return
		}
		where := ""
		if within != nil {
			where = " in the selection"
		}
		if !m.Found {
			f.status("Find: Can’t find the text “"+s.raw+"”"+where+".", true)
			fail()
			return
		}
		f.e.selectOffsets(d, m.From, m.To, m.Line, func() {
			f.found(d, m.From, m.To)
			if f.scope != nil && within != nil {
				f.scope.seq = d.seq
			}
			f.avoidMatch()
			what := "document"
			if within != nil {
				what = "selection"
			}
			switch {
			case m.Wrapped && backwards:
				f.status("Find: Found the last occurrence from the bottom. The start of the "+what+" has been reached.", false)
			case m.Wrapped:
				f.status("Find: Found the first occurrence from the top. The end of the "+what+" has been reached.", false)
			default:
				f.status("Match on line "+count(m.Line+1)+".", false)
			}
			if done != nil {
				done(true)
			}
		})
	})
}

// typed is search as you type (Normal mode): a pause in typing Find what
// moves to the first match from where the cursor was when typing began.
func (f *finder) typed() {
	f.stopTypingTimer()
	d := f.e.active
	query := f.win.query.field.Value
	if d == nil || f.opts.mode != "normal" || f.tab == "mark" || query == "" || u16len(query) > 4096 || f.readBlocked(d) != "" {
		return
	}
	if f.typingAt == nil || f.typingAt.d != d {
		a, _ := f.selection(d)
		f.typingAt = &spot{d: d, from: a}
	}
	f.typingSeq++
	seq := f.typingSeq
	run := func() {
		if seq != f.typingSeq || f.e.active != d || f.win.query.field.Value != query {
			return
		}
		within, problem := f.area(d)
		if problem != "" {
			return
		}
		q := Search{Query: query, MatchCase: f.opts.matchCase, WholeWord: f.opts.word}
		var m Match
		d.call(Request{Action: "find", Search: &q, At: f.typingAt.from, Within: within, Wrap: f.opts.wrap}, &m, func(err error) {
			if err != nil || seq != f.typingSeq || f.e.active != d || f.win.query.field.Value != query {
				return
			}
			if !m.Found {
				f.status("Find: Can’t find the text “"+query+"”.", true)
				return
			}
			f.e.selectOffsets(d, m.From, m.To, m.Line, func() {
				f.found(d, m.From, m.To)
				f.status("Match on line "+count(m.Line+1)+".", false)
			})
		})
	}
	if x := f.e.x; x != nil && x.Host != nil {
		f.typingCancel = x.Host.After(typingPause, run)
	}
}

func (f *finder) stopTypingTimer() {
	if f.typingCancel != nil {
		f.typingCancel()
		f.typingCancel = nil
	}
}

func (f *finder) stopTyping() {
	f.stopTypingTimer()
	f.typingSeq++
	f.typingAt = nil
}

func (f *finder) countMatches() {
	f.stopTyping()
	d := f.e.active
	if s := f.readBlocked(d); s != "" {
		f.status(s, true)
		return
	}
	s := f.search()
	if s == nil {
		return
	}
	within, problem := f.area(d)
	if problem != "" {
		f.status(problem, true)
		return
	}
	f.remember("find", s.raw)
	q := s.search
	f.job(d, Request{Kind: "count", Search: &q, Within: within}, "Counting", func(st JobState, err error) {
		f.release(st.Job)
		if err != nil {
			f.status(err.Error(), true)
			return
		}
		where := ""
		if within != nil {
			where = " in the selection"
		}
		f.status("Count: "+plural(st.Count, "match", "matches")+where+".", false)
	})
}

// ---- Replace ----

func (f *finder) replaceOne() {
	f.stopTyping()
	d := f.e.active
	if s := f.writeBlocked(d); s != "" {
		f.status(s, true)
		return
	}
	s := f.search()
	if s == nil {
		return
	}
	rraw, rtext, rerr := f.replacement()
	if rerr != nil {
		f.status(rerr.Error(), true)
		return
	}
	within, problem := f.area(d)
	if problem != "" {
		f.status(problem, true)
		return
	}
	f.remember("find", s.raw)
	if rraw != "" {
		f.remember("replace", rraw)
	}
	from, to := f.selection(d)
	before := d.seq
	l := f.lastFound
	empty := from == to && l != nil && l.d == d && l.seq == before && l.from == from && l.to == to
	if to <= from && !empty {
		f.findNext(false, nil)
		return
	}
	q := s.search
	var out struct {
		Found bool   `json:"found"`
		Text  string `json:"text"`
	}
	d.call(Request{Action: "replace-text", Search: &q, Replace: rtext, From: from, To: to}, &out, func(err error) {
		if err != nil {
			f.status(err.Error(), true)
			return
		}
		if f.e.active != d {
			return
		}
		if a, b := f.selection(d); d.seq != before || a != from || b != to || !out.Found {
			// The document or the selection changed while the engine
			// answered, or the selection is not a match: search again.
			f.findNext(false, nil)
			return
		}
		f.e.view.Insert(f.e.x, out.Text)
		if f.scope != nil && f.scope.d == d && f.scope.seq == before && within != nil {
			f.scope.to += u16len(out.Text) - (to - from)
			f.scope.seq = d.seq
		}
		end := from + u16len(out.Text)
		f.lastFound = &spot{d: d, seq: d.seq, from: end, to: end}
		f.findNext(false, func(ok bool) {
			if !ok {
				where := ""
				if within != nil {
					where = " in the selection"
				}
				f.status("Replace: 1 occurrence was replaced. No more matches"+where+".", false)
			}
		})
	})
}

// replaceIn replaces every match of d (in within) as one undo step.
func (f *finder) replaceIn(d *Document, s *searchInput, text string, within *[2]int64, done func(n, from, to int64, err error)) {
	q := s.search
	d.locked = true
	f.job(d, Request{Kind: "replace", Search: &q, Replace: text, Within: within}, "Replacing", func(st JobState, err error) {
		f.release(st.Job)
		d.locked = false
		if err != nil {
			done(0, 0, 0, err)
			return
		}
		d.replaced(st.Metadata, func() {
			done(st.Count, st.From, st.To, nil)
		})
	})
}

func (f *finder) replaceAll() {
	f.stopTyping()
	d := f.e.active
	if s := f.writeBlocked(d); s != "" {
		f.status(s, true)
		return
	}
	s := f.search()
	if s == nil {
		return
	}
	rraw, rtext, rerr := f.replacement()
	if rerr != nil {
		f.status(rerr.Error(), true)
		return
	}
	within, problem := f.area(d)
	if problem != "" {
		f.status(problem, true)
		return
	}
	f.remember("find", s.raw)
	if rraw != "" {
		f.remember("replace", rraw)
	}
	f.replaceIn(d, s, rtext, within, func(n, from, to int64, err error) {
		if err != nil {
			f.status(err.Error(), true)
			return
		}
		if within != nil && n > 0 {
			f.scope = &spot{d: d, seq: d.seq, from: from, to: to}
			f.e.selectOffsets(d, from, to, -1, nil)
			f.lastFound = nil
		}
		f.e.refresh()
		switch {
		case n > 0 && within != nil:
			f.status("Replace All: "+plural(n, "occurrence was", "occurrences were")+" replaced in the selection.", false)
		case n > 0:
			f.status("Replace All: "+plural(n, "occurrence was", "occurrences were")+" replaced in the entire file.", false)
		case within != nil:
			f.status("Replace All: no occurrences were replaced in the selection.", false)
		default:
			f.status("Replace All: no occurrences were replaced.", false)
		}
	})
}

func (f *finder) replaceAllOpen() {
	f.stopTyping()
	s := f.search()
	if s == nil {
		return
	}
	rraw, rtext, rerr := f.replacement()
	if rerr != nil {
		f.status(rerr.Error(), true)
		return
	}
	f.remember("find", s.raw)
	if rraw != "" {
		f.remember("replace", rraw)
	}
	docs := append([]*Document(nil), f.e.docs...)
	var total int64
	var changed, skipped, failed []string
	var next func(i int)
	next = func(i int) {
		if i >= len(docs) {
			f.e.refresh()
			text := "Replace All in all opened documents: " + plural(total, "occurrence was", "occurrences were") + " replaced in " + plural(int64(len(changed)), "document", "documents") + "."
			if len(changed) > 0 {
				text += " Nothing was saved: the changed documents show as unsaved, and Undo takes back each one."
			}
			if len(skipped) > 0 {
				text += " Skipped: " + strings.Join(skipped, ", ") + "."
			}
			if len(failed) > 0 {
				text += " Not replaced: " + strings.Join(failed, ", ") + "."
			}
			f.status(text, len(failed) > 0)
			return
		}
		d := docs[i]
		if b := f.writeBlocked(d); b != "" {
			reason := "read-only"
			if d.Loading {
				reason = "still opening"
			}
			skipped = append(skipped, d.Name()+" ("+reason+")")
			next(i + 1)
			return
		}
		f.replaceIn(d, s, rtext, nil, func(n, _, _ int64, err error) {
			if err != nil {
				failed = append(failed, d.Name()+" ("+strings.TrimSuffix(err.Error(), ".")+")")
			} else if n > 0 {
				total += n
				changed = append(changed, d.Name())
			}
			next(i + 1)
		})
	}
	next(0)
}

// ---- Mark ----

func (f *finder) markAll() {
	f.stopTyping()
	d := f.e.active
	if s := f.readBlocked(d); s != "" {
		f.status(s, true)
		return
	}
	s := f.search()
	if s == nil {
		return
	}
	within, problem := f.area(d)
	if problem != "" {
		f.status(problem, true)
		return
	}
	f.remember("find", s.raw)
	q := s.search
	f.job(d, Request{Kind: "mark", Search: &q, Within: within}, "Marking", func(st JobState, err error) {
		f.release(st.Job)
		if err != nil {
			f.status(err.Error(), true)
			return
		}
		if f.opts.purge {
			delete(f.marks, d)
			if f.opts.bookmark {
				delete(f.bookmarks, d)
			}
		}
		key := func(m markSearch) string { b, _ := json.Marshal([]any{m.search, m.within}); return string(b) }
		mine := key(markSearch{q, within})
		var list []markSearch
		for _, m := range f.marks[d] {
			if key(m) != mine {
				list = append(list, m)
			}
		}
		if st.Count > 0 {
			list = append(list, markSearch{q, within})
		}
		if len(list) > markPatterns {
			list = list[len(list)-markPatterns:]
		}
		if len(list) > 0 {
			f.marks[d] = list
		} else {
			delete(f.marks, d)
		}
		note := ""
		if f.opts.bookmark && len(st.Lines) > 0 {
			seen := map[int64]bool{}
			var merged []int64
			for _, l := range append(append([]int64(nil), f.bookmarks[d]...), st.Lines...) {
				if !seen[l] {
					seen[l] = true
					merged = append(merged, l)
				}
			}
			sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
			if len(merged) > bookmarkMax || st.More {
				if len(merged) > bookmarkMax {
					merged = merged[:bookmarkMax]
				}
				note = " Bookmarked the first " + count(bookmarkMax) + " lines."
			}
			f.bookmarks[d] = merged
		}
		f.markGen++
		delete(f.cache, d)
		where := ""
		if within != nil {
			where = " in the selection"
		}
		f.status("Mark: "+plural(st.Count, "match", "matches")+where+"."+note, false)
	})
}

func (f *finder) clearMarks() {
	d := f.e.active
	if d == nil {
		return
	}
	delete(f.marks, d)
	f.markGen++
	delete(f.cache, d)
	f.status("Marks cleared.", false)
}

func (f *finder) copyMarked() {
	d := f.e.active
	if s := f.readBlocked(d); s != "" {
		f.status(s, true)
		return
	}
	list := f.marks[d]
	if len(list) == 0 {
		f.status("Nothing is marked in this document. Use Mark All first.", true)
		return
	}
	marks := make([]MarkSearch, len(list))
	for i, m := range list {
		marks[i] = MarkSearch{Search: m.search, Within: m.within}
	}
	sep := "\n"
	if d.Format.EOL == "CRLF" {
		sep = "\r\n"
	} else if d.Format.EOL == "CR" {
		sep = "\r"
	}
	f.job(d, Request{Kind: "copy", Marks: marks, Separator: sep}, "Reading marked text", func(st JobState, err error) {
		f.release(st.Job)
		if err != nil {
			f.status(err.Error(), true)
			return
		}
		if st.Count == 0 {
			f.status("No marked text is left in this document.", true)
			return
		}
		if x := f.e.x; x == nil || x.Host == nil || !x.Host.SetClipboardText(st.Text) {
			f.status("The clipboard could not be written.", true)
			return
		}
		f.status("Copied the text of "+plural(st.Count, "mark", "marks")+".", false)
	})
}

// marksIn are the marks of [from, to) of d for painting, and whether they
// are known yet (a repaint follows once they are found).
func (f *finder) marksIn(d *Document, from, to int64) [][2]int64 {
	list := f.marks[d]
	if len(list) == 0 {
		return nil
	}
	key := fmt.Sprintf("%d:%d:%d:%d", d.seq, from, to, f.markGen)
	c := f.cache[d]
	if c != nil && c.key == key {
		return c.ranges
	}
	if c != nil && c.pending == key {
		return c.ranges
	}
	entry := &markCache{pending: key}
	if c != nil {
		entry.ranges = c.ranges
	}
	f.cache[d] = entry
	var ranges [][2]int64
	var next func(i int)
	next = func(i int) {
		if f.cache[d] != entry {
			return
		}
		if i >= len(list) {
			sort.Slice(ranges, func(a, b int) bool { return ranges[a][0] < ranges[b][0] })
			f.cache[d] = &markCache{key: key, ranges: ranges}
			f.e.invalidate()
			return
		}
		m := list[i]
		lo, hi := from, to
		if m.within != nil {
			lo, hi = max(lo, m.within[0]), min(hi, m.within[1])
		}
		if hi < lo {
			next(i + 1)
			return
		}
		q := m.search
		var out struct {
			Hits []Hit `json:"hits"`
		}
		d.call(Request{Action: "find-matches", Search: &q, From: lo, To: hi, Within: m.within}, &out, func(err error) {
			for _, h := range out.Hits {
				ranges = append(ranges, [2]int64{h.From, h.To})
			}
			next(i + 1)
		})
	}
	next(0)
	return entry.ranges
}

// edited keeps bookmarks on their lines and a mark's range on its text
// after an edit of the lines [line, line+removed] that became [line,
// line+inserted] and the range [from, to) that became length units.
func (f *finder) edited(d *Document, line, removed, inserted int64, from, to, length int64) {
	if list := f.bookmarks[d]; len(list) > 0 {
		delta := inserted - removed
		if delta != 0 {
			var out []int64
			for _, v := range list {
				n := v
				if v > line+removed {
					n = v + delta
				} else if v > line+inserted {
					n = line + inserted
				}
				if n >= 0 && (len(out) == 0 || out[len(out)-1] != n) {
					out = append(out, n)
				}
			}
			f.bookmarks[d] = out
		}
	}
	if from < 0 {
		return
	}
	marks := f.marks[d]
	moved := false
	for i, m := range marks {
		if m.within == nil {
			continue
		}
		r := *m.within
		delta := length - (to - from)
		start := r[0]
		switch {
		case r[0] < from || r[0] == from && to > from:
		case r[0] >= to:
			start = r[0] + delta
		default:
			start = from
		}
		end := r[1]
		switch {
		case r[1] <= from:
		case r[1] >= to:
			end = r[1] + delta
		default:
			end = from + length
		}
		marks[i].within = &[2]int64{start, max(start, end)}
		moved = true
	}
	if moved {
		f.markGen++
		delete(f.cache, d)
	}
}

// closed forgets a closed document's marks, bookmarks and results.
func (f *finder) closed(d *Document) {
	delete(f.marks, d)
	delete(f.bookmarks, d)
	delete(f.cache, d)
	if f.scope != nil && f.scope.d == d {
		f.scope = nil
	}
	if f.lastFound != nil && f.lastFound.d == d {
		f.lastFound = nil
	}
	f.results.invalidate()
}

// ---- Bookmarks ----

func (f *finder) toggleBookmark() {
	d := f.e.active
	if d == nil {
		return
	}
	line := d.Caret.Line
	list := append([]int64(nil), f.bookmarks[d]...)
	at := sort.Search(len(list), func(i int) bool { return list[i] >= line })
	if at < len(list) && list[at] == line {
		list = append(list[:at], list[at+1:]...)
		f.e.setMessage("Bookmark removed from line "+count(line+1)+".", false)
	} else {
		if len(list) >= bookmarkMax {
			f.e.setMessage("A document keeps at most "+count(bookmarkMax)+" bookmarks.", true)
			return
		}
		list = append(list, 0)
		copy(list[at+1:], list[at:])
		list[at] = line
		f.e.setMessage("Bookmarked line "+count(line+1)+".", false)
	}
	if len(list) > 0 {
		f.bookmarks[d] = list
	} else {
		delete(f.bookmarks, d)
	}
	f.e.invalidate()
}

func (f *finder) nextBookmark(back bool) {
	d := f.e.active
	list := f.bookmarks[d]
	if d == nil || len(list) == 0 {
		f.e.setMessage("There are no bookmarks in this document. Ctrl+F2 bookmarks the cursor’s line.", false)
		return
	}
	line := d.Caret.Line
	target := int64(-1)
	if back {
		for i := len(list) - 1; i >= 0; i-- {
			if list[i] < line {
				target = list[i]
				break
			}
		}
	} else {
		for _, v := range list {
			if v > line {
				target = v
				break
			}
		}
	}
	wrapped := target < 0
	if wrapped {
		if back {
			target = list[len(list)-1]
		} else {
			target = list[0]
		}
	}
	f.e.goLine(d, target)
	msg := "Bookmark on line " + count(target+1)
	if wrapped && len(list) > 1 {
		msg += " (wrapped around)."
	} else {
		msg += "."
	}
	f.e.setMessage(msg, false)
}

func (f *finder) bookmarked(d *Document, line int64) bool {
	list := f.bookmarks[d]
	i := sort.Search(len(list), func(i int) bool { return list[i] >= line })
	return i < len(list) && list[i] == line
}

// ---- The window ----

func (f *finder) shown() bool { return !f.win.Hidden }

// open shows the window on a tab, with the selection (one line, at most
// 1,024 characters) as Find what.
func (f *finder) open(tab string) {
	d := f.e.active
	wasHidden := f.win.Hidden
	f.win.Hidden = false
	f.stopTyping()
	if d != nil && d == f.e.active {
		if a, b := f.selection(d); b > a && b-a <= 1024 {
			if text, ok := f.e.view.pageText(a, b); ok && !strings.Contains(text, "\n") {
				f.win.query.field.SetValue(text)
			}
		}
	}
	f.setTab(tab, true)
	if wasHidden {
		f.statusEcho("", false, false)
	}
	f.loadHistory()
	f.explainCaret(false)
	f.e.relayout()
}

func (f *finder) close() {
	if f.win.Hidden {
		return
	}
	f.win.Hidden = true
	f.syncToolbar()
	if x := f.e.x; x != nil && f.e.active != nil {
		f.e.view.focus(x)
	}
	f.e.relayout()
}

// toggle is the toolbar's Find and Replace and Ctrl+F, Ctrl+H, Ctrl+M: the
// one of the tab that shows closes the window.
func (f *finder) toggle(tab string) {
	if f.shown() && f.tab == tab {
		f.close()
		return
	}
	f.open(tab)
}

func (f *finder) setTab(tab string, focus bool) {
	if tab != "find" && tab != "replace" && tab != "mark" {
		tab = "find"
	}
	f.tab = tab
	f.win.sync()
	f.syncToolbar()
	if focus {
		f.win.query.field.SelectAll()
		f.e.focusIn(f.win.query.field)
	}
	f.e.relayout()
}

func (f *finder) syncToolbar() {
	for id, label := range map[string]string{"find": "Find", "replace": "Replace"} {
		b := f.e.buttons[id]
		if b == nil {
			continue
		}
		on := f.shown() && f.tab == id
		b.Selected = on
		key := "Ctrl+F"
		if id == "replace" {
			key = "Ctrl+H"
		}
		if on {
			b.Tooltip = "Close the Find window (" + key + ")"
		} else {
			b.Tooltip = "Open the Find window on " + label + " (" + key + ")"
		}
	}
	f.e.invalidate()
}

// avoidMatch moves the window out of the way when it covers the match it
// just showed, as Notepad++'s Find dialog does.
func (f *finder) avoidMatch() {
	if !f.shown() || f.e.x == nil {
		return
	}
	m, ok := f.e.view.selectionRect(f.e.x)
	if !ok {
		return
	}
	w := f.win.Bounds
	if m.Right() <= w.X || m.X >= w.Right() || m.Bottom() <= w.Y || m.Y >= w.Bottom() {
		return
	}
	area := f.e.body.Bounds
	box := f.e.Bounds
	left := area.Right() - w.W - 12
	if (m.X+m.Right())/2 > (area.X+area.Right())/2 {
		left = area.X + 12
	}
	top := w.Y
	if !(m.Right() <= left || m.X >= left+w.W) {
		if m.Bottom()+12+w.H <= area.Bottom() {
			top = m.Bottom() + 12
		} else {
			top = math.Max(area.Y, m.Y-12-w.H)
		}
	}
	f.pos = &ui.Point{X: left - box.X, Y: top - box.Y}
	f.e.relayout()
}

// place is the window's rectangle in the editor.
func (f *finder) place(x *ui.Ctx, box ui.Rect) ui.Rect {
	w := math.Min(findWindowW, box.W-8)
	h := f.win.Measure(x, ui.Size{W: w, H: box.H}).H
	h = math.Min(h, box.H-8)
	if f.pos == nil {
		area := f.e.body.Bounds
		f.pos = &ui.Point{X: area.Right() - box.X - w - 28, Y: area.Y - box.Y + 34}
	}
	f.pos.X = math.Max(4, math.Min(f.pos.X, box.W-w-4))
	f.pos.Y = math.Max(4, math.Min(f.pos.Y, box.H-math.Min(h, box.H-8)-4))
	return ui.Rect{X: box.X + f.pos.X, Y: box.Y + f.pos.Y, W: w, H: h}
}

// useQuick fills the fields and the Search Mode from a quick search.
func (f *finder) useQuick(q quickSearch) {
	f.win.query.field.SetValue(q.Find)
	if q.Replace != nil {
		f.win.replace.field.SetValue(*q.Replace)
	}
	f.opts.mode, f.opts.dotAll, f.opts.word, f.opts.matchCase = q.Mode, false, false, q.MatchCase
	if q.Replace != nil && f.tab != "replace" {
		f.setTab("replace", false)
	} else if q.Replace == nil && f.tab == "replace" {
		f.setTab("find", false)
	}
	f.win.sync()
	f.explainCaret(true)
	if q.Replace != nil {
		f.statusEcho(q.Label+": press Replace All to change every match (Ctrl+Z undoes it), or Replace for one at a time.", false, false)
	} else {
		f.statusEcho(q.Label+": press Find Next, Count, Find All or Mark All.", false, false)
	}
	f.e.focusIn(f.win.query.field)
}

func (f *finder) swap(kind string) {
	q, r := f.win.query.field, f.win.replace.field
	switch kind {
	case "to-replace":
		r.SetValue(q.Value)
	case "to-find":
		q.SetValue(r.Value)
	default:
		a, b := q.Value, r.Value
		q.SetValue(b)
		r.SetValue(a)
	}
	f.e.invalidate()
}

// selectionChanged turns In selection off when nothing is selected.
func (f *finder) selectionChanged() {
	if f.win == nil {
		return
	}
	d := f.e.active
	var a, b int64
	if d != nil {
		a, b = f.selection(d)
	}
	keep := f.scope != nil && d != nil && f.scope.d == d && f.lastFound != nil && a == f.lastFound.from && b == f.lastFound.to
	disabled := !(b > a) && !keep
	f.win.inSelection.Disabled = disabled
	if disabled && f.opts.inSelection {
		f.opts.inSelection = false
		f.win.inSelection.Checked = false
	}
}

// explainCaret is the line under Find what: what the token at the cursor
// means, or what is wrong with the pattern. Hidden in Normal mode.
func (f *finder) explainCaret(changed bool) {
	line := f.win.explain
	if f.opts.mode == "normal" {
		line.Hidden = true
		f.problem = nil
		return
	}
	line.Hidden = false
	field := "find"
	if f.lastField == "replace" && f.tab == "replace" {
		field = "replace"
	}
	in := f.win.query.field
	if field == "replace" {
		in = f.win.replace.field
	}
	text := in.Value
	if changed && field == "find" {
		f.checkPattern()
	}
	line.Tone = ui.ToneMuted
	if p := f.problem; field == "find" && p != nil && p.text == text {
		line.Text = "Problem at character " + count(int64(p.at+1)) + ": " + p.error
		line.Tone = ui.ToneBad
		return
	}
	if f.opts.mode == "extended" {
		if _, err := decodeExtended(text); err != nil {
			line.Text = err.Error()
			line.Tone = ui.ToneBad
			return
		}
	}
	meaning := explain(text, in.Caret(), f.opts.mode, field)
	switch {
	case meaning != "":
		line.Text = meaning
	case field == "replace":
		line.Text = "Replace with: what each match becomes."
	default:
		line.Text = "Type a pattern; the meaning of each part shows here."
	}
}

// checkPattern asks the engine whether it can use the regular expression.
func (f *finder) checkPattern() {
	if f.checkCancel != nil {
		f.checkCancel()
		f.checkCancel = nil
	}
	text := f.win.query.field.Value
	f.checkTicket++
	ticket := f.checkTicket
	if f.opts.mode != "regex" || text == "" {
		f.problem = nil
		return
	}
	run := func() {
		go func() {
			var out struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
				At    int    `json:"at"`
			}
			err := f.e.backend.Find(context.Background(), FindRequest{Action: "check", Search: &Search{Query: text, Regex: true}}, &out)
			f.e.post(func() {
				if err != nil || ticket != f.checkTicket {
					return
				}
				if out.OK {
					f.problem = nil
				} else {
					f.problem = &patternProblem{text: text, error: out.Error, at: out.At}
				}
				f.explainCaret(false)
				f.e.invalidate()
			})
		}()
	}
	if x := f.e.x; x != nil && x.Host != nil {
		f.checkCancel = x.Host.After(180*time.Millisecond, run)
	}
}

// fieldChanged follows typing in Find what or Replace with.
func (f *finder) fieldChanged(field string) {
	f.lastField = field
	f.explainCaret(true)
	if field == "find" {
		f.typed()
	}
}

// action runs one of the window's buttons.
func (f *finder) action(name string) {
	switch name {
	case "next":
		f.findNext(f.opts.backward, nil)
	case "count":
		f.countMatches()
	case "all-current":
		f.results.findAll(false)
	case "all-open":
		f.results.findAll(true)
	case "replace-one":
		f.replaceOne()
	case "replace-all":
		f.replaceAll()
	case "replace-open":
		f.replaceAllOpen()
	case "mark":
		f.markAll()
	case "clear-marks":
		f.clearMarks()
	case "copy-marks":
		f.copyMarked()
	}
}

// key handles the Find window's shortcuts from anywhere in the editor;
// true means the editor should not handle the key itself.
func (f *finder) key(x *ui.Ctx, ev *ui.Event) bool {
	ctrl := ev.Ctrl()
	switch {
	case ctrl && !ev.Shift() && !ev.Alt() && (ev.Key == 'F' || ev.Key == 'H' || ev.Key == 'M'):
		f.toggle(map[ui.Key]string{'F': "find", 'H': "replace", 'M': "mark"}[ev.Key])
		return true
	case ev.Key == ui.KeyF3 && !ctrl && !ev.Alt():
		if f.win.query.field.Value == "" {
			f.open("find")
			return true
		}
		f.findNext(ev.Shift(), nil)
		return true
	case ev.Key == ui.KeyF2 && ctrl && !ev.Alt() && !ev.Shift():
		f.toggleBookmark()
		return true
	case ev.Key == ui.KeyF2 && !ctrl && !ev.Alt():
		f.nextBookmark(ev.Shift())
		return true
	}
	return false
}
