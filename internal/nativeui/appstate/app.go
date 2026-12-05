package appstate

import (
	"context"
	"encoding/json"
	"sync"

	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
)

// App is what one window's pages share. Get it with Of.
type App struct {
	Engine *engine.Client
	Post   Poster
	State  *Store
	Jobs   *Jobs
	// System is /api/system (the page's `system`); Status is /api/status.
	System      System
	Status      map[string]json.RawMessage
	systemSubs  []*sub
	systemBusy  bool
	statusReady bool
}

// System is the part of /api/system the pages read. Raw keeps everything.
type System struct {
	Hostname   string         `json:"hostname"`
	OS         string         `json:"os"`
	Arch       string         `json:"arch"`
	Interfaces []Interface    `json:"interfaces"`
	Gateways   []any          `json:"gateways"`
	DNSServers []any          `json:"dnsServers"`
	Warnings   []any          `json:"warnings"`
	Raw        map[string]any `json:"-"`
}

// Interface is one adapter of /api/system.
type Interface struct {
	Index       int            `json:"index"`
	ID          string         `json:"id,omitempty"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	MAC         string         `json:"mac,omitempty"`
	MTU         int            `json:"mtu,omitempty"`
	Up          bool           `json:"up"`
	Loopback    bool           `json:"loopback"`
	Addresses   []string       `json:"addresses"`
	Gateway     any            `json:"gateway,omitempty"`
	Gateways    []any          `json:"gateways,omitempty"`
	DNS         []string       `json:"dns,omitempty"`
	SpeedMbps   float64        `json:"speedMbps,omitempty"`
	Raw         map[string]any `json:"-"`
}

var (
	appsMu sync.Mutex
	apps   = map[*engine.Client]*App{}
)

// Of returns the window's shared state for an engine, making it (and
// starting the settings load and the jobs poll) the first time.
func Of(e *engine.Client, post Poster) *App {
	appsMu.Lock()
	defer appsMu.Unlock()
	if a := apps[e]; a != nil {
		return a
	}
	a := &App{Engine: e, Post: post, State: New(e, post), Jobs: NewJobs(e, post)}
	apps[e] = a
	nativeui.ConfigureColorPicker(ColorPickerConfig(a.State))
	if e != nil {
		a.State.Load(nil)
		a.Jobs.Start()
		a.RefreshSystem(nil)
	}
	return a
}

// SubscribeSystem calls fn after /api/system is read again.
func (a *App) SubscribeSystem(fn func()) func() {
	it := &sub{fn: fn}
	a.systemSubs = append(a.systemSubs, it)
	return func() {
		for i, x := range a.systemSubs {
			if x == it {
				a.systemSubs = append(a.systemSubs[:i:i], a.systemSubs[i+1:]...)
				return
			}
		}
	}
}

// RefreshSystem reads /api/system (and /api/status the first time).
func (a *App) RefreshSystem(done func(error)) {
	if a.systemBusy {
		if done != nil {
			done(nil)
		}
		return
	}
	a.systemBusy = true
	first := !a.statusReady
	go func() {
		var raw json.RawMessage
		err := a.Engine.Get(context.Background(), "/api/system", &raw)
		var status map[string]json.RawMessage
		if first {
			_ = a.Engine.Get(context.Background(), "/api/status", &status)
		}
		a.Post(func() {
			a.systemBusy = false
			if err == nil {
				a.System = ParseSystem(raw)
			}
			if status != nil {
				a.Status, a.statusReady = status, true
			}
			for _, it := range append([]*sub(nil), a.systemSubs...) {
				it.fn()
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

// ParseSystem reads /api/system's answer leniently (a member of another
// type is skipped, never the whole answer), keeping every member in Raw.
func ParseSystem(raw json.RawMessage) System {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	s := System{Raw: m}
	s.Hostname, _ = m["hostname"].(string)
	s.OS, _ = m["os"].(string)
	s.Arch, _ = m["arch"].(string)
	s.Gateways, _ = m["gateways"].([]any)
	s.DNSServers, _ = m["dnsServers"].([]any)
	s.Warnings, _ = m["warnings"].([]any)
	list, _ := m["interfaces"].([]any)
	for _, item := range list {
		r, ok := item.(map[string]any)
		if !ok {
			continue
		}
		it := Interface{Raw: r}
		if v, ok := r["index"].(float64); ok {
			it.Index = int(v)
		}
		it.ID, _ = r["id"].(string)
		it.Name, _ = r["name"].(string)
		it.Description, _ = r["description"].(string)
		it.MAC, _ = r["mac"].(string)
		if v, ok := r["mtu"].(float64); ok {
			it.MTU = int(v)
		}
		it.Up, _ = r["up"].(bool)
		it.Loopback, _ = r["loopback"].(bool)
		it.Addresses = stringList(r["addresses"])
		it.Gateway = r["gateway"]
		it.Gateways, _ = r["gateways"].([]any)
		it.DNS = stringList(r["dns"])
		it.SpeedMbps, _ = r["speedMbps"].(float64)
		s.Interfaces = append(s.Interfaces, it)
	}
	return s
}

func stringList(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ColorPickerConfig keeps the colour picker's recent and saved colours in
// the colorPickerPreferences key (shared live, as the page's
// NetworkToolkitColorPicker.configure does).
func ColorPickerConfig(s *Store) nativeui.ColorPickerConfig {
	return nativeui.ColorPickerConfig{
		GetPrefs: func() nativeui.ColorPrefs {
			var p nativeui.ColorPrefs
			s.Get("colorPickerPreferences", &p)
			return nativeui.NormalizeColorPrefs(p)
		},
		SetPrefs: func(p nativeui.ColorPrefs) error {
			return s.Set("colorPickerPreferences", nativeui.NormalizeColorPrefs(p))
		},
	}
}
