//go:build windows

package main

// The native pages outside Terminal, Text Editor and Packet capture register
// themselves with the native shell (app.Register) from this package.
import _ "networktoolkit/internal/nativeui/tools"
