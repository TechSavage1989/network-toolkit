package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithHeaderAddsOnlyOrdinaryHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Write([]byte("{}"))
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	ctx := WithHeader(context.Background(), "X-Terminal-Revision", "7")
	ctx = WithHeader(ctx, "X-Session-Token", "other")
	ctx = WithHeader(ctx, "Content-Type", "text/plain")
	if err := c.Post(ctx, "/api/x", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if got.Get("X-Terminal-Revision") != "7" || got.Get("X-Session-Token") != "tok" || got.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", got)
	}
	if err := c.Post(context.Background(), "/api/x", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got.Get("X-Terminal-Revision") != "" {
		t.Fatal("header leaked into a request without it")
	}
}
