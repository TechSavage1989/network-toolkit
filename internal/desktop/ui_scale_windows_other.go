//go:build windows && !amd64

package desktop

// controllerSetZoom is not wired for other Windows architectures (no release
// builds them); the interface keeps 100%.
func controllerSetZoom(uintptr, float64) bool { return false }
