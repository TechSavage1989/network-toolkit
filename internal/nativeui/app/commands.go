package app

import "networktoolkit/internal/nativeui"

// Command is a row of Search tools and commands (ux-command-palette.js).
// Commands are a view over existing controls: they never store data.
type Command struct {
	Label, Group, Shortcut, Keywords string
	Run                              func()
}

// HelpRow is a row of Keyboard shortcuts and help: group, keys, what it does.
type HelpRow struct{ Group, Keys, Text string }

var (
	commandSources []func(s *Shell) []Command
	helpRows       []HelpRow
)

// RegisterCommands adds commands to the palette (Terminal and Text Editor
// add theirs while their page shows). Call from init.
func RegisterCommands(fn func(s *Shell) []Command) { commandSources = append(commandSources, fn) }

// Commands are the registered commands for this window now.
func (s *Shell) Commands() []Command {
	var out []Command
	for _, fn := range commandSources {
		out = append(out, fn(s)...)
	}
	return out
}

// RegisterHelp adds rows to the help sheet, in order. Call from init.
func RegisterHelp(rows ...HelpRow) { helpRows = append(helpRows, rows...) }

// HelpRows are the registered help rows.
func HelpRows() []HelpRow { return helpRows }

// PageContent is the shown page's area (the palette lists its buttons).
func (s *Shell) PageContent() nativeui.Widget { return s.content }

// Shortcut is the window's shortcut hook (UI.Shortcut) for keys pressed
// while nothing has the focus: F1 and Ctrl+Shift+P reach the shell, which
// handles them itself when the focus is inside it.
func (s *Shell) Shortcut(x *nativeui.Ctx, e *nativeui.Event) bool {
	if !x.Focused(nil) {
		return false
	}
	return s.Event(x, e)
}
