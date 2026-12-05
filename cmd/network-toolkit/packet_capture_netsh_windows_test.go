//go:build windows

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"networktoolkit/internal/capture"
)

func TestPacketNetshStartArguments(t *testing.T) {
	o := capture.Options{MaxMB: 32, SnapLen: 128}
	got := strings.Join(packetNetshStartArgs(`C:\Temp dir\capture.etl`, o, false), " ")
	for _, want := range []string{"trace start capture=yes", `traceFile=C:\Temp dir\capture.etl`, "maxSize=32", "fileMode=circular", "report=disabled", "persistent=no", "correlation=disabled", "packetTruncateBytes=128"} {
		if !strings.Contains(got, want) {
			t.Fatalf("netsh arguments %q lack %q", got, want)
		}
	}
	if minimal := strings.Join(packetNetshStartArgs("x.etl", o, true), " "); strings.Contains(minimal, "packetTruncateBytes") || strings.Contains(minimal, "correlation") {
		t.Fatalf("minimal arguments %q", minimal)
	}
}

// TestPacketNetshTraceCapture records real traffic with netsh trace on the
// hosted runner (administrator), with a temporary folder whose path has a
// space, and reads the ETL file back as packets. It records twice: the first
// trace is stopped through the event trace API (packetNetshQuickStop), so the
// second start proves that netsh was left ready for the next capture.
func TestPacketNetshTraceCapture(t *testing.T) {
	if os.Getenv("TOOLKIT_NETSH_CAPTURE_TEST") != "1" {
		t.Skip("set TOOLKIT_NETSH_CAPTURE_TEST=1 on an administrator runner")
	}
	if !localElevated() {
		t.Fatal("this check needs an administrator process")
	}
	temp := filepath.Join(t.TempDir(), "with space")
	if e := os.MkdirAll(temp, 0o700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	for round := 1; round <= 2; round++ {
		packetNetshCaptureRound(t, round, temp)
	}
}

func packetNetshCaptureRound(t *testing.T, round int, temp string) {
	o := capture.Options{Interface: "nics", Duration: 8, MaxMB: 16}
	if e := o.Normalize(); e != nil {
		t.Fatal(e)
	}
	// netsh can take well over eight seconds to start the first capture on a
	// machine (it binds its capture filter to the adapters), so the eight
	// seconds of recording and the test traffic start when the trace is ready.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	recording, stopRecording := context.WithCancel(ctx)
	defer stopRecording()
	started := make(chan struct{})
	begun := time.Now()
	var recordEnd time.Time
	var sent atomic.Int32
	var sendMu sync.Mutex
	sources := map[string]bool{}
	sendNote := ""
	// The test packet is sent from every local IPv4 address as well as from
	// the default route: on a machine whose default route is a VPN tunnel
	// (the owner's self-hosted runner), the unbound packet leaves inside the
	// tunnel, encrypted, and no adapter's capture shows it. Windows sends a
	// packet bound to an address out of that address's adapter.
	// A VPN client can still pull a packet bound to a LAN address into its
	// tunnel (it did on that runner), so each round also sends the payload to
	// the broadcast address of every local subnet: a broadcast is delivered
	// on the local segment, never routed, so the adapter's capture sees it.
	// Go sets SO_BROADCAST on UDP sockets itself.
	type send struct{ from, to *net.UDPAddr }
	sends := []send{}
	locals := []*net.UDPAddr{nil}
	if interfaces, e := net.Interfaces(); e == nil {
		for _, in := range interfaces {
			if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := in.Addrs()
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
					ip := n.IP.To4()
					locals = append(locals, &net.UDPAddr{IP: ip})
					if mask := n.Mask; len(mask) == net.IPv4len {
						broadcast := make(net.IP, net.IPv4len)
						for i := range broadcast {
							broadcast[i] = ip[i] | ^mask[i]
						}
						sends = append(sends, send{&net.UDPAddr{IP: ip}, &net.UDPAddr{IP: broadcast, Port: 9}})
					}
				}
			}
		}
	}
	target := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 9}
	for _, local := range locals {
		sends = append(sends, send{local, target})
	}
	go func() {
		select {
		case <-started:
		case <-ctx.Done():
			return
		}
		for i := 0; recording.Err() == nil && i < 40; i++ {
			for _, each := range sends {
				c, e := net.DialUDP("udp4", each.from, each.to)
				if e == nil {
					if _, e = c.Write([]byte("network toolkit netsh capture check")); e == nil {
						sent.Add(1)
						sendMu.Lock()
						sources[c.LocalAddr().(*net.UDPAddr).IP.String()+"->"+each.to.IP.String()] = true
						sendMu.Unlock()
					}
					_ = c.Close()
				}
				if e != nil {
					sendMu.Lock()
					if sendNote == "" {
						sendNote = "; first error: " + e.Error()
					}
					sendMu.Unlock()
				}
			}
			if c, e := net.DialTimeout("tcp", "github.com:443", 2*time.Second); e == nil {
				_ = c.Close()
			}
			time.Sleep(150 * time.Millisecond)
		}
	}()
	type kind struct {
		provider [16]byte
		id       uint16
	}
	seen := map[kind]int{}
	var sample []byte
	packetNetshObserve = func(ev ndisCapEvent) {
		seen[kind{ev.Provider, ev.ID}]++
		if ev.Provider == ndisCapProvider && ev.ID == ndisCapFragmentEvent && sample == nil {
			sample = append([]byte(nil), ev.UserData[:min(len(ev.UserData), 32)]...)
			t.Logf("round %d first fragment event: keyword=%#x userData=%d bytes, starts %x", round, ev.Keyword, len(ev.UserData), sample)
		}
	}
	defer func() { packetNetshObserve = nil }()
	var packets []capture.Record
	var lost uint64
	notes := []string{}
	ready := false
	var shown time.Duration
	e := packetCaptureNetsh(recording, o, func(m packetCaptureMessage) error {
		if m.Type == "ready" && !ready {
			ready = true
			recordEnd = time.Now().Add(8 * time.Second)
			t.Logf("round %d: the trace started after %v", round, time.Since(begun).Round(time.Millisecond))
			close(started)
			time.AfterFunc(8*time.Second, stopRecording)
		}
		if len(m.Packets) > 0 && shown == 0 {
			shown = time.Since(recordEnd)
		}
		packets = append(packets, m.Packets...)
		lost += m.Lost
		if m.Note != "" {
			notes = append(notes, m.Note)
		}
		return nil
	})
	for k, n := range seen {
		t.Logf("round %d events: provider %x id %d: %d", round, k.provider, k.id, n)
	}
	t.Logf("round %d lost=%d notes=%q; first packets %v after the end of the recording; direct stop: %q", round, lost, notes, shown, packetNetshQuickStopNote)
	if e != nil {
		status, statusError := packetNetshRun(context.Background(), 30*time.Second, "trace", "show", "status")
		t.Logf("netsh trace show status (%v):\n%s", statusError, status)
		t.Fatalf("round %d: %v", round, e)
	}
	if !ready || len(packets) == 0 {
		t.Fatalf("round %d: ready=%v packets=%d", round, ready, len(packets))
	}
	quick := false
	for _, note := range notes {
		if strings.Contains(note, "still closing") {
			quick = true
		}
		if strings.Contains(note, "Stopping Windows network tracing") {
			t.Fatalf("round %d stopped the trace through netsh, not directly: %q", round, notes)
		}
	}
	if !quick || !strings.HasPrefix(notes[len(notes)-1], "Read ") {
		t.Fatalf("round %d notes %q", round, notes)
	}
	// A broadcast can also come back in (GitHub's Azure runners echo it), so
	// the check needs one outgoing copy and ignores incoming ones.
	sawTest := false
	echoes := 0
	for _, r := range packets {
		if !strings.Contains(string(r.Data), "network toolkit netsh capture check") {
			continue
		}
		if r.Direction != "out" {
			echoes++
			continue
		}
		if r.LinkType != 1 || r.Time.IsZero() {
			t.Fatalf("test packet %+v", r)
		}
		sawTest = true
	}
	if echoes > 0 {
		t.Logf("round %d: %d incoming copies of the test packet ignored", round, echoes)
	}
	t.Logf("round %d: netsh trace captured %d packets (test packet seen: %v)", round, len(packets), sawTest)
	if !sawTest {
		sendMu.Lock()
		from := make([]string, 0, len(sources))
		for ip := range sources {
			from = append(from, ip)
		}
		note := sendNote
		sendMu.Unlock()
		sort.Strings(from)
		t.Logf("round %d: %d test packets sent from %s%s; captured IPv4 traffic: %s", round, sent.Load(), strings.Join(from, ", "), note, packetNetshSummary(packets))
		t.Fatal("the UDP packet this check sent was not captured")
	}
	status, _ := packetNetshRun(context.Background(), 30*time.Second, "trace", "show", "status")
	t.Logf("round %d netsh trace show status afterwards:\n%s", round, status)
	if owned, e := packetNetshOwns(context.Background(), temp); e != nil || owned {
		t.Fatalf("a trace is still running: %v %v", owned, e)
	}
	entries, _ := os.ReadDir(temp)
	if len(entries) != 0 {
		t.Fatalf("the capture left %d entries in the temporary folder", len(entries))
	}
}

// packetNetshSummary counts captured IPv4 packets by direction, protocol and
// destination, so a missing test packet can be told apart from a capture of
// the wrong adapter.
func packetNetshSummary(packets []capture.Record) string {
	counts := map[string]int{}
	other := 0
	for _, r := range packets {
		d := r.Data
		if r.LinkType != 1 || len(d) < 34 || d[12] != 8 || d[13] != 0 {
			other++
			continue
		}
		key := fmt.Sprintf("%s proto %d %d.%d.%d.%d->%d.%d.%d.%d", r.Direction, d[23], d[26], d[27], d[28], d[29], d[30], d[31], d[32], d[33])
		counts[key]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return counts[keys[i]] > counts[keys[j]] })
	if len(keys) > 15 {
		keys = keys[:15]
	}
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s x%d", k, counts[k]))
	}
	return fmt.Sprintf("%s; %d not IPv4 over Ethernet", strings.Join(parts, ", "), other)
}
