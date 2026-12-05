package speedtest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLatencyStats(t *testing.T) {
	ms := time.Millisecond
	median, low, high, jitter := latencyStats([]time.Duration{10 * ms, 14 * ms, 12 * ms, 20 * ms})
	if median != 13 || low != 10 || high != 20 {
		t.Fatalf("median %v low %v high %v", median, low, high)
	}
	// |14-10| + |12-14| + |20-12| = 14 over 3 differences.
	if jitter != 4.667 {
		t.Fatalf("jitter %v", jitter)
	}
	if m, _, _, j := latencyStats([]time.Duration{5 * ms}); m != 5 || j != 0 {
		t.Fatalf("single sample %v %v", m, j)
	}
}

func TestOptionsNormalize(t *testing.T) {
	o := Options{Streams: 99, Duration: time.Hour}.Normalize()
	if o.Streams != MaxStreams || o.Duration != MaxDuration {
		t.Fatalf("%+v", o)
	}
	o = Options{}.Normalize()
	if o.Streams != DefaultStreams || o.Duration != DefaultDuration {
		t.Fatalf("%+v", o)
	}
}

func TestServerTime(t *testing.T) {
	cases := map[string]time.Duration{
		"cfRequestDuration;dur=12.5":                    12500 * time.Microsecond,
		"cdn-cache; desc=MISS, cfRequestDuration;dur=3": 3 * time.Millisecond,
		"cfRequestDuration;dur=-1":                      0,
		"other;dur=4":                                   0,
		"":                                              0,
	}
	for header, want := range cases {
		if got := serverTime(header); got != want {
			t.Errorf("%q: got %v want %v", header, got, want)
		}
	}
}

func TestParseHello(t *testing.T) {
	if mode, seconds, code, err := parseHello("NTKSPEED/1 download 10 123456"); err != nil || mode != "download" || seconds != 10 || code != "123456" {
		t.Fatalf("%v %v %v %v", mode, seconds, code, err)
	}
	for _, bad := range []string{"", "GET / HTTP/1.1", "NTKSPEED/1 shell 10 1", "NTKSPEED/1 ping 0 1", "NTKSPEED/1 ping 999 1", "NTKSPEED/2 ping 5 1"} {
		if _, _, _, err := parseHello(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func startServer(t *testing.T) *Server {
	t.Helper()
	s, err := Listen(context.Background(), "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestLANRunMeasuresBothDirections(t *testing.T) {
	s := startServer(t)
	target := &LAN{Host: "127.0.0.1", Port: s.Port(), Code: s.Code()}
	var phases []string
	result, err := Run(context.Background(), "lan", target, Options{Streams: 2, Duration: MinDuration, Download: true, Upload: true}, func(p Progress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.DownloadMbps <= 0 || result.UploadMbps <= 0 || result.DownloadBytes == 0 || result.UploadBytes == 0 {
		t.Fatalf("no throughput: %+v", result)
	}
	if result.LatencySamples == 0 || result.LatencyMs <= 0 {
		t.Fatalf("no latency: %+v", result)
	}
	if strings.Join(phases, ",") != "connecting,latency,download,upload" {
		t.Fatalf("phases %v", phases)
	}
	if len(result.DownloadSeries) == 0 || len(result.UploadSeries) == 0 {
		t.Fatal("no series")
	}
	// The server records a connection once its side has finished too.
	events := s.Status().Events
	streams := func() int {
		n := 0
		for _, e := range events {
			n += e.Streams
		}
		return n
	}
	for wait := time.Now().Add(3 * time.Second); streams() < 4 && time.Now().Before(wait); events = s.Status().Events {
		time.Sleep(50 * time.Millisecond)
	}
	// Two streams each way: one entry per direction, two connections each.
	if len(events) != 2 || streams() != 4 || events[0].Mode != "upload" || events[1].Mode != "download" {
		t.Fatalf("server recorded %+v", events)
	}
}

func TestLANRefusesAWrongCode(t *testing.T) {
	s := startServer(t)
	wrong := "000000"
	if s.Code() == wrong {
		wrong = "111111"
	}
	target := &LAN{Host: "127.0.0.1", Port: s.Port(), Code: wrong}
	_, err := Run(context.Background(), "lan", target, Options{Download: true}, nil)
	if err == nil || !strings.Contains(Describe(err), "access code") {
		t.Fatalf("got %v", err)
	}
	if ev := s.Status().Events; len(ev) != 1 || ev[0].Refused == "" {
		t.Fatalf("events %+v", ev)
	}
}

func TestLANLocksOutRepeatedWrongCodes(t *testing.T) {
	s := startServer(t)
	for range lanFailureLimit {
		s.fail("127.0.0.1")
	}
	target := &LAN{Host: "127.0.0.1", Port: s.Port(), Code: s.Code()}
	_, err := target.NewPinger(context.Background())
	if err == nil || !strings.Contains(Describe(err), "Too many") {
		t.Fatalf("got %v", err)
	}
}

func TestLANReportsANonServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	target := &LAN{Host: "127.0.0.1", Port: port, Code: "123456"}
	_, err := target.NewPinger(context.Background())
	if err == nil || !strings.Contains(Describe(err), "not a Network Toolkit") {
		t.Fatalf("got %v", err)
	}
}

func TestLANStopsWhenCancelled(t *testing.T) {
	s := startServer(t)
	target := &LAN{Host: "127.0.0.1", Port: s.Port(), Code: s.Code()}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(700 * time.Millisecond); cancel() }()
	began := time.Now()
	_, err := Run(ctx, "lan", target, Options{Duration: MaxDuration, Download: true, Upload: true}, nil)
	if err == nil {
		t.Fatal("no error after cancel")
	}
	if time.Since(began) > 5*time.Second {
		t.Fatalf("took %v to stop", time.Since(began))
	}
}

// fakeCloudflare serves the three endpoints the Internet test uses.
func fakeCloudflare(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cdn-cgi/trace":
			fmt.Fprint(w, "fl=1\nip=192.0.2.44\ncolo=TST\nloc=ZZ\n")
		case "/__down":
			n, err := strconv.Atoi(r.URL.Query().Get("bytes"))
			if err != nil || n < 0 || n > maxDownloadChunk {
				http.Error(w, "bad", 400)
				return
			}
			w.Header().Set("Server-Timing", "cfRequestDuration;dur=0.5")
			w.Header().Set("Content-Length", strconv.Itoa(n))
			for n > 0 {
				k := min(n, len(payload))
				if _, err := w.Write(payload[:k]); err != nil {
					return
				}
				n -= k
			}
		case "/__up":
			if r.Method != http.MethodPost {
				http.Error(w, "bad", 405)
				return
			}
			_, _ = io.Copy(io.Discard, r.Body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCloudflareRun(t *testing.T) {
	srv := fakeCloudflare(t)
	target := &Cloudflare{BaseURL: srv.URL, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}
	result, err := Run(context.Background(), "internet", target, Options{Streams: 2, Duration: MinDuration, Download: true, Upload: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Server != "Cloudflare (TST)" || result.ClientIP != "192.0.2.44" || result.Location != "TST" {
		t.Fatalf("info %+v", result.Info)
	}
	if result.DownloadMbps <= 0 || result.UploadMbps <= 0 || result.LatencySamples == 0 {
		t.Fatalf("%+v", result)
	}
	if len(result.Notes) != 0 {
		t.Fatalf("notes %v", result.Notes)
	}
}

func TestCloudflareUnreachable(t *testing.T) {
	srv := fakeCloudflare(t)
	url := srv.URL
	srv.Close()
	target := &Cloudflare{BaseURL: url}
	_, err := Run(context.Background(), "internet", target, Options{Download: true}, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestCloudflareDescribeRefusesOddValues(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ip=<script>\ncolo=<b>bad</b>\n")
	}))
	defer srv.Close()
	info := (&Cloudflare{BaseURL: srv.URL, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}).Describe(context.Background())
	if info.Server != "Cloudflare" || info.ClientIP != "" || info.Location != "" {
		t.Fatalf("%+v", info)
	}
}
