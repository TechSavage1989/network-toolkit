// Package speedtest measures latency, jitter and throughput to an Internet
// speed test service (Cloudflare) or to another copy of Network Toolkit on the
// local network. Everything is plain Go: no helper program is bundled or run.
package speedtest

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	MinStreams      = 1
	MaxStreams      = 16
	DefaultStreams  = 4
	MinDuration     = 3 * time.Second
	MaxDuration     = 30 * time.Second
	DefaultDuration = 10 * time.Second
	latencySamples  = 20
	sampleEvery     = 250 * time.Millisecond
	loadedPingEvery = 500 * time.Millisecond
	maxSeriesPoints = 4 * 30
	// A connection's first moments measure TCP slow start, not the path.
	maxWarmup = 2 * time.Second
)

// Options choose what a run measures.
type Options struct {
	Streams  int
	Duration time.Duration
	Download bool
	Upload   bool
}

// Normalize clamps options to the supported range.
func (o Options) Normalize() Options {
	if o.Streams < MinStreams {
		o.Streams = DefaultStreams
	}
	if o.Streams > MaxStreams {
		o.Streams = MaxStreams
	}
	if o.Duration <= 0 {
		o.Duration = DefaultDuration
	}
	if o.Duration < MinDuration {
		o.Duration = MinDuration
	}
	if o.Duration > MaxDuration {
		o.Duration = MaxDuration
	}
	return o
}

// Target is one place to measure against. Each Download or Upload call is one
// connection that moves data until the deadline and reports every byte moved.
type Target interface {
	Describe(ctx context.Context) Info
	NewPinger(ctx context.Context) (Pinger, error)
	Download(ctx context.Context, deadline time.Time, count func(int)) error
	Upload(ctx context.Context, deadline time.Time, count func(int)) error
	Close()
}

// Pinger measures round trips over one kept connection.
type Pinger interface {
	Ping(ctx context.Context) (time.Duration, error)
	Close()
}

// Info describes the other end.
type Info struct {
	Server   string `json:"server"`
	Location string `json:"location,omitempty"`
	ClientIP string `json:"clientIp,omitempty"`
}

// Point is one throughput sample, in seconds since the phase began.
type Point struct {
	Seconds float64 `json:"t"`
	Mbps    float64 `json:"mbps"`
}

// Result is the outcome of a run. Zero throughput with a note means the
// direction was skipped or failed.
type Result struct {
	Info
	Kind              string   `json:"kind"`
	Started           string   `json:"started"`
	Finished          string   `json:"finished"`
	LatencyMs         float64  `json:"latencyMs"`
	LatencyMinMs      float64  `json:"latencyMinMs"`
	LatencyMaxMs      float64  `json:"latencyMaxMs"`
	JitterMs          float64  `json:"jitterMs"`
	LatencySamples    int      `json:"latencySamples"`
	LatencyLost       int      `json:"latencyLost"`
	DownloadMbps      float64  `json:"downloadMbps"`
	DownloadBytes     int64    `json:"downloadBytes"`
	DownloadLatencyMs float64  `json:"downloadLatencyMs,omitempty"`
	DownloadSeries    []Point  `json:"downloadSeries,omitempty"`
	UploadMbps        float64  `json:"uploadMbps"`
	UploadBytes       int64    `json:"uploadBytes"`
	UploadLatencyMs   float64  `json:"uploadLatencyMs,omitempty"`
	UploadSeries      []Point  `json:"uploadSeries,omitempty"`
	Streams           int      `json:"streams"`
	DurationSeconds   float64  `json:"durationSeconds"`
	Notes             []string `json:"notes,omitempty"`
}

// Progress is reported while a run is under way.
type Progress struct {
	Phase       string  `json:"phase"` // connecting, latency, download, upload
	Fraction    float64 `json:"fraction"`
	CurrentMbps float64 `json:"currentMbps,omitempty"`
	Series      []Point `json:"series,omitempty"`
	Partial     Result  `json:"partial"`
}

// ErrUnreachable means not even one latency sample succeeded.
var ErrUnreachable = errors.New("unreachable")

// Run measures latency, then download, then upload.
func Run(ctx context.Context, kind string, target Target, opts Options, report func(Progress)) (Result, error) {
	opts = opts.Normalize()
	if report == nil {
		report = func(Progress) {}
	}
	result := Result{Kind: kind, Started: time.Now().UTC().Format(time.RFC3339), Streams: opts.Streams, DurationSeconds: opts.Duration.Seconds()}
	phases := 1.0
	if opts.Download {
		phases++
	}
	if opts.Upload {
		phases++
	}
	done := 0.0
	send := func(p Progress) {
		p.Fraction = math.Min(1, (done+p.Fraction)/phases)
		p.Partial = result
		report(p)
	}
	send(Progress{Phase: "connecting"})
	result.Info = target.Describe(ctx)
	if err := ctx.Err(); err != nil {
		return finish(result), err
	}

	pinger, err := target.NewPinger(ctx)
	if err != nil {
		return finish(result), err
	}
	samples, lost := measureLatency(ctx, pinger, func(f float64) { send(Progress{Phase: "latency", Fraction: f}) })
	pinger.Close()
	if err := ctx.Err(); err != nil {
		return finish(result), err
	}
	if len(samples) == 0 {
		return finish(result), ErrUnreachable
	}
	result.LatencySamples, result.LatencyLost = len(samples), lost
	result.LatencyMs, result.LatencyMinMs, result.LatencyMaxMs, result.JitterMs = latencyStats(samples)
	done++

	if opts.Download {
		t := measureThroughput(ctx, target, opts, target.Download, func(p Progress) { p.Phase = "download"; send(p) })
		result.DownloadMbps, result.DownloadBytes, result.DownloadLatencyMs, result.DownloadSeries = t.mbps, t.bytes, t.loadedMs, t.series
		if t.err != nil && t.bytes == 0 {
			result.Notes = append(result.Notes, "Download failed: "+Describe(t.err))
		}
		done++
		if err := ctx.Err(); err != nil {
			return finish(result), err
		}
	}
	if opts.Upload {
		t := measureThroughput(ctx, target, opts, target.Upload, func(p Progress) { p.Phase = "upload"; send(p) })
		result.UploadMbps, result.UploadBytes, result.UploadLatencyMs, result.UploadSeries = t.mbps, t.bytes, t.loadedMs, t.series
		if t.err != nil && t.bytes == 0 {
			result.Notes = append(result.Notes, "Upload failed: "+Describe(t.err))
		}
		done++
		if err := ctx.Err(); err != nil {
			return finish(result), err
		}
	}
	return finish(result), nil
}

func finish(r Result) Result {
	r.Finished = time.Now().UTC().Format(time.RFC3339)
	return r
}

func measureLatency(ctx context.Context, pinger Pinger, progress func(float64)) ([]time.Duration, int) {
	// The first exchange may include connection setup; it is not counted.
	_, _ = pinger.Ping(ctx)
	var samples []time.Duration
	lost := 0
	for i := 0; i < latencySamples && ctx.Err() == nil; i++ {
		rtt, err := pinger.Ping(ctx)
		if err != nil {
			lost++
		} else {
			samples = append(samples, rtt)
		}
		progress(float64(i+1) / latencySamples)
	}
	return samples, lost
}

// latencyStats returns the median, minimum, maximum and jitter (the mean
// difference between consecutive samples, as RFC 3550 and most speed tests
// define it), all in milliseconds.
func latencyStats(samples []time.Duration) (median, low, high, jitter float64) {
	if len(samples) == 0 {
		return 0, 0, 0, 0
	}
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	sum := 0.0
	for i := 1; i < len(samples); i++ {
		sum += math.Abs(ms(samples[i]) - ms(samples[i-1]))
	}
	if len(samples) > 1 {
		jitter = sum / float64(len(samples)-1)
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	if n%2 == 1 {
		median = ms(sorted[n/2])
	} else {
		median = (ms(sorted[n/2-1]) + ms(sorted[n/2])) / 2
	}
	// Three decimals: a LAN round trip can be a few microseconds.
	return round3(median), round3(ms(sorted[0])), round3(ms(sorted[n-1])), round3(jitter)
}

func medianMs(samples []time.Duration) float64 {
	m, _, _, _ := latencyStats(samples)
	return m
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

type throughput struct {
	mbps     float64
	bytes    int64
	loadedMs float64
	series   []Point
	err      error
}

func measureThroughput(ctx context.Context, target Target, opts Options, stream func(context.Context, time.Time, func(int)) error, report func(Progress)) throughput {
	phaseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	start := time.Now()
	deadline := start.Add(opts.Duration)
	var moved atomic.Int64
	count := func(n int) { moved.Add(int64(n)) }

	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	var failed atomic.Int32
	for i := 0; i < opts.Streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := stream(phaseCtx, deadline, count); err != nil && phaseCtx.Err() == nil && time.Now().Before(deadline) {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				failed.Add(1)
			}
		}()
	}
	streamsDone := make(chan struct{})
	go func() { wg.Wait(); close(streamsDone) }()

	// Latency under load, on its own connection.
	var loadedMu sync.Mutex
	var loaded []time.Duration
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		pinger, err := target.NewPinger(phaseCtx)
		if err != nil {
			return
		}
		defer pinger.Close()
		ticker := time.NewTicker(loadedPingEvery)
		defer ticker.Stop()
		for {
			select {
			case <-phaseCtx.Done():
				return
			case <-streamsDone:
				return
			case <-ticker.C:
				// Samples in the warm-up are not representative either.
				if time.Since(start) < warmupFor(opts.Duration) {
					continue
				}
				pingCtx, stop := context.WithTimeout(phaseCtx, 2*time.Second)
				rtt, err := pinger.Ping(pingCtx)
				stop()
				if err == nil {
					loadedMu.Lock()
					loaded = append(loaded, rtt)
					loadedMu.Unlock()
				}
			}
		}
	}()

	warmup := warmupFor(opts.Duration)
	var warmBytes int64 = -1
	var warmAt time.Time
	var series []Point
	ticker := time.NewTicker(sampleEvery)
	defer ticker.Stop()
	lastBytes, lastAt := int64(0), start
	var window []Point // recent instantaneous rates for the live value
	current := 0.0
	for running := true; running; {
		select {
		case <-ctx.Done():
			running = false
		case <-streamsDone:
			running = false
		case now := <-ticker.C:
			total := moved.Load()
			elapsed := now.Sub(start)
			if warmBytes < 0 && elapsed >= warmup {
				warmBytes, warmAt = total, now
			}
			if dt := now.Sub(lastAt).Seconds(); dt > 0 {
				rate := float64(total-lastBytes) * 8 / dt / 1e6
				window = append(window, Point{Mbps: rate})
				if len(window) > 4 {
					window = window[1:]
				}
				sum := 0.0
				for _, p := range window {
					sum += p.Mbps
				}
				current = round2(sum / float64(len(window)))
				if len(series) < maxSeriesPoints {
					series = append(series, Point{Seconds: round2(elapsed.Seconds()), Mbps: current})
				}
			}
			lastBytes, lastAt = total, now
			fraction := math.Min(1, elapsed.Seconds()/opts.Duration.Seconds())
			report(Progress{Fraction: fraction, CurrentMbps: current, Series: append([]Point(nil), series...)})
			if !now.Before(deadline) {
				running = false
			}
		}
	}
	end := time.Now()
	cancel()
	<-streamsDone
	<-pingDone
	total := moved.Load()
	out := throughput{bytes: total, series: series}
	if warmBytes < 0 || !end.After(warmAt) {
		warmBytes, warmAt = 0, start
	}
	if dt := end.Sub(warmAt).Seconds(); dt > 0 {
		out.mbps = round2(float64(total-warmBytes) * 8 / dt / 1e6)
	}
	loadedMu.Lock()
	out.loadedMs = medianMs(loaded)
	loadedMu.Unlock()
	if int(failed.Load()) == opts.Streams {
		out.err = firstErr
	} else if total == 0 {
		out.err = firstErr
	}
	return out
}

func warmupFor(d time.Duration) time.Duration {
	w := d / 5
	if w > maxWarmup {
		w = maxWarmup
	}
	return w
}

// payload is incompressible data shared by every upload.
var payload = func() []byte {
	b := make([]byte, 1<<20)
	if _, err := rand.Read(b); err != nil {
		panic("speedtest: no system randomness")
	}
	return b
}()

// Describe turns an error into a short sentence for the page.
func Describe(err error) string {
	if err == nil {
		return ""
	}
	var described interface{ UserMessage() string }
	if errors.As(err, &described) {
		return described.UserMessage()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "The connection timed out."
	}
	return err.Error()
}

// UserError is an error with a message meant for the user.
type UserError struct {
	Message string
	Err     error
}

func (e *UserError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}
func (e *UserError) Unwrap() error       { return e.Err }
func (e *UserError) UserMessage() string { return e.Message }

func userError(message string, err error) error { return &UserError{Message: message, Err: err} }
