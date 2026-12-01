package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"networktoolkit/internal/speedtest"
)

// Speed Test (Diagnose): an Internet test against Cloudflare's public speed
// test service and a LAN test between two copies of Network Toolkit. Results
// live in this process's memory only; nothing is saved or sent elsewhere.
const (
	speedTestHistory = 20
	speedTestMaxRun  = 3 * time.Minute
)

type speedTestRun struct {
	ID       string              `json:"id"`
	Kind     string              `json:"kind"`
	Status   string              `json:"status"` // running, completed, failed, cancelled
	Error    string              `json:"error,omitempty"`
	Progress *speedtest.Progress `json:"progress,omitempty"`
	Result   *speedtest.Result   `json:"result,omitempty"`
	cancel   context.CancelFunc
	done     chan struct{}
}

type speedTestManager struct {
	ctx     context.Context
	mu      sync.Mutex
	run     *speedTestRun
	history []speedtest.Result
	server  *speedtest.Server
	// internet builds the Internet target; tests replace it.
	internet func() speedtest.Target
}

func newSpeedTestManager(ctx context.Context) *speedTestManager {
	m := &speedTestManager{ctx: ctx, internet: func() speedtest.Target { return &speedtest.Cloudflare{} }}
	go func() { <-ctx.Done(); m.close() }()
	return m
}

func (m *speedTestManager) close() {
	m.mu.Lock()
	run, server := m.run, m.server
	m.server = nil
	m.mu.Unlock()
	if run != nil && run.cancel != nil {
		run.cancel()
	}
	if server != nil {
		server.Close()
	}
}

type speedTestStatus struct {
	Run       *speedTestRun           `json:"run"`
	History   []speedtest.Result      `json:"history"`
	Server    *speedtest.ServerStatus `json:"server"`
	Addresses []string                `json:"addresses"`
	Provider  string                  `json:"provider"`
	Defaults  map[string]int          `json:"defaults"`
}

func (m *speedTestManager) status() speedTestStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := speedTestStatus{History: append([]speedtest.Result{}, m.history...), Provider: speedtest.CloudflareURL, Addresses: speedtest.LocalAddresses(),
		Defaults: map[string]int{"port": speedtest.DefaultLANPort, "streams": speedtest.DefaultStreams, "seconds": int(speedtest.DefaultDuration / time.Second), "minSeconds": int(speedtest.MinDuration / time.Second), "maxSeconds": int(speedtest.MaxDuration / time.Second), "maxStreams": speedtest.MaxStreams}}
	if m.run != nil {
		copyRun := *m.run
		if copyRun.Progress != nil {
			p := *copyRun.Progress
			copyRun.Progress = &p
		}
		out.Run = &copyRun
	}
	if m.server != nil {
		s := m.server.Status()
		out.Server = &s
	}
	return out
}

func (m *speedTestManager) running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.run != nil && m.run.Status == "running"
}

type speedTestStartRequest struct {
	Kind     string `json:"kind"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Code     string `json:"code"`
	Streams  int    `json:"streams"`
	Seconds  int    `json:"seconds"`
	Download bool   `json:"download"`
	Upload   bool   `json:"upload"`
}

var errSpeedTestBusy = errors.New("A speed test is already running. Stop it or wait for it to finish.")

func validSpeedTestHost(host string) bool {
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " \t\r\n/\\@?#") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

func (m *speedTestManager) start(req speedTestStartRequest) (*speedTestRun, error) {
	if !req.Download && !req.Upload {
		return nil, errors.New("Choose download, upload or both.")
	}
	opts := speedtest.Options{Streams: req.Streams, Duration: time.Duration(req.Seconds) * time.Second, Download: req.Download, Upload: req.Upload}.Normalize()
	var target speedtest.Target
	switch req.Kind {
	case "internet":
		target = m.internet()
	case "lan":
		host := strings.TrimSpace(req.Host)
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if !validSpeedTestHost(host) {
			return nil, errors.New("Enter the IP address or name of the computer running the LAN speed test server.")
		}
		if req.Port < 1 || req.Port > 65535 {
			return nil, errors.New("Choose a port from 1 to 65535.")
		}
		code := strings.TrimSpace(req.Code)
		if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
			return nil, errors.New("Enter the six digit access code shown on the other computer.")
		}
		target = &speedtest.LAN{Host: host, Port: req.Port, Code: code}
	default:
		return nil, errors.New("Choose the Internet or LAN test.")
	}
	m.mu.Lock()
	if m.ctx.Err() != nil {
		m.mu.Unlock()
		return nil, errors.New("The application is closing.")
	}
	if m.run != nil && m.run.Status == "running" {
		m.mu.Unlock()
		return nil, errSpeedTestBusy
	}
	ctx, cancel := context.WithTimeout(m.ctx, speedTestMaxRun)
	run := &speedTestRun{ID: randomHex(8), Kind: req.Kind, Status: "running", Progress: &speedtest.Progress{Phase: "connecting"}, cancel: cancel, done: make(chan struct{})}
	m.run = run
	copyRun := *run
	m.mu.Unlock()
	go func() {
		defer close(run.done)
		defer cancel()
		defer target.Close()
		result, err := speedtest.Run(ctx, req.Kind, target, opts, func(p speedtest.Progress) {
			m.mu.Lock()
			if run.Status == "running" {
				run.Progress = &p
			}
			m.mu.Unlock()
		})
		m.mu.Lock()
		defer m.mu.Unlock()
		run.Result = &result
		run.Progress = nil
		switch {
		case err == nil:
			run.Status = "completed"
			m.history = append([]speedtest.Result{result}, m.history...)
			if len(m.history) > speedTestHistory {
				m.history = m.history[:speedTestHistory]
			}
		case errors.Is(ctx.Err(), context.Canceled) && m.ctx.Err() == nil:
			run.Status = "cancelled"
		case errors.Is(err, speedtest.ErrUnreachable):
			run.Status = "failed"
			if req.Kind == "internet" {
				run.Error = "Could not reach Cloudflare's speed test service (speed.cloudflare.com). Check the Internet connection, VPN, proxy or firewall."
			} else {
				run.Error = "The other computer did not answer the latency test."
			}
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			run.Status = "failed"
			run.Error = "The test took too long and was stopped."
		default:
			run.Status = "failed"
			run.Error = speedtest.Describe(err)
		}
	}()
	return &copyRun, nil
}

func (m *speedTestManager) stop() {
	m.mu.Lock()
	run := m.run
	m.mu.Unlock()
	if run != nil && run.Status == "running" {
		run.cancel()
		<-run.done
	}
}

func (m *speedTestManager) startServer(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("Choose a port from 1 to 65535.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return errors.New("The application is closing.")
	}
	if m.server != nil {
		return errors.New("The LAN speed test server is already running.")
	}
	server, err := speedtest.Listen(m.ctx, "", port)
	if err != nil {
		return errors.New(speedtest.Describe(err))
	}
	m.server = server
	return nil
}

func (m *speedTestManager) stopServer() {
	m.mu.Lock()
	server := m.server
	m.server = nil
	m.mu.Unlock()
	if server != nil {
		server.Close()
	}
}

// activity reports a running test and a running server for the sidebar.
func (m *speedTestManager) activity() activityCounts {
	m.mu.Lock()
	defer m.mu.Unlock()
	var counts activityCounts
	if m.run != nil && m.run.Status == "running" {
		counts.Operations = 1
	}
	if m.server != nil {
		counts.Servers = 1
	}
	return counts
}

func (a *application) handleSpeedTest(w http.ResponseWriter, r *http.Request) {
	if a.windowMode != "main" || a.speedTests == nil {
		http.NotFound(w, r)
		return
	}
	m := a.speedTests
	switch r.URL.Path {
	case "/api/speed-test":
		if r.Method != http.MethodGet {
			methodError(w)
			return
		}
		jsonResponse(w, http.StatusOK, m.status())
	case "/api/speed-test/start":
		if r.Method != http.MethodPost {
			methodError(w)
			return
		}
		var req speedTestStartRequest
		if err := decodeSpeedTestBody(w, r, 4<<10, &req); err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := m.start(req); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errSpeedTestBusy) {
				status = http.StatusConflict
			}
			jsonError(w, status, err.Error())
			return
		}
		jsonResponse(w, http.StatusAccepted, m.status())
	case "/api/speed-test/stop":
		if r.Method != http.MethodPost {
			methodError(w)
			return
		}
		m.stop()
		jsonResponse(w, http.StatusOK, m.status())
	case "/api/speed-test/server/start":
		if r.Method != http.MethodPost {
			methodError(w)
			return
		}
		var req struct {
			Port int `json:"port"`
		}
		if err := decodeSpeedTestBody(w, r, 1<<10, &req); err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := m.startServer(req.Port); err != nil {
			jsonError(w, http.StatusConflict, err.Error())
			return
		}
		jsonResponse(w, http.StatusOK, m.status())
	case "/api/speed-test/server/stop":
		if r.Method != http.MethodPost {
			methodError(w)
			return
		}
		m.stopServer()
		jsonResponse(w, http.StatusOK, m.status())
	case "/api/speed-test/history/clear":
		if r.Method != http.MethodPost {
			methodError(w)
			return
		}
		m.mu.Lock()
		m.history = nil
		m.mu.Unlock()
		jsonResponse(w, http.StatusOK, m.status())
	default:
		http.NotFound(w, r)
	}
}

func decodeSpeedTestBody(w http.ResponseWriter, r *http.Request, limit int64, out any) error {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		return errors.New("Send an application/json request.")
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return errors.New("Invalid speed test request.")
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("Send one speed test request only.")
	}
	return nil
}
