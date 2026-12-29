//go:build windows

package riotclient

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"riftsensei/internal/desktop"
)

const (
	th32csSnapProcess = 0x00000002
	maxPathUTF16      = 260
	invalidHandleVal  = ^uintptr(0)
)

var (
	lcuKernel32DLL               = syscall.NewLazyDLL("kernel32.dll")
	procCreateToolhelp32Snapshot = lcuKernel32DLL.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = lcuKernel32DLL.NewProc("Process32FirstW")
	procProcess32NextW           = lcuKernel32DLL.NewProc("Process32NextW")
	procLCUCloseHandle           = lcuKernel32DLL.NewProc("CloseHandle")
)

type processEntry32W struct {
	size            uint32
	usage           uint32
	processID       uint32
	defaultHeapID   uintptr
	moduleID        uint32
	threads         uint32
	parentProcessID uint32
	priClassBase    int32
	flags           uint32
	exeFile         [maxPathUTF16]uint16
}

var (
	winCmdLineCacheMu sync.Mutex
	cachedPID         int
	cachedAuth        *LCUAuth
)

// findLeagueClientUxPID scans running processes via Toolhelp32 snapshot only.
func findLeagueClientUxPID() (int, bool) {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == invalidHandleVal {
		return 0, false
	}
	defer procLCUCloseHandle.Call(snap)

	var entry processEntry32W
	entry.size = uint32(unsafe.Sizeof(entry))

	ret, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	for ret != 0 {
		name := syscall.UTF16ToString(entry.exeFile[:])
		if strings.EqualFold(name, "LeagueClientUx.exe") && entry.processID > 0 {
			return int(entry.processID), true
		}
		entry.size = uint32(unsafe.Sizeof(entry))
		ret, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	}
	return 0, false
}

// discoverWindowsCmdLine resolves LCU credentials on Windows without spawning
// PowerShell when League is offline or when the PID is already cached.
func discoverWindowsCmdLine(timeout time.Duration) (*LCUAuth, error) {
	pid, running := findLeagueClientUxPID()
	if !running {
		winCmdLineCacheMu.Lock()
		cachedPID = 0
		cachedAuth = nil
		winCmdLineCacheMu.Unlock()
		return nil, ErrLCUNotFound
	}

	winCmdLineCacheMu.Lock()
	if pid == cachedPID && cachedAuth != nil {
		cp := *cachedAuth
		winCmdLineCacheMu.Unlock()
		return &cp, nil
	}
	winCmdLineCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	psScript := fmt.Sprintf(`$p = Get-CimInstance Win32_Process -Filter "ProcessId=%d" | Select-Object -First 1 -ExpandProperty CommandLine; if ($p) { Write-Output $p }`, pid)
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	desktop.ConfigureHiddenCommand(cmd)

	out, err := cmd.Output()
	if err != nil {
		return nil, ErrLCUNotFound
	}
	cmdline := strings.TrimSpace(string(out))
	if cmdline == "" {
		return nil, ErrLCUNotFound
	}
	auth, err := ParseCommandLineAuth(cmdline)
	if err != nil {
		return nil, ErrLCUNotFound
	}
	auth.PID = pid

	winCmdLineCacheMu.Lock()
	cachedPID = pid
	stored := *auth
	cachedAuth = &stored
	winCmdLineCacheMu.Unlock()

	return auth, nil
}
