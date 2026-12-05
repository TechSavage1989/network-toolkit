package editor

import (
	"encoding/json"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

type memStore struct {
	values map[string]json.RawMessage
	subs   map[string][]func()
	sets   int
}

func (m *memStore) Raw(k string) json.RawMessage { return m.values[k] }
func (m *memStore) Set(k string, v any) error {
	b, _ := json.Marshal(v)
	if string(m.values[k]) == string(b) {
		return nil
	}
	m.values[k] = b
	m.sets++
	for _, fn := range m.subs[k] {
		fn()
	}
	return nil
}
func (m *memStore) Subscribe(k string, fn func()) func() {
	m.subs[k] = append(m.subs[k], fn)
	return func() {}
}

func TestEditorPreferencesAreReadKeptAndFollowed(t *testing.T) {
	e, _, _, _, _ := newTestEditor(t, ui.Dark)
	s := &memStore{values: map[string]json.RawMessage{
		prefKey: json.RawMessage(`{"wordWrap":true,"indent":2,"fontSize":16,"palette":"forest","toolbarLabels":"text","documentMap":true,"findTransparency":{"enabled":true,"mode":"always","level":40}}`),
	}, subs: map[string][]func(){}}
	e.UsePreferences(s)
	if !e.wrap.Checked || e.indent.Value != "2" || e.view.FontSize != 16 || e.palette.Value != "forest" || !e.labels {
		t.Fatal("preferences not applied")
	}
	if !e.find.trans.enabled || e.find.trans.mode != "always" || e.find.trans.level != 40 {
		t.Fatalf("transparency %+v", e.find.trans)
	}
	if s.sets != 0 {
		t.Fatal("reading wrote the preferences back")
	}
	// A change is kept with every member this window does not set.
	e.syntax.OnChange(false)
	var m map[string]any
	_ = json.Unmarshal(s.values[prefKey], &m)
	if m["syntax"] != false || m["documentMap"] != true || m["fontSize"] != 16.0 {
		t.Fatalf("kept %v", m)
	}
	// Another app's change is followed; bad values are the defaults.
	_ = s.Set(prefKey, map[string]any{"fontSize": 40, "indent": 3, "palette": "neon"})
	if e.view.FontSize != 13 || e.indent.Value != "4" || e.palette.Value != "auto" || e.labels || e.wrap.Checked {
		t.Fatal("defaults not restored")
	}
}

func TestCtrlWheelZoomsTheText(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	openSample(t, e, l)
	u.Layout()
	s := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
	e.UsePreferences(s)
	at := ui.Point{X: e.view.Bounds.X + 100, Y: e.view.Bounds.Y + 50}
	u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: at, Wheel: 1, Mods: ui.ModCtrl})
	if e.view.FontSize != 14 || e.fontSize.Value != "14" {
		t.Fatalf("zoom: %v %q", e.view.FontSize, e.fontSize.Value)
	}
	for i := 0; i < 20; i++ {
		u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: at, Wheel: -1, Mods: ui.ModCtrl})
	}
	if e.view.FontSize != 10 || string(s.values[prefKey]) == "" {
		t.Fatal("zoom out did not stop at 10 or was not kept")
	}
}
