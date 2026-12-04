//go:build !windows

package main

import (
	"context"
	"errors"
)

func webViewRunVerified(context.Context, string) error {
	return errors.New("The WebView2 Runtime is a Windows component.")
}
