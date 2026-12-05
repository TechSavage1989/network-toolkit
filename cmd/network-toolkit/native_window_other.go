//go:build !windows

package main

import (
	"context"
	"errors"
)

func nativeViewChosen() bool { return false }

func runNativeView(context.Context, string, string, string, string, string, <-chan struct{}, context.CancelFunc) error {
	return errors.New("the native interface is Windows only")
}
