//go:build windows && amd64

package desktop

import "math"

// controllerSetZoom passes the double in the second argument slot. The Go
// runtime copies the first four arguments into XMM0..XMM3 as well, as the
// Win64 ABI expects for floating-point parameters.
func controllerSetZoom(controller uintptr, value float64) bool {
	return !failed(comCall(controller, 8, uintptr(math.Float64bits(value))))
}
