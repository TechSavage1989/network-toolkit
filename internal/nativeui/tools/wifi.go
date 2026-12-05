package tools

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

// Wi-Fi connections and saved profiles (renderWifiProfiles). The revealed
// key is transient: it lives only in wifiState.secret, never in saved
// preferences, jobs, reports or exports, and is cleared when hidden, on
// reload, on another profile and when the view is left.

var wifiView = "profiles"

type wifiConn struct {
	ProfileName    string   `json:"profileName"`
	SSID           string   `json:"ssid"`
	Authentication string   `json:"authentication"`
	Encryption     string   `json:"encryption"`
	SignalQuality  *float64 `json:"signalQuality"`
}

type wifiProfile struct {
	Name           string `json:"name"`
	SSID           string `json:"ssid"`
	Authentication string `json:"authentication"`
	Encryption     string `json:"encryption"`
	Scope          string `json:"scope"`
	KeyKind        string `json:"keyKind"`
	CanReveal      bool   `json:"canReveal"`
	Current        bool   `json:"current"`
	Note           string `json:"note"`
}

type wifiAdapter struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Description   string        `json:"description"`
	State         string        `json:"state"`
	Current       *wifiConn     `json:"current"`
	CurrentError  string        `json:"currentError"`
	Profiles      []wifiProfile `json:"profiles"`
	ProfilesError string        `json:"profilesError"`
}

type wifiSnapshot struct {
	Available  bool          `json:"available"`
	Interfaces []wifiAdapter `json:"interfaces"`
	Note       string        `json:"note"`
	raw        jv
}

type wifiItem struct {
	adapter *wifiAdapter
	profile *wifiProfile
	key     string
}

var wifiState = struct {
	snapshot           *wifiSnapshot
	loading, attempted bool
	err, selectedKey   string
	query              string
	secret             string
	revealed, busy     bool
	revealErr          string
	canElevate         bool
	revealGen, metaGen int
	cancel             context.CancelFunc
}{}

func wifiProfileKey(id, name string) string {
	b, _ := json.Marshal([]string{id, name})
	return string(b)
}

var reGUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func adapterIdentityKey(v string) string {
	t := strings.TrimSpace(v)
	g := strings.TrimSuffix(strings.TrimPrefix(t, "{"), "}")
	switch {
	case t == "":
		return ""
	case reGUID.MatchString(g):
		return "guid:" + strings.ToLower(g)
	}
	return "id:" + t
}

// wifiAdapterLabel names a Wi-Fi adapter, borrowing the name of the one
// system interface with the same native id.
func (e *env) wifiAdapterLabel(a *wifiAdapter) string {
	name := a.Name
	if name == "" {
		if k := adapterIdentityKey(a.ID); k != "" {
			var match []string
			for _, i := range e.app.System.Interfaces {
				if adapterIdentityKey(i.ID) == k {
					match = append(match, i.Name)
				}
			}
			if len(match) == 1 {
				name = match[0]
			}
		}
	}
	return nameDescLabel(name, a.Description, orText(a.ID, "Wi-Fi adapter"))
}

func (e *env) wifiProfiles() []wifiItem {
	var out []wifiItem
	if wifiState.snapshot == nil {
		return nil
	}
	for i := range wifiState.snapshot.Interfaces {
		a := &wifiState.snapshot.Interfaces[i]
		for j := range a.Profiles {
			p := &a.Profiles[j]
			out = append(out, wifiItem{a, p, wifiProfileKey(a.ID, p.Name)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := orText(out[i].profile.SSID, out[i].profile.Name), orText(out[j].profile.SSID, out[j].profile.Name)
		if x != y {
			return localeLess(x, y)
		}
		return localeLess(e.wifiAdapterLabel(out[i].adapter), e.wifiAdapterLabel(out[j].adapter))
	})
	return out
}

func localeLess(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return la < lb
	}
	return a < b
}

func (e *env) wifiVisible() []wifiItem {
	q := strings.ToLower(strings.TrimSpace(wifiState.query))
	var out []wifiItem
	for _, it := range e.wifiProfiles() {
		hay := strings.ToLower(strings.Join([]string{it.profile.Name, it.profile.SSID, it.profile.Authentication, it.profile.Encryption, e.wifiAdapterLabel(it.adapter)}, " "))
		if q == "" || strings.Contains(hay, q) {
			out = append(out, it)
		}
	}
	return out
}

func (e *env) selectedWifi() *wifiItem {
	for _, it := range e.wifiProfiles() {
		if it.key == wifiState.selectedKey {
			it := it
			return &it
		}
	}
	return nil
}

// clearWifiSecret drops the key and stops a read in progress.
func clearWifiSecret() {
	wifiState.revealGen++
	if wifiState.cancel != nil {
		wifiState.cancel()
		wifiState.cancel = nil
	}
	wifiState.secret = ""
	wifiState.revealed, wifiState.busy = false, false
	wifiState.revealErr, wifiState.canElevate = "", false
	if wifiSecretField != nil {
		wifiSecretField.SetValue("")
	}
}

var wifiSecretField *ui.TextField

func wifiKeyLabel(kind string) string {
	if l := map[string]string{"passphrase": "Wi-Fi passphrase", "wep_key": "WEP key", "raw_psk": "Pre-shared key", "enterprise": "Enterprise authentication", "none": "No shared key", "unknown": "Stored Wi-Fi key"}[kind]; l != "" {
		return l
	}
	return "Stored Wi-Fi key"
}

type wifiPanel struct {
	ui.Box
	e       *env
	reload  *xbtn
	body    *ui.Box
	details *ui.Box
	count   *ui.Label
	picker  *ui.Select
	filter  *ui.TextField
}

func newWifiPanel(e *env) *wifiPanel {
	w := &wifiPanel{e: e}
	w.Axis, w.Align = ui.AxisColumn, ui.AlignStretch
	w.Grow = 1
	w.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	title := ui.VBox(2, ui.Text("Wi-Fi connections and saved profiles", 13, ui.WeightBold, ui.ToneText),
		&ui.Label{Text: "Inspect current connections and reveal a selected saved network key.", Size: 10, Tone: ui.ToneMuted})
	title.Grow = 1
	w.reload = newXbtn("Reload", "refresh", "ghost", 11, 10, 29, func() { w.load() })
	w.reload.Gap = 6
	bar := ui.HBox(8, title, w.reload)
	bar.Align = ui.AlignCenter
	bar.Style.Padding = ui.Sym(8, 9)
	w.body = ui.VBox(0)
	w.body.Align = ui.AlignStretch
	w.body.Style.Padding = ui.Sym(14, 14)
	sc := ui.NewScroll(w.body)
	sc.Grow = 1
	w.Children = []ui.Widget{bar, sc}
	return w
}

// leave is called when the view is no longer shown: the key goes.
func (w *wifiPanel) leave() { clearWifiSecret() }

func (w *wifiPanel) render() {
	e := w.e
	online := e.app.Jobs.Online()
	if online && wifiState.snapshot == nil && !wifiState.loading && !wifiState.attempted {
		w.load()
		return
	}
	w.reload.Disabled = !online || wifiState.loading
	snap := wifiState.snapshot
	var kids []ui.Widget
	if snap != nil {
		kids = append(kids, helpLine("Snapshot recorded ("+timeZoneLabel()+"): "+timeCell(recordedTime(snap.raw), true)))
	}
	if wifiState.err != "" {
		kids = append(kids, notice("warn", "alert", "", wifiState.err), vgap(8))
	}
	switch {
	case snap == nil:
		switch {
		case wifiState.loading:
			kids = append(kids, emptyState("wifi", "Reading Wi-Fi profiles", "Metadata is read without retrieving stored keys.", false))
		case online:
			kids = append(kids, emptyState("wifi", "Wi-Fi profiles have not been loaded", "Select Reload to read Wi-Fi metadata.", false))
		default:
			kids = append(kids, emptyState("wifi", "Open the Windows application", "Wi-Fi profiles are available from the portable Windows application.", false))
		}
	case !snap.Available:
		kids = append(kids, notice("info", "info", "", orText(snap.Note, "Wi-Fi profile information is unavailable on this computer.")))
	case len(snap.Interfaces) == 0:
		kids = append(kids, emptyState("wifi", "No Wi-Fi adapters", "Windows did not report a Wi-Fi interface. Connect or enable a wireless adapter, then reload.", false))
	default:
		kids = append(kids, sectionHeading("Current connections"), vgap(8), w.currentGrid(snap), vgap(20))
		w.count = &ui.Label{Size: 12, Tone: ui.ToneFaint}
		kids = append(kids, sectionHeading("Saved Wi-Fi profiles", w.count), vgap(8))
		w.filter = ui.NewTextField("Network, profile, adapter or security", func(v string) {
			wifiState.query = v
			w.updatePicker()
		})
		w.filter.Clear, w.filter.Height = true, 31
		w.filter.SetValue(wifiState.query)
		w.picker = ui.NewSelect(nil, "", func(v string) { w.selectProfile(v) })
		fl := ui.VBox(4, fieldLabel("Filter profiles", 11), w.filter)
		pk := ui.VBox(4, fieldLabel("Saved profile", 11), w.picker)
		fl.Align, pk.Align = ui.AlignStretch, ui.AlignStretch
		g := &Grid{Cols: []GridCol{{Fr: 0.7, Min: 170}, {Fr: 1.3, Min: 240}}, Gap: 12}
		g.Responsive = func(g *Grid, wd float64) {
			if viewport(wd) <= 800 {
				g.Cols = []GridCol{{Fr: 1}}
			} else {
				g.Cols = []GridCol{{Fr: 0.7, Min: 170}, {Fr: 1.3, Min: 240}}
			}
		}
		g.Children = []ui.Widget{fl, pk}
		w.details = ui.VBox(0)
		w.details.Align = ui.AlignStretch
		w.details.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(14, 14), Border: x.Theme.Line, BorderW: 1, Radius: 8}
		}
		kids = append(kids, g, vgap(14), w.details)
	}
	if snap != nil && snap.Note != "" {
		kids = append(kids, vgap(8), helpLine(snap.Note))
	}
	w.body.Children = kids
	if w.picker != nil && snap != nil && snap.Available && len(snap.Interfaces) > 0 {
		w.updatePicker()
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (w *wifiPanel) currentGrid(snap *wifiSnapshot) ui.Widget {
	e := w.e
	g := &Grid{Gap: 10, AutoMin: 220}
	for i := range snap.Interfaces {
		a := &snap.Interfaces[i]
		cur := a.Current
		title := "Not connected"
		switch {
		case cur != nil && cur.SSID != "":
			title = cur.SSID
		case a.CurrentError != "":
			title = "Current connection unavailable"
		case strings.EqualFold(a.State, "connected"):
			title = "Network name unavailable"
		}
		st, txt := "unknown", label(orText(a.State, "Unknown"))
		if cur != nil {
			st, txt = "responded", "Connected"
		}
		name := &ui.Label{Text: title, Size: 12, Weight: ui.WeightBold, Tone: ui.ToneText, Wrap: true}
		name.Grow, name.Shrink = 1, true
		head := ui.HBox(6, name, pill(st, txt))
		head.Align = ui.AlignCenter
		card := localCard(head, helpLine(e.wifiAdapterLabel(a)))
		card.Gap = 0
		card.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(12, 12), Border: x.Theme.Line, BorderW: 1, Radius: 8}
		}
		if cur != nil {
			meta := []string{cur.Authentication, cur.Encryption}
			if cur.SignalQuality != nil {
				meta = append(meta, jsNumber(*cur.SignalQuality)+"% signal")
			}
			card.Children = append(card.Children, vgap(8), &ui.Label{Text: strings.Join(nonEmpty(meta...), " · "), Size: 10, Tone: ui.ToneMuted, Wrap: true})
			var match *wifiProfile
			for j := range a.Profiles {
				if a.Profiles[j].Name == cur.ProfileName {
					match = &a.Profiles[j]
				}
			}
			if match != nil {
				key := wifiProfileKey(a.ID, match.Name)
				b := newXbtn("View saved profile", "", "ghost", 10, 8, 27, func() {
					wifiState.query = ""
					if w.filter != nil {
						w.filter.SetValue("")
					}
					w.selectProfile(key)
				})
				card.Children = append(card.Children, vgap(8), ui.HBox(0, b))
			} else {
				card.Children = append(card.Children, helpLine("The current connection has no accessible saved profile."))
			}
		}
		for _, warn := range []string{a.CurrentError, a.ProfilesError} {
			if warn != "" {
				l := helpLine(warn)
				l.Tone = ui.ToneWarn
				card.Children = append(card.Children, l)
			}
		}
		g.Children = append(g.Children, card)
	}
	return g
}

func (w *wifiPanel) selectProfile(key string) {
	clearWifiSecret()
	wifiState.selectedKey = key
	w.updatePicker()
}

// updatePicker is updateWifiProfilePicker.
func (w *wifiPanel) updatePicker() {
	e := w.e
	vis := e.wifiVisible()
	found := false
	for _, it := range vis {
		if it.key == wifiState.selectedKey {
			found = true
		}
	}
	if !found {
		clearWifiSecret()
		wifiState.selectedKey = ""
		if len(vis) > 0 {
			wifiState.selectedKey = vis[0].key
		}
	}
	var opts []ui.Option
	for _, it := range vis {
		t := orText(it.profile.SSID, it.profile.Name)
		if it.profile.SSID != "" && it.profile.SSID != it.profile.Name {
			t += " (" + it.profile.Name + ")"
		}
		opts = append(opts, ui.Option{Value: it.key, Text: t + " · " + e.wifiAdapterLabel(it.adapter)})
	}
	if len(opts) == 0 {
		opts = []ui.Option{{Value: "", Text: "No matching saved profiles"}}
	}
	w.picker.Options = opts
	w.picker.Value = wifiState.selectedKey
	w.picker.Disabled = len(vis) == 0
	n := len(vis)
	w.count.Text = itoa(n) + " saved profile" + onOff(n == 1, "", "s")
	w.renderDetails()
}

// renderDetails is renderWifiProfileDetails.
func (w *wifiPanel) renderDetails() {
	e := w.e
	if w.details == nil {
		return
	}
	sel := e.selectedWifi()
	if sel == nil {
		desc := "Windows has not returned any saved Wi-Fi profiles."
		if len(e.wifiProfiles()) > 0 {
			desc = "Choose a profile above, or change the filter."
		}
		w.details.Children = []ui.Widget{emptyState("wifi", "No saved profile selected", desc, true)}
		return
	}
	a, p := sel.adapter, sel.profile
	current := p.Current || (a.Current != nil && a.Current.ProfileName == p.Name)
	badge := pill("plain", "Saved profile")
	if current {
		badge = pill("good", "Currently connected")
	}
	kids := []ui.Widget{sectionHeading(orText(p.SSID, p.Name), badge), vgap(10), kvGridOf([][2]string{
		{"Profile name", p.Name}, {"Network name (SSID)", orText(p.SSID, "Not reported")}, {"Wi-Fi adapter", e.wifiAdapterLabel(a)},
		{"Authentication", orText(p.Authentication, "Not reported")}, {"Encryption", orText(p.Encryption, "Not reported")},
		{"Profile scope", label(orText(p.Scope, "unknown"))},
	})}
	key := ui.VBox(8, fieldLabel(wifiKeyLabel(p.KeyKind), 11))
	key.Align = ui.AlignStretch
	key.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 13}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	online := e.app.Jobs.Online()
	switch {
	case wifiState.revealed:
		f := ui.NewTextField("", nil)
		f.Mono, f.ReadOnly, f.Height = true, true, 29
		f.Label = "Revealed Wi-Fi key"
		f.SetValue(wifiState.secret)
		f.Grow, f.MinW = 1, 180
		wifiSecretField = f
		hide := newXbtn("Hide", "", "ghost", 10, 8, 27, func() { clearWifiSecret(); w.renderDetails() })
		cp := newXbtn("Copy", "copy", "primary", 10, 8, 27, func() {
			if wifiState.revealed && wifiState.secret != "" {
				e.copyText(wifiState.secret)
			}
		})
		cp.Gap = 5
		row := ui.HBox(8, f, hide, cp)
		row.Align, row.Wrap = ui.AlignCenter, true
		key.Children = append(key.Children, row)
	case p.CanReveal:
		hidden := &ui.Label{Text: onOff(wifiState.busy, "Reading selected profile...", "Hidden"), Size: 12, Mono: true, Tone: ui.ToneFaint}
		hidden.MinW = 90
		show := newXbtn("Show", onOff(wifiState.busy, "refresh", "lock"), "primary", 10, 8, 27, func() { w.reveal(false) })
		show.Gap = 5
		show.Disabled = !online || wifiState.busy
		row := ui.HBox(6, hidden, show)
		row.Align, row.Wrap = ui.AlignCenter, true
		if wifiState.busy {
			row.Children = append(row.Children, newXbtn("Cancel", "", "ghost", 10, 8, 27, func() { clearWifiSecret(); w.renderDetails() }))
		}
		key.Children = append(key.Children, row)
	default:
		msg := p.Note
		if msg == "" {
			switch p.KeyKind {
			case "enterprise":
				msg = "This profile uses enterprise authentication and does not have a shared Wi-Fi passphrase."
			case "none":
				msg = "This profile does not contain a shared Wi-Fi key."
			default:
				msg = "Windows does not expose a stored key for this profile."
			}
		}
		key.Children = append(key.Children, notice("info", "info", "", msg))
	}
	if wifiState.revealErr != "" {
		key.Children = append(key.Children, notice("warn", "alert", "", wifiState.revealErr))
	}
	if wifiState.canElevate && !wifiState.busy {
		key.Children = append(key.Children, ui.HBox(0, newXbtn("Show with administrator approval", "", "ghost", 10, 8, 27, func() { w.reveal(true) })))
	}
	if p.CanReveal {
		key.Children = append(key.Children, helpLine("Show reads only this selected profile. The displayed key clears when hidden, refreshed, or when you leave this view. Copied values remain on your clipboard."))
	}
	kids = append(kids, vgap(15), key)
	if p.Note != "" && p.CanReveal {
		kids = append(kids, helpLine(p.Note))
	}
	w.details.Children = kids
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// load is loadWifiProfiles: metadata only, never a key.
func (w *wifiPanel) load() {
	e := w.e
	if !e.app.Jobs.Online() || wifiState.loading {
		return
	}
	clearWifiSecret()
	wifiState.loading, wifiState.attempted, wifiState.err = true, true, ""
	wifiState.metaGen++
	gen := wifiState.metaGen
	w.render()
	app.Go(e.shell, func() (*wifiSnapshot, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var raw json.RawMessage
		if err := e.app.Engine.Get(ctx, "/api/local-tools/wifi", &raw); err != nil {
			return nil, err
		}
		var s wifiSnapshot
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		s.raw, _ = parseOrdered(raw)
		return &s, nil
	}, func(s *wifiSnapshot, err error) {
		if gen != wifiState.metaGen {
			return
		}
		wifiState.loading = false
		if err != nil {
			wifiState.err = "Could not read Wi-Fi profiles: " + err.Error()
		} else {
			wifiState.snapshot = s
			if e.selectedWifi() == nil {
				wifiState.selectedKey = ""
				items := e.wifiProfiles()
				for _, it := range items {
					if it.profile.Current {
						wifiState.selectedKey = it.key
						break
					}
				}
				if wifiState.selectedKey == "" && len(items) > 0 {
					wifiState.selectedKey = items[0].key
				}
			}
		}
		if e.localTab() == "wifi" && wifiView == "profiles" {
			w.render()
		}
	})
}

// reveal is revealWifiSecret: one profile, on the user's click.
func (w *wifiPanel) reveal(elevate bool) {
	e := w.e
	sel := e.selectedWifi()
	if !e.app.Jobs.Online() || sel == nil || !sel.profile.CanReveal || wifiState.busy || (elevate && !wifiState.canElevate) {
		return
	}
	clearWifiSecret()
	gen, key := wifiState.revealGen, sel.key
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	wifiState.cancel = cancel
	wifiState.busy = true
	w.renderDetails()
	type reply struct {
		InterfaceID string `json:"interfaceId"`
		ProfileName string `json:"profileName"`
		Secret      string `json:"secret"`
	}
	ifID, name := sel.adapter.ID, sel.profile.Name
	app.Go(e.shell, func() (*reply, error) {
		defer cancel()
		var r reply
		err := e.app.Engine.Post(ctx, "/api/local-tools/wifi/reveal", map[string]any{"interfaceId": ifID, "profileName": name, "elevate": elevate}, &r)
		return &r, err
	}, func(r *reply, err error) {
		visible := e.localTab() == "wifi" && wifiView == "profiles" && e.shell.Active == "local"
		if gen != wifiState.revealGen || ctx.Err() == context.Canceled || !visible || wifiState.selectedKey != key {
			if r != nil {
				r.Secret = ""
			}
			return
		}
		if err == nil && (!strings.EqualFold(r.InterfaceID, ifID) || r.ProfileName != name || r.Secret == "" || len(r.Secret) > 4096) {
			err = errors.New("The local engine did not return the selected profile's stored key.")
		}
		if err != nil {
			wifiState.secret, wifiState.revealed = "", false
			wifiState.revealErr = err.Error()
			var ee *engine.Error
			wifiState.canElevate = errors.As(err, &ee) && ee.Code == "permission" && ee.CanElevate && !elevate
		} else {
			wifiState.secret = r.Secret
			r.Secret = ""
			wifiState.revealed = true
		}
		wifiState.busy, wifiState.cancel = false, nil
		w.renderDetails()
	})
}
