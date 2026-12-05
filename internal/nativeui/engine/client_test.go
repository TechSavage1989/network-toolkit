package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientSendsTheTokenAndReadsRefusals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Session-Token") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "The app session is unavailable."})
			return
		}
		switch r.URL.Path {
		case "/api/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "1.2.3"})
		case "/api/echo":
			_, _ = io.Copy(w, r.Body)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Nope."})
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	c := New(srv.URL, "secret")
	var st struct{ Version string }
	if err := c.Get(ctx, "/api/status", &st); err != nil || st.Version != "1.2.3" {
		t.Fatalf("status %v %+v", err, st)
	}
	var echo map[string]int
	if err := c.Post(ctx, "/api/echo", map[string]int{"n": 4}, &echo); err != nil || echo["n"] != 4 {
		t.Fatalf("echo %v %v", err, echo)
	}
	var e *Error
	if err := c.Get(ctx, "/api/other", nil); !errors.As(err, &e) || e.Status != 400 || e.Message != "Nope." {
		t.Fatalf("refusal %v", err)
	}
	if err := New(srv.URL, "wrong").Get(ctx, "/api/status", nil); !errors.As(err, &e) || e.Status != 401 {
		t.Fatalf("bad token %v", err)
	}
	if err := c.Get(ctx, "/elsewhere", nil); err == nil {
		t.Fatal("a non-API path was sent")
	}
	body, err := c.Stream(ctx, http.MethodPost, "/api/echo", "streamed")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != "\"streamed\"" {
		t.Fatalf("stream %q", b)
	}
}
