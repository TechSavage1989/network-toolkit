package tools

import (
	"math"
	"math/big"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	ui "networktoolkit/internal/nativeui"
)

// ListCol is one column of a data list (typedColumn() in index.html).
type ListCol struct {
	ID, Name string
	// Type is "", "number", "port", "date", "ip" or "endpoint" (sorting).
	Type string
	// Value is the sort and search value; Text the shown text (Value's
	// scalar when nil).
	Value func(row any) any
	Text  func(row any) string
	Mono  bool
	Muted bool
	// Pill shows the cell as a .pill.
	Pill func(row any) (status, text string)
	// Button shows a .btn.small.ghost.
	Button func(row any) (text string, onClick func())
	NoSort bool
	// Check shows a checkbox cell; HeadCheck a checkbox as the header.
	Check     func(row any) (checked bool, toggle func())
	HeadCheck func() (checked bool, toggle func())
	// Width fixes the column's width (padding included).
	Width float64
}

func (c ListCol) text(row any) string {
	if c.Text != nil {
		return c.Text(row)
	}
	if c.Value == nil {
		return ""
	}
	return scalar(c.Value(row))
}

// ListConfig is dataList()'s config.
type ListConfig struct {
	ID, View, Name string
	Columns        []ListCol
	Rows           func() []any
	Search         func(row any) string
	DefaultSort    string
	DefaultDesc    bool
	PageSize       int
	// Card draws a row as a card (card mode); CardGap is the cards' gap.
	Card    func(row any) ui.Widget
	CardGap float64
	Empty   string
	NoTools bool
	// Placeholder of the filter field ("Filter <name>..." by default).
	Placeholder string
	// StatusOptions adds the status select; Status is a row's status.
	StatusOptions [][2]string
	Status        func(row any) string
	// CardGrid lays the cards out in a grid (cardClass "grid …").
	CardGrid func(g *Grid, contentW float64)
}

// listPref is a saved list preference (normalizeListPreference).
type listPref struct {
	Query         string `json:"query"`
	Sort          string `json:"sort"`
	Direction     string `json:"direction"`
	Status        string `json:"status"`
	RespondedOnly bool   `json:"respondedOnly"`
}

func (e *env) listPref(view, defSort string, desc bool) listPref {
	var all map[string]listPref
	e.app.State.Get("listPreferences", &all)
	p, ok := all[view]
	if !ok {
		p = listPref{Sort: defSort, Direction: "asc", Status: "all"}
		if desc {
			p.Direction = "desc"
		}
	}
	if p.Direction != "desc" {
		p.Direction = "asc"
	}
	if p.Status == "" {
		p.Status = "all"
	}
	if len(p.Query) > 300 && !strings.HasPrefix(view, "network:") {
		p.Query = p.Query[:300]
	}
	return p
}

// saveListPref keeps at most 160 views, the newest last, as saveListPreference.
func (e *env) saveListPref(view string, p listPref) {
	var raw map[string]any
	e.app.State.Get("listPreferences", &raw)
	if raw == nil {
		raw = map[string]any{}
	}
	var order []string
	var keyed map[string]jsonRaw
	_ = keyed
	order = orderedKeys(e.app.State.Raw("listPreferences"))
	delete(raw, view)
	out := orderedMap{}
	for _, k := range order {
		if v, ok := raw[k]; ok && k != view {
			out = append(out, kv{k, v})
		}
	}
	out = append(out, kv{view, p})
	if len(out) > 160 {
		out = out[len(out)-160:]
	}
	_ = e.app.State.Set("listPreferences", out)
}

var (
	emptyValues = map[string]bool{"-": true, "Not recorded": true, "Not reported": true, "Not available": true, "Not measured": true, "Unknown": true, "None reported": true}
	reLeadNum   = regexp.MustCompile(`^[+-]?\d+(?:\.\d+)?`)
)

func valueEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == "" || emptyValues[x]
	case []string:
		return len(x) == 0
	}
	return false
}

func valueString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []string:
		return strings.Join(x, ", ")
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return scalar(v)
}

func valueNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	}
	m := reLeadNum.FindString(strings.ReplaceAll(valueString(v), ",", ""))
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	return f, err == nil
}

// addressKey is addressSortParts: family, value, prefix and port.
func addressKey(v string) (fam int, n *big.Int, prefix, port int, zone string, ok bool) {
	text := strings.TrimSpace(v)
	port, prefix = -1, -1
	if strings.HasPrefix(text, "[") {
		if i := strings.Index(text, "]"); i > 0 {
			rest := text[i+1:]
			text = text[1:i]
			if strings.HasPrefix(rest, ":") {
				port, _ = strconv.Atoi(rest[1:])
			}
		}
	} else if m := regexp.MustCompile(`^(\d+\.\d+\.\d+\.\d+):(\d+)$`).FindStringSubmatch(text); m != nil {
		text = m[1]
		port, _ = strconv.Atoi(m[2])
	}
	if i := strings.Index(text, "/"); i >= 0 {
		p, err := strconv.Atoi(text[i+1:])
		if err != nil {
			return 0, nil, 0, 0, "", false
		}
		prefix, text = p, text[:i]
	}
	if i := strings.Index(text, "%"); i >= 0 {
		zone, text = text[i+1:], text[:i]
	}
	ip := net.ParseIP(text)
	if ip == nil {
		return 0, nil, 0, 0, "", false
	}
	if v4 := ip.To4(); v4 != nil && !strings.Contains(text, ":") {
		return 4, new(big.Int).SetBytes(v4), prefix, port, zone, true
	}
	return 6, new(big.Int).SetBytes(ip.To16()), prefix, port, zone, true
}

// compareValues is compareListValues.
func compareValues(a, b any, typ string) int {
	ea, eb := valueEmpty(a), valueEmpty(b)
	if ea || eb {
		switch {
		case ea == eb:
			return 0
		case ea:
			return 1
		}
		return -1
	}
	switch typ {
	case "number", "port":
		an, ok1 := valueNumber(a)
		bn, ok2 := valueNumber(b)
		if ok1 && ok2 {
			return sign(an - bn)
		}
	case "date":
		at, ok1 := parseTime(valueString(a))
		bt, ok2 := parseTime(valueString(b))
		if ok1 && ok2 {
			return at.Compare(bt)
		}
		if !ok1 || !ok2 {
			switch {
			case ok1:
				return -1
			case ok2:
				return 1
			}
			return 0
		}
	case "ip", "endpoint":
		fa, na, pa, qa, za, ok1 := addressKey(valueString(a))
		fb, nb, pb, qb, zb, ok2 := addressKey(valueString(b))
		if ok1 && ok2 {
			if fa != fb {
				return fa - fb
			}
			if c := na.Cmp(nb); c != 0 {
				return c
			}
			if pa != pb {
				return pa - pb
			}
			if qa != qb {
				return qa - qb
			}
			return naturalCompare(za, zb)
		}
	}
	return naturalCompare(valueString(a), valueString(b))
}

func sign(f float64) int {
	switch {
	case f < 0:
		return -1
	case f > 0:
		return 1
	}
	return 0
}

// naturalCompare is localeCompare with numeric:true, sensitivity:"base".
func naturalCompare(a, b string) int {
	ar, br := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if unicode.IsDigit(ar[i]) && unicode.IsDigit(br[j]) {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			x := strings.TrimLeft(string(ar[si:i]), "0")
			y := strings.TrimLeft(string(br[sj:j]), "0")
			if len(x) != len(y) {
				return len(x) - len(y)
			}
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
			continue
		}
		ca, cb := ar[i], br[j]
		pa, pb := punctFirst(ca), punctFirst(cb)
		if pa != pb {
			return pa - pb
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		i++
		j++
	}
	return (len(ar) - i) - (len(br) - j)
}

// punctFirst orders punctuation and spaces before digits before letters, as ICU does.
func punctFirst(r rune) int {
	switch {
	case unicode.IsLetter(r):
		return 2
	case unicode.IsDigit(r):
		return 1
	}
	return 0
}

// listRows filters and sorts as dataListRows does.
func listRows(cfg *ListConfig, p listPref) []any {
	q := strings.ToLower(strings.TrimSpace(p.Query))
	var rows []any
	for _, r := range cfg.Rows() {
		if cfg.Status != nil && p.Status != "" && p.Status != "all" && cfg.Status(r) != p.Status {
			continue
		}
		if q != "" {
			var hay string
			if cfg.Search != nil {
				hay = cfg.Search(r)
			} else {
				parts := make([]string, len(cfg.Columns))
				for i, c := range cfg.Columns {
					if c.Value != nil {
						parts[i] = valueString(c.Value(r))
					}
				}
				hay = strings.Join(parts, " ")
			}
			if !strings.Contains(strings.ToLower(hay), q) {
				continue
			}
		}
		rows = append(rows, r)
	}
	var col *ListCol
	for i := range cfg.Columns {
		if cfg.Columns[i].ID == p.Sort && !cfg.Columns[i].NoSort && cfg.Columns[i].Value != nil {
			col = &cfg.Columns[i]
		}
	}
	if col == nil {
		return rows
	}
	type entry struct {
		row   any
		idx   int
		val   any
		empty bool
	}
	es := make([]entry, len(rows))
	for i, r := range rows {
		v := col.Value(r)
		em := valueEmpty(v)
		if col.Type == "date" {
			if _, ok := parseTime(valueString(v)); !ok {
				em = true
			}
		}
		es[i] = entry{r, i, v, em}
	}
	desc := p.Direction == "desc"
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.empty || b.empty {
			if a.empty == b.empty {
				return a.idx < b.idx
			}
			return !a.empty
		}
		c := compareValues(a.val, b.val, col.Type)
		if desc {
			c = -c
		}
		if c != 0 {
			return c < 0
		}
		return a.idx < b.idx
	})
	out := make([]any, len(es))
	for i, e := range es {
		out[i] = e.row
	}
	return out
}

// DataList is dataList(): filter field, sort, count, a table or cards, and
// the page footer with Previous and Next.
type DataList struct {
	ui.Box
	e       *env
	cfg     *ListConfig
	page    int
	query   *ui.TextField
	sortSel *ui.Select
	// statusSel is the status filter (StatusOptions).
	statusSel *ui.Select
	count     *ui.Label
	content   *ui.Box
	foot      *ui.Box
	table     *listTable
}

func (e *env) dataList(cfg *ListConfig) *DataList {
	if cfg.PageSize == 0 {
		cfg.PageSize = 100
	}
	d := &DataList{e: e, cfg: cfg}
	d.Axis, d.Align = ui.AxisColumn, ui.AlignStretch
	p := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
	ph := cfg.Placeholder
	if ph == "" {
		name := cfg.Name
		if name == "" {
			name = "entries"
		}
		ph = "Filter " + name + "..."
	}
	d.query = ui.NewTextField(ph, func(v string) {
		if len(v) > 300 {
			v = v[:300]
		}
		pr := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
		pr.Query = v
		e.saveListPref(cfg.View, pr)
		d.page = 0
		d.Refresh()
	})
	d.query.SetValue(p.Query)
	d.query.FontSize, d.query.Height = 11, 31
	d.query.Clear = true
	q := &ui.Box{Node: ui.Node{Children: []ui.Widget{d.query}, Grow: 1, MinW: 160}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	tools := ui.HBox(8, q)
	tools.Wrap = true
	if cfg.StatusOptions != nil {
		var opts []ui.Option
		for _, o := range cfg.StatusOptions {
			opts = append(opts, ui.Option{Value: o[0], Text: o[1]})
		}
		st := p.Status
		if st == "" {
			st = "all"
		}
		d.statusSel = ui.NewSelect(opts, st, func(v string) {
			pr := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
			pr.Status = v
			e.saveListPref(cfg.View, pr)
			d.page = 0
			d.Refresh()
		})
		d.statusSel.Small = true
		d.statusSel.Label = "Filter " + cfg.Name + " by status"
		tools.Children = append(tools.Children, d.statusSel)
	}
	if cfg.Card != nil {
		var opts []ui.Option
		for _, c := range cfg.Columns {
			if c.NoSort {
				continue
			}
			opts = append(opts, ui.Option{Value: c.ID + "|asc", Text: c.Name + " · ascending"}, ui.Option{Value: c.ID + "|desc", Text: c.Name + " · descending"})
		}
		d.sortSel = ui.NewSelect(opts, p.Sort+"|"+p.Direction, func(v string) {
			i := strings.LastIndex(v, "|")
			pr := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
			pr.Sort, pr.Direction = v[:i], v[i+1:]
			e.saveListPref(cfg.View, pr)
			d.Refresh()
		})
		d.sortSel.Small = true
		d.sortSel.MaxW = 230
		tools.Children = append(tools.Children, d.sortSel)
	}
	reset := ui.NewButton("Reset", "", ui.BtnGhost, func() {
		pr := listPref{Sort: cfg.DefaultSort, Direction: "asc", Status: "all"}
		if cfg.DefaultDesc {
			pr.Direction = "desc"
		}
		e.saveListPref(cfg.View, pr)
		d.query.SetValue("")
		if d.sortSel != nil {
			d.sortSel.Value = pr.Sort + "|" + pr.Direction
		}
		if d.statusSel != nil {
			d.statusSel.Value = "all"
		}
		d.page = 0
		d.Refresh()
	})
	reset.Small = true
	d.count = ui.Text("", 10, ui.WeightNormal, ui.ToneFaint)
	tools.Children = append(tools.Children, reset, d.count)
	tools.Style.Padding = ui.Sym(10, 0)
	d.content = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	d.foot = &ui.Box{Axis: ui.AxisRow, Align: ui.AlignCenter, Justify: ui.AlignBetween, Gap: 12, Wrap: true}
	d.foot.Style.Padding = ui.Sym(10, 0)
	if !cfg.NoTools {
		d.Children = append(d.Children, tools)
	}
	d.Children = append(d.Children, d.content, d.foot)
	d.Refresh()
	return d
}

// Refresh draws the rows again (after the data or a preference changed).
func (d *DataList) Refresh() {
	cfg := d.cfg
	p := d.e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
	rows := listRows(cfg, p)
	d.count.Text = num(float64(len(rows)), 0) + " matching"
	size := cfg.PageSize
	pages := (len(rows) + size - 1) / size
	if d.page > pages-1 {
		d.page = pages - 1
	}
	if d.page < 0 {
		d.page = 0
	}
	start := d.page * size
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	shown := rows[start:end]
	empty := cfg.Empty
	if empty == "" {
		empty = "No results have been recorded."
	}
	if len(cfg.Rows()) > 0 {
		empty = "No results match the current filters."
	}
	if cfg.Card != nil {
		if len(shown) == 0 {
			d.content.Children = []ui.Widget{listEmpty(empty)}
		} else {
			var kids []ui.Widget
			for _, r := range shown {
				kids = append(kids, cfg.Card(r))
			}
			if cfg.CardGrid != nil {
				g := &Grid{Gap: 16, Responsive: cfg.CardGrid}
				g.Children = kids
				d.content.Children = []ui.Widget{g}
			} else {
				g := &ui.Box{Axis: ui.AxisColumn, Gap: cfg.CardGap, Align: ui.AlignStretch}
				g.Children = kids
				d.content.Children = []ui.Widget{g}
			}
		}
	} else {
		if d.table == nil {
			d.table = &listTable{list: d}
		}
		d.table.rows, d.table.empty, d.table.pref = shown, empty, p
		d.content.Children = []ui.Widget{d.table}
	}
	text := "0 matching"
	if len(rows) > 0 {
		text = num(float64(start+1), 0) + " to " + num(float64(end), 0) + " of " + num(float64(len(rows)), 0) + " matching"
	}
	text += " · " + num(float64(len(cfg.Rows())), 0) + " total"
	d.foot.Children = []ui.Widget{ui.Text(text, 10, ui.WeightNormal, ui.ToneMuted)}
	if len(rows) > size {
		prev := ui.NewButton("Previous", "", ui.BtnGhost, func() { d.page--; d.Refresh() })
		next := ui.NewButton("Next", "", ui.BtnGhost, func() { d.page++; d.Refresh() })
		prev.Small, next.Small = true, true
		prev.Disabled = d.page == 0
		next.Disabled = end >= len(rows)
		d.foot.Children = append(d.foot.Children, ui.HBox(6, prev, next))
	}
	if d.e != nil && lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func listEmpty(text string) ui.Widget {
	l := &ui.Label{Text: text, Size: 11, Tone: ui.ToneMuted, Wrap: true}
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{centred(l)}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.Style.Padding = ui.Sym(26, 15)
	return b
}

// listTable is .table-wrap > table.data-table: sortable headings, rows with
// text, pills and small ghost buttons, hover and keyboard focus.
type listTable struct {
	ui.Node
	list   *DataList
	rows   []any
	empty  string
	pref   listPref
	widths []float64
	rowY   []float64
	rowH   []float64
	hotBtn [2]int
	press  [2]int
}

const (
	thH     = 34.0 // 9 + 15 (10 px × 1.5) + 9 + 1 border
	cellPad = 12.0
)

func (t *listTable) cols() []ListCol { return t.list.cfg.Columns }

func (t *listTable) cellWidth(x *ui.Ctx, c ListCol, row any) float64 {
	switch {
	case c.Pill != nil:
		st, tx := c.Pill(row)
		if tx == "" {
			tx = label(st)
		}
		return pillWidth(x, st, tx)
	case c.Button != nil:
		tx, _ := c.Button(row)
		return x.Measure(x.Theme.SansFont(11, ui.WeightSemibold), tx).W + 18 + 2
	}
	f := x.Theme.SansFont(11, ui.WeightNormal)
	if c.Mono {
		f = x.Theme.MonoFont(11, ui.WeightNormal)
	}
	return x.Measure(f, c.text(row)).W
}

// layoutCols is the browser's automatic table layout for cells with
// overflow-wrap:anywhere: a column's minimum is its header (th is nowrap) or
// its pill or button, its maximum its widest content. Extra width is shared
// by maximum; a narrower table gives each column its minimum plus the same
// share of what it wants beyond it, and the text wraps.
func (t *listTable) layoutCols(x *ui.Ctx, w float64) {
	cols := t.cols()
	want := make([]float64, len(cols))
	least := make([]float64, len(cols))
	hf := x.Theme.SansFont(10, ui.WeightBold)
	for i, c := range cols {
		if c.Width > 0 {
			want[i], least[i] = c.Width, c.Width
			continue
		}
		head := x.Measure(hf, c.Name).W
		if !c.NoSort && c.Name != "" {
			head += 8 + x.Measure(x.Theme.SansFont(8, ui.WeightHeavy), "Desc").W
		}
		want[i], least[i] = head, head
		for _, r := range t.rows {
			cw := t.cellWidth(x, c, r)
			want[i] = math.Max(want[i], cw)
			if c.Pill != nil || c.Button != nil {
				least[i] = math.Max(least[i], cw)
			}
		}
		want[i] += 2 * cellPad
		least[i] += 2 * cellPad
	}
	total, minTotal := 0.0, 0.0
	for i := range want {
		total += want[i]
		minTotal += least[i]
	}
	t.widths = make([]float64, len(cols))
	switch {
	case total <= w:
		for i := range want {
			t.widths[i] = want[i] + (w-total)*want[i]/total
		}
	case minTotal >= w:
		copy(t.widths, least)
	default:
		ratio := (w - minTotal) / (total - minTotal)
		for i := range want {
			t.widths[i] = least[i] + (want[i]-least[i])*ratio
		}
	}
}

// cellLines wraps a text cell to its column (overflow-wrap:anywhere).
func (t *listTable) cellLines(x *ui.Ctx, ci int, row any) []string {
	c := t.cols()[ci]
	f := x.Theme.SansFont(11, ui.WeightNormal)
	if c.Mono {
		f = x.Theme.MonoFont(11, ui.WeightNormal)
	}
	return wrapAnywhere(x, f, c.text(row), t.widths[ci]-2*cellPad)
}

// wrapAnywhere breaks at spaces, and inside a word only when the word alone
// is wider than w.
func wrapAnywhere(x *ui.Ctx, f ui.Font, s string, w float64) []string {
	if w <= 0 || x.Measure(f, s).W <= w {
		return []string{s}
	}
	var out []string
	for _, line := range wrapLines(x, f, s, w) {
		for x.Measure(f, line).W > w {
			r := []rune(line)
			n := 1
			for n < len(r) && x.Measure(f, string(r[:n+1])).W <= w {
				n++
			}
			out = append(out, string(r[:n]))
			line = string(r[n:])
		}
		out = append(out, line)
	}
	return out
}

func (t *listTable) rowHeight(c []ListCol) float64 {
	h := 36.5
	for _, col := range c {
		if col.Button != nil {
			h = math.Max(h, 10+29+10)
		} else if col.Pill != nil {
			h = math.Max(h, 10+24.5+10)
		}
	}
	return h
}

func (t *listTable) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	w := avail.W
	if math.IsInf(w, 1) {
		w = 800
	}
	h := thH
	if len(t.rows) == 0 {
		h += 26*2 + 16.5
	} else {
		t.layoutCols(x, w)
		for _, rh := range t.heights(x) {
			h += rh + 1
		}
	}
	return ui.Size{W: w, H: h}
}

// heights are the rows' heights at the current column widths.
func (t *listTable) heights(x *ui.Ctx) []float64 {
	base := t.rowHeight(t.cols())
	out := make([]float64, len(t.rows))
	for ri, row := range t.rows {
		h := base
		for ci, c := range t.cols() {
			if c.Pill == nil && c.Button == nil && c.Check == nil {
				h = math.Max(h, float64(len(t.cellLines(x, ci, row)))*16.5+20)
			}
		}
		out[ri] = h
	}
	return out
}

func (t *listTable) Layout(x *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.layoutCols(x, r.W)
	t.rowY, t.rowH = t.rowY[:0], t.rowH[:0]
	y := r.Y + thH
	for _, h := range t.heights(x) {
		t.rowY = append(t.rowY, y)
		t.rowH = append(t.rowH, h)
		y += h + 1
	}
}

func (t *listTable) colX(i int) float64 {
	x := t.Bounds.X
	for j := 0; j < i; j++ {
		x += t.widths[j]
	}
	return x
}

func (t *listTable) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	r := t.Bounds
	c.PushClip(r)
	defer c.PopClip()
	head := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: thH}
	c.FillRect(head, th.Panel2)
	c.FillRect(ui.Rect{X: r.X, Y: head.Bottom() - 1, W: r.W, H: 1}, th.Border)
	hf := th.SansFont(10, ui.WeightBold)
	sf := th.SansFont(8, ui.WeightNormal)
	ptr := x.Pointer()
	for i, col := range t.cols() {
		cell := ui.Rect{X: t.colX(i) + cellPad, Y: head.Y, W: t.widths[i] - 2*cellPad, H: head.H - 1}
		tone := th.Muted
		if !col.NoSort && x.Hovered(t) && cell.Contains(ptr) {
			tone = th.Accent
		}
		if col.HeadCheck != nil {
			on, _ := col.HeadCheck()
			paintCheck(x, c, ui.Rect{X: cell.X, Y: head.Y + (thH-1-14)/2, W: 14, H: 14}, on)
			continue
		}
		s := ui.TextFits(c, hf, col.Name, cell.W)
		ui.TextCentered(c, hf, tone, cell.X, cell, s)
		if !col.NoSort && col.Name != "" {
			ind, ic := "Sort", th.Faint.WithAlpha(0.65)
			f := sf
			if t.pref.Sort == col.ID {
				ind, ic = "Asc", th.Accent
				if t.pref.Direction == "desc" {
					ind = "Desc"
				}
				f = th.SansFont(8, ui.WeightHeavy)
			}
			ui.TextCentered(c, f, ic, cell.X+c.MeasureText(hf, s).W+8, cell, ind)
		}
	}
	if len(t.rows) == 0 {
		f := th.SansFont(11, ui.WeightNormal)
		body := ui.Rect{X: r.X, Y: head.Bottom(), W: r.W, H: r.Bottom() - head.Bottom()}
		w := c.MeasureText(f, t.empty).W
		ui.TextCentered(c, f, th.Muted, body.X+(body.W-w)/2, body, t.empty)
		return
	}
	f := th.SansFont(11, ui.WeightNormal)
	mf := th.MonoFont(11, ui.WeightNormal)
	for ri, row := range t.rows {
		rr := ui.Rect{X: r.X, Y: t.rowY[ri], W: r.W, H: t.rowH[ri]}
		if hr := (ui.Rect{X: rr.X, Y: rr.Y, W: rr.W, H: rr.H + 1}); x.Hovered(t) && hr.Contains(ptr) {
			c.FillRect(rr, ui.Mix(th.Hover, 0.55, ui.Transparent))
		}
		if ri < len(t.rows)-1 {
			c.FillRect(ui.Rect{X: r.X, Y: rr.Bottom(), W: r.W, H: 1}, th.Line)
		}
		for i, col := range t.cols() {
			cell := ui.Rect{X: t.colX(i) + cellPad, Y: rr.Y + 10, W: t.widths[i] - 2*cellPad, H: rr.H - 20}
			switch {
			case col.Check != nil:
				on, _ := col.Check(row)
				paintCheck(x, c, ui.Rect{X: cell.X, Y: cell.Y + 1.25, W: 14, H: 14}, on)
			case col.Pill != nil:
				st, tx := col.Pill(row)
				if tx == "" {
					tx = label(st)
				}
				paintPill(x, c, ui.Rect{X: cell.X, Y: cell.Y, W: pillWidth(x, st, tx), H: 24.5}, st, tx)
			case col.Button != nil:
				tx, _ := col.Button(row)
				br := t.buttonRect(x, ri, i)
				bg, bd := ui.Transparent, ui.Transparent
				if t.hotBtn == [2]int{ri + 1, i} && x.Hovered(t) {
					bg, bd = th.Hover, th.Faint
				}
				c.FillRoundRect(br, 7, bg)
				c.StrokeRoundRect(br, 7, 1, bd)
				bf := th.SansFont(11, ui.WeightSemibold)
				ui.TextCentered(c, bf, th.Text, br.X+(br.W-c.MeasureText(bf, tx).W)/2, br, tx)
			default:
				font := f
				if col.Mono {
					font = mf
				}
				tone := th.Text
				if col.Muted {
					tone = th.Muted
				}
				pad := (16.5 - c.MeasureText(font, "Ag").H) / 2
				for li, s := range t.cellLines(x, i, row) {
					c.Text(font, tone, cell.X, cell.Y+pad+float64(li)*16.5, s)
				}
			}
		}
	}
}

func (t *listTable) buttonRect(x *ui.Ctx, ri, ci int) ui.Rect {
	col := t.cols()[ci]
	tx, _ := col.Button(t.rows[ri])
	w := x.Measure(x.Theme.SansFont(11, ui.WeightSemibold), tx).W + 20
	return ui.Rect{X: t.colX(ci) + cellPad, Y: t.rowY[ri] + 10, W: w, H: 29}
}

func (t *listTable) hit(x *ui.Ctx, p ui.Point) (row, col int, head bool) {
	if p.Y < t.Bounds.Y+thH {
		for i := range t.cols() {
			if p.X >= t.colX(i) && p.X < t.colX(i)+t.widths[i] {
				return -1, i, true
			}
		}
		return -1, -1, true
	}
	for ri := range t.rows {
		if p.Y >= t.rowY[ri] && p.Y < t.rowY[ri]+t.rowH[ri]+1 {
			for i, c := range t.cols() {
				if c.Button != nil && t.buttonRect(x, ri, i).Contains(p) {
					return ri, i, false
				}
				if c.Check != nil && p.X >= t.colX(i) && p.X < t.colX(i)+t.widths[i] {
					return ri, i, false
				}
			}
			return ri, -1, false
		}
	}
	return -1, -1, false
}

func (t *listTable) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		r, c, head := t.hit(x, e.Pos)
		t.hotBtn = [2]int{}
		if !head && c >= 0 {
			t.hotBtn = [2]int{r + 1, c}
		}
		if (head && c >= 0 && !t.cols()[c].NoSort) || (!head && c >= 0) {
			x.Host.SetCursor(ui.CursorHand)
		}
		x.Invalidate()
		return true
	case ui.MouseDown:
		r, c, head := t.hit(x, e.Pos)
		t.press = [2]int{r + 1, c}
		_ = head
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		r, c, head := t.hit(x, e.Pos)
		if e.Button != ui.ButtonLeft || t.press != [2]int{r + 1, c} || c < 0 {
			return true
		}
		if head {
			col := t.cols()[c]
			if col.HeadCheck != nil {
				if _, toggle := col.HeadCheck(); toggle != nil {
					toggle()
				}
				return true
			}
			if col.NoSort {
				return true
			}
			d := t.list
			p := d.e.listPref(d.cfg.View, d.cfg.DefaultSort, d.cfg.DefaultDesc)
			if p.Sort == col.ID {
				if p.Direction == "asc" {
					p.Direction = "desc"
				} else {
					p.Direction = "asc"
				}
			} else {
				p.Sort, p.Direction = col.ID, "asc"
			}
			d.e.saveListPref(d.cfg.View, p)
			d.Refresh()
			return true
		}
		col := t.cols()[c]
		if col.Check != nil {
			if _, toggle := col.Check(t.rows[r]); toggle != nil {
				toggle()
			}
			return true
		}
		if _, on := col.Button(t.rows[r]); on != nil {
			on()
		}
		return true
	}
	return false
}

// paintCheck draws a 14 px checkbox (the page's native input, accent-color).
func paintCheck(x *ui.Ctx, c ui.Canvas, r ui.Rect, on bool) {
	th := x.Theme
	if on {
		c.FillRoundRect(r, 3, th.Accent)
		c.StrokePath([][]ui.Point{{{X: r.X + 3.2, Y: r.Y + 7.2}, {X: r.X + 5.8, Y: r.Y + 9.8}, {X: r.X + 10.8, Y: r.Y + 4.4}}}, 1.8, th.PrimaryText)
		return
	}
	c.FillRoundRect(r, 3, th.Input)
	c.StrokeRoundRect(r, 3, 1, th.Faint)
}
