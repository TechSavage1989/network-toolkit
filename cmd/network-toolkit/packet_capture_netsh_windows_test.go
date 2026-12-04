//go:build windows

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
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
// space, and reads the ETL file back as packets.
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
	o := capture.Options{Interface: "nics", Duration: 8, MaxMB: 16}
	if e := o.Normalize(); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go func() {
		for i := 0; ctx.Err() == nil && i < 40; i++ {
			if c, e := net.DialTimeout("udp", "192.0.2.1:9", time.Second); e == nil {
				_, _ = c.Write([]byte("network toolkit netsh capture check"))
				_ = c.Close()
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
			t.Logf("first fragment event: keyword=%#x userData=%d bytes, starts %x", ev.Keyword, len(ev.UserData), sample)
		}
	}
	defer func() { packetNetshObserve = nil }()
	var packets []capture.Record
	var lost uint64
	notes := []string{}
	ready := false
	e := packetCaptureNetsh(ctx, o, func(m packetCaptureMessage) error {
		if m.Type == "ready" {
			ready = true
		}
		packets = append(packets, m.Packets...)
		lost += m.Lost
		if m.Note != "" {
			notes = append(notes, m.Note)
		}
		return nil
	})
	for k, n := range seen {
		t.Logf("events: provider %x id %d: %d", k.provider, k.id, n)
	}
	t.Logf("lost=%d notes=%q", lost, notes)
	if e != nil {
		status, statusError := packetNetshRun(context.Background(), 30*time.Second, "trace", "show", "status")
		t.Logf("netsh trace show status (%v):\n%s", statusError, status)
		t.Fatal(e)
	}
	if !ready || len(packets) == 0 {
		t.Fatalf("ready=%v packets=%d", ready, len(packets))
	}
	sawTest := false
	for _, r := range packets {
		if strings.Contains(string(r.Data), "network toolkit netsh capture check") {
			sawTest = true
			if r.Direction != "out" || r.LinkType != 1 || r.Time.IsZero() {
				t.Fatalf("test packet %+v", r)
			}
		}
	}
	t.Logf("netsh trace captured %d packets (test packet seen: %v)", len(packets), sawTest)
	if !sawTest {
		t.Fatal("the UDP packet this check sent was not captured")
	}
	if owned, e := packetNetshOwns(context.Background(), temp); e != nil || owned {
		t.Fatalf("a trace is still running: %v %v", owned, e)
	}
	entries, _ := os.ReadDir(temp)
	if len(entries) != 0 {
		t.Fatalf("the capture left %d entries in the temporary folder", len(entries))
	}
}
