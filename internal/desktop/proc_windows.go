//go:build windows

package desktop

import (
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	createNoWindow = 0x08000000
	swShowNormal   = 1
)

var procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")

// ConfigureHiddenCommand configures a Windows subprocess so it never allocates
// or flashes a visible console window (HideWindow + CREATE_NO_WINDOW).
func ConfigureHiddenCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}

// OpenBrowser opens url using native Win32 ShellExecuteW with zero rundll32.exe subprocess.
func OpenBrowser(url string) {
	target := strings.TrimSpace(url)
	if target == "" {
		return
	}
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return
	}
	targetPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return
	}
	_, _, _ = procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(targetPtr)),
		0,
		0,
		swShowNormal,
	)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(targetPtr)
}
