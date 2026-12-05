package nativeui

import "time"

// EventKind says what happened.
type EventKind int

const (
	MouseMove EventKind = iota
	MouseDown
	MouseUp
	MouseWheel
	MouseLeave
	KeyDown
	KeyUp
	Char
	FocusIn
	FocusOut
)

// Mouse buttons.
const (
	ButtonLeft = iota + 1
	ButtonRight
	ButtonMiddle
)

// Modifier keys.
type Mods uint8

const (
	ModShift Mods = 1 << iota
	ModCtrl
	ModAlt
)

// Key codes are Windows virtual-key codes, which every backend maps to.
type Key int

const (
	KeyBack       Key = 0x08
	KeyTab        Key = 0x09
	KeyEnter      Key = 0x0D
	KeyEscape     Key = 0x1B
	KeySpace      Key = 0x20
	KeyPageUp     Key = 0x21
	KeyPageDown   Key = 0x22
	KeyEnd        Key = 0x23
	KeyHome       Key = 0x24
	KeyArrowLeft  Key = 0x25
	KeyArrowUp    Key = 0x26
	KeyArrowRight Key = 0x27
	KeyArrowDown  Key = 0x28
	KeyInsert     Key = 0x2D
	KeyDelete     Key = 0x2E
	KeyA          Key = 0x41
	KeyC          Key = 0x43
	KeyV          Key = 0x56
	KeyX          Key = 0x58
	KeyY          Key = 0x59
	KeyZ          Key = 0x5A
	KeyF1         Key = 0x70
	KeyF2         Key = 0x71
	KeyF3         Key = 0x72
	KeyF4         Key = 0x73
	KeyF5         Key = 0x74
	KeyF10        Key = 0x79
	KeyF11        Key = 0x7A
	KeyF12        Key = 0x7B
)

// Event is one input event. Positions are in DIPs, window coordinates.
type Event struct {
	Kind   EventKind
	Pos    Point
	Button int
	Clicks int     // 2 for a double click
	Wheel  float64 // positive scrolls up, in lines (3 per notch, as the page)
	Key    Key
	Rune   rune
	Mods   Mods
	Time   time.Time
}

func (e *Event) Shift() bool { return e.Mods&ModShift != 0 }
func (e *Event) Ctrl() bool  { return e.Mods&ModCtrl != 0 }
func (e *Event) Alt() bool   { return e.Mods&ModAlt != 0 }
