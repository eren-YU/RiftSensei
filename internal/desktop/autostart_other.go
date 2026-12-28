//go:build !windows

package desktop

// IsLaunchAtLoginSupported reports whether OS user-login auto-start is supported on this platform.
func IsLaunchAtLoginSupported() bool {
	return false
}

// IsLaunchAtLoginEnabled always returns false on non-Windows platforms.
func IsLaunchAtLoginEnabled() bool {
	return false
}

// SetLaunchAtLogin is a safe no-op on non-Windows platforms.
func SetLaunchAtLogin(_ bool) error {
	return nil
}
