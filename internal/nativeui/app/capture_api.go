package app

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"networktoolkit/internal/capture"
)

// The packet capture page talks to the same /api/packet-captures routes as
// web/assets/packet-capture.js, with the same parameters, so the engine's
// checks (recording consent through Windows approval, filter validation,
// export limits) apply unchanged.

// captureInfo is packetCaptureInfo (cmd/network-toolkit/packet_capture.go).
type captureInfo struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	State       string          `json:"state"`
	Engine      string          `json:"engine"`
	Started     time.Time       `json:"started"`
	Finished    *time.Time      `json:"finished,omitempty"`
	Options     capture.Options `json:"options"`
	Count       int             `json:"count"`
	Bytes       int             `json:"bytes"`
	Observed    uint64          `json:"observed"`
	Lost        uint64          `json:"lost"`
	Overwritten uint64          `json:"overwritten"`
	Revision    uint64          `json:"revision"`
	Note        string          `json:"note,omitempty"`
	Error       string          `json:"error,omitempty"`
}

// active is captureActive.
func (c captureInfo) active() bool {
	return c.State == "starting" || c.State == "running" || c.State == "stopping"
}

type captureCaps struct {
	Available  bool                `json:"available"`
	Live       bool                `json:"live"`
	File       bool                `json:"file"`
	Elevated   bool                `json:"elevated"`
	Note       string              `json:"note"`
	Interfaces []capture.Interface `json:"interfaces"`
}

type packetWindow struct {
	Capture     captureInfo      `json:"capture"`
	Total       int              `json:"total"`
	Offset      int              `json:"offset"`
	Packets     []capture.Packet `json:"packets"`
	NewestIndex int              `json:"newestIndex"`
	LocateIndex int              `json:"locateIndex"`
}

type packetDetail struct {
	Packet capture.Packet  `json:"packet"`
	Layers []capture.Layer `json:"layers"`
	Hex    string          `json:"hex"`
	ASCII  string          `json:"ascii"`
	Data   []byte          `json:"data"`
}

const captureAPI = "/api/packet-captures"

func (p *capturePage) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func (p *capturePage) get(path string, out any) error {
	ctx, cancel := p.ctx()
	defer cancel()
	return p.shell.Engine.Get(ctx, captureAPI+path, out)
}

func (p *capturePage) post(path string, body, out any) error {
	ctx, cancel := p.ctx()
	defer cancel()
	return p.shell.Engine.Post(ctx, captureAPI+path, body, out)
}

func (p *capturePage) del(path string) error {
	ctx, cancel := p.ctx()
	defer cancel()
	return p.shell.Engine.Do(ctx, "DELETE", captureAPI+path, nil, nil)
}

func (p *capturePage) importFile(name string, r io.Reader) (captureInfo, error) {
	var info captureInfo
	err := p.shell.Engine.PostRaw(context.Background(), captureAPI+"/import?name="+url.QueryEscape(name), "application/octet-stream", r, &info)
	return info, err
}

func (p *capturePage) download(path string) (io.ReadCloser, error) {
	return p.shell.Engine.Stream(context.Background(), "GET", captureAPI+path, nil)
}

// Display filters, as packetFilterExpression and parameters in the page.

var packetStatisticExpressions = map[string]string{
	"bytes": "frame.len > 0", "duration": "frame.time_recorded", "expert": "expert", "traffic": "frame.time_recorded",
	"dnsrequests": "dns.request", "dnsreplies": "dns.response",
	"tcpstarts": "tcp.flags.syn && !tcp.flags.ack && !tcp.flags.fin && !tcp.flags.rst",
	"tcpresets": "tcp.flags.rst", "icmperrors": "icmp.error",
}

var packetStatisticLabels = map[string]string{
	"packets": "Packets", "bytes": "Bytes", "duration": "Duration", "expert": "Decoder notes", "average": "Average packet",
	"traffic": "Average traffic", "dnsrequests": "Name lookups (DNS)", "dnsreplies": "Lookup answers",
	"tcpstarts": "Connections started", "tcpresets": "Connections cut off or refused", "icmperrors": "Delivery problems reported",
}

var packetStatisticExplanations = map[string]string{
	"packets":     "Shows all packets within the other active filters.",
	"bytes":       "Shows packets contributing nonzero displayed bytes.",
	"duration":    "Shows packets with recorded times that contribute to the observed span.",
	"expert":      "Shows packets with recorded decoder or capture notes; notes are not necessarily faults.",
	"average":     "Shows every contributing packet. The displayed average is an aggregate reference, not an individual packet.",
	"traffic":     "Shows timed packets contributing bytes to the aggregate observed average traffic rate.",
	"dnsrequests": "Shows assessed DNS requests contributing to this report, within the other display filters.",
	"dnsreplies":  "Shows assessed DNS replies contributing to this report, within the other display filters.",
	"tcpstarts":   "The report counts distinct connection attempts. Shows their captured initial SYN contributors; retries may contribute more than one packet per attempt.",
	"tcpresets":   "Shows captured TCP reset packets; a reset alone does not establish a fault.",
	"icmperrors":  "Shows assessed ICMP delivery and hop-limit messages; hop-limit messages may be expected during a trace route.",
}

func quotedFilter(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func (p *capturePage) filterExpression(includeStatistic bool) string {
	var parts []string
	add := func(s string) {
		if s != "" {
			parts = append(parts, "("+s+")")
		}
	}
	add(p.expression)
	if p.severityFilter != "any" {
		add(`frame.severity == "` + p.severityFilter + `"`)
	}
	if p.typeFilter != "any" {
		add("protocol == " + quotedFilter(p.typeFilter))
	}
	if includeStatistic {
		add(packetStatisticExpressions[p.statFilter])
	}
	return strings.Join(parts, " && ")
}

func (p *capturePage) hasFilters() bool {
	return p.expression != "" || p.query != "" || p.severityFilter != "any" || p.typeFilter != "any" || p.statFilter != ""
}

// parameters is the page's parameters(): the plain expression when nothing
// else narrows the view, otherwise every part joined.
func (p *capturePage) parameters(includeStatistic bool) url.Values {
	v := url.Values{}
	if e := p.filterExpression(includeStatistic); e != "" {
		if p.severityFilter == "any" && p.typeFilter == "any" && (!includeStatistic || packetStatisticExpressions[p.statFilter] == "") {
			v.Set("filter", p.expression)
		} else {
			v.Set("filter", e)
		}
	}
	if p.query != "" {
		v.Set("query", p.query)
	}
	return v
}

// Formatting helpers shared by the views.

func groupInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// formatBytes is the page's bytes(): B below 1 KiB, then KiB and MiB with one decimal.
func formatBytes(n float64) string {
	switch {
	case n < 1024:
		return strconv.FormatFloat(n, 'f', -1, 64) + " B"
	case n < 1048576:
		return strconv.FormatFloat(n/1024, 'f', 1, 64) + " KiB"
	}
	return strconv.FormatFloat(n/1048576, 'f', 1, 64) + " MiB"
}

// Recorded times follow resultTimePreferences (web/assets/result-time.js):
// a 12- or 24-hour clock, and local time, UTC or a named zone.
var (
	resultTimeMu    sync.RWMutex
	resultHour24    bool
	resultZoneMode  = "local"
	resultZone      *time.Location
	resultZoneLabel = "local"
)

// setResultTimePreferences applies the saved value (normalizePreferences).
func setResultTimePreferences(raw json.RawMessage) {
	var v struct {
		HourFormat string `json:"hourFormat"`
		ZoneMode   string `json:"zoneMode"`
		TimeZone   string `json:"timeZone"`
	}
	_ = json.Unmarshal(raw, &v)
	mode := v.ZoneMode
	if mode != "utc" && mode != "named" {
		mode = "local"
	}
	var loc *time.Location
	label := "local"
	switch mode {
	case "utc":
		loc, label = time.UTC, "UTC"
	case "named":
		name := strings.TrimSpace(v.TimeZone)
		if l, err := time.LoadLocation(name); err == nil && name != "" && len(name) <= 100 && name != "Local" {
			loc, label = l, name
		} else {
			mode = "local"
		}
	}
	resultTimeMu.Lock()
	resultHour24, resultZoneMode, resultZone, resultZoneLabel = v.HourFormat == "24", mode, loc, label
	resultTimeMu.Unlock()
}

func resultTime(t time.Time, date, zone bool) string {
	resultTimeMu.RLock()
	h24, loc := resultHour24, resultZone
	resultTimeMu.RUnlock()
	if loc != nil {
		t = t.In(loc)
	} else {
		t = t.Local()
	}
	layout := "03:04:05.000 PM"
	if h24 {
		layout = "15:04:05.000"
	}
	if date {
		layout = "01/02/2006, " + layout
	}
	if zone {
		layout += " MST"
	}
	return t.Format(layout)
}

// packetClock is the list's recorded time: date, time and milliseconds
// without the zone.
func packetClock(t time.Time) string {
	if t.IsZero() {
		return "Not recorded"
	}
	return resultTime(t, true, false)
}

// packetLocalTime is the same with the zone name.
func packetLocalTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "Not recorded"
	}
	return resultTime(*t, true, true)
}

// zoneLabel is NetworkToolkitResultTime.zoneLabel: local, UTC or the zone.
func zoneLabel() string {
	resultTimeMu.RLock()
	defer resultTimeMu.RUnlock()
	return resultZoneLabel
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
