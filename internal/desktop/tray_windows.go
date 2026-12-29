//go:build windows

package desktop

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	wmNull          = 0x0000
	wmDestroy       = 0x0002
	wmApp           = 0x8000
	wmTrayIcon      = wmApp + 1
	wmTrayQuit      = wmApp + 2
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString = 0x00000000

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmNonotify    = 0x0080
	tpmReturnCmd   = 0x0100

	cmdOpenStudio  = 1001
	cmdQuitEngine  = 1002
	cmdSyncMatches = 1003

	idiApplication = 32512
	imageIcon      = 1
	lrDefaultColor = 0x00000000
	smCxSmIcon     = 49
	smCySmIcon     = 50

	wsPopup          = 0x80000000
	trayIconID       = 1
	trayClassName    = "RiftSenseiTrayWindowClass"
	trayMenuOpenText = "打开 RiftSensei 工作台"
	trayMenuSyncText = "立即同步最新战绩"
	trayMenuQuitText = "退出后台引擎"
)

var (
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	shell32DLL  = syscall.NewLazyDLL("shell32.dll")
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW       = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32DLL.NewProc("CreateWindowExW")
	procDefWindowProcW         = user32DLL.NewProc("DefWindowProcW")
	procDestroyWindow          = user32DLL.NewProc("DestroyWindow")
	procPostMessageW           = user32DLL.NewProc("PostMessageW")
	procPostQuitMessage        = user32DLL.NewProc("PostQuitMessage")
	procGetMessageW            = user32DLL.NewProc("GetMessageW")
	procTranslateMessage       = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW       = user32DLL.NewProc("DispatchMessageW")
	procCreatePopupMenu        = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32DLL.NewProc("AppendMenuW")
	procSetForegroundWindow    = user32DLL.NewProc("SetForegroundWindow")
	procTrackPopupMenu         = user32DLL.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32DLL.NewProc("DestroyMenu")
	procGetCursorPos           = user32DLL.NewProc("GetCursorPos")
	procLoadIconW              = user32DLL.NewProc("LoadIconW")
	procLoadImageW             = user32DLL.NewProc("LoadImageW")
	procDestroyIcon            = user32DLL.NewProc("DestroyIcon")
	procGetSystemMetrics       = user32DLL.NewProc("GetSystemMetrics")
	procRegisterWindowMessageW = user32DLL.NewProc("RegisterWindowMessageW")

	procShellNotifyIconW = shell32DLL.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW = kernel32DLL.NewProc("GetModuleHandleW")
)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         guid
	hBalloonIcon     uintptr
}

type point struct {
	x int32
	y int32
}

type winMsg struct {
	hWnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       point
	lPrivate uint32
}

type trayState struct {
	hwnd             uintptr
	nid              notifyIconDataW
	ownedIcon        bool
	onOpen           func()
	onSync           func()
	onQuit           func()
	lastOpenAt       time.Time
	wmTaskbarCreated uint32
	iconAdded        bool
}

var (
	trayMu           sync.Mutex
	activeTray       *trayState
	wndProcOnce      sync.Once
	wndProcPtr       uintptr
	registerClassMu  sync.Mutex
	classRegistered  bool
	taskbarMsgOnce   sync.Once
	taskbarCreatedID uint32
)

func getWndProc() uintptr {
	wndProcOnce.Do(func() {
		wndProcPtr = syscall.NewCallback(trayWndProc)
	})
	return wndProcPtr
}

func getTaskbarCreatedMsg() uint32 {
	taskbarMsgOnce.Do(func() {
		name, err := syscall.UTF16PtrFromString("TaskbarCreated")
		if err != nil {
			return
		}
		ret, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
		taskbarCreatedID = uint32(ret)
	})
	return taskbarCreatedID
}

func copyUTF16Fixed(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	encoded := utf16.Encode([]rune(s))
	if len(encoded) >= len(dst) {
		encoded = encoded[:len(dst)-1]
	}
	copy(dst, encoded)
	dst[len(encoded)] = 0
}

func loadTrayIcon(hInstance uintptr) (hIcon uintptr, owned bool) {
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	if cx == 0 {
		cx = 16
	}
	if cy == 0 {
		cy = 16
	}
	// Resource ID 1 matches RT_GROUP_ICON emitted by packaging/windows/gen_syso.go.
	h, _, _ := procLoadImageW.Call(
		hInstance,
		uintptr(1),
		imageIcon,
		cx,
		cy,
		lrDefaultColor,
	)
	if h != 0 {
		return h, true
	}
	fallback, _, _ := procLoadIconW.Call(0, idiApplication)
	return fallback, false
}

func shellNotify(action uint32, nid *notifyIconDataW) bool {
	ret, _, _ := procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(nid)))
	return ret != 0
}

func showTrayContextMenu(st *trayState) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	openText, err := syscall.UTF16PtrFromString(trayMenuOpenText)
	if err != nil {
		return
	}
	quitText, err := syscall.UTF16PtrFromString(trayMenuQuitText)
	if err != nil {
		return
	}

	procAppendMenuW.Call(menu, mfString, cmdOpenStudio, uintptr(unsafe.Pointer(openText)))
	if st.onSync != nil {
		if syncText, sErr := syscall.UTF16PtrFromString(trayMenuSyncText); sErr == nil {
			procAppendMenuW.Call(menu, mfString, cmdSyncMatches, uintptr(unsafe.Pointer(syncText)))
		}
	}
	procAppendMenuW.Call(menu, mfString, cmdQuitEngine, uintptr(unsafe.Pointer(quitText)))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	// Standard Win32 pattern so clicking outside reliably dismisses the popup menu.
	procSetForegroundWindow.Call(st.hwnd)
	selected, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmBottomAlign|tpmNonotify|tpmReturnCmd,
		uintptr(pt.x),
		uintptr(pt.y),
		0,
		st.hwnd,
		0,
	)
	procPostMessageW.Call(st.hwnd, wmNull, 0, 0)

	switch selected {
	case cmdOpenStudio:
		if st.onOpen != nil {
			go st.onOpen()
		}
	case cmdSyncMatches:
		if st.onSync != nil {
			go st.onSync()
		}
	case cmdQuitEngine:
		if st.onQuit != nil {
			go st.onQuit()
		}
	}
}

func removeTrayIcon(st *trayState) {
	if st == nil {
		return
	}
	if st.iconAdded {
		shellNotify(nimDelete, &st.nid)
		st.iconAdded = false
	}
}

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	trayMu.Lock()
	st := activeTray
	trayMu.Unlock()

	if st != nil && st.hwnd == hwnd {
		if st.wmTaskbarCreated != 0 && uMsg == st.wmTaskbarCreated {
			if shellNotify(nimAdd, &st.nid) {
				st.iconAdded = true
			}
			return 0
		}

		switch uMsg {
		case wmTrayIcon:
			event := uint32(lParam & 0xFFFF)
			switch event {
			case wmLButtonUp, wmLButtonDblClk:
				if st.onOpen != nil {
					now := time.Now()
					if now.Sub(st.lastOpenAt) >= 400*time.Millisecond {
						st.lastOpenAt = now
						go st.onOpen()
					}
				}
				return 0
			case wmRButtonUp, wmContextMenu:
				showTrayContextMenu(st)
				return 0
			}
		case wmTrayQuit:
			removeTrayIcon(st)
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			removeTrayIcon(st)
			procPostQuitMessage.Call(0)
			return 0
		}
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func ensureWindowClass(hInstance uintptr, className *uint16) bool {
	registerClassMu.Lock()
	defer registerClassMu.Unlock()
	if classRegistered {
		return true
	}
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   getWndProc(),
		hInstance:     hInstance,
		lpszClassName: className,
	}
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return false
	}
	classRegistered = true
	return true
}

// StartTray launches a zero-CGO native Win32 system tray icon with a minimal
// context menu ("打开 RiftSensei 工作台", optional "立即同步最新战绩", and "退出后台引擎").
// Call the returned stop function on shutdown to remove the tray icon cleanly.
func StartTray(url string, onOpen, onQuit func(), onSync ...func()) (stop func()) {
	var syncFn func()
	if len(onSync) > 0 && onSync[0] != nil {
		syncFn = onSync[0]
	}
	ready := make(chan uintptr, 1)
	done := make(chan struct{})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		className, err := syscall.UTF16PtrFromString(trayClassName)
		if err != nil {
			ready <- 0
			return
		}
		windowTitle, err := syscall.UTF16PtrFromString("RiftSensei")
		if err != nil {
			ready <- 0
			return
		}

		hInstance, _, _ := procGetModuleHandleW.Call(0)
		if !ensureWindowClass(hInstance, className) {
			ready <- 0
			return
		}

		hwnd, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(windowTitle)),
			wsPopup,
			0, 0, 0, 0,
			0, 0,
			hInstance,
			0,
		)
		if hwnd == 0 {
			ready <- 0
			return
		}

		hIcon, ownedIcon := loadTrayIcon(hInstance)
		tip := "RiftSensei"
		if url != "" {
			tip = "RiftSensei · " + url
		}

		st := &trayState{
			hwnd:             hwnd,
			ownedIcon:        ownedIcon,
			onOpen:           onOpen,
			onSync:           syncFn,
			onQuit:           onQuit,
			wmTaskbarCreated: getTaskbarCreatedMsg(),
		}
		st.nid = notifyIconDataW{
			cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
			hWnd:             hwnd,
			uID:              trayIconID,
			uFlags:           nifMessage | nifIcon | nifTip,
			uCallbackMessage: wmTrayIcon,
			hIcon:            hIcon,
		}
		copyUTF16Fixed(st.nid.szTip[:], tip)

		trayMu.Lock()
		activeTray = st
		trayMu.Unlock()

		defer func() {
			removeTrayIcon(st)
			if st.ownedIcon && st.nid.hIcon != 0 {
				procDestroyIcon.Call(st.nid.hIcon)
				st.nid.hIcon = 0
			}
			trayMu.Lock()
			if activeTray == st {
				activeTray = nil
			}
			trayMu.Unlock()
		}()

		if shellNotify(nimAdd, &st.nid) {
			st.iconAdded = true
		}

		ready <- hwnd

		var m winMsg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()

	hwnd := <-ready
	var once sync.Once
	return func() {
		once.Do(func() {
			if hwnd != 0 {
				procPostMessageW.Call(hwnd, wmTrayQuit, 0, 0)
			}
			<-done
		})
	}
}
