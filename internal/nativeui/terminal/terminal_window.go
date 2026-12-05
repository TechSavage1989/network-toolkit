package terminal

// Opening the Terminal from other pages (connectDeviceTerminal and
// openSeparateTerminal in index.html): a prefilled connection form here, or
// a separate terminal window. Neither connects: the user reviews the form.

import (
	"context"
	"encoding/json"
	"time"

	"networktoolkit/internal/nativeui/app"
)

func init() {
	app.OpenTerminalConnect = openTerminalConnect
	app.OpenTerminalWindow = func(s *app.Shell, r app.TerminalRequest) {
		w := workspaces[s]
		cfg := requestConfig(w, r)
		if w == nil {
			postSeparate(s, &cfg)
			return
		}
		w.openSeparate(&cfg)
	}
}

// requestConfig is openTerminalConnect's draft: the last connection's
// settings with the device's type, host and port.
func requestConfig(w *Workspace, r app.TerminalRequest) Config {
	raw := json.RawMessage(`{}`)
	if w != nil {
		if v := w.store().Raw("terminalConnection"); len(v) > 0 {
			raw = v
		}
	}
	c := SafeConfig(raw)
	c.CredentialID = ""
	c.Type, c.Host, c.Port = r.Type, r.Host, r.Port
	c.SSHCompatibility = r.SSHCompatibility
	if c.SSHCompatibility == "" {
		c.SSHCompatibility = "auto"
	}
	c.SSHAutoContinueNotices = r.AutoContinueNotices
	return c.Normalize()
}

func openTerminalConnect(s *app.Shell, r app.TerminalRequest) {
	s.Show("terminal")
	w := workspaces[s]
	if w == nil {
		return
	}
	cfg := requestConfig(w, r)
	open := func() { w.openConnect("", &cfg) }
	if w.x == nil {
		// The page shows at its next layout.
		w.pendingOpen = open
		return
	}
	open()
}

// windowAvailable is status.terminalWindowAvailable.
func (w *Workspace) windowAvailable() bool {
	var ok bool
	if raw, has := w.app.Status["terminalWindowAvailable"]; has {
		_ = json.Unmarshal(raw, &ok)
	}
	return ok && w.shell.Engine != nil
}

// openSeparate is openSeparateTerminal: an empty terminal window, or one
// whose connection form is prefilled with cfg.
func (w *Workspace) openSeparate(cfg *Config) {
	if !w.windowAvailable() {
		w.toast("Separate terminal windows are available in the Windows application.")
		return
	}
	if w.windowBusy {
		return
	}
	w.windowBusy = true
	postSeparate(w.shell, cfg, func() { w.windowBusy = false })
}

func postSeparate(s *app.Shell, cfg *Config, done ...func()) {
	if s.Engine == nil {
		return
	}
	body := map[string]any{}
	if cfg != nil {
		c := *cfg
		c.CredentialID = ""
		body["config"] = c
	}
	app.Go(s, func() (struct{}, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return struct{}{}, s.Engine.Post(ctx, "/api/terminal-window", body, nil)
	}, func(_ struct{}, err error) {
		for _, fn := range done {
			fn()
		}
		switch {
		case err != nil:
			s.Toast("Could not open the terminal window: "+err.Error(), "error")
		case cfg != nil:
			s.Toast("Terminal window opened. Review the connection there.", "success")
		default:
			s.Toast("Terminal window opened.", "success")
		}
	})
}
