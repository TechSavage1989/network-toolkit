package editor

import (
	"context"
	"errors"
	"sync"

	"networktoolkit/internal/editorbuffer"
)

// fakeCompare answers the comparison route as editor_disk_compare.go does,
// computing the whole comparison at once (no moves).
type fakeCompare struct {
	mu    sync.Mutex
	id    string
	diffs []Diff
	st    CompareStatus
	calls map[string]int
}

func (f *fakeBackend) Compare(ctx context.Context, req CompareRequest, out any) error {
	f.mu.Lock()
	if f.cmp == nil {
		f.cmp = &fakeCompare{calls: map[string]int{}}
	}
	c := f.cmp
	f.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[req.Action]++
	if req.Action == "start" {
		input := func(s *CompareSource) (editorbuffer.ComparisonInput, func(), error) {
			f.mu.Lock()
			d := f.docs[s.UID]
			f.mu.Unlock()
			if d == nil || d.lease != s.Lease {
				return editorbuffer.ComparisonInput{}, nil, errors.New("lease")
			}
			snap, err := d.imp.Buffer.Snapshot()
			if err != nil {
				return editorbuffer.ComparisonInput{}, nil, err
			}
			if snap.Revision != s.Revision {
				snap.Close()
				return editorbuffer.ComparisonInput{}, nil, errors.New("revision")
			}
			return snap.ComparisonInput(), snap.Close, nil
		}
		l, cl, err := input(req.Left)
		if err != nil {
			return err
		}
		defer cl()
		r, cr, err := input(req.Right)
		if err != nil {
			return err
		}
		defer cr()
		c.id, c.diffs = req.ID, nil
		st := CompareStatus{LeftTotal: l.Lines(), RightTotal: r.Lines(), LeftSize: l.Bytes(), RightSize: r.Bytes(), LeftOverview: make([]int, 2048), RightOverview: make([]int, 2048)}
		total := max(st.LeftTotal, st.RightTotal)
		over := func(bins []int, start, n int64, kind int) {
			if n <= 0 {
				return
			}
			bin := func(line int64) int { return min(len(bins)-1, int(float64(line)/float64(total)*float64(len(bins)))) }
			for i := bin(start); i <= bin(start+n-1); i++ {
				bins[i] = max(bins[i], kind)
			}
		}
		err = editorbuffer.CompareWithOptions(ctx, l, r, func(d editorbuffer.Difference) error {
			c.diffs = append(c.diffs, Diff{Left: d.Left, Right: d.Right, LeftCount: d.LeftCount, RightCount: d.RightCount})
			p := min(d.LeftCount, d.RightCount)
			over(st.LeftOverview, d.Left, p, 3)
			over(st.RightOverview, d.Right, p, 3)
			over(st.LeftOverview, d.Left+p, d.LeftCount-p, 1)
			over(st.RightOverview, d.Right+p, d.RightCount-p, 2)
			st.Count++
			st.ChangedRows += max(d.LeftCount, d.RightCount)
			return nil
		}, func(p editorbuffer.CompareProgress) {
			st.LeftLines, st.RightLines, st.LeftBytes, st.RightBytes = p.LeftLines, p.RightLines, p.LeftBytes, p.RightBytes
		}, editorbuffer.CompareOptions{Spaces: req.Spaces})
		if err != nil {
			return err
		}
		st.LeftLines, st.RightLines, st.Done = st.LeftTotal, st.RightTotal, true
		c.st = st
		c.st.Rows = int64(len(c.display(0)))
		st = c.st
		return roundTrip(st, out)
	}
	if req.ID != c.id {
		if req.Action == "cancel" {
			return nil
		}
		return errors.New("Comparison has closed. Choose Compare to start again.")
	}
	side := 0
	if req.Side == "right" {
		side = 1
	}
	switch req.Action {
	case "cancel":
		c.id = ""
		return nil
	case "status":
		return roundTrip(c.st, out)
	case "page":
		end := min(int64(len(c.diffs)), req.Start+int64(req.Limit))
		return roundTrip(map[string]any{"start": req.Start, "differences": c.diffs[min(req.Start, end):end]}, out)
	case "locate":
		index, peer := 0, req.Line
		for index < len(c.diffs) && c.diffs[index].at(side) <= req.Line {
			index++
		}
		if index > 0 {
			p := c.diffs[index-1]
			rel := req.Line - p.at(side)
			if rel < p.count(side) {
				peer = p.at(1-side) + min(rel, max(0, p.count(1-side)-1))
				index--
			} else {
				peer = p.at(1-side) + p.count(1-side) + rel - p.count(side)
			}
		}
		var ds []Diff
		for n := index; n < len(c.diffs) && len(ds) < req.Limit; n++ {
			if c.diffs[n].at(side) > req.End {
				break
			}
			ds = append(ds, c.diffs[n])
		}
		if ds == nil {
			ds = []Diff{}
		}
		return roundTrip(map[string]any{"aligned": true, "peerLine": peer, "start": index, "differences": ds}, out)
	case "changed-rows":
		runs := []changedRun{}
		row, end := int64(0), req.Start+int64(req.Limit)
		at := req.Start
		for _, d := range c.diffs {
			n := max(d.LeftCount, d.RightCount)
			if at < end && at < row+n && at >= row {
				next := min(end, row+n)
				runs = append(runs, changedRun{Diff: d, Offset: at - row, Count: next - at})
				at = next
			}
			row += n
		}
		return roundTrip(runs, out)
	case "alignment":
		disp := c.display(side)
		row, found := int64(0), false
		var gaps []alignGap
		for r, v := range disp {
			if v == req.Line && !found {
				row, found = int64(r), true
			}
			if v < 0 && -v-1 >= req.Line && -v-1 <= req.End && (len(gaps) == 0 || gaps[len(gaps)-1].Line != -v-1) {
				gaps = append(gaps, alignGap{Line: -v - 1})
			}
			if v < 0 && len(gaps) > 0 && gaps[len(gaps)-1].Line == -v-1 {
				gaps[len(gaps)-1].Count++
			}
		}
		for _, g := range gaps {
			if g.Line == req.Line {
				row -= g.Count
			}
		}
		if gaps == nil {
			gaps = []alignGap{}
		}
		return roundTrip(alignLayout{Row: row, Gaps: gaps}, out)
	case "alignment-row":
		disp := c.display(side)
		v := disp[min(req.Line, int64(len(disp)-1))]
		if v < 0 {
			return roundTrip(alignRow{Line: -v - 1, Gap: 1}, out)
		}
		return roundTrip(alignRow{Line: v}, out)
	case "map":
		marks := func(right int) []int {
			m := make([]int, req.End-req.Start)
			for _, d := range c.diffs {
				for line := max(req.Start, d.at(right)); line < min(req.End, d.at(right)+d.count(right)); line++ {
					kind := 1 + right
					if line-d.at(right) < d.count(1-right) {
						kind = 3
					}
					m[line-req.Start] = kind
				}
			}
			return m
		}
		return roundTrip(map[string]any{"left": marks(0), "right": marks(1)}, out)
	}
	return errors.New("Unsupported comparison action.")
}

// display lists side's display rows: a line, or -(1+line) for a gap row
// before line.
func (c *fakeCompare) display(side int) []int64 {
	var out []int64
	total := c.st.LeftTotal
	if side == 1 {
		total = c.st.RightTotal
	}
	line := int64(0)
	for _, d := range c.diffs {
		for ; line < d.at(side)+d.count(side); line++ {
			out = append(out, line)
		}
		for k := d.count(side); k < d.count(1-side); k++ {
			out = append(out, -(line + 1))
		}
	}
	for ; line < total; line++ {
		out = append(out, line)
	}
	return out
}
