package terminal

// Serial line controls and settings of the Active session bar
// (renderTerminalSerialControls, toggleTerminalSerialLine,
// sendTerminalSerialBreak, updateTerminalRemoteLineEnding), Clear
// scrollback and Export transcript (terminalTranscript).

import (
	"context"
	"os"
	"regexp"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/term"
)

// serialLines are the requested DTR and RTS (nil unknown) and the flow
// control the session was opened with ("" unknown after a restore).
type serialLines struct {
	dtr, rts   *bool
	flow       string
	busy       string
	note, err  string
	lineChange int
}

type serialBar struct {
	controls, settings *ui.Box
	dtr, rts, brk      *btn
	note               *ui.Label
	echo               *check
	ending, width      *ui.Select
}

func (w *Workspace) buildSerial() []ui.Widget {
	sb := &w.serialUI
	sb.dtr = actionBtn("DTR: Unknown", "", kindGhost, func() { w.toggleSerialLine("dtr") })
	sb.rts = actionBtn("RTS: Unknown", "", kindGhost, func() { w.toggleSerialLine("rts") })
	sb.brk = actionBtn("Send break", "", kindGhost, func() { w.serialBreak() })
	sb.brk.Tooltip = "Request a 250 ms break pulse. The engine clears break after 1 second if needed."
	sb.note = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	sb.controls = ui.HBox(6, ui.Text("Requested lines", 11, ui.WeightSemibold, ui.ToneMuted), sb.dtr, sb.rts, sb.brk, sb.note)
	sb.controls.Wrap, sb.controls.Align = true, ui.AlignCenter
	sb.controls.Hidden = true
	sb.echo = newCheck("Local echo", false, func(v bool) { w.serialSetting(func(c *Config) { c.LocalEcho = v }) })
	sb.ending = ui.NewSelect([]ui.Option{{Value: "crlf", Text: "CR + LF"}, {Value: "cr", Text: "CR"}, {Value: "lf", Text: "LF"}}, "crlf", func(v string) {
		w.serialSetting(func(c *Config) { c.LineEnding = v })
		w.remoteLineEnding(w.current())
	})
	sb.ending.Small, sb.ending.Label = true, "Enter sends"
	sb.width = ui.NewSelect([]ui.Option{{Value: "80", Text: "80 columns (most devices)"}, {Value: "132", Text: "132 columns"}, {Value: "fit", Text: "Fit window"}}, "80", func(v string) {
		w.serialSetting(func(c *Config) { c.SerialWidth = v })
		if s := w.current(); s != nil {
			w.refit(s)
		}
	})
	sb.width.Small, sb.width.Label = true, "Line width"
	sb.width.Tooltip = "A serial console cannot tell the device how wide this window is. Most devices assume 80 columns and rewrite long lines at that width, so a wider terminal shows them garbled."
	lbl := func(s string) *ui.Label { return ui.Text(s, 11, ui.WeightNormal, ui.ToneMuted) }
	sb.settings = ui.HBox(6, sb.echo, lbl("Enter sends"), sb.ending, lbl("Line width"), sb.width)
	sb.settings.Wrap, sb.settings.Align = true, ui.AlignCenter
	sb.settings.Hidden = true
	return []ui.Widget{sb.controls, sb.settings}
}

// refit applies a changed line width at once.
func (w *Workspace) refit(s *session) {
	cols, rows := s.view.Emu.Size()
	if sz, ok := w.stageSize(); ok {
		cols, rows = sz[0], sz[1]
	}
	s.lastSize = [2]int{}
	w.resized(s.info.ID, cols, rows)
}

func (w *Workspace) serialSetting(fn func(c *Config)) {
	s := w.current()
	if s == nil || s.info.Type != "serial" {
		return
	}
	fn(&s.cfg)
	_ = w.store().Set("terminalConnection", s.cfg)
	w.syncSerial()
}

func (w *Workspace) remoteLineEnding(s *session) {
	if s == nil || s.info.Type != "serial" || s.info.State != "connected" {
		return
	}
	sl := w.serialOf(s)
	sl.lineChange++
	change, id, ending := sl.lineChange, s.info.ID, s.cfg.LineEnding
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.api.LineEnding(context.Background(), id, ending)
	}, func(_ struct{}, err error) {
		if sl.lineChange != change || w.sessions[id] != s {
			return
		}
		if err == nil {
			s.info.LineEnding = ending
			return
		}
		if s.info.LineEnding != "" {
			s.cfg.LineEnding = s.info.LineEnding
			_ = w.store().Set("terminalConnection", s.cfg)
		}
		w.syncSerial()
		w.toast("Could not update the serial line ending: " + err.Error())
	})
}

func (w *Workspace) serialOf(s *session) *serialLines {
	if s.serial == nil {
		s.serial = &serialLines{}
	}
	return s.serial
}

// openedSerial records the lines a new serial connection requested.
func openedSerial(s *session, c Config) {
	if c.Type != "serial" {
		return
	}
	on := true
	sl := &serialLines{dtr: &on, flow: c.FlowControl}
	if c.FlowControl != "rtscts" {
		rts := true
		sl.rts = &rts
	}
	s.serial = sl
}

func (w *Workspace) serialReady(s *session) bool {
	return s != nil && w.sessions[s.info.ID] == s && s.info.Type == "serial" && s.info.State == "connected" && w.serialOf(s).busy == ""
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func (w *Workspace) toggleSerialLine(key string) {
	s := w.current()
	if !w.serialReady(s) {
		return
	}
	sl := w.serialOf(s)
	if key == "rts" && (sl.flow == "" || sl.flow == "rtscts") {
		return
	}
	ptr := &sl.dtr
	if key == "rts" {
		ptr = &sl.rts
	}
	value := *ptr == nil || !**ptr
	label := strings.ToUpper(key)
	sl.busy, sl.err, sl.note = key, "", "Requesting "+label+" "+onOff(value)+"..."
	w.syncSerial()
	id := s.info.ID
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.api.Control(context.Background(), id, map[string]any{key: value})
	}, func(_ struct{}, err error) {
		sl.busy = ""
		if err == nil {
			*ptr = boolp(value)
			sl.note = label + " " + onOff(value) + " requested."
		} else {
			*ptr = nil
			sl.note = "The last " + label + " request was not confirmed."
			sl.err = "Serial " + label + " request was not confirmed: " + err.Error()
			w.toast(serialName(s) + ": " + sl.err)
		}
		w.syncSerial()
		w.sync()
	})
}

func serialName(s *session) string {
	for _, v := range []string{s.info.SerialPort, s.info.Label} {
		if v != "" {
			return v
		}
	}
	return "Serial session"
}

// serialBreak requests a 250 ms break pulse, then clears it.
func (w *Workspace) serialBreak() {
	s := w.current()
	if !w.serialReady(s) {
		return
	}
	sl := w.serialOf(s)
	sl.busy, sl.err, sl.note = "break", "", "Requesting a short break pulse..."
	w.syncSerial()
	id := s.info.ID
	type result struct{ start, clear error }
	app.Go(w.shell, func() (result, error) {
		var r result
		r.start = w.api.Control(context.Background(), id, map[string]any{"break": true})
		if r.start == nil {
			w.shell.Post(func() { sl.note = "Break requested. Clearing after 250 ms..."; w.syncSerial() })
			time.Sleep(250 * time.Millisecond)
		}
		r.clear = w.api.Control(context.Background(), id, map[string]any{"break": false})
		return r, nil
	}, func(r result, _ error) {
		sl.busy = ""
		if r.start != nil || r.clear != nil {
			var parts []string
			if r.start != nil {
				parts = append(parts, "Break request was not confirmed: "+r.start.Error())
			}
			if r.clear != nil {
				parts = append(parts, "Break clear was not confirmed: "+r.clear.Error())
			}
			sl.err = strings.Join(parts, " ")
			sl.note = "Break clear requested."
			if r.clear != nil {
				sl.note = "The engine also attempts to clear break after 1 second."
			}
			w.toast(serialName(s) + ": " + sl.err)
		} else {
			sl.note = "250 ms break pulse requested."
		}
		w.syncSerial()
		w.sync()
	})
}

func (w *Workspace) syncSerial() {
	sb := &w.serialUI
	if sb.controls == nil {
		return
	}
	s := w.current()
	serial := s != nil && s.info.Type == "serial"
	sb.controls.Hidden, sb.settings.Hidden = !serial, !serial
	if !serial {
		return
	}
	sl := w.serialOf(s)
	connected := s.info.State == "connected"
	busy := sl.busy != ""
	for _, k := range []struct {
		key   string
		b     *btn
		value *bool
	}{{"dtr", sb.dtr, sl.dtr}, {"rts", sb.rts, sl.rts}} {
		managed := k.key == "rts" && sl.flow == "rtscts"
		unknownFlow := k.key == "rts" && sl.flow == ""
		state := "Unknown"
		switch {
		case managed:
			state = "Driver managed"
		case unknownFlow:
			state = "Unavailable"
		case k.value != nil:
			state = map[bool]string{true: "On", false: "Off"}[*k.value]
		}
		k.b.Text = strings.ToUpper(k.key) + ": " + state
		k.b.Label = k.b.Text
		k.b.Disabled = !connected || busy || managed || unknownFlow
		k.b.Selected = k.value != nil && *k.value && !managed && !unknownFlow
		switch {
		case managed:
			k.b.Tooltip = "RTS is controlled by RTS/CTS flow control."
		case unknownFlow:
			k.b.Tooltip = "This restored session did not report its flow-control setting. Reconnect to enable manual RTS."
		default:
			next := "on"
			if k.value != nil && *k.value {
				next = "off"
			}
			k.b.Tooltip = "Request " + strings.ToUpper(k.key) + " " + next + ". This shows the requested setting, not a measurement of the physical line."
		}
	}
	sb.brk.Disabled = !connected || busy
	sb.brk.Text = "Send break"
	if sl.busy == "break" {
		sb.brk.Text = "Sending break..."
	}
	note := sl.note
	if note == "" {
		switch sl.flow {
		case "rtscts":
			note = "RTS is managed by RTS/CTS. DTR shows its requested setting."
		case "":
			note = "Previous line requests are unknown after restoring this session. Reconnect for manual RTS."
		default:
			note = "DTR and RTS show requested settings, not physical measurements."
		}
	}
	sb.note.Text = note
	sb.echo.Checked = s.cfg.LocalEcho
	sb.ending.Value = s.cfg.LineEnding
	sb.width.Value = s.cfg.SerialWidth
}

// clearScrollback is Clear scrollback: the console and its output blocks.
func (w *Workspace) clearScrollback() {
	s := w.current()
	if s == nil {
		return
	}
	s.out.clear()
	s.view.Emu.ClearScrollback()
	s.view.ClearSelection()
	s.view.ScrollToBottom()
	w.shell.Toast("Terminal scrollback cleared.", "")
	w.syncConsole()
}

// bufferText is terminalBufferText: wrapped rows joined, trailing blank
// lines dropped.
func bufferText(n int, line func(int) *term.Line) string {
	var lines []string
	for i := 0; i < n; i++ {
		l := line(i)
		if l.Wrapped && len(lines) > 0 {
			lines[len(lines)-1] += l.String()
		} else {
			lines = append(lines, l.String())
		}
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

// transcript is terminalTranscript.
func transcript(s *session, now time.Time) string {
	conn := s.info.Label
	for _, v := range []string{s.info.Host, s.info.SerialPort, s.info.Type} {
		if conn == "" {
			conn = v
		}
	}
	e := s.view.Emu
	parts := []string{"Network Toolkit terminal transcript", "Exported: " + now.UTC().Format("2006-01-02T15:04:05.000Z"),
		"Connection: " + conn, "Type: " + strings.ToUpper(s.info.Type), "Status: " + StatusLabel(s.info.State), "Retained screen and scrollback only.", ""}
	if e.AltScreen() {
		parts = append(parts, bufferText(e.MainLines(), e.MainLine), "", "Current alternate screen:", "", bufferText(e.Lines(), e.Line))
	} else {
		parts = append(parts, bufferText(e.Lines(), e.Line))
	}
	return strings.Join(parts, "\n")
}

func (w *Workspace) exportTranscript() {
	s := w.current()
	if s == nil {
		return
	}
	now := time.Now()
	text := transcript(s, now)
	name := s.info.Label
	if name == "" {
		name = "Terminal"
	}
	name = unsafeName.ReplaceAllString(name, "_")
	if len(name) > 70 {
		name = name[:70]
	}
	if name == "" {
		name = "Terminal"
	}
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(now.UTC().Format("2006-01-02T15:04:05.000Z"))
	app.SaveFile(w.shell, "Export transcript", "Network_Toolkit_"+name+"_"+stamp+".txt", "Text files", "txt", func(path string) {
		if path == "" {
			return
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			w.toast("Could not save the transcript: " + err.Error())
			return
		}
		w.shell.Toast("Transcript saved.", "success")
	})
}
