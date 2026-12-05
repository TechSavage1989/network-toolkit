package editor

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// PrefStore is the app's saved settings (appstate.Store): the editor keeps
// its preferences in the shared key editorPreferences, as the page's
// readPreferences and keepPreferences do.
type PrefStore interface {
	Raw(key string) json.RawMessage
	Set(key string, v any) error
	Subscribe(key string, fn func()) func()
}

const prefKey = "editorPreferences"

// findTransparency is editorPreferences.findTransparency (setPreferences in
// editor-find.js).
type findTransparency struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
	Level   int    `json:"level"`
}

// UsePreferences reads the editor's preferences from the app's settings and
// follows them when another window or app changes them.
func (e *Editor) UsePreferences(s PrefStore) {
	e.prefs = s
	e.readPreferences()
	s.Subscribe(prefKey, e.readPreferences)
	e.readFilesPreferences()
	s.Subscribe(filesPrefKey, e.readFilesPreferences)
}

// readFilesPreferences applies editorFilesPreferences (the sidebar).
func (e *Editor) readFilesPreferences() {
	e.reading = true
	defer func() { e.reading = false }()
	e.sidebar.readFiles(e.prefs.Raw(filesPrefKey))
	e.placeWorkspace()
	e.relayout()
}

func (e *Editor) prefMap() map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	if e.prefs != nil {
		_ = json.Unmarshal(e.prefs.Raw(prefKey), &m)
	}
	return m
}

// readPreferences applies editorPreferences with the page's defaults and
// checks: a value out of range is the default.
func (e *Editor) readPreferences() {
	e.reading = true
	defer func() { e.reading = false }()
	m := e.prefMap()
	var b struct {
		WordWrap      *bool            `json:"wordWrap"`
		Syntax        *bool            `json:"syntax"`
		Indent        *int             `json:"indent"`
		FontSize      *int             `json:"fontSize"`
		Palette       *string          `json:"palette"`
		ToolbarLabels *string          `json:"toolbarLabels"`
		AskSave       *bool            `json:"askSaveBeforeClose"`
		Find          *json.RawMessage `json:"findTransparency"`
		Colors        map[string]any   `json:"colors"`
		SidebarPanels json.RawMessage  `json:"sidebarPanels"`
		DocumentMap   *bool            `json:"documentMap"`
		MapWidth      *float64         `json:"documentMapWidth"`
	}
	raw, _ := json.Marshal(m)
	_ = json.Unmarshal(raw, &b)
	e.wordWrap = b.WordWrap != nil && *b.WordWrap
	e.highlight = b.Syntax == nil || *b.Syntax
	indent := 4
	if b.Indent != nil && (*b.Indent == 0 || *b.Indent == 2 || *b.Indent == 4 || *b.Indent == 8) {
		indent = *b.Indent
	}
	font := 13
	if b.FontSize != nil && *b.FontSize >= 10 && *b.FontSize <= 24 {
		font = *b.FontSize
	}
	e.paletteName = "auto"
	if b.Palette != nil {
		for _, p := range []string{"auto", "dark", "light", "pastel", "forest", "highContrast", "custom"} {
			if *b.Palette == p {
				e.paletteName = p
			}
		}
	}
	e.askOnClose = b.AskSave == nil || *b.AskSave
	e.sidebar.readShown(b.SidebarPanels)
	e.mapOn = b.DocumentMap != nil && *b.DocumentMap
	e.mapWidth = 0
	if b.MapWidth != nil && *b.MapWidth == math.Trunc(*b.MapWidth) && *b.MapWidth >= 64 && *b.MapWidth <= mapWidthMax {
		e.mapWidth = *b.MapWidth
	}
	e.placeWorkspace()
	e.customColors = map[string]string{}
	for k, v := range b.Colors {
		if s, ok := v.(string); ok && goodColor.MatchString(s) {
			if _, known := editorColorDefaults[k]; known {
				e.customColors[k] = strings.ToLower(s)
			}
		}
	}
	var ft findTransparency
	if b.Find != nil {
		_ = json.Unmarshal(*b.Find, &ft)
	}
	e.find.trans.enabled = ft.Enabled
	e.find.trans.mode = "blur"
	if ft.Mode == "always" {
		e.find.trans.mode = "always"
	}
	e.find.trans.level = 70
	if ft.Level >= 20 && ft.Level <= 95 {
		e.find.trans.level = float64(ft.Level)
	}
	// Controls.
	e.wrap.Checked, e.syntax.Checked = e.wordWrap, e.highlight
	for _, v := range e.views() {
		v.SetWrap(e.wordWrap)
	}
	e.indent.Value = strconv.Itoa(indent)
	e.setIndent(e.indent.Value)
	e.fontSize.SetValue(strconv.Itoa(font))
	for _, v := range e.views() {
		v.FontSize, v.maxWidth = float64(font), 0
	}
	e.palette.Value = e.paletteName
	labels := b.ToolbarLabels != nil && *b.ToolbarLabels == "text"
	if labels != e.labels {
		e.setLabels(labels)
	}
	if e.find.win != nil {
		e.find.win.sync()
	}
	e.invalidate()
}

// keepPreferences writes the editor's preferences into editorPreferences,
// keeping every member this window does not set (compare and map settings
// of the page, the session switch).
func (e *Editor) keepPreferences() {
	if e.prefs == nil || e.reading {
		return
	}
	m := e.prefMap()
	put := func(k string, v any) {
		b, _ := json.Marshal(v)
		m[k] = b
	}
	indent, _ := strconv.Atoi(e.indent.Value)
	font := int(e.view.FontSize)
	labels := "icons"
	if e.labels {
		labels = "text"
	}
	put("wordWrap", e.wordWrap)
	put("syntax", e.highlight)
	put("indent", indent)
	put("fontSize", font)
	put("palette", e.paletteName)
	put("toolbarLabels", labels)
	put("askSaveBeforeClose", e.askOnClose)
	put("colors", e.customColors)
	put("documentMap", e.mapOn)
	if e.mapWidth > 0 {
		put("documentMapWidth", int(e.mapWidth))
	} else {
		delete(m, "documentMapWidth")
	}
	put("sidebarPanels", map[string]bool{"documents": e.sidebar.shown["documents"], "connections": e.sidebar.shown["connections"], "files": e.sidebar.shown["files"]})
	put("findTransparency", findTransparency{Enabled: e.find.trans.enabled, Mode: e.find.trans.mode, Level: int(e.find.trans.level)})
	_ = e.prefs.Set(prefKey, m)
}

// setDocumentMap is More → View → Document map.
func (e *Editor) setDocumentMap(on bool) {
	e.mapOn = on
	e.placeWorkspace()
	e.relayout()
	e.keepPreferences()
	if on {
		e.setMessage("Document map shown at the right edge.", false)
	} else {
		e.setMessage("Document map hidden.", false)
	}
}

// setSidebarPanel is More → View → Document list, Connections or Files:
// ticking a box opens its panel.
func (e *Editor) setSidebarPanel(name string, on bool) {
	s := e.sidebar
	s.shown[name] = on
	if on {
		s.prefs.Panel, s.prefs.Collapsed = name, false
		s.remember()
	}
	s.sync()
	e.relayout()
	e.keepPreferences()
}
