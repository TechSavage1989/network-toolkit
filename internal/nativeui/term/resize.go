package term

// Resize changes the terminal to cols x rows. The normal screen reflows
// wrapped lines to the new width and keeps the cursor on its character, as
// xterm.js does; the alternate screen is cut or padded (programs redraw it).
func (e *Emulator) Resize(cols, rows int) {
	if cols < 2 {
		cols = 2
	}
	if rows < 1 {
		rows = 1
	}
	if cols == e.cols && rows == e.rows {
		return
	}
	oldCols, oldRows := e.cols, e.rows
	e.cols, e.rows = cols, rows
	if cols != oldCols {
		e.reflow(e.main, oldRows)
	} else {
		e.fitRows(e.main, oldRows)
	}
	e.resizeAlt(oldRows)
	// Tab stops: keep the old ones, add defaults past the old width.
	tabs := make([]bool, cols)
	copy(tabs, e.tabs)
	for i := (oldCols/8 + 1) * 8; i < cols; i += 8 {
		tabs[i] = true
	}
	e.tabs = tabs
	for _, b := range []*buffer{e.main, e.alt} {
		b.top, b.bottom = 0, rows-1
		b.x = clamp(b.x, 0, cols-1)
		b.y = clamp(b.y, 0, rows-1)
		if b.saved.valid {
			b.saved.x = clamp(b.saved.x, 0, cols-1)
			b.saved.y = clamp(b.saved.y, 0, rows-1)
		}
	}
	e.Changed++
}

// fitRows changes the number of rows of the normal screen without reflow:
// blank lines below the cursor go first when shrinking, and growing pulls
// lines back from the scrollback.
func (e *Emulator) fitRows(b *buffer, oldRows int) {
	curLine := len(b.lines) - oldRows + b.y
	b.lines = e.settle(b.lines, curLine, e.rows)
	b.y = curLine - (len(b.lines) - e.rows)
	e.trim(b)
}

// settle drops blank lines after the cursor's line that would push content
// into the scrollback, then pads to at least rows lines.
func (e *Emulator) settle(lines []*Line, curLine, rows int) []*Line {
	for len(lines) > rows && len(lines)-1 > curLine && lines[len(lines)-1].Length() == 0 && !lines[len(lines)-1].Wrapped {
		lines = lines[:len(lines)-1]
	}
	for len(lines) < rows {
		lines = append(lines, newLine(e.cols, Attr{}))
	}
	// When the screen would start below the cursor line, pad below it.
	for len(lines)-rows > curLine {
		lines = append(lines, newLine(e.cols, Attr{}))
	}
	return lines
}

type logical struct {
	cells []Cell
	comb  map[int]string
}

func (e *Emulator) reflow(b *buffer, oldRows int) {
	oldBase := len(b.lines) - oldRows
	curLine := oldBase + b.y
	curX := b.x
	if b.wrapNext {
		curX = len(b.lines[curLine].Cells)
	}
	var logs []logical
	var oldLog map[*Line]int
	curLog, curOff := 0, 0
	for i := 0; i < len(b.lines); i++ {
		l := b.lines[i]
		if i == 0 || !l.Wrapped {
			logs = append(logs, logical{})
		}
		if len(b.markers) > 0 {
			if oldLog == nil {
				oldLog = map[*Line]int{}
			}
			oldLog[l] = len(logs) - 1
		}
		lg := &logs[len(logs)-1]
		cells := l.Cells
		next := i+1 < len(b.lines) && b.lines[i+1].Wrapped
		if !next {
			n := l.Length()
			if i == curLine && curX > n {
				n = min(curX, len(cells))
			}
			cells = cells[:n]
		} else if n := len(cells); n > 0 && cells[n-1].Width == 1 && cells[n-1].Ch == ' ' && i+1 < len(b.lines) && len(b.lines[i+1].Cells) > 0 && b.lines[i+1].Cells[0].Width == 2 {
			// The blank a wide character left when it wrapped whole.
			cells = cells[:n-1]
		}
		if i == curLine {
			curLog, curOff = len(logs)-1, len(lg.cells)+curX
		}
		for k, v := range l.comb {
			if k < len(cells) {
				if lg.comb == nil {
					lg.comb = map[int]string{}
				}
				lg.comb[len(lg.cells)+k] = v
			}
		}
		lg.cells = append(lg.cells, cells...)
	}
	var out []*Line
	var firstOut []*Line
	cur, newX := -1, 0
	for li, lg := range logs {
		pos := 0
		first := true
		firstAt := len(out)
		for first || pos < len(lg.cells) {
			nl := newLine(e.cols, Attr{})
			nl.Wrapped = !first
			first = false
			startPos := pos
			x := 0
			for pos < len(lg.cells) && x < e.cols {
				c := lg.cells[pos]
				if c.Width == 2 && x == e.cols-1 {
					break
				}
				nl.Cells[x] = c
				if v, ok := lg.comb[pos]; ok {
					if nl.comb == nil {
						nl.comb = map[int]string{}
					}
					nl.comb[x] = v
				}
				x++
				pos++
				if c.Width == 2 && pos < len(lg.cells) && lg.cells[pos].Width == 0 {
					if x < e.cols {
						nl.Cells[x] = lg.cells[pos]
					}
					x++
					pos++
				}
			}
			if li == curLog && cur < 0 && (curOff < pos || pos >= len(lg.cells)) {
				cur, newX = len(out), curOff-startPos
			}
			out = append(out, nl)
		}
		if oldLog != nil {
			firstOut = append(firstOut, out[firstAt])
		}
	}
	if cur < 0 {
		cur = len(out) - 1
		newX = 0
	}
	b.wrapNext = false
	if newX >= e.cols {
		newX = e.cols - 1
		b.wrapNext = true
	}
	out = e.settle(out, cur, e.rows)
	b.lines = out
	if oldLog != nil {
		b.remapMarkers(oldLog, firstOut)
	}
	b.y = cur - (len(out) - e.rows)
	b.x = newX
	e.trim(b)
}

func (e *Emulator) resizeAlt(oldRows int) {
	b := e.alt
	for _, l := range b.lines {
		l.resize(e.cols, Attr{})
	}
	for len(b.lines) < e.rows {
		b.lines = append(b.lines, newLine(e.cols, Attr{}))
	}
	if len(b.lines) > e.rows {
		// Drop from the bottom unless the cursor is there.
		drop := len(b.lines) - e.rows
		keepTop := b.y + 1
		fromBottom := min(drop, len(b.lines)-keepTop)
		if fromBottom < 0 {
			fromBottom = 0
		}
		b.lines = b.lines[:len(b.lines)-fromBottom]
		if over := len(b.lines) - e.rows; over > 0 {
			b.lines = b.lines[over:]
			b.y -= over
		}
	}
	_ = oldRows
}
