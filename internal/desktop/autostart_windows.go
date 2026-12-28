//go:build windows

package desktop

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regSz           = 1
	errorSuccess    = 0
	runRegSubKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	runRegValueName = "RiftSensei"
)

var (
	advapi32DLL         = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32DLL.NewProc("RegOpenKeyExW")
	procRegCreateKeyExW = advapi32DLL.NewProc("RegCreateKeyExW")
	procRegQueryValueEx = advapi32DLL.NewProc("RegQueryValueExW")
	procRegSetValueExW  = advapi32DLL.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32DLL.NewProc("RegDeleteValueW")
	procRegCloseKey     = advapi32DLL.NewProc("RegCloseKey")
)

// IsLaunchAtLoginSupported reports whether OS user-login auto-start is supported on this platform.
func IsLaunchAtLoginSupported() bool {
	return true
}

// IsLaunchAtLoginEnabled checks whether HKCU\Software\Microsoft\Windows\CurrentVersion\Run\RiftSensei is set.
func IsLaunchAtLoginEnabled() bool {
	subKey, err := syscall.UTF16PtrFromString(runRegSubKey)
	if err != nil {
		return false
	}
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != errorSuccess || hKey == 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valName, err := syscall.UTF16PtrFromString(runRegValueName)
	if err != nil {
		return false
	}
	var dataType uint32
	var dataLen uint32
	ret, _, _ = procRegQueryValueEx.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		0,
		uintptr(unsafe.Pointer(&dataLen)),
	)
	return ret == errorSuccess && dataLen > 2
}

// SetLaunchAtLogin writes or removes HKCU\Software\Microsoft\Windows\CurrentVersion\Run\RiftSensei
// using "--no-open" so Windows boots the engine silently into the system tray without UAC elevation.
func SetLaunchAtLogin(enabled bool) error {
	subKey, err := syscall.UTF16PtrFromString(runRegSubKey)
	if err != nil {
		return err
	}
	valName, err := syscall.UTF16PtrFromString(runRegValueName)
	if err != nil {
		return err
	}

	if !enabled {
		var hKey uintptr
		ret, _, _ := procRegOpenKeyExW.Call(
			hkeyCurrentUser,
			uintptr(unsafe.Pointer(subKey)),
			0,
			keySetValue,
			uintptr(unsafe.Pointer(&hKey)),
		)
		if ret != errorSuccess || hKey == 0 {
			return nil
		}
		defer procRegCloseKey.Call(hKey)
		_, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
		return nil
	}

	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return fmt.Errorf("无法定位当前可执行文件路径: %w", err)
	}
	cmdLine := fmt.Sprintf(`"%s" --no-open`, exePath)
	utf16Val, err := syscall.UTF16FromString(cmdLine)
	if err != nil {
		return err
	}

	var hKey uintptr
	var disposition uint32
	ret, _, _ := procRegCreateKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		0,
		0,
		keySetValue,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		uintptr(unsafe.Pointer(&disposition)),
	)
	if ret != errorSuccess || hKey == 0 {
		return fmt.Errorf("打开注册表自启项失败 (code=%d)", ret)
	}
	defer procRegCloseKey.Call(hKey)

	byteLen := uintptr(len(utf16Val) * 2)
	ret, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		regSz,
		uintptr(unsafe.Pointer(&utf16Val[0])),
		byteLen,
	)
	if ret != errorSuccess {
		return fmt.Errorf("写入注册表自启项失败 (code=%d)", ret)
	}
	return nil
}
