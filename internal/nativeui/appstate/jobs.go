package appstate

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"networktoolkit/internal/nativeui/engine"
)

// Event is one line of a diagnostic's log (model.Event).
type Event struct {
	Time    string          `json:"time"`
	Level   string          `json:"level"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Result is a finished diagnostic's result (model.Result).
type Result struct {
	Time    string          `json:"time,omitempty"`
	Summary string          `json:"summary"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Job is one diagnostic as the engine reports it. Brief entries (from the
// list) carry no events or result data until Full has read them.
type Job struct {
	ID            string         `json:"id"`
	Tool          string         `json:"tool"`
	Target        string         `json:"target"`
	Options       map[string]any `json:"options,omitempty"`
	Status        string         `json:"status"`
	Started       string         `json:"started"`
	Finished      string         `json:"finished,omitempty"`
	Error         string         `json:"error,omitempty"`
	EventSequence int            `json:"eventSequence,omitempty"`
	Events        []Event        `json:"events,omitempty"`
	Result        *Result        `json:"result,omitempty"`

	// From the brief list.
	EventCount int    `json:"eventCount,omitempty"`
	Summary    string `json:"summary,omitempty"`

	briefVersion, fullVersion string
}

// Running reports a job that is running or queued.
func (j *Job) Running() bool { return j != nil && (j.Status == "running" || j.Status == "queued") }

// SummaryText is the result summary, from the full job or the brief list.
func (j *Job) SummaryText() string {
	if j.Result != nil && j.Result.Summary != "" {
		return j.Result.Summary
	}
	return j.Summary
}

func (j *Job) brief() string {
	return j.Status + "\x00" + strconv.Itoa(j.EventCount) + "\x00" + strconv.Itoa(j.EventSequence) + "\x00" + j.Finished + "\x00" + j.Error + "\x00" + j.Summary
}
func (j *Job) full() string {
	s := ""
	if j.Result != nil {
		s = j.Result.Summary
	}
	return j.Status + "\x00" + strconv.Itoa(len(j.Events)) + "\x00" + strconv.Itoa(j.EventSequence) + "\x00" + j.Finished + "\x00" + j.Error + "\x00" + s
}

// Jobs is the window's diagnostics list, polled as pollJobs does: every
// 600 ms while one runs, every 2.2 s otherwise.
type Jobs struct {
	engine *engine.Client
	post   Poster
	after  func(d time.Duration, fn func()) func()

	list    []*Job
	online  bool
	polling bool
	stop    func()
	stopped bool
	sig     string
	subs    []*sub
	nextID  int
	pending map[string][]func(*Job, error)
	// Watched jobs are kept complete (events and result), as the page does
	// for the selected job of the shown tool.
	watched map[string]int
}

// NewJobs makes the list; call Start to begin polling.
func NewJobs(e *engine.Client, post Poster) *Jobs {
	j := &Jobs{engine: e, post: post, pending: map[string][]func(*Job, error){}, watched: map[string]int{}}
	j.after = func(d time.Duration, fn func()) func() {
		t := time.AfterFunc(d, func() { j.post(fn) })
		return func() { t.Stop() }
	}
	return j
}

// List returns the jobs, newest first as the engine orders them.
func (j *Jobs) List() []*Job { return j.list }

// Online reports that the last poll reached the engine.
func (j *Jobs) Online() bool { return j.online }

// Get returns a job by id.
func (j *Jobs) Get(id string) *Job {
	for _, x := range j.list {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// Latest returns the newest job of a tool.
func (j *Jobs) Latest(tool string) *Job {
	for _, x := range j.list {
		if x.Tool == tool {
			return x
		}
	}
	return nil
}

// RunningCount is the number of running or queued jobs.
func (j *Jobs) RunningCount() int {
	n := 0
	for _, x := range j.list {
		if x.Running() {
			n++
		}
	}
	return n
}

// Subscribe calls fn after the list or a watched job changes.
func (j *Jobs) Subscribe(fn func()) func() {
	j.nextID++
	it := &sub{id: j.nextID, fn: fn}
	j.subs = append(j.subs, it)
	return func() {
		for i, x := range j.subs {
			if x == it {
				j.subs = append(j.subs[:i:i], j.subs[i+1:]...)
				return
			}
		}
	}
}

func (j *Jobs) changed() {
	for _, it := range append([]*sub(nil), j.subs...) {
		it.fn()
	}
}

// Watch keeps a job's full record fresh while it is shown; the returned
// function stops watching.
func (j *Jobs) Watch(id string) func() {
	j.watched[id]++
	j.Full(id, false, nil)
	done := false
	return func() {
		if done {
			return
		}
		done = true
		if j.watched[id]--; j.watched[id] <= 0 {
			delete(j.watched, id)
		}
	}
}

// Start begins polling.
func (j *Jobs) Start() {
	if j.stop != nil || j.stopped {
		return
	}
	j.schedule(0)
}

// Stop ends polling (window closing).
func (j *Jobs) Stop() {
	j.stopped = true
	if j.stop != nil {
		j.stop()
		j.stop = nil
	}
}

func (j *Jobs) schedule(d time.Duration) {
	if j.stopped {
		return
	}
	if j.stop != nil {
		j.stop()
	}
	j.stop = j.after(d, func() {
		j.stop = nil
		j.Poll(func() {
			d := 2200 * time.Millisecond
			if j.RunningCount() > 0 {
				d = 600 * time.Millisecond
			}
			j.schedule(d)
		})
	})
}

// PollSoon polls now and keeps the schedule.
func (j *Jobs) PollSoon() { j.schedule(0) }

// Poll reads the brief list once; next (may be nil) runs after it.
func (j *Jobs) Poll(next func()) {
	if j.polling {
		if next != nil {
			next()
		}
		return
	}
	j.polling = true
	go func() {
		var brief []*Job
		err := j.engine.Get(context.Background(), "/api/jobs?brief=1", &brief)
		j.post(func() {
			j.polling = false
			defer func() {
				if next != nil {
					next()
				}
			}()
			if err != nil {
				if j.online {
					j.online = false
					j.changed()
				}
				return
			}
			was := j.online
			j.online = true
			old := map[string]*Job{}
			for _, x := range j.list {
				old[x.ID] = x
			}
			sig := ""
			list := make([]*Job, 0, len(brief))
			for _, b := range brief {
				if b == nil || b.ID == "" {
					continue
				}
				b.briefVersion = b.brief()
				sig += b.ID + "\x01" + b.briefVersion + "\x02"
				if p := old[b.ID]; p != nil {
					b.Options, b.Events, b.fullVersion = p.Options, p.Events, p.fullVersion
					if p.Result != nil {
						r := *p.Result
						b.Result = &r
					}
				}
				if b.Summary != "" {
					if b.Result == nil {
						b.Result = &Result{}
					}
					b.Result.Summary = b.Summary
				}
				list = append(list, b)
			}
			j.list = list
			for id := range j.watched {
				if x := j.Get(id); x != nil && x.fullVersion != x.briefVersion {
					j.Full(id, false, nil)
				}
			}
			if !was || sig != j.sig {
				j.sig = sig
				j.changed()
			}
		})
	}()
}

// Full reads a job's complete record (events and result) unless the held
// one is current; done (may be nil) runs on the window thread.
func (j *Jobs) Full(id string, force bool, done func(*Job, error)) {
	x := j.Get(id)
	if !force && x != nil && x.fullVersion != "" && x.fullVersion == x.briefVersion {
		if done != nil {
			done(x, nil)
		}
		return
	}
	if waiters, busy := j.pending[id]; busy {
		if done != nil {
			j.pending[id] = append(waiters, done)
		}
		return
	}
	j.pending[id] = nil
	if done != nil {
		j.pending[id] = []func(*Job, error){done}
	}
	go func() {
		var full Job
		err := j.engine.Get(context.Background(), "/api/jobs/"+url.PathEscape(id), &full)
		j.post(func() {
			waiters := j.pending[id]
			delete(j.pending, id)
			var got *Job
			if err == nil {
				for i, x := range j.list {
					if x.ID == id {
						full.briefVersion = full.full()
						full.fullVersion = full.briefVersion
						full.EventCount = len(full.Events)
						if full.Result != nil {
							full.Summary = full.Result.Summary
						}
						j.list[i] = &full
						got = &full
						j.changed()
						break
					}
				}
				if got == nil {
					err = errors.New("Diagnostic not found.")
				}
			}
			for _, w := range waiters {
				w(got, err)
			}
		})
	}()
}

// Start a diagnostic: POST /api/jobs. done runs on the window thread with
// the new job (already at the head of the list).
func (j *Jobs) Create(tool, target string, options map[string]any, done func(*Job, error)) {
	go func() {
		var job Job
		err := j.engine.Post(context.Background(), "/api/jobs", map[string]any{"tool": tool, "target": target, "options": options}, &job)
		j.post(func() {
			if err == nil && job.ID == "" {
				err = errors.New("The app did not return a diagnostic ID.")
			}
			if err != nil {
				done(nil, err)
				return
			}
			job.fullVersion = job.full()
			job.briefVersion = job.fullVersion
			list := []*Job{&job}
			for _, x := range j.list {
				if x.ID != job.ID {
					list = append(list, x)
				}
			}
			j.list = list
			j.changed()
			done(&job, nil)
			j.PollSoon()
		})
	}()
}

// Cancel asks the engine to stop a job.
func (j *Jobs) Cancel(id string, done func(error)) {
	go func() {
		err := j.engine.Post(context.Background(), "/api/jobs/"+url.PathEscape(id)+"/cancel", nil, nil)
		j.post(func() {
			if done != nil {
				done(err)
			}
			j.PollSoon()
		})
	}()
}

// Clear removes finished jobs (DELETE /api/jobs, the Reports page's Clear).
func (j *Jobs) Clear(done func(error)) {
	go func() {
		err := j.engine.Do(context.Background(), "DELETE", "/api/jobs", nil, nil)
		j.post(func() {
			if done != nil {
				done(err)
			}
			j.PollSoon()
		})
	}()
}

func itoa(n int) string { return strconv.Itoa(n) }

func queryEscape(s string) string { return url.QueryEscape(s) }
