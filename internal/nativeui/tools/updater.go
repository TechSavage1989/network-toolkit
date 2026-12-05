package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// The updater is app-updater.js: the same /api/updates/ routes, the same
// consent steps (a review before Download, a second confirmation before
// Install and restart), checksum verification in the engine, and a scheduler
// that only checks: it never downloads, installs or restarts.

const releasesURL = "https://github.com/TechSavage1989/network-toolkit/releases/latest"

type updateRelease struct {
	Version string `json:"version"`
	Beta    bool   `json:"beta"`
	Notes   string `json:"notes"`
}

type updateProgress struct {
	Phase    string  `json:"phase"`
	Received float64 `json:"received"`
	Total    float64 `json:"total"`
	Version  string  `json:"version"`
}

type updateStatus struct {
	CurrentVersion       string `json:"currentVersion"`
	RestartedAfterUpdate bool   `json:"restartedAfterUpdate"`
	Supported            *bool  `json:"supported"`
	Channel              string `json:"channel"`
	Executable           *struct {
		CurrentPath   string `json:"currentPath"`
		CanonicalPath string `json:"canonicalPath"`
		Warning       string `json:"warning"`
	} `json:"executable"`
	Latest     *updateRelease `json:"latest"`
	HasUpdate  bool           `json:"hasUpdate"`
	CheckAfter float64        `json:"checkAfter"`
	Staged     *struct {
		Version    string `json:"version"`
		Beta       bool   `json:"beta"`
		SHA256     string `json:"sha256"`
		Companions []struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
		} `json:"companions"`
	} `json:"staged"`
	Installing bool            `json:"installing"`
	Restarting bool            `json:"restarting"`
	Progress   *updateProgress `json:"progress"`
	Busy       []string        `json:"busy"`
	Companions *struct {
		Needed   bool `json:"needed"`
		Programs []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"programs"`
	} `json:"companions"`
	CompanionsInstall *struct {
		State     string `json:"state"`
		Automatic bool   `json:"automatic"`
		Reason    string `json:"reason"`
		Shortcuts string `json:"shortcuts"`
		StartMenu string `json:"startMenu"`
	} `json:"companionsInstall"`
}

func (d *updateStatus) unsupported() bool { return d != nil && d.Supported != nil && !*d.Supported }

type updatePrefs struct {
	Enabled   bool    `json:"enabled"`
	Beta      bool    `json:"beta"`
	Dismissed string  `json:"dismissed"`
	Until     float64 `json:"until"`
}

type updater struct {
	e                                 *env
	data                              *updateStatus
	busy                              bool
	err, message, backgroundErr       string
	checkAfter                        float64
	progress                          *updateProgress
	revision                          int
	welcomed, warned, companionsToast bool
	announced                         string
	companionsPoll                    bool
	// scheduler
	timer                             *time.Timer
	generation, failures              int
	lastAttempt, nextAt               time.Time
	lastResult, lastSummary, nextKind string
	running                           bool
	// open dialogs
	downloadDlg, installDlg *ui.Dialog
	dlgResult               *ui.Label
	importPkg, importSums   string
}

var updaters = map[*env]*updater{}

func (e *env) updater() *updater {
	if u := updaters[e]; u != nil {
		return u
	}
	u := &updater{e: e}
	updaters[e] = u
	return u
}

func (u *updater) prefs() updatePrefs {
	p := updatePrefs{Enabled: true}
	var raw map[string]any
	u.e.app.State.Get("appUpdatePreferences", &raw)
	if v, ok := raw["enabled"].(bool); ok {
		p.Enabled = v
	}
	p.Beta, _ = raw["beta"].(bool)
	p.Dismissed, _ = raw["dismissed"].(string)
	p.Until, _ = raw["until"].(float64)
	return p
}

func (u *updater) setPrefs(change func(*updatePrefs)) {
	p := u.prefs()
	change(&p)
	u.e.app.State.Set("appUpdatePreferences", map[string]any{"enabled": p.Enabled, "beta": p.Beta, "dismissed": p.Dismissed, "until": p.Until})
}

func (u *updater) channel() string { return onOff(u.prefs().Beta, "beta", "stable") }

// visible hides a release of another channel than the one chosen now.
func (u *updater) visible() *updateStatus {
	d := u.data
	if d != nil && d.Channel != "" && d.Channel != u.channel() {
		c := *d
		c.Latest, c.HasUpdate = nil, false
		return &c
	}
	return d
}

func nowMS() float64 { return float64(time.Now().UnixMilli()) }

func (u *updater) render() {
	if openSettings != nil && openSettings.e == u.e {
		openSettings.renderUpdates()
	}
	u.renderNotice()
	d := u.data
	if d != nil && d.RestartedAfterUpdate && !u.welcomed {
		u.welcomed = true
		u.e.toast("Now running Network Toolkit "+d.CurrentVersion+". Your saved settings are kept.", "")
	}
	if d != nil && d.Executable != nil && d.Executable.Warning != "" && !u.warned {
		u.warned = true
		u.e.toast("The app is running, but stable filename setup needs attention. Open App settings > Updates.", "error")
	}
	if d != nil && d.CompanionsInstall != nil {
		run := d.CompanionsInstall
		if (run.State == "pending" || run.State == "running") && !u.companionsPoll && !u.busy {
			u.companionsPoll = true
			time.AfterFunc(2*time.Second, func() {
				u.e.shell.Post(func() { u.companionsPoll = false; u.load(true) })
			})
		}
		if run.Automatic && run.State == "added" && !u.companionsToast {
			u.companionsToast = true
			u.e.toast("The separate Text Editor and Terminal programs were added.", "")
		}
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (u *updater) call(method, path string, body any, timeout time.Duration) (*updateStatus, error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var out updateStatus
	var err error
	if method == "GET" {
		err = u.e.app.Engine.Get(ctx, path, &out)
	} else if timeout > 0 {
		err = u.e.app.Engine.Post(ctx, path, body, &out)
	} else {
		// Downloads take as long as they take; read the answer as a stream.
		var rc io.ReadCloser
		rc, err = u.e.app.Engine.Stream(ctx, method, path, body)
		if err == nil {
			defer rc.Close()
			err = json.NewDecoder(rc).Decode(&out)
		}
	}
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("The update or saved-settings request timed out. It will be retried.")
	}
	return &out, err
}

// load reads /api/updates/status; done gets "ok", "retry" or "skip".
func (u *updater) load(background bool, done ...func(string)) {
	finish := func(r string) {
		for _, f := range done {
			f(r)
		}
	}
	if u.busy {
		finish("skip")
		return
	}
	u.revision++
	turn := u.revision
	u.busy = true
	if !background {
		u.err = ""
	}
	u.render()
	app.Go(u.e.shell, func() (*updateStatus, error) { return u.call("GET", "/api/updates/status", nil, 10*time.Second) }, func(d *updateStatus, err error) {
		outcome := "retry"
		if turn == u.revision {
			if err != nil {
				if background {
					u.backgroundErr = "Automatic update status could not be read: " + err.Error()
				} else {
					u.err = "Could not read update status: " + err.Error()
				}
			} else {
				u.data, u.checkAfter, outcome = d, d.CheckAfter, "ok"
			}
			u.busy = false
			u.render()
		}
		finish(outcome)
	})
}

func (u *updater) check(background bool, done func(string)) {
	if u.busy || u.data != nil && u.data.Installing || background && u.data != nil && u.data.CompanionsInstall != nil && u.data.CompanionsInstall.State == "running" {
		done("skip")
		return
	}
	if u.checkAfter > nowMS() {
		if !background {
			u.err = "Update checks are paused until " + formatTime(time.UnixMilli(int64(u.checkAfter)), false, false) + ". Please try again then."
			u.render()
		}
		done("retry")
		return
	}
	u.busy = true
	if !background {
		u.err, u.message = "", "Checking the official release feed…"
	}
	u.render()
	body := map[string]any{}
	if u.channel() == "beta" {
		body["channel"] = "beta"
	}
	app.Go(u.e.shell, func() (*updateStatus, error) { return u.call("POST", "/api/updates/check", body, 25*time.Second) }, func(d *updateStatus, err error) {
		outcome := "retry"
		if err != nil {
			if background {
				u.backgroundErr, u.message = "Automatic update check could not complete: "+err.Error(), ""
			} else {
				u.err, u.message = "Could not check for updates: "+err.Error(), ""
			}
		} else {
			u.data, u.checkAfter, u.backgroundErr, outcome = d, d.CheckAfter, "", "ok"
			if !background {
				if d.HasUpdate && d.Latest != nil {
					u.message = "Update available: " + d.Latest.Version + "."
				} else {
					u.message = "No newer update was found at the last successful check."
				}
				u.setPrefs(func(p *updatePrefs) { p.Dismissed, p.Until = "", 0 })
			} else if d.HasUpdate {
				if it := u.noticeItem(); it != nil && it.key != u.announced {
					u.announced = it.key
					u.e.toast("Network Toolkit "+it.version+" is available. See what’s new in the update notice at the top of the app.", "")
				}
			}
		}
		u.busy = false
		u.render()
		done(outcome)
	})
}

func (u *updater) watchProgress(turn int) func() {
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				st, err := u.call("GET", "/api/updates/status", nil, 10*time.Second)
				if err == nil && st.Progress != nil {
					u.e.shell.Post(func() {
						if turn == u.revision && u.busy {
							u.progress = st.Progress
							u.render()
						}
					})
				}
			}
		}
	}()
	return func() { close(stop) }
}

func (u *updater) download(version string, done func()) {
	d := u.data
	if u.busy || d != nil && d.Installing {
		return
	}
	if d == nil || d.Latest == nil || d.Latest.Version != version || d.Channel != "" && d.Channel != u.channel() {
		u.err = "The available release changed or the update channel changed. Check again before downloading."
		u.render()
		return
	}
	u.revision++
	turn := u.revision
	u.busy, u.err = true, ""
	u.progress = &updateProgress{Phase: "checksums", Version: version}
	u.message = "Downloading and verifying the update. The installed app is unchanged."
	u.render()
	stop := u.watchProgress(turn)
	body := map[string]any{"version": version}
	if u.channel() == "beta" {
		body["channel"] = "beta"
	}
	app.Go(u.e.shell, func() (*updateStatus, error) { return u.call("POST", "/api/updates/download", body, 0) }, func(st *updateStatus, err error) {
		stop()
		if err == nil && st.Staged == nil {
			err = fmt.Errorf("No staged package was returned. Refresh update status before retrying.")
		}
		if err != nil {
			u.progress, u.err, u.message = nil, "The update could not be downloaded: "+err.Error(), ""
		} else {
			u.data = st
			u.progress = &updateProgress{Phase: "ready", Version: version}
			u.message = "Update downloaded, verified and staged. Ready to install when you choose."
		}
		u.busy = false
		u.render()
		if done != nil {
			done()
		}
	})
}

func (u *updater) installBlock() string {
	for _, f := range u.e.shell.InstallBlockers {
		if r := f(); r != "" {
			return r
		}
	}
	return ""
}

func (u *updater) install(version string, done func()) {
	d := u.data
	finish := func() {
		u.busy = false
		u.render()
		if done != nil {
			done()
		}
	}
	if u.busy || d != nil && d.Installing {
		return
	}
	if d == nil || d.Staged == nil || d.Staged.Version != version {
		u.err = "The staged update changed. Refresh update status and try again."
		u.render()
		return
	}
	if d.Staged.Beta && u.channel() != "beta" {
		u.err = "This beta update was staged while beta updates were enabled. Enable beta updates to install it."
		u.render()
		return
	}
	if r := u.installBlock(); r != "" {
		u.err, u.message = r, ""
		u.render()
		return
	}
	u.busy, u.err = true, ""
	u.progress = &updateProgress{Phase: "saving", Version: version}
	u.message = "Saving settings before restart…"
	u.render()
	fail := func(msg string) {
		u.progress, u.err, u.message = nil, msg, ""
		finish()
	}
	u.e.app.State.Flush(func(err error) {
		if err != nil {
			fail("Settings could not be saved. Installation was not started.")
			return
		}
		if r := u.installBlock(); r != "" {
			fail(r)
			return
		}
		app.Go(u.e.shell, func() (*updateStatus, error) { return u.call("GET", "/api/updates/status", nil, 10*time.Second) }, func(cur *updateStatus, err error) {
			if err != nil {
				fail(err.Error())
				return
			}
			u.data = cur
			if r := u.installBlock(); r != "" {
				fail(r)
				return
			}
			if cur.Staged == nil || cur.Staged.Version != version {
				fail("The staged update changed. Refresh update status and try again.")
				return
			}
			if len(cur.Busy) > 0 {
				fail("Finish or stop active operations first: " + strings.Join(cur.Busy, ", "))
				return
			}
			u.progress = &updateProgress{Phase: "installing", Version: version}
			u.message = "Requesting installation. Do not close the app until it restarts."
			u.render()
			if r := u.installBlock(); r != "" {
				fail(r)
				return
			}
			app.Go(u.e.shell, func() (*updateStatus, error) {
				return u.call("POST", "/api/updates/install", map[string]any{"confirm": true, "version": version}, 30*time.Second)
			}, func(res *updateStatus, err error) {
				if err == nil && !res.Restarting {
					err = fmt.Errorf("The app did not confirm a restart. Refresh status before trying again.")
				}
				if err != nil {
					fail(err.Error())
					return
				}
				u.data.Installing = true
				u.progress = &updateProgress{Phase: "restarting", Version: version}
				u.message = "Installation requested. The app will close and restart. Settings are kept."
				u.e.toast("Installing update. The app will close, then reopen. Allow up to 90 seconds.", "")
				finish()
			})
		})
	})
}

func (u *updater) installCompanions(version string) {
	d := u.data
	if u.busy || d != nil && d.Installing || d != nil && d.CompanionsInstall != nil && (d.CompanionsInstall.State == "pending" || d.CompanionsInstall.State == "running") {
		return
	}
	if d == nil || d.Companions == nil || !d.Companions.Needed || d.CurrentVersion != version {
		u.err = "The separate programs are already installed. Refresh update status."
		u.render()
		return
	}
	u.revision++
	turn := u.revision
	u.busy, u.err = true, ""
	u.progress = &updateProgress{Phase: "checksums", Version: version}
	u.message = "Downloading and verifying the separate Text Editor and Terminal programs of this version. The installed app is unchanged until both are verified."
	u.render()
	stop := u.watchProgress(turn)
	app.Go(u.e.shell, func() (*updateStatus, error) {
		return u.call("POST", "/api/updates/companions", map[string]any{"confirm": true, "version": version}, 0)
	}, func(st *updateStatus, err error) {
		stop()
		u.progress = nil
		if err != nil {
			u.err, u.message = "The separate programs were not installed: "+err.Error(), ""
		} else {
			u.data = st
			u.message = "The separate Text Editor and Terminal programs are installed beside Network_Toolkit.exe."
		}
		u.busy = false
		u.render()
	})
}

func (u *updater) importPackage() {
	if u.busy {
		return
	}
	pkg, sums := u.importPkg, u.importSums
	if pkg == "" || sums == "" {
		u.err = "Choose both the portable ZIP and SHA256SUMS from the same official release."
		u.render()
		return
	}
	ps, err1 := os.Stat(pkg)
	ss, err2 := os.Stat(sums)
	if err1 != nil || err2 != nil || !strings.EqualFold(filepath.Ext(pkg), ".zip") || ps.Size() > 128<<20 || ss.Size() > 64<<10 {
		u.err = "Choose a portable ZIP under 128 MiB and a SHA256SUMS file under 64 KiB."
		u.render()
		return
	}
	u.busy, u.err = true, ""
	u.message = "Uploading and verifying the update. The installed app is unchanged."
	u.render()
	app.Go(u.e.shell, func() (*updateStatus, error) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for _, f := range [][2]string{{"package", pkg}, {"checksums", sums}} {
			data, err := os.ReadFile(f[1])
			if err != nil {
				return nil, err
			}
			part, err := w.CreateFormFile(f[0], filepath.Base(f[1]))
			if err != nil {
				return nil, err
			}
			_, _ = part.Write(data)
		}
		_ = w.Close()
		var out updateStatus
		err := u.e.app.Engine.PostRaw(context.Background(), "/api/updates/import", w.FormDataContentType(), &buf, &out)
		return &out, err
	}, func(st *updateStatus, err error) {
		if err == nil && st.Staged == nil {
			err = fmt.Errorf("No staged package was returned. Refresh update status before retrying.")
		}
		if err != nil {
			u.err, u.message = "Update was not imported: "+err.Error(), ""
		} else {
			u.data = st
			u.message = "Update verified and staged. Ready to install when you choose."
		}
		u.busy = false
		u.render()
	})
}

// ---- scheduler (createScheduler): checks only ----

const (
	updateInterval  = 30 * time.Minute
	updateFreshness = 10 * time.Minute
	updateMaxBack   = 6 * time.Hour
)

func (u *updater) retryDelay() time.Duration {
	switch u.failures {
	case 1:
		return 30 * time.Second
	case 2:
		return 2 * time.Minute
	}
	n := u.failures - 3
	if n > 5 {
		n = 5
	}
	d := 15 * time.Minute << n
	if d > updateMaxBack {
		d = updateMaxBack
	}
	return d
}

// autoUpdates lets tests leave the scheduler off.
var autoUpdates = true

// startUpdates starts automatic checks (once per window).
func (e *env) startUpdates() {
	if !autoUpdates {
		return
	}
	u := e.updater()
	if u.generation > 0 {
		return
	}
	u.schedule(0, u.nextGen(), "check")
}

func (u *updater) nextGen() int { u.generation++; return u.generation }

func (u *updater) schedule(delay time.Duration, gen int, kind string) {
	if nb := time.UnixMilli(int64(u.checkAfter)); time.Until(nb) > delay {
		delay = time.Until(nb)
	}
	u.nextAt, u.nextKind = time.Now().Add(delay), kind
	if u.timer != nil {
		u.timer.Stop()
	}
	u.timer = time.AfterFunc(delay, func() { u.e.shell.Post(func() { u.fire(gen) }) })
	u.render()
}

func (u *updater) fire(gen int) {
	if gen != u.generation {
		return
	}
	u.nextAt, u.nextKind = time.Time{}, ""
	after := func(result string) {
		if gen != u.generation {
			return
		}
		u.running = false
		if result != "" {
			u.lastResult, u.lastSummary = result, u.describe(result)
		}
		switch result {
		case "ok":
			u.failures = 0
		case "retry":
			u.failures++
		}
		enabled := u.prefs().Enabled
		switch {
		case !enabled:
			u.schedule(updateMaxBack, gen, "disabled")
		case result == "skip" || result == "":
			u.schedule(15*time.Second, gen, "waiting")
		case result == "retry":
			u.schedule(u.retryDelay(), gen, "retry")
		default:
			u.schedule(updateInterval, gen, "check")
		}
	}
	// Never contact the release feed with default preferences: wait for the
	// saved choice first.
	if !u.e.app.State.Loaded() {
		after("retry")
		return
	}
	if !u.prefs().Enabled || !u.e.app.Jobs.Online() || float64(time.Now().UnixMilli()) < u.checkAfter {
		after("skip")
		return
	}
	u.lastAttempt, u.running = time.Now(), true
	u.render()
	u.load(true, func(r string) {
		if r != "ok" || !u.prefs().Enabled {
			after(onOff(r == "ok", "skip", r))
			return
		}
		if u.data == nil || u.data.Supported == nil || !*u.data.Supported {
			after("ok")
			return
		}
		u.check(true, after)
	})
}

// manualChecked is scheduler.checked: a manual check replaces the pending one.
func (u *updater) manualChecked(result string) {
	if result == "skip" {
		return
	}
	gen := u.nextGen()
	u.running = false
	if result == "ok" {
		u.failures = 0
	} else {
		u.failures++
	}
	switch {
	case !u.prefs().Enabled:
		u.schedule(updateMaxBack, gen, "disabled")
	case result == "ok":
		u.schedule(updateInterval, gen, "check")
	default:
		u.schedule(u.retryDelay(), gen, "retry")
	}
}

func (u *updater) reset() {
	u.failures = 0
	u.running = false
	u.schedule(0, u.nextGen(), "check")
}

// wake is the focus/reconnect check after more than ten minutes away.
func (u *updater) wake() {
	if u.generation == 0 || u.running || !u.prefs().Enabled || u.nextKind == "retry" || float64(time.Now().UnixMilli()) < u.checkAfter {
		return
	}
	if !u.lastAttempt.IsZero() && time.Since(u.lastAttempt) < updateFreshness {
		return
	}
	u.schedule(0, u.generation, "check")
}

func (u *updater) describe(result string) string {
	switch result {
	case "retry":
		return u.backgroundErr
	case "ok":
		if u.data.unsupported() {
			return "Automatic updates are not supported on this platform."
		}
		if u.data != nil && u.data.HasUpdate && u.data.Latest != nil {
			return "Update available: " + u.data.Latest.Version + "."
		}
		return "No newer update was found at the last successful check."
	}
	return ""
}

func (u *updater) automaticText() string {
	stamp := func(t time.Time) string { return formatTime(t, false, false) }
	if !u.prefs().Enabled {
		return "Automatic checks are turned off. You can still check manually."
	}
	if u.generation == 0 {
		return "Automatic checks have not started in this window."
	}
	text := "No automatic update check has run in this window yet."
	if !u.lastAttempt.IsZero() {
		sum := u.lastSummary
		if u.running {
			sum = "Checking…"
		} else if sum == "" {
			sum = map[string]string{"ok": "Check completed.", "retry": "Could not complete the check.", "skip": "Deferred while another update action was busy."}[u.lastResult]
		}
		text = "Last automatic attempt: " + stamp(u.lastAttempt) + ". " + sum
	}
	if !u.nextAt.IsZero() {
		label := "Next automatic check: "
		if u.nextKind == "retry" {
			label = "Next automatic retry: "
		} else if u.nextKind == "waiting" {
			label = "Next readiness check: "
		}
		text += " " + label + stamp(u.nextAt) + "."
	}
	return text
}

// ---- the notice above every page ----

type updateNoticeItem struct{ kind, version, key string }

func (u *updater) noticeItem() *updateNoticeItem {
	d, p := u.visible(), u.prefs()
	if d == nil || d.unsupported() || d.Installing {
		return nil
	}
	if d.Latest != nil && d.Latest.Beta && !p.Beta && d.Staged == nil || d.Staged != nil && d.Staged.Beta && !p.Beta {
		return nil
	}
	it := &updateNoticeItem{kind: "download"}
	if d.Staged != nil {
		it.kind, it.version = "install", d.Staged.Version
	} else if d.HasUpdate && d.Latest != nil {
		it.version = d.Latest.Version
	}
	if it.version == "" {
		return nil
	}
	it.key = it.kind + ":" + it.version
	if p.Dismissed == it.key && p.Until > nowMS() {
		return nil
	}
	return it
}

func (u *updater) renderNotice() {
	it := u.noticeItem()
	if it == nil || !u.e.app.Jobs.Online() {
		u.e.shell.SetNotice(nil)
		return
	}
	text := "Network Toolkit " + it.version + onOff(it.kind == "install", " is downloaded and verified. Save your work before restarting.", " is available. See what’s new before updating.")
	msg := &ui.Label{Text: text, Size: 12, Tone: ui.ToneText, Wrap: true, LineHeight: 1.5}
	msgBox := ui.HBox(0, msg)
	msgBox.Grow = 1
	main := smallBtn(onOff(it.kind == "install", "Install and restart", "See what's new"), "", "primary", func() {
		if it.kind == "install" {
			u.confirmInstall(it.version)
		} else {
			u.reviewDownload(it.version)
		}
	})
	main.Disabled = u.busy
	later := smallBtn("Remind me tomorrow", "", "ghost", func() {
		u.setPrefs(func(p *updatePrefs) { p.Dismissed, p.Until = it.key, nowMS()+24*60*60*1000 })
		u.render()
	})
	row := ui.HBox(6, msgBox, main, later)
	row.Wrap = true
	body := stack(6, row)
	if u.err != "" {
		body.Children = append(body.Children, &ui.Label{Text: u.err, Size: 12, Tone: ui.ToneText, Wrap: true})
	}
	if u.busy && u.message != "" {
		body.Children = append(body.Children, &ui.Label{Text: u.message, Size: 12, Tone: ui.ToneText, Wrap: true})
	}
	if u.busy {
		if p := u.progressWidget(); p != nil {
			body.Children = append(body.Children, p)
		}
	}
	u.e.shell.SetNotice(noticeBox("info", body))
}

// noticeBox is .notice of kind around any content.
func noticeBox(kind string, w ui.Widget) *ui.Box {
	b := stack(0, w)
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		bg, border := (&noticeW{kind: kind}).colors(x)
		return ui.Style{Padding: ui.Sym(11, 13), Background: bg, Border: border, BorderW: 1, Radius: 8}
	}
	return b
}

// ---- progress (progressHTML) ----

var updatePhases = map[string]string{"checksums": "Preparing download", "download": "Downloading update", "verifying": "Verifying update", "staging": "Staging update", "ready": "Update verified and ready", "saving": "Saving settings", "installing": "Preparing installation", "restarting": "Installing and restarting"}

func updateBytes(n float64) string {
	if n < 1048576 {
		return fmt.Sprintf("%.0f KiB", n/1024)
	}
	return fmt.Sprintf("%.1f MiB", n/1048576)
}

func (u *updater) progressWidget() ui.Widget {
	p := u.progress
	if p == nil || updatePhases[p.Phase] == "" {
		return nil
	}
	label := updatePhases[p.Phase]
	received, total := maxf(0, p.Received), maxf(0, p.Total)
	known := p.Phase == "download" && total > 0 && received <= total
	detail := ""
	if p.Phase == "download" {
		if known {
			detail = fmt.Sprintf("%s of %s (%d%%)", updateBytes(received), updateBytes(total), int(received/total*100))
		} else {
			detail = updateBytes(received) + " received"
		}
	}
	frac := -1.0
	if p.Phase == "ready" {
		frac = 1
	} else if known {
		frac = received / total
	}
	head := ui.HBox(6, &ui.Label{Text: label, Size: 12, Tone: ui.ToneText})
	head.Justify = ui.AlignBetween
	if detail != "" {
		head.Children = append(head.Children, &ui.Label{Text: detail, Size: 12, Tone: ui.ToneText})
	}
	start := time.Now()
	animating := false
	bar := &ui.Fixed{Node: ui.Node{FixedH: 8}}
	bar.PaintFn = func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRoundRect(r, 4, x.Theme.Panel2)
		c.StrokeRoundRect(r, 4, 1, x.Theme.Border)
		if frac >= 0 {
			w := r.W * frac
			if w > 0 {
				c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, 4, x.Theme.Accent)
			}
			return
		}
		// Indeterminate: a sliding segment, like <progress> without a value.
		t := float64(time.Since(start).Milliseconds()%1500) / 1500
		seg := r.W * 0.3
		c.FillRoundRect(ui.Rect{X: r.X + (r.W+seg)*t - seg, Y: r.Y, W: seg, H: r.H}, 4, x.Theme.Accent)
		if !animating {
			animating = true
			time.AfterFunc(50*time.Millisecond, func() {
				u.e.shell.Post(func() {
					animating = false
					if lastCtx != nil && u.busy {
						lastCtx.Invalidate()
					}
				})
			})
		}
	}
	kids := []ui.Widget{head, bar}
	if p.Phase == "restarting" {
		kids = append(kids, ui.Text("The installer keeps a progress window open until the updated app starts.", 11, ui.WeightNormal, ui.ToneMuted))
	}
	return marginTop(stack(5, kids...), 8)
}

// ---- release notes (app-update-notes.js) ----

var (
	reNoteBold    = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	reNoteUnder   = regexp.MustCompile(`__([^_\n]+)__`)
	reNoteStrike  = regexp.MustCompile(`~~([^~\n]+)~~`)
	reNoteCode    = regexp.MustCompile("`([^`\n]+)`")
	reNoteFence   = regexp.MustCompile("^(`{3,}|~{3,})")
	reNoteHeading = regexp.MustCompile(`^#{1,6}\s+(.+?)(?:\s+#+)?$`)
	reNoteRule    = regexp.MustCompile(`^(?:-(?:\s*-){2,}|\*(?:\s*\*){2,}|_(?:\s*_){2,}|={3,})$`)
	reNoteBullet  = regexp.MustCompile(`^(?:[-*+•]|\d+[.)])\s+(?:\[[ xX]\]\s+)?(.+)$`)
	reNoteTitle   = regexp.MustCompile(`(?i)^(?:Network Toolkit \d+\.\d+\.\d+|What['’]s new)$`)
	reNoteWhats   = regexp.MustCompile(`(?i)^what['’]s new$`)
	reNoteAdd     = regexp.MustCompile(`(?i)^additional details$`)
	reNoteSpace   = regexp.MustCompile(`\s+`)
)

func notePlain(s string) string {
	for _, re := range []*regexp.Regexp{reNoteBold, reNoteUnder, reNoteStrike, reNoteCode} {
		s = re.ReplaceAllString(s, "$1")
	}
	return s
}

type noteBlock struct{ kind, text string }

// parseReleaseNotes is parse() of app-update-notes.js.
func parseReleaseNotes(notes, version string) (highlights []string, full string) {
	src := strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(notes))
	var bullets, paragraphs []string
	var blocks []noteBlock
	para, fence := "", false
	flush := func() {
		if para != "" {
			paragraphs = append(paragraphs, para)
			blocks = append(blocks, noteBlock{"paragraph", para})
			para = ""
		}
	}
	if src != "" {
		for _, raw := range strings.Split(src, "\n") {
			line := strings.TrimSpace(raw)
			if reNoteFence.MatchString(line) {
				flush()
				fence = !fence
				continue
			}
			if fence {
				blocks = append(blocks, noteBlock{"code", raw})
				continue
			}
			if line == "" {
				flush()
				continue
			}
			if m := reNoteHeading.FindStringSubmatch(line); m != nil {
				flush()
				blocks = append(blocks, noteBlock{"heading", notePlain(m[1])})
				continue
			}
			if reNoteRule.MatchString(line) {
				flush()
				continue
			}
			m := reNoteBullet.FindStringSubmatch(line)
			text := line
			if m != nil {
				text = m[1]
			}
			text = notePlain(text)
			switch {
			case m != nil:
				flush()
				bullets = append(bullets, text)
				blocks = append(blocks, noteBlock{"bullet", text})
			case reNoteTitle.MatchString(text):
				flush()
				blocks = append(blocks, noteBlock{"heading", text})
			default:
				if para != "" {
					para += " "
				}
				para += text
			}
		}
	}
	flush()
	key := func(t string) string { return strings.TrimSpace(reNoteSpace.ReplaceAllString(t, " ")) }
	unique := func(list []string) []string {
		seen := map[string]bool{}
		var out []string
		for _, t := range list {
			if !seen[key(t)] {
				seen[key(t)] = true
				out = append(out, t)
			}
		}
		return out
	}
	join := func(bs []noteBlock) string {
		var parts []string
		for _, b := range bs {
			parts = append(parts, onOff(b.kind == "bullet", "• ", "")+b.text)
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	}
	versionTitle := "network toolkit " + strings.ToLower(strings.TrimSpace(version))
	whats := -1
	for i, b := range blocks {
		if b.kind == "heading" && reNoteWhats.MatchString(key(b.text)) {
			whats = i
			break
		}
	}
	add := -1
	for i, b := range blocks {
		if i > whats && b.kind == "heading" && reNoteAdd.MatchString(key(b.text)) {
			add = i
			break
		}
	}
	if whats >= 0 && add > whats {
		var changes []string
		for _, b := range blocks[whats+1 : add] {
			if b.kind == "bullet" || b.kind == "paragraph" {
				changes = append(changes, b.text)
			}
		}
		highlights = unique(changes)
		shown := map[string]bool{}
		for _, h := range highlights {
			shown[key(h)] = true
		}
		var detail []noteBlock
		for i, b := range blocks {
			if i == whats || i == add {
				continue
			}
			if i < whats && b.kind == "heading" && strings.ToLower(b.text) == versionTitle {
				continue
			}
			if i > whats && i < add && shown[key(b.text)] {
				continue
			}
			detail = append(detail, b)
		}
		return highlights, join(detail)
	}
	src2 := bullets
	if len(src2) == 0 {
		src2 = paragraphs
	}
	highlights = unique(src2)
	if len(highlights) > 4 {
		highlights = highlights[:4]
	}
	shown := map[string]bool{}
	for _, h := range highlights {
		shown[key(h)] = true
	}
	var remaining []noteBlock
	for _, b := range blocks {
		if b.kind == "code" || b.kind == "heading" || !shown[key(b.text)] {
			remaining = append(remaining, b)
		}
	}
	var details []noteBlock
	for i, b := range remaining {
		if b.kind != "heading" || len(highlights) == 0 {
			details = append(details, b)
			continue
		}
		if reNoteWhats.MatchString(b.text) || strings.ToLower(b.text) == versionTitle {
			continue
		}
		for _, r := range remaining[i+1:] {
			if r.kind != "heading" {
				details = append(details, b)
				break
			}
		}
	}
	return highlights, join(details)
}

// releaseNotesCard is .nt-update-notes.
func (u *updater) releaseNotesCard(version string) ui.Widget {
	d := u.visible()
	notes, current := "", ""
	if d != nil {
		current = strings.TrimSpace(d.CurrentVersion)
		if d.Latest != nil && d.Latest.Version == version {
			notes = d.Latest.Notes
		}
	}
	highlights, full := parseReleaseNotes(notes, version)
	next := strings.TrimSpace(version)
	versionPill := func(text string, release bool) ui.Widget {
		l := &ui.Label{Text: text, Size: 11, Tone: ui.ToneMuted}
		if release {
			l.Tone = ui.ToneText
		}
		b := ui.HBox(0, l)
		b.StyleFn = func(x *ui.Ctx) ui.Style {
			s := ui.Style{Padding: ui.Sym(3, 8), Border: x.Theme.Border, BorderW: 1, Radius: 6}
			if release {
				s.Background = x.Theme.AccentBg
			}
			return s
		}
		return b
	}
	versions := ui.HBox(6)
	if current != "" && current != next {
		versions.Children = append(versions.Children, versionPill(current, false), ui.Text("→", 12, ui.WeightNormal, ui.ToneMuted))
	}
	versions.Children = append(versions.Children, versionPill(orText(next, "Upcoming release"), true))
	head := ui.HBox(12, ui.Text("What's new", 12, ui.WeightSemibold, ui.ToneText), versions)
	head.Justify, head.Wrap = ui.AlignBetween, true
	kids := []ui.Widget{head}
	if len(highlights) > 0 {
		list := stack(6)
		for _, h := range highlights {
			dot := ui.Text("•", 12, ui.WeightNormal, ui.ToneText)
			text := &ui.Label{Text: h, Size: 12, Tone: ui.ToneText, Wrap: true, LineHeight: 1.6}
			tb := ui.HBox(0, text)
			tb.Grow = 1
			row := ui.HBox(8, dot, tb)
			row.Align = ui.AlignStart
			list.Children = append(list.Children, row)
		}
		list.Style.Padding = ui.Insets{Top: 10, Left: 4}
		kids = append(kids, list)
	} else {
		kids = append(kids, marginTop(&ui.Label{Text: "Release notes are not available for this update.", Size: 12, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.6}, 9))
	}
	if full != "" {
		body := &ui.Label{Text: full, Size: 12, Tone: ui.ToneText, Wrap: true, LineHeight: 1.65}
		sc := ui.NewScroll(body)
		sc.MaxH = 256
		frame := stack(0, sc)
		frame.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(10, 10), Border: x.Theme.Border, BorderW: 1, Radius: 6, Background: x.Theme.Panel}
		}
		disc := ui.NewDisclosure("Additional details", false, marginTop(frame, 7))
		disc.SummarySize, disc.SummaryWeight, disc.SummaryTone = 11, ui.WeightNormal, ui.ToneAccent
		kids = append(kids, marginTop(disc, 9))
	}
	card := stack(0, kids...)
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 12, Right: 14, Bottom: 12, Left: 16}, Border: x.Theme.Border, BorderW: 1, Radius: 9, Background: x.Theme.Panel2}
	}
	accent := &ui.Fixed{}
	accent.PaintFn = func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRoundRect(ui.Rect{X: card.Bounds.X, Y: card.Bounds.Y, W: 3, H: card.Bounds.H}, 1.5, x.Theme.Accent)
	}
	card.Children = append(card.Children, accent)
	out := stack(0, card)
	out.Style.Padding = ui.Insets{Top: 10, Bottom: 10}
	return out
}

// ---- review dialogs ----

func (u *updater) reviewDownload(version string) {
	d := u.visible()
	if u.busy || d == nil || !d.HasUpdate || d.Latest == nil || d.Latest.Version != version || lastCtx == nil {
		return
	}
	u.dlgResult = &ui.Label{Size: 12, Tone: ui.ToneMuted, Wrap: true}
	progress := stack(0)
	var confirm *ui.Button
	confirm = ui.NewButton("Download update", "", ui.BtnPrimary, func() {
		confirm.Disabled = true
		u.dlgResult.Text = "Downloading and verifying…"
		u.download(version, func() {
			confirm.Disabled = false
			if u.downloadDlg == nil {
				return
			}
			u.dlgResult.Text = orText(u.err, u.message)
			if u.err == "" && u.data != nil && u.data.Staged != nil && u.data.Staged.Version == version {
				u.downloadDlg.Close()
				u.confirmInstall(version)
			}
		})
		u.renderDialogs(progress)
	})
	body := stack(0, u.releaseNotesCard(version),
		helpLine("Download and verify this update now? Your current app stays running. Installation and restart require a separate confirmation."),
		progress, u.dlgResult)
	var dlg *ui.Dialog
	dlg = ui.NewDialog("Update Network Toolkit", body, ui.NewButton("Not now", "", ui.BtnGhost, func() { dlg.Close() }), confirm)
	dlg.Wide = true
	dlg.OnClose = func() {
		if u.downloadDlg == dlg {
			u.downloadDlg = nil
		}
	}
	u.downloadDlg = dlg
	dlg.Show(lastCtx)
}

// renderDialogs keeps a dialog's progress host current while it is open.
func (u *updater) renderDialogs(host *ui.Box) {
	if host == nil {
		return
	}
	host.Children = nil
	if p := u.progressWidget(); p != nil {
		host.Children = []ui.Widget{p}
	}
	if u.busy {
		time.AfterFunc(300*time.Millisecond, func() { u.e.shell.Post(func() { u.renderDialogs(host) }) })
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (u *updater) confirmInstall(version string) {
	if u.busy || u.data == nil || u.data.Staged == nil || u.data.Staged.Version != version || lastCtx == nil {
		return
	}
	errL := &ui.Label{Size: 12, Tone: ui.ToneMuted, Wrap: true}
	progress := stack(0)
	var confirm *ui.Button
	confirm = ui.NewButton("Install and restart", "", ui.BtnPrimary, func() {
		confirm.Disabled = true
		u.install(version, func() {
			errL.Text = orText(u.err, u.message)
			confirm.Disabled = u.data != nil && u.data.Installing
		})
		u.renderDialogs(progress)
	})
	body := stack(0, u.releaseNotesCard(version),
		&ui.Label{Text: "Replace the current app with version " + version + " and restart?", Size: 13, Tone: ui.ToneText, Wrap: true},
		marginTop(notice("warn", "", "", "Save your work before restarting."), 10), progress, errL)
	var dlg *ui.Dialog
	dlg = ui.NewDialog("Install Network Toolkit "+version, body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }), confirm)
	dlg.Wide = true
	dlg.OnClose = func() {
		if u.installDlg == dlg {
			u.installDlg = nil
		}
	}
	u.installDlg = dlg
	dlg.Show(lastCtx)
}

// ---- App settings → Updates (preferenceHTML + html) ----

func (s *settingsDialog) renderUpdates() {
	if s.updates == nil {
		return
	}
	e := s.e
	u := e.updater()
	p := u.prefs()
	d := u.visible()
	online := e.app.Jobs.Online()
	disabled := !online || u.busy || d != nil && d.Installing || d.unsupported()
	loaded := e.app.State.Loaded()
	auto := ui.NewCheckbox("", p.Enabled, func(v bool) {
		u.setPrefs(func(p *updatePrefs) { p.Enabled = v })
		u.reset()
	})
	auto.Label = "Automatically check for updates"
	beta := ui.NewCheckbox("", p.Beta, func(v bool) {
		u.setPrefs(func(p *updatePrefs) { p.Beta, p.Dismissed, p.Until = v, "", 0 })
		u.reset()
	})
	beta.Label = "Allow beta updates"
	auto.Disabled, beta.Disabled = !loaded, !loaded
	kids := []ui.Widget{
		settingRow("Automatic update checks", "Check at startup, every 30 minutes while the app is running, and when you return to the app after 10 minutes away. Manual checks remain available. Temporary failures and service limits may delay checks. Downloads and installation always need your approval. Remind me tomorrow hides that version for 24 hours, including after reopening; App settings stays available.", auto),
		settingRow("Beta updates (opt in)", "Off by default. Check for both stable and prerelease builds. Betas may contain bugs. Download and Install and restart still need your approval. Turning this off resumes stable-only checks; an installed beta stays installed until a newer stable version is available.", beta),
		marginTop(helpLine(u.automaticText()), 6),
		marginTop(h3("Network Toolkit updates"), 14),
	}
	current := e.shell.Version
	if v := e.statusString("version"); v != "" {
		current = v
	}
	if d != nil && d.CurrentVersion != "" {
		current = d.CurrentVersion
	}
	kids = append(kids, marginTop(helpLine("Installed version: "+current), 6))
	if d != nil && d.Executable != nil {
		kids = append(kids, helpLine("Running file: "+d.Executable.CurrentPath))
		if d.Executable.CanonicalPath != "" && d.Executable.CanonicalPath != d.Executable.CurrentPath {
			kids = append(kids, helpLine("Stable executable: "+d.Executable.CanonicalPath+". Pinned shortcuts, shared shortcuts, and shortcuts elsewhere may need to be pointed to Network_Toolkit.exe manually."))
		}
		if d.Executable.Warning != "" {
			kids = append(kids, notice("warn", "", "", d.Executable.Warning))
		}
	}
	kids = append(kids, helpLine("Update channel: "+onOff(p.Beta, "Beta (opted in)", "Stable")+". Check the official public binary-release feed. Downloads are verified before installation; the public main repository provides a binary-only update package. Nothing installs until you confirm."))
	check := smallBtn("Check for updates", "", "primary", func() {
		u.check(false, func(r string) { u.manualChecked(r) })
	})
	rel := smallBtn("Open release notes in browser", "", "ghost", nil)
	rel.OnClick = func() {
		rel.Disabled = true
		app.Go(e.shell, func() (struct{}, error) {
			return struct{}{}, e.app.Engine.Post(context.Background(), "/api/updates/open-releases", map[string]any{}, nil)
		}, func(_ struct{}, err error) {
			rel.Disabled = false
			if err != nil {
				e.toast("Could not open releases: "+err.Error(), "error")
			}
		})
	}
	check.Disabled, rel.Disabled = disabled, disabled
	row := ui.HBox(6, check, rel)
	row.Wrap = true
	kids = append(kids, marginTop(row, 4))
	if d != nil && d.Latest != nil {
		kids = append(kids, marginTop(notice("info", "", "", "Latest release: "+d.Latest.Version+onOff(d.Latest.Beta, " (Beta)", " (Stable)")), 10), u.releaseNotesCard(d.Latest.Version))
		if d.HasUpdate {
			v := d.Latest.Version
			b := smallBtn("Download update", "", "default", func() { u.reviewDownload(v) })
			b.Disabled = disabled
			kids = append(kids, ui.HBox(0, b))
		} else {
			kids = append(kids, helpLine("No newer update was found at the last successful check."))
		}
	}
	// Import a downloaded update instead.
	imp := []ui.Widget{helpLine("Select the binary-only Update.zip and SHA256SUMS from the same official release. No GitHub credentials are needed."), helpLine("Official feed: " + releasesURL)}
	switch {
	case !online:
		imp = append(imp, helpLine("Open the executable to import and install updates."))
	case d.unsupported():
		imp = append(imp, helpLine("In-app installation is supported only by the Windows x64 executable."))
	default:
		pick := func(label, chosen string, filters []app.FileFilter, set func(string)) ui.Widget {
			name := orText(filepath.Base(chosen), "No file chosen")
			if chosen == "" {
				name = "No file chosen"
			}
			b := smallBtn("Choose file…", "", "default", func() {
				e.shell.OpenFile(label, filters, func(path string) {
					if path != "" {
						set(path)
						s.renderUpdates()
					}
				})
			})
			b.Disabled = disabled
			r := ui.HBox(8, b, ui.Text(name, 12, ui.WeightNormal, ui.ToneMuted))
			return formField(label, r, "")
		}
		verify := smallBtn("Verify and stage update", "", "default", func() { u.importPackage() })
		verify.Disabled = disabled
		imp = append(imp, marginTop(stack(10,
			pick("Official binary-only Update ZIP", u.importPkg, []app.FileFilter{{Label: "ZIP archives", Pattern: "*.zip"}}, func(p string) { u.importPkg = p }),
			pick("SHA256SUMS from the same release", u.importSums, []app.FileFilter{{Label: "All files", Pattern: "*.*"}}, func(p string) { u.importSums = p }),
			ui.HBox(0, verify)), 8))
	}
	disc := ui.NewDisclosure("Import a downloaded update instead", false, stack(4, imp...))
	kids = append(kids, marginTop(disc, 10),
		helpLine("SHA-256 checks detect corruption, not publisher identity. Use files only from the official release page. Only the app's programs are replaced (Network_Toolkit.exe and, beside it, the separate Text Editor and Terminal programs); your app data folder is not changed."))
	if st := u.data; st != nil && st.Staged != nil {
		kids = append(kids, marginTop(notice("info", "", "", "Ready to install version "+st.Staged.Version+onOff(st.Staged.Beta, " (Beta)", "")+". Save your work before restarting."), 10),
			helpLine("Executable SHA-256: "+st.Staged.SHA256))
		if len(st.Staged.Companions) > 0 {
			var parts []string
			for _, c := range st.Staged.Companions {
				parts = append(parts, c.Name+" (SHA-256: "+c.SHA256+")")
			}
			kids = append(kids, helpLine("Also installs "+strings.Join(parts, ", ")+"."))
		}
		if st.Staged.Beta && !p.Beta {
			kids = append(kids, helpLine("Enable beta updates to install this staged beta."))
		} else {
			v := st.Staged.Version
			b := newXbtn("Install and restart", "", "primary", 13, 14, 36, func() { u.confirmInstall(v) })
			b.Disabled = disabled
			kids = append(kids, ui.HBox(0, b))
		}
	}
	if d != nil && len(d.Busy) > 0 {
		kids = append(kids, helpLine("Active operations: "+strings.Join(d.Busy, ", ")+". Finish or stop them before installing."))
	}
	kids = append(kids, u.companionsWidgets(disabled)...)
	if pw := u.progressWidget(); pw != nil {
		kids = append(kids, pw)
	}
	if u.message != "" {
		kids = append(kids, helpLine(u.message))
	}
	if u.busy && u.message == "" {
		kids = append(kids, helpLine("Reading update status…"))
	}
	if u.backgroundErr != "" {
		kids = append(kids, helpLine(u.backgroundErr+" Use Check for updates to retry."))
	}
	if u.err != "" {
		kids = append(kids, marginTop(notice("warn", "", "", u.err), 10))
	}
	s.updates.Children = []ui.Widget{stack(4, kids...)}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (u *updater) companionsWidgets(disabled bool) []ui.Widget {
	d := u.data
	if d == nil || d.unsupported() {
		return nil
	}
	c, run := d.Companions, d.CompanionsInstall
	var shortcuts []ui.Widget
	if run != nil && run.State == "added" {
		if run.Shortcuts != "" {
			shortcuts = append(shortcuts, helpLine("The Start menu shortcuts still open them through Network_Toolkit.exe: "+run.Shortcuts))
		} else if run.StartMenu == "next-setup" {
			shortcuts = append(shortcuts, helpLine("The Start menu shortcuts open them through Network_Toolkit.exe until the next Setup points the shortcuts at them."))
		}
	}
	info := func(t string) ui.Widget { return marginTop(notice("info", "", "", t), 10) }
	if run != nil {
		switch {
		case run.State == "pending":
			return []ui.Widget{info("The separate Text Editor and Terminal programs of this version will be added in a moment, in the background.")}
		case run.State == "running":
			return []ui.Widget{info("Adding the separate Text Editor and Terminal programs of this version in the background. Until they are added, Network_Toolkit.exe opens the Text Editor and the Terminal itself.")}
		case run.State == "added" && run.Automatic && (c == nil || !c.Needed):
			return append([]ui.Widget{info("The separate Text Editor and Terminal programs were added.")}, shortcuts...)
		}
	}
	if c == nil || !c.Needed {
		return shortcuts
	}
	var missing []string
	for _, p := range c.Programs {
		if p.State != "current" {
			missing = append(missing, p.Name)
		}
	}
	failed := ""
	if run != nil && run.State == "failed" && run.Automatic {
		failed = " They could not be added automatically: " + orText(run.Reason, "unknown error") + "."
	}
	v := d.CurrentVersion
	b := smallBtn("Install the separate programs", "", "default", func() { u.installCompanions(v) })
	b.Disabled = disabled
	return []ui.Widget{info("The separate Text Editor and Terminal programs of this version are not installed beside Network_Toolkit.exe (" + strings.Join(missing, " and ") + ")." + failed + " Until they are, Network_Toolkit.exe opens the Text Editor and the Terminal itself, as before. They come with this version's update package and are checked against its SHA256SUMS before anything is added."), ui.HBox(0, b)}
}
