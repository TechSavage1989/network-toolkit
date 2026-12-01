package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"networktoolkit/internal/speedtest"
)

type speedTestReply struct {
	Run *struct {
		Status string            `json:"status"`
		Error  string            `json:"error"`
		Result *speedtest.Result `json:"result"`
	} `json:"run"`
	History []speedtest.Result      `json:"history"`
	Server  *speedtest.ServerStatus `json:"server"`
}

func speedTestState(t *testing.T, a *application) speedTestReply {
	t.Helper()
	r := requestApp(a, "GET", "/api/speed-test", "", true)
	if r.Code != http.StatusOK {
		t.Fatalf("status %d %s", r.Code, r.Body.String())
	}
	var reply speedTestReply
	if err := json.Unmarshal(r.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

func TestSpeedTestAPIGuards(t *testing.T) {
	a := testApplication(t)
	if r := requestApp(a, "GET", "/api/speed-test", "", false); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", r.Code)
	}
	for _, test := range []struct{ method, path string }{{"POST", "/api/speed-test"}, {"GET", "/api/speed-test/start"}, {"GET", "/api/speed-test/stop"}, {"GET", "/api/speed-test/server/start"}, {"GET", "/api/speed-test/server/stop"}, {"GET", "/api/speed-test/history/clear"}} {
		if r := requestApp(a, test.method, test.path, `{}`, true); r.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: %d", test.method, test.path, r.Code)
		}
	}
	for _, body := range []string{`{"kind":"internet"}`, `{"kind":"other","download":true}`, `{"kind":"lan","download":true,"host":"bad host","port":5299,"code":"123456"}`, `{"kind":"lan","download":true,"host":"192.0.2.1","port":0,"code":"123456"}`, `{"kind":"lan","download":true,"host":"192.0.2.1","port":5299,"code":"12ab"}`, `{"kind":"internet","download":true,"extra":1}`, `not json`} {
		if r := requestApp(a, "POST", "/api/speed-test/start", body, true); r.Code != http.StatusBadRequest {
			t.Fatalf("%s accepted: %d", body, r.Code)
		}
	}
	if r := requestApp(a, "GET", "/api/speed-test/other", "", true); r.Code != http.StatusNotFound {
		t.Fatalf("unknown route %d", r.Code)
	}
	a.windowMode = "terminal"
	if r := requestApp(a, "GET", "/api/speed-test", "", true); r.Code != http.StatusNotFound {
		t.Fatalf("standalone Terminal reached the speed test: %d", r.Code)
	}
}

func TestSpeedTestLANThroughTheAPI(t *testing.T) {
	a := testApplication(t)
	if r := requestApp(a, "POST", "/api/speed-test/server/start", `{"port":0}`, true); r.Code != http.StatusConflict {
		t.Fatalf("port 0 accepted: %d", r.Code)
	}
	// The server under test listens on a free port of its own.
	server, err := speedtest.Listen(context.Background(), "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	a.speedTests.mu.Lock()
	a.speedTests.server = server
	a.speedTests.mu.Unlock()
	state := speedTestState(t, a)
	if state.Server == nil || state.Server.Code == "" || state.Server.Port != server.Port() {
		t.Fatalf("server %+v", state.Server)
	}
	if r := requestApp(a, "POST", "/api/speed-test/server/start", `{"port":5299}`, true); r.Code != http.StatusConflict {
		t.Fatalf("second server accepted: %d", r.Code)
	}
	body := `{"kind":"lan","host":"127.0.0.1","port":` + strconv.Itoa(server.Port()) + `,"code":"` + server.Code() + `","streams":2,"seconds":3,"download":true,"upload":false}`
	if r := requestApp(a, "POST", "/api/speed-test/start", body, true); r.Code != http.StatusAccepted {
		t.Fatalf("start %d %s", r.Code, r.Body.String())
	}
	if r := requestApp(a, "POST", "/api/speed-test/start", body, true); r.Code != http.StatusConflict {
		t.Fatalf("second run accepted: %d", r.Code)
	}
	if got := a.speedTests.activity(); got.Operations != 1 || got.Servers != 1 {
		t.Fatalf("activity %+v", got)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		state = speedTestState(t, a)
		if state.Run != nil && state.Run.Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run did not finish")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if state.Run.Status != "completed" || state.Run.Result.DownloadMbps <= 0 || state.Run.Result.UploadMbps != 0 {
		t.Fatalf("run %+v %+v", state.Run, state.Run.Result)
	}
	if len(state.History) != 1 {
		t.Fatalf("history %d", len(state.History))
	}
	if r := requestApp(a, "POST", "/api/speed-test/history/clear", `{}`, true); r.Code != http.StatusOK {
		t.Fatal(r.Code)
	}
	if r := requestApp(a, "POST", "/api/speed-test/server/stop", `{}`, true); r.Code != http.StatusOK {
		t.Fatal(r.Code)
	}
	state = speedTestState(t, a)
	if len(state.History) != 0 || state.Server != nil {
		t.Fatalf("after clear and stop: %+v", state)
	}
}

func TestSpeedTestStopCancelsTheRun(t *testing.T) {
	a := testApplication(t)
	server, err := speedtest.Listen(context.Background(), "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	body := `{"kind":"lan","host":"127.0.0.1","port":` + strconv.Itoa(server.Port()) + `,"code":"` + server.Code() + `","seconds":30,"download":true,"upload":true}`
	if r := requestApp(a, "POST", "/api/speed-test/start", body, true); r.Code != http.StatusAccepted {
		t.Fatalf("start %d %s", r.Code, r.Body.String())
	}
	time.Sleep(300 * time.Millisecond)
	began := time.Now()
	if r := requestApp(a, "POST", "/api/speed-test/stop", `{}`, true); r.Code != http.StatusOK {
		t.Fatal(r.Code)
	}
	if time.Since(began) > 5*time.Second {
		t.Fatalf("stop took %v", time.Since(began))
	}
	if state := speedTestState(t, a); state.Run == nil || state.Run.Status != "cancelled" || len(state.History) != 0 {
		t.Fatalf("after stop %+v", state.Run)
	}
}
