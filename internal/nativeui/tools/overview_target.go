package tools

import (
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// overviewTarget is #targetForm as the Overview shows it (.targetbar): the
// current target with Save current target, "Enter to run" and Run device
// check, then the shared source interface. The Overview's tool is the
// device check (activeTool() is 'quick' there).
type overviewTarget struct {
	e      *env
	w      *ui.Box
	input  *ui.TextField
	run    *xbtn
	config *diagConfig
}

func newOverviewTarget(e *env) *overviewTarget {
	o := &overviewTarget{e: e}
	const tool = "quick"
	def := diagTools[tool]
	o.config = &diagConfig{p: &diagPage{e: e, tool: tool, def: def}, idleHint: true}
	o.input = ui.NewTextField(orText(def.Target, "Hostname or IP address"), func(v string) { e.setCurrentTarget(tool, v) })
	o.input.Mono, o.input.FontSize, o.input.Height, o.input.Clear = true, 13, 40, true
	o.input.Label = "Current target"
	o.input.SetValue(e.currentTarget(tool))
	o.input.OnEnter = o.start
	field := ui.VBox(5, fieldLabel("Current target", 11), o.input)
	field.Align, field.Grow = ui.AlignStretch, 1
	save := newXbtn("", "bookmark", "iconbtn", 13, 6, 40, func() { e.saveCurrentTarget(tool) })
	save.IconOnly, save.IconSz, save.MinW = true, 16, 40
	save.Label = "Save current target"
	hint := &ui.Label{Text: "Enter to run", Size: 11, Tone: ui.ToneFaint}
	hintBox := ui.VBox(0, hint)
	hintBox.Style.Padding = ui.Insets{Bottom: 12}
	o.run = newXbtn(orText(def.Run, "Run device check"), "play", "primary", 13, 16, 40, o.start)
	o.run.Gap = 8
	entry := ui.HBox(10, field, save, hintBox, o.run)
	entry.Align = ui.AlignEnd
	o.w = ui.VBox(16, entry, o.config.sourceControl())
	o.w.Align = ui.AlignStretch
	o.w.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(14, 16), Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	e.app.State.Subscribe("target", o.sync)
	e.app.State.Subscribe("diagnosticSource", o.config.syncSource)
	e.app.SubscribeSystem(o.config.syncSource)
	e.app.Jobs.Subscribe(o.sync)
	return o
}

func (o *overviewTarget) sync() {
	if v := o.e.currentTarget("quick"); v != o.input.Value && !focused(o.input) {
		o.input.SetValue(v)
	}
	o.run.Disabled = o.running() != nil
}

func (o *overviewTarget) running() *appstate.Job {
	for _, j := range o.e.app.Jobs.List() {
		if j.Tool == "quick" && j.Running() {
			return j
		}
	}
	return nil
}

// start is startJob() on the Overview: the device check, then the Device
// check page shows it (navigate('quick')).
func (o *overviewTarget) start() {
	e := o.e
	const tool = "quick"
	if !e.app.Jobs.Online() {
		e.toast("Open the portable executable to run live diagnostics.", "error")
		return
	}
	if o.running() != nil {
		e.toast("This diagnostic is already running.", "")
		return
	}
	target := strings.TrimSpace(e.currentTarget(tool))
	if target == "" {
		e.toast("Enter a target first.", "error")
		o.focus()
		return
	}
	if msg := e.sourceValidation(tool, false); msg != "" {
		e.toast(msg, "error")
		return
	}
	if _, err := parseSubnet(target); err == nil {
		e.toast("This test checks one device. Use Network discovery to scan a network or address range.", "error")
		o.focus()
		return
	}
	opts := e.toolOptions(tool)
	for _, f := range diagTools[tool].fields() {
		switch f.Type {
		case "number":
			v, ok := toNumber(opts[f.ID])
			if !ok || v != math.Trunc(v) || v < f.Min || v > f.Max {
				e.toast(f.Name+" must be a whole number from "+jsNumber(f.Min)+" to "+jsNumber(f.Max)+".", "error")
				return
			}
			opts[f.ID] = v
		case "select":
			if _, isNum := f.Value.(float64); isNum {
				v, _ := toNumber(opts[f.ID])
				opts[f.ID] = v
			}
		}
	}
	o.run.Disabled = true
	e.app.Jobs.Create(tool, target, opts, func(j *appstate.Job, err error) {
		o.run.Disabled = false
		if err != nil {
			e.toast(err.Error(), "error")
			return
		}
		selectedJob[tool] = j.ID
		e.navigate(tool)
	})
}

func (o *overviewTarget) focus() {
	if lastCtx != nil {
		lastCtx.Focus(o.input)
	}
}
