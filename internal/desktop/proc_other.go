//go:build !windows

package desktop

import (
	"os/exec"
	"runtime"
	"strings"
)

// ConfigureHiddenCommand is a no-op on non-Windows platforms.
func ConfigureHiddenCommand(cmd *exec.Cmd) {}

// OpenBrowser opens url with the platform default browser launcher.
func OpenBrowser(url string) {
	target := strings.TrimSpace(url)
	if target == "" {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	_ = cmd.Start()
}
