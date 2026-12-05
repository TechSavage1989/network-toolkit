package engine

import (
	"context"
	"net/http"
	"strings"
)

type headersKey struct{}

// WithHeader returns a context whose requests also carry the header name:
// value, as the page adds one to a single fetch (X-Terminal-Revision on a
// settings save). It cannot set the session token, Content-Type, Host,
// Cookie or Origin: those stay the client's own.
func WithHeader(ctx context.Context, name, value string) context.Context {
	prev, _ := ctx.Value(headersKey{}).(http.Header)
	h := prev.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set(name, value)
	return context.WithValue(ctx, headersKey{}, h)
}

func reservedHeader(name string) bool {
	switch strings.ToLower(http.CanonicalHeaderKey(name)) {
	case "x-session-token", "content-type", "content-length", "host", "cookie", "origin", "referer", "authorization", "transfer-encoding", "connection":
		return true
	}
	return false
}

func addContextHeaders(req *http.Request) {
	h, _ := req.Context().Value(headersKey{}).(http.Header)
	for k, vs := range h {
		if reservedHeader(k) || len(vs) == 0 || strings.ContainsAny(vs[0], "\r\n") {
			continue
		}
		req.Header.Set(k, vs[0])
	}
}
