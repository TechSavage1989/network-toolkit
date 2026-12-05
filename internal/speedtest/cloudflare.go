package speedtest

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"time"
)

// CloudflareURL is the public speed test service the Internet test uses.
const CloudflareURL = "https://speed.cloudflare.com"

const (
	firstDownloadChunk = 1 << 20
	maxDownloadChunk   = 50 << 20
	firstUploadChunk   = 256 << 10
	maxUploadChunk     = 16 << 20
	traceLimit         = 4 << 10
	userAgent          = "NetworkToolkit-SpeedTest/1"
)

// Cloudflare measures against speed.cloudflare.com (or BaseURL in tests).
type Cloudflare struct {
	BaseURL string
	// TLS lets tests trust their own server; nil uses the system roots.
	TLS *tls.Config
}

func (c *Cloudflare) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return CloudflareURL
}

// client returns a client with its own single connection. Every stream gets
// one, so parallel streams are parallel TCP connections over HTTP/1.1.
func (c *Cloudflare) client() *http.Client {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.TLS != nil {
		tlsConfig = c.TLS.Clone()
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		// Measure this computer's own route, like the public IP check.
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		TLSClientConfig:        tlsConfig,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  15 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
		MaxIdleConnsPerHost:    1,
		MaxConnsPerHost:        1,
		DisableCompression:     true,
		ForceAttemptHTTP2:      false,
	}
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func measID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Cloudflare) request(ctx context.Context, method, path string, body io.Reader, length int64) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base()+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Cache-Control", "no-store")
	if body != nil {
		req.ContentLength = length
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	return req, nil
}

// Describe reads the Cloudflare location and the address it sees.
func (c *Cloudflare) Describe(ctx context.Context) Info {
	info := Info{Server: "Cloudflare"}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := c.client()
	defer client.CloseIdleConnections()
	req, err := c.request(ctx, http.MethodGet, "/cdn-cgi/trace", nil, 0)
	if err != nil {
		return info
	}
	resp, err := client.Do(req)
	if err != nil {
		return info
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return info
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, traceLimit))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "colo":
			if validToken(value, 8) {
				info.Location = value
				info.Server = "Cloudflare (" + value + ")"
			}
		case "ip":
			if net.ParseIP(value) != nil {
				info.ClientIP = value
			}
		}
	}
	return info
}

func validToken(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func httpFailure(err error) error {
	if err == nil {
		return nil
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return userError("Cloudflare's speed test service did not answer in time. Check the Internet connection, VPN or firewall.", err)
	}
	return userError("Could not reach Cloudflare's speed test service (speed.cloudflare.com). Check the Internet connection, VPN, proxy or firewall.", err)
}

type cloudflarePinger struct {
	c      *Cloudflare
	client *http.Client
}

func (c *Cloudflare) NewPinger(ctx context.Context) (Pinger, error) {
	return &cloudflarePinger{c: c, client: c.client()}, nil
}

// Ping times one empty download from the moment the request is written to the
// first byte of the answer, less the time Cloudflare says it spent on it.
func (p *cloudflarePinger) Ping(ctx context.Context) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var wrote, first time.Time
	trace := &httptrace.ClientTrace{
		WroteRequest:         func(httptrace.WroteRequestInfo) { wrote = time.Now() },
		GotFirstResponseByte: func() { first = time.Now() },
	}
	req, err := p.c.request(httptrace.WithClientTrace(ctx, trace), http.MethodGet, "/__down?bytes=0&measId="+measID(), nil, 0)
	if err != nil {
		return 0, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, httpFailure(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, userError(fmt.Sprintf("Cloudflare's speed test service answered HTTP %d.", resp.StatusCode), nil)
	}
	if wrote.IsZero() || first.IsZero() || first.Before(wrote) {
		return 0, userError("The response time could not be measured.", nil)
	}
	rtt := first.Sub(wrote) - serverTime(resp.Header.Get("Server-Timing"))
	if rtt <= 0 {
		rtt = first.Sub(wrote)
	}
	return rtt, nil
}

func (p *cloudflarePinger) Close() { p.client.CloseIdleConnections() }

// serverTime reads "cfRequestDuration;dur=12.3" from Server-Timing.
func serverTime(header string) time.Duration {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "cfRequestDuration") {
			continue
		}
		for _, param := range strings.Split(params, ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(key, "dur") {
				continue
			}
			ms, err := strconv.ParseFloat(strings.Trim(value, `"`), 64)
			if err != nil || ms < 0 || ms > 10000 {
				return 0
			}
			return time.Duration(ms * float64(time.Millisecond))
		}
	}
	return 0
}

// Download repeats ever larger downloads on one connection until the deadline.
func (c *Cloudflare) Download(ctx context.Context, deadline time.Time, count func(int)) error {
	client := c.client()
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	buf := make([]byte, 64<<10)
	chunk := int64(firstDownloadChunk)
	for ctx.Err() == nil {
		began := time.Now()
		req, err := c.request(ctx, http.MethodGet, "/__down?bytes="+strconv.FormatInt(chunk, 10)+"&measId="+measID(), nil, 0)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return httpFailure(err)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return userError(fmt.Sprintf("Cloudflare's speed test service answered HTTP %d.", resp.StatusCode), nil)
		}
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				count(n)
			}
			if err != nil {
				break
			}
		}
		resp.Body.Close()
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(began) < time.Second && chunk < maxDownloadChunk {
			chunk *= 2
		}
	}
	return nil
}

// countingReader hands out the shared payload and reports what the transport
// has taken from it.
type countingReader struct {
	ctx    context.Context
	remain int64
	offset int
	count  func(int)
}

func (r *countingReader) Read(p []byte) (int, error) {
	if r.remain <= 0 {
		return 0, io.EOF
	}
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(len(p)) > r.remain {
		p = p[:r.remain]
	}
	n := copy(p, payload[r.offset:])
	r.offset = (r.offset + n) % len(payload)
	r.remain -= int64(n)
	r.count(n)
	return n, nil
}

// Upload repeats ever larger uploads on one connection until the deadline.
func (c *Cloudflare) Upload(ctx context.Context, deadline time.Time, count func(int)) error {
	client := c.client()
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	chunk := int64(firstUploadChunk)
	for ctx.Err() == nil {
		began := time.Now()
		body := &countingReader{ctx: ctx, remain: chunk, count: count}
		req, err := c.request(ctx, http.MethodPost, "/__up?measId="+measID(), body, chunk)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return httpFailure(err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return userError(fmt.Sprintf("Cloudflare's speed test service answered HTTP %d.", resp.StatusCode), nil)
		}
		if time.Since(began) < time.Second && chunk < maxUploadChunk {
			chunk *= 2
		}
	}
	return nil
}

func (c *Cloudflare) Close() {}
