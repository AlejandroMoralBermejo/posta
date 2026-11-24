package cli

import "testing"

// SetHostOS simula otro sistema durante un test.
func SetHostOS(t *testing.T, goos string) {
	old := hostOS
	hostOS = goos
	t.Cleanup(func() { hostOS = old })
}
