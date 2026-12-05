package term

// Marker follows one line of the normal screen as output scrolls, the
// scrollback is trimmed and the screen reflows (xterm.js registerMarker). A
// marker whose line was dropped reports -1.
type Marker struct {
	line     *Line
	b        *buffer
	disposed bool
}

// Mark returns a marker on absolute line abs of the normal screen (the
// numbering of Trimmed and Line), or nil when that line is not held.
func (e *Emulator) Mark(abs int) *Marker {
	b := e.main
	i := abs - b.trimmed
	if i < 0 || i >= len(b.lines) {
		return nil
	}
	m := &Marker{line: b.lines[i], b: b}
	if len(b.markers) >= 64 && len(b.markers)%64 == 0 {
		b.pruneMarkers()
	}
	b.markers = append(b.markers, m)
	return m
}

// Line is the marker's absolute line, or -1 once its line is gone.
func (m *Marker) Line() int {
	if m == nil || m.disposed || m.line == nil {
		return -1
	}
	for i := len(m.b.lines) - 1; i >= 0; i-- {
		if m.b.lines[i] == m.line {
			return m.b.trimmed + i
		}
	}
	m.line = nil
	return -1
}

// Live reports whether the marker still has a line.
func (m *Marker) Live() bool { return m.Line() >= 0 }

// Dispose stops the marker.
func (m *Marker) Dispose() {
	if m != nil {
		m.disposed = true
		m.line = nil
	}
}

func (b *buffer) pruneMarkers() {
	held := make(map[*Line]bool, len(b.lines))
	for _, l := range b.lines {
		held[l] = true
	}
	kept := b.markers[:0]
	for _, m := range b.markers {
		if !m.disposed && m.line != nil && held[m.line] {
			kept = append(kept, m)
		} else {
			m.line = nil
		}
	}
	for i := len(kept); i < len(b.markers); i++ {
		b.markers[i] = nil
	}
	b.markers = kept
}

// remapMarkers moves markers from old lines to the first new line of the
// same logical line after a reflow.
func (b *buffer) remapMarkers(old map[*Line]int, first []*Line) {
	for _, m := range b.markers {
		if m.disposed || m.line == nil {
			continue
		}
		if li, ok := old[m.line]; ok && li < len(first) {
			m.line = first[li]
		} else {
			m.line = nil
		}
	}
}
