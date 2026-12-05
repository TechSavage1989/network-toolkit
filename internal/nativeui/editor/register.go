package editor

import (
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

func init() {
	app.Register("editor", app.Page{
		Eyebrow: "Configure", Title: "Text Editor",
		FullBleed: true,
		Build: func(s *app.Shell) ui.Widget {
			return NewEditor(EngineBackend{Client: s.Engine}, s.Post)
		},
	})
}
