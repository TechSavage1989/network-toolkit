// Package appstate holds what every native page shares: the app's saved
// settings (the page's `state`, loaded from and saved to /api/state with the
// shared-data rules of web/assets/shared-data.js) and the diagnostics list
// (/api/jobs). Everything here runs on the window thread; engine calls run in
// goroutines and come back through the poster the store was made with.
package appstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"networktoolkit/internal/nativeui/engine"
)

// Poster runs fn on the window thread (app.Shell.Post).
type Poster func(fn func())

// Live keys are refreshed while a window runs when another app of the same
// data folder changes them; AtStart keys are read when the window starts.
// Together they are the engine's sharedDataKeys (LIVE and AT_START in
// web/assets/shared-data.js); store_test.go keeps the three lists equal.
var Live = []string{
	"terminalProfiles", "terminalRecent", "terminalSavedManualOrder", "terminalPromptNames",
	"ftpProfiles", "ftpRecent", "sftpRecent", "sftpVerifiedHostKeys",
	"theme", "accentColor", "uiScale", "colorPickerPreferences", "diagnosticColors",
	"terminalAppearance", "terminalSyntax", "terminalHighlight", "terminalBehavior",
	"terminalInteraction", "terminalFontSize", "terminalMacroConfirmation",
	"terminalActiveActionsPosition", "terminalSidebarSide", "terminalSessionConfirmDelete",
	"terminalConfirmClose", "terminalConfirmReconnectAll", "terminalConfirmDisconnectAll",
	"terminalConfirmCloseAll", "editorPreferences",
}

var AtStart = []string{
	"resultTimePreferences", "editorFilesPreferences", "transferExplorerSettings", "profiles",
	"savedResultFilters", "tftpProfiles", "tftpRecent", "transferServerSettings", "tableColumns",
	"testTabOrder", "overviewLayout", "graphPlotPreferences", "packetMapSettings",
	"interfaceMode",
}

func shared() []string { return append(append([]string(nil), Live...), AtStart...) }

// SavedLimits is the largest number of entries the user can add to a saved
// list (MaxSaved in the engine's table). A saved list is never shortened: it
// is loaded and saved whole, and a full list refuses another entry (Full).
var SavedLimits = map[string]int{"terminalProfiles": 200, "ftpProfiles": 200, "profiles": 200, "tftpProfiles": 100}

var listNames = map[string]string{
	"terminalProfiles": "saved sessions", "ftpProfiles": "saved FTP connections",
	"profiles": "saved targets", "tftpProfiles": "saved TFTP profiles",
}

// Full says, in the page's words, why a saved list with count entries cannot
// take another one; "" when it can.
func Full(key string, count int) string {
	limit := SavedLimits[key]
	if limit == 0 || count < limit {
		return ""
	}
	return "The list of " + listNames[key] + " is full (" + itoa(limit) + "). Remove one you no longer need before adding another."
}

// untouched is what shared-data.js's normalize({}) gives for each shared key:
// a value nobody saved yet that a page merely filled with this default is not
// a change the user made, so no _sharedBase entry is sent for it.
var untouched = map[string]string{
	"terminalProfiles": `[]`, "terminalRecent": `[]`, "terminalSavedManualOrder": `false`,
	"terminalPromptNames": `[]`, "ftpProfiles": `[]`, "ftpRecent": `[]`, "sftpRecent": `[]`,
	"sftpVerifiedHostKeys": `{}`, "theme": `"dark"`, "uiScale": `"auto"`, "interfaceMode": `"native"`, "accentColor": `""`,
	"terminalHighlight": `true`, "terminalFontSize": `13`, "terminalMacroConfirmation": `"always"`,
	"terminalActiveActionsPosition": `"top"`, "terminalSidebarSide": `"right"`,
	"terminalSessionConfirmDelete": `true`, "terminalConfirmClose": `true`,
	"terminalConfirmReconnectAll": `true`, "terminalConfirmDisconnectAll": `true`,
	"terminalConfirmCloseAll": `true`, "editorPreferences": `{}`,
}

// Store is the window's settings.
type Store struct {
	engine *engine.Client
	post   Poster
	// after runs fn on the window thread after d; tests replace it.
	after func(d time.Duration, fn func()) (cancel func())

	values   map[string]json.RawMessage
	loaded   bool
	baseline map[string]string // shared key -> JSON text last agreed with the engine
	pending  []map[string]string
	revision string // shared-data revision

	changes, saved int // change counter and the counter of the last good save
	saveCancel     func()
	saving         bool
	again          bool
	retry          time.Duration
	retryCancel    func()
	permanent      bool
	saves          int

	subs   map[string][]*sub
	nextID int

	// OnProblem is told when a save fails ("" once one succeeds) and about
	// entries a full list refused; the window shows it as the page's toast.
	OnProblem func(message string, isError bool)
	// Busy reports that the user is in a dialog or typing in a way a refresh
	// from another app would disturb (shared-data.js busy()).
	Busy func(keys []string) bool

	pollStop func()
}

type sub struct {
	id int
	fn func()
}

// New makes a store for an engine. post is the shell's Post.
func New(e *engine.Client, post Poster) *Store {
	s := &Store{engine: e, post: post, values: map[string]json.RawMessage{}, subs: map[string][]*sub{}}
	s.after = func(d time.Duration, fn func()) func() {
		t := time.AfterFunc(d, func() { s.post(fn) })
		return func() { t.Stop() }
	}
	return s
}

// Loaded reports that the settings were read. Until then nothing is saved:
// a save before the load would replace the user's settings with defaults.
func (s *Store) Loaded() bool { return s.loaded }

// Load reads the settings once; done runs on the window thread.
func (s *Store) Load(done func(error)) {
	go func() {
		var raw map[string]json.RawMessage
		err := s.engine.Get(context.Background(), "/api/state", &raw)
		s.post(func() {
			if err == nil {
				s.accept(raw)
				s.startPolling()
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

// accept takes the settings the engine served as the starting point.
func (s *Store) accept(raw map[string]json.RawMessage) {
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}
	s.values = raw
	s.loaded = true
	s.baseline = map[string]string{}
	for _, k := range shared() {
		if v, ok := raw[k]; ok {
			s.baseline[k] = compact(v)
		}
	}
	s.pending = nil
	for k := range s.subs {
		s.notify(k)
	}
}

func compact(v json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, v) != nil {
		return string(v)
	}
	return b.String()
}

// Raw returns a key's JSON (nil when absent).
func (s *Store) Raw(key string) json.RawMessage { return s.values[key] }

// Has reports whether the settings hold key.
func (s *Store) Has(key string) bool { _, ok := s.values[key]; return ok }

// Get decodes key into out and reports whether it was present and decodable.
func (s *Store) Get(key string, out any) bool {
	v, ok := s.values[key]
	if !ok || len(v) == 0 || string(v) == "null" {
		return false
	}
	return json.Unmarshal(v, out) == nil
}

// String, Bool, Int and Float read a scalar key with a default for a value
// that is missing or of another type.
func (s *Store) String(key, def string) string {
	var v string
	if s.Get(key, &v) {
		return v
	}
	return def
}
func (s *Store) Bool(key string, def bool) bool {
	var v bool
	if s.Get(key, &v) {
		return v
	}
	return def
}
func (s *Store) Float(key string, def float64) float64 {
	var v float64
	if s.Get(key, &v) {
		return v
	}
	return def
}
func (s *Store) Int(key string, def int) int {
	v := s.Float(key, float64(def))
	if v != float64(int(v)) {
		return def
	}
	return int(v)
}

// Set stores v under key, tells subscribers and schedules a save. Setting
// the value already held does nothing.
func (s *Store) Set(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if old, ok := s.values[key]; ok && compact(old) == string(b) {
		return nil
	}
	s.values[key] = b
	s.notify(key)
	s.Changed()
	return nil
}

// Delete removes key (as the page's `delete state[key]`).
func (s *Store) Delete(key string) {
	if _, ok := s.values[key]; !ok {
		return
	}
	delete(s.values, key)
	s.notify(key)
	s.Changed()
}

// Subscribe calls fn on the window thread after key changes (by this window
// or another app). The returned function stops it.
func (s *Store) Subscribe(key string, fn func()) func() {
	s.nextID++
	it := &sub{id: s.nextID, fn: fn}
	s.subs[key] = append(s.subs[key], it)
	return func() {
		list := s.subs[key]
		for i, x := range list {
			if x == it {
				s.subs[key] = append(list[:i:i], list[i+1:]...)
				return
			}
		}
	}
}

func (s *Store) notify(key string) {
	for _, it := range append([]*sub(nil), s.subs[key]...) {
		it.fn()
	}
}

// Changed schedules a save 550 ms after the last change, as saveState does.
func (s *Store) Changed() {
	s.changes++
	if s.saveCancel != nil {
		s.saveCancel()
	}
	s.saveCancel = s.after(550*time.Millisecond, func() {
		s.saveCancel = nil
		s.Flush(nil)
	})
}

// Dirty reports changes that are not saved yet.
func (s *Store) Dirty() bool { return s.changes != s.saved || s.saveCancel != nil || s.saving }

// outgoing is what a save sends: every setting plus, for each shared key the
// window changed, the value it started from (null for one nobody had saved).
func (s *Store) outgoing() (map[string]json.RawMessage, map[string]string) {
	out := make(map[string]json.RawMessage, len(s.values)+1)
	for k, v := range s.values {
		out[k] = v
	}
	started := map[string]json.RawMessage{}
	sent := map[string]string{}
	for _, k := range shared() {
		now := "null"
		if v, ok := s.values[k]; ok {
			now = compact(v)
		}
		sent[k] = now
		before, known := s.baseline[k]
		if known && now == before {
			continue
		}
		if !known {
			if now == "null" || now == untouched[k] {
				continue
			}
			started[k] = json.RawMessage("null")
			continue
		}
		started[k] = json.RawMessage(before)
	}
	b, _ := json.Marshal(started)
	out["_sharedBase"] = b
	return out, sent
}

type saveAnswer struct {
	SharedData *struct {
		Revision string                     `json:"revision"`
		Values   map[string]json.RawMessage `json:"values"`
		Refused  map[string]json.RawMessage `json:"refused"`
	} `json:"sharedData"`
}

// Flush saves now; done (may be nil) gets the result on the window thread.
// Saves run one at a time; a change during a save is saved after it.
func (s *Store) Flush(done func(error)) {
	if s.saveCancel != nil {
		s.saveCancel()
		s.saveCancel = nil
	}
	if !s.loaded {
		err := errors.New("Saved settings have not loaded. Reopen the app before saving changes; existing saved settings are unchanged.")
		if done != nil {
			done(err)
		}
		return
	}
	if s.saving {
		s.again = true
		if done != nil {
			done(nil)
		}
		return
	}
	body, sent := s.outgoing()
	at := s.changes
	s.saving = true
	s.saves++
	s.pending = append(s.pending, sent)
	go func() {
		var ans saveAnswer
		err := s.engine.Do(context.Background(), "PUT", "/api/state", body, &ans)
		s.post(func() {
			s.saving = false
			if err != nil {
				if len(s.pending) > 0 {
					s.pending = s.pending[1:]
				}
				s.failed(err)
			} else {
				s.succeeded(at, &ans)
			}
			if done != nil {
				done(err)
			}
			if s.again {
				s.again = false
				s.Flush(nil)
			}
		})
	}()
}

func (s *Store) succeeded(at int, ans *saveAnswer) {
	if len(s.pending) > 0 {
		for k, v := range s.pending[0] {
			s.baseline[k] = v
		}
		s.pending = s.pending[1:]
	}
	if at > s.saved {
		s.saved = at
	}
	if s.retryCancel != nil {
		s.retryCancel()
		s.retryCancel = nil
	}
	if s.retry != 0 || s.permanent {
		s.retry, s.permanent = 0, false
		s.problem("", false)
	}
	sd := ans.SharedData
	if sd == nil {
		return
	}
	if len(sd.Refused) > 0 {
		s.notSaved(sd.Refused)
	}
	if sd.Values == nil {
		s.revision = sd.Revision
		return
	}
	// The engine merged in something this window did not have.
	if s.changes != at || s.saveCancel != nil || len(s.pending) > 0 {
		return
	}
	if s.applyLive(sd.Values) {
		s.revision = sd.Revision
	}
}

// failed handles a refused save: retried after 1 s, then twice as long each
// time, at most every 30 s; a save that can never succeed as it is (4xx
// other than 409, or a display-name record that needs a reload) is not
// retried and the user's next change is saved as usual.
func (s *Store) failed(err error) {
	var e *engine.Error
	permanent := errors.As(err, &e) && (e.Code == "settings-reload-required" || (e.Status >= 400 && e.Status < 500 && e.Status != 409))
	msg := "Settings could not be saved: " + err.Error()
	if permanent {
		s.permanent = true
		s.problem(msg+" Your last changes are not saved.", true)
		return
	}
	if s.retry == 0 {
		s.retry = time.Second
	} else if s.retry *= 2; s.retry > 30*time.Second {
		s.retry = 30 * time.Second
	}
	s.problem(msg+" The app keeps trying.", true)
	if s.retryCancel != nil {
		s.retryCancel()
	}
	s.retryCancel = s.after(s.retry, func() {
		s.retryCancel = nil
		s.Flush(nil)
	})
}

func (s *Store) problem(msg string, isErr bool) {
	if s.OnProblem != nil {
		s.OnProblem(msg, isErr)
	}
}

// notSaved removes entries a full list refused (another app filled it at
// the same moment), from the window's list and from the agreed value, and
// says which ones, as shared-data.js notSaved does.
func (s *Store) notSaved(refused map[string]json.RawMessage) {
	keys := make([]string, 0, len(SavedLimits))
	for k := range SavedLimits {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	for _, k := range keys {
		var rows []map[string]any
		if json.Unmarshal(refused[k], &rows) != nil {
			continue
		}
		var gone []map[string]any
		for _, r := range rows {
			if _, ok := r["id"].(string); ok {
				gone = append(gone, r)
			}
		}
		if len(gone) == 0 {
			continue
		}
		without := func(raw json.RawMessage) json.RawMessage {
			var list []json.RawMessage
			if json.Unmarshal(raw, &list) != nil {
				return raw
			}
			for _, r := range gone {
				for i := len(list) - 1; i >= 0; i-- {
					var item struct {
						ID string `json:"id"`
					}
					if json.Unmarshal(list[i], &item) == nil && item.ID == r["id"] {
						list = append(list[:i:i], list[i+1:]...)
						break
					}
				}
			}
			b, _ := json.Marshal(list)
			return b
		}
		if v, ok := s.values[k]; ok {
			s.values[k] = without(v)
		}
		if b, ok := s.baseline[k]; ok {
			s.baseline[k] = compact(without(json.RawMessage(b)))
		}
		names := ""
		for i, r := range gone {
			if i > 0 {
				names += ", "
			}
			n, _ := r["name"].(string)
			if len([]rune(n)) > 100 {
				n = string([]rune(n)[:100])
			}
			names += `"` + n + `"`
		}
		lines = append(lines, names+" was not saved: the list of "+listNames[k]+" is full ("+itoa(SavedLimits[k])+") because another Network Toolkit app added entries at the same time. Remove one you no longer need, then save it again.")
		s.notify(k)
	}
	if len(lines) > 0 {
		msg := lines[0]
		for _, l := range lines[1:] {
			msg += " " + l
		}
		s.problem(msg, true)
	}
}

// applyLive puts values another app saved into the window. It reports false
// when the user is busy, so the next poll offers them again.
func (s *Store) applyLive(values map[string]json.RawMessage) bool {
	var changed []string
	for _, k := range Live {
		v, ok := values[k]
		if !ok {
			continue
		}
		cur := "null"
		if have, ok := s.values[k]; ok {
			cur = compact(have)
		}
		if compact(v) != cur {
			changed = append(changed, k)
		}
	}
	if len(changed) > 0 && s.Busy != nil && s.Busy(changed) {
		return false
	}
	for _, k := range changed {
		s.values[k] = values[k]
	}
	for _, k := range Live {
		if v, ok := s.values[k]; ok {
			s.baseline[k] = compact(v)
		}
	}
	for _, k := range changed {
		s.notify(k)
	}
	return true
}

// startPolling asks every 2.5 s whether another app changed a live setting.
func (s *Store) startPolling() {
	if s.pollStop != nil {
		return
	}
	stopped := false
	var tick func()
	tick = func() {
		if stopped {
			return
		}
		s.pollOnce(func() {
			if !stopped {
				s.pollStop = s.after(2500*time.Millisecond, tick)
			}
		})
	}
	s.pollStop = s.after(2500*time.Millisecond, tick)
	stop := s.pollStop
	s.pollStop = func() { stopped = true; stop() }
}

// Stop ends the shared-data poll (window closing).
func (s *Store) Stop() {
	if s.pollStop != nil {
		s.pollStop()
	}
}

func (s *Store) pollOnce(next func()) {
	asked := s.saves
	rev := s.revision
	go func() {
		var res struct {
			Revision string                     `json:"revision"`
			Values   map[string]json.RawMessage `json:"values"`
		}
		err := s.engine.Get(context.Background(), "/api/shared-data?revision="+queryEscape(rev), &res)
		s.post(func() {
			defer next()
			if err != nil || res.Revision == "" || asked != s.saves {
				return
			}
			if res.Values == nil {
				s.revision = res.Revision
				return
			}
			if s.Dirty() || len(s.pending) > 0 {
				return
			}
			if s.applyLive(res.Values) {
				s.revision = res.Revision
			}
		})
	}()
}
