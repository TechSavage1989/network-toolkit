package tools

import (
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// Status colors (openDiagnosticColorSettings in index.html): the global
// diagnostic palette. Every change is saved at once, as the page does;
// Close only closes.

var diagColorLabels = map[string]string{"bad": "Error / missing / no reply", "warn": "Warning / partial", "good": "Success", "info": "Information", "latency": "Latency chart line"}

// diagPalettes is diagnosticPalettes, in its order.
var diagPalettes = []struct {
	ID, Label string
	Colors    map[string]string
}{
	{"standard", "Standard", map[string]string{"bad": "#e23e50", "warn": "#e9b53e", "good": "#249a6a", "info": "#267fea", "latency": "#438ef5"}},
	{"pastel", "Pastel", map[string]string{"bad": "#ee9caa", "warn": "#edc786", "good": "#78c6a2", "info": "#9dbde8", "latency": "#b6a4dd"}},
	{"vivid", "Vivid", map[string]string{"bad": "#f05062", "warn": "#fab743", "good": "#26d193", "info": "#34b8e5", "latency": "#7d9bff"}},
	{"muted", "Muted", map[string]string{"bad": "#b86a79", "warn": "#c29e64", "good": "#6baf93", "info": "#6899bb", "latency": "#9389b5"}},
	{"contrast", "High contrast", map[string]string{"bad": "#ff315e", "warn": "#ffcf26", "good": "#00c67c", "info": "#42adff", "latency": "#b37aff"}},
}

// diagColors are the saved colours with an open picker's preview over them.
func (e *env) diagColors() map[string]string {
	c := appstate.DiagnosticColors(e.app.State)
	for k, v := range e.diagPreview {
		c[k] = v
	}
	return c
}

// setDiagColors is changeDiagnosticColor / a palette / Restore defaults.
func (e *env) setDiagColors(c map[string]string) {
	out := map[string]any{}
	for _, k := range appstate.DiagnosticColorKeys {
		out[k] = c[k]
	}
	e.diagPreview = nil
	e.app.State.Set("diagnosticColors", out)
	e.applyAccent("")
}

// diagnosticColors opens Status colors.
func (e *env) diagnosticColors() {
	if lastCtx == nil {
		return
	}
	type line struct {
		btn *ui.ColorButton
		hex *ui.TextField
	}
	lines := map[string]*line{}
	sync := func() {
		c := e.diagColors()
		for k, l := range lines {
			l.btn.SetValue(c[k])
			if lastCtx == nil || !lastCtx.Focused(l.hex) {
				l.hex.SetValue(c[k])
			}
		}
	}
	change := func(name, v string) {
		if !appstate.IsHexColor(v) {
			return
		}
		c := appstate.DiagnosticColors(e.app.State)
		c[name] = strings.ToLower(v)
		e.setDiagColors(c)
		sync()
	}
	var opts = []ui.Option{{Value: "", Text: "Custom palette"}}
	for _, p := range diagPalettes {
		opts = append(opts, ui.Option{Value: p.ID, Text: p.Label})
	}
	var pal *ui.Select
	pal = ui.NewSelect(opts, "", func(v string) {
		for _, p := range diagPalettes {
			if p.ID == v {
				e.setDiagColors(p.Colors)
				sync()
			}
		}
	})
	pal.FixedW = 220
	palRow := ui.HBox(12, ui.Text("Color palette", 12, ui.WeightNormal, ui.ToneText), ui.Spacer(), pal)
	palRow.Align = ui.AlignCenter
	palRow.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(4, 6), Background: x.Theme.Panel2, Radius: 5}
	}
	kids := []ui.Widget{helpLine("Controls result severity and graphs across diagnostics. Choose a complete palette or customize individual colors."), palRow}
	cur := e.diagColors()
	for _, k := range appstate.DiagnosticColorKeys {
		k := k
		label := diagColorLabels[k]
		btn := ui.NewColorButton(cur[k], label+" color", nil)
		btn.Options = ui.ColorPickerOptions{Title: label + " color", DefaultValue: appstate.DiagnosticColorDefaults[k],
			OnPreview: func(hex string, _ bool) {
				e.diagPreview = map[string]string{k: hex}
				e.applyAccent("")
			},
			OnApply: func(hex string, _ bool) { change(k, hex) },
			OnCancel: func(string) {
				e.diagPreview = nil
				e.applyAccent("")
				sync()
			},
		}
		btn.Options.Background = colorHex(lastCtx.Theme.Panel)
		for _, p := range []string{"bad", "warn", "good"} {
			if p != k {
				btn.Options.Semantic = append(btn.Options.Semantic, ui.SemanticColor{Label: diagColorLabels[p], Value: cur[p]})
			}
		}
		hex := ui.NewTextField("", func(v string) {
			if v = strings.TrimSpace(v); appstate.IsHexColor(v) {
				change(k, v)
			}
		})
		hex.Mono, hex.FontSize, hex.Height, hex.FixedW, hex.Clear = true, 11, 30, 84, true
		hex.Label = label + " hex code"
		hex.SetValue(cur[k])
		lines[k] = &line{btn, hex}
		name := &ui.Label{Text: label, Size: 12, Tone: ui.ToneText, Wrap: true}
		head := ui.HBox(10, name, ui.Spacer(), btn)
		head.Align = ui.AlignCenter
		top := ui.HBox(7, head, hex)
		top.Align = ui.AlignCenter
		head.Grow = 1
		sw := ui.HBox(9)
		sw.Wrap = true
		for _, p := range diagPalettes {
			sw.Children = append(sw.Children, diagSwatch(p.Colors[k], func(c string) { change(k, c) }))
		}
		swPad := ui.VBox(0, sw)
		swPad.StyleFn = func(*ui.Ctx) ui.Style { return ui.Style{Padding: ui.Insets{Top: 3}} }
		box := ui.VBox(7, top, swPad)
		box.Align = ui.AlignStretch
		box.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(7, 7), Border: x.Theme.Line, BorderW: 1, Radius: 8}
		}
		kids = append(kids, box)
	}
	body := stack(12, kids...)
	var dlg *ui.Dialog
	reset := ui.NewButton("Restore defaults", "", ui.BtnGhost, func() {
		e.setDiagColors(appstate.DiagnosticColorDefaults)
		sync()
	})
	done := ui.NewButton("Close", "", ui.BtnPrimary, func() { dlg.Close() })
	dlg = ui.NewDialog("Global diagnostic color palette", body, reset, done)
	dlg.Show(lastCtx)
}

// diagSwatch is a .diagnostic-swatches button: 30×21, a 2 px border of
// the colour mixed 40% into the border, an accent outline on hover.
func diagSwatch(c string, pick func(string)) ui.Widget {
	col := ui.Hex(c)
	holder := &ui.Box{}
	f := &ui.Fixed{Node: ui.Node{FixedW: 30, FixedH: 21}}
	holder.Children = []ui.Widget{f}
	holder.Focusable, holder.Cursor, holder.Tooltip, holder.Label = true, ui.CursorHand, "Apply "+c, "Choose "+c
	f.PaintFn = func(x *ui.Ctx, cv ui.Canvas, r ui.Rect) {
		cv.FillRoundRect(r, 5, col)
		cv.StrokeRoundRect(r, 5, 2, ui.Mix(col, 0.4, x.Theme.Border))
		if x.Hovered(holder) || x.FocusVisible(holder) {
			cv.StrokeRoundRect(ui.Rect{X: r.X - 4, Y: r.Y - 4, W: r.W + 8, H: r.H + 8}, 7, 2, x.Theme.Accent)
		}
	}
	holder.OnClick = func() { pick(c) }
	return holder
}
