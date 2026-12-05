package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// PostRaw sends body as it is (a file being imported) with contentType and
// decodes a JSON answer into out (nil to discard). Like every other call it
// goes to the page's own route with the session token.
func (c *Client) PostRaw(ctx context.Context, path, contentType string, body io.Reader, out any) error {
	req, err := c.request(ctx, http.MethodPost, path, nil)
	if err != nil {
		return err
	}
	req.Body = io.NopCloser(body)
	req.Header.Set("Content-Type", contentType)
	res, err := c.stream.Do(req)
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
