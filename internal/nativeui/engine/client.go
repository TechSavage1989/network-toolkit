// Package engine is the native interface's link to the app's engine. It
// sends the same requests the web page sends, to the same /api/ routes with
// the same session token, so every check the engine makes (validation,
// approvals, ownership, consent) applies to the native interface unchanged.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to one running engine.
type Client struct {
	base  string
	token string
	http  *http.Client
	// stream has no overall timeout, for long polls and event streams.
	stream *http.Client
}

// New makes a client for the engine at base (http://127.0.0.1:port) with the
// session token the engine gave its main window.
func New(base, token string) *Client {
	return &Client{
		base:   strings.TrimRight(base, "/"),
		token:  token,
		http:   &http.Client{Timeout: 35 * time.Second},
		stream: &http.Client{},
	}
}

// Error is an engine refusal: its status and the plain message it returned.
type Error struct {
	Status  int
	Message string
	Code    string
	// CanElevate is set when the refusal can be retried with Windows'
	// administrator approval (a Wi-Fi key read).
	CanElevate bool
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("the engine answered %d", e.Status)
}

func (c *Client) request(ctx context.Context, method, path string, body any) (*http.Request, error) {
	if !strings.HasPrefix(path, "/api/") {
		return nil, errors.New("engine routes start with /api/")
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, err
	}
	addContextHeaders(req)
	req.Header.Set("X-Session-Token", c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func readError(res *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	e := &Error{Status: res.StatusCode}
	var v struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Code    string `json:"code"`
		Elevate bool   `json:"canElevate"`
	}
	if json.Unmarshal(b, &v) == nil {
		e.Message, e.Code, e.CanElevate = v.Error, v.Code, v.Elevate
		if e.Message == "" {
			e.Message = v.Message
		}
	}
	return e
}

// Do sends body as JSON (nil for none) and decodes a JSON answer into out (nil to discard).
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	req, err := c.request(ctx, method, path, body)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return readError(res)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Get and Post are Do for the two common methods.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.Do(ctx, http.MethodGet, path, nil, out)
}
func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPost, path, body, out)
}

// Stream opens a long-lived answer (event streams, long polls, downloads).
// The caller closes the body; cancelling ctx ends it.
func (c *Client) Stream(ctx context.Context, method, path string, body any) (io.ReadCloser, error) {
	req, err := c.request(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	res, err := c.stream.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		return nil, readError(res)
	}
	return res.Body, nil
}
