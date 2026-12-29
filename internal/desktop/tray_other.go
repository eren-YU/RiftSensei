//go:build !windows

package desktop

// StartTray is a no-op on non-Windows platforms and returns a callable stop function.
func StartTray(url string, onOpen, onQuit func(), onSync ...func()) (stop func()) {
	return func() {}
}
