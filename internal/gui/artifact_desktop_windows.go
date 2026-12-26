//go:build windows && !nogui

package gui

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/gateway"
)

var (
	user32DesktopDLL              = windows.NewLazySystemDLL("user32.dll")
	deskProcGetCursorPos          = user32DesktopDLL.NewProc("GetCursorPos")
	deskProcGetWindowLongPtrW     = user32DesktopDLL.NewProc("GetWindowLongPtrW")
	deskProcSetWindowLongPtrW     = user32DesktopDLL.NewProc("SetWindowLongPtrW")
	deskProcSetLayeredWindowAttrs = user32DesktopDLL.NewProc("SetLayeredWindowAttributes")
	deskProcSetWindowPos          = user32DesktopDLL.NewProc("SetWindowPos")
	deskProcRegisterHotKey        = user32DesktopDLL.NewProc("RegisterHotKey")
	deskProcUnregisterHotKey      = user32DesktopDLL.NewProc("UnregisterHotKey")
	deskProcGetMessageW           = user32DesktopDLL.NewProc("GetMessageW")
	deskProcPostThreadMessageW    = user32DesktopDLL.NewProc("PostThreadMessageW")
	deskProcCreatePopupMenu       = user32DesktopDLL.NewProc("CreatePopupMenu")
	deskProcAppendMenuW           = user32DesktopDLL.NewProc("AppendMenuW")
	deskProcTrackPopupMenuEx      = user32DesktopDLL.NewProc("TrackPopupMenuEx")
	deskProcDestroyMenu           = user32DesktopDLL.NewProc("DestroyMenu")
	deskProcGetForegroundWindow   = user32DesktopDLL.NewProc("GetForegroundWindow")
	deskProcFlashWindowEx         = user32DesktopDLL.NewProc("FlashWindowEx")
	deskProcCallWindowProcW       = user32DesktopDLL.NewProc("CallWindowProcW")
	deskProcScreenToClient        = user32DesktopDLL.NewProc("ScreenToClient")
	deskProcCreateIconFromResEx   = user32DesktopDLL.NewProc("CreateIconFromResourceEx")
	deskProcDestroyIcon           = user32DesktopDLL.NewProc("DestroyIcon")
	deskProcSendMessageW          = user32DesktopDLL.NewProc("SendMessageW")
	kernel32DesktopDLL            = windows.NewLazySystemDLL("kernel32.dll")
	deskProcGetCurrentThreadID    = kernel32DesktopDLL.NewProc("GetCurrentThreadId")
)

const (
	winGWLWndProc      = ^uintptr(3)  // -4 (GWLP_WNDPROC)
	winGWLExStyle      = ^uintptr(19) // -20 (GWL_EXSTYLE)
	winWSExLayered     = 0x00080000
	winWSExTopMost     = 0x00000008
	winWSExToolWindow  = 0x00000080
	winLWAAlpha        = 0x00000002
	winHWNDTopMost     = ^uintptr(0) // -1
	winHWNDNoTopMost   = ^uintptr(1) // -2
	winHWNDBottom      = 1
	winSWPNoSize       = 0x0001
	winSWPNoMove       = 0x0002
	winSWPNoActivate   = 0x0010
	winSWPFrameChanged = 0x0020
	winWMNCHitTest     = 0x0084
	winWMSetIcon       = 0x0080
	winHTCaption       = 2
	winIconSmall       = 0
	winIconBig         = 1
	winWMHotKey        = 0x0312
	winWMApp           = 0x8000
	winMFString        = 0x0000
	winMFSeparator     = 0x0800
	winMFGrayed        = 0x0001
	winMFPopup         = 0x0010
	winTPMReturnCmd    = 0x0100
	winTPMNonotify     = 0x0080
	winFlashWAll       = 0x00000003
	winFlashWTimerNoFG = 0x0000000C
)

type winPoint struct {
	X, Y int32
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type winFlashInfo struct {
	CbSize    uint32
	HWnd      uintptr
	DwFlags   uint32
	UCount    uint32
	DwTimeout uint32
}

var (
	winDragMu     sync.RWMutex
	winDragState  = map[uintptr]*winDragEntry{}
	winDragCBOnce sync.Once
	winDragCB     uintptr

	winIconMu  sync.Mutex
	winIcon    uintptr // the icon a page gave
	winIconWin uintptr // the window that has it
)

type winDragEntry struct {
	origProc uintptr
	regs     []desktopDragRect
}

func winDragWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	winDragMu.RLock()
	ent := winDragState[hwnd]
	var orig uintptr
	var regs []desktopDragRect
	if ent != nil {
		orig = ent.origProc
		regs = ent.regs
	}
	winDragMu.RUnlock()
	if orig == 0 {
		return 0
	}
	if msg == winWMNCHitTest && len(regs) > 0 {
		pt := winPoint{
			X: int32(int16(lParam & 0xffff)),
			Y: int32(int16((lParam >> 16) & 0xffff)),
		}
		_, _, _ = deskProcScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
		if hitTestDragRegion(int(pt.X), int(pt.Y), regs) {
			return winHTCaption
		}
	}
	r, _, _ := deskProcCallWindowProcW.Call(orig, hwnd, msg, wParam, lParam)
	return r
}

func setArtifactWindowAllWorkspaces(hwnd unsafe.Pointer, on bool) {
	if hwnd == nil {
		return
	}
	h := uintptr(hwnd)
	ex, _, _ := deskProcGetWindowLongPtrW.Call(h, winGWLExStyle)
	if on {
		_, _, _ = deskProcSetWindowLongPtrW.Call(h, winGWLExStyle, ex|winWSExTopMost|winWSExToolWindow)
		_, _, _ = deskProcSetWindowPos.Call(h, winHWNDTopMost, 0, 0, 0, 0, winSWPNoSize|winSWPNoMove|winSWPNoActivate|winSWPFrameChanged)
	} else {
		_, _, _ = deskProcSetWindowLongPtrW.Call(h, winGWLExStyle, ex&^(winWSExTopMost|winWSExToolWindow))
		_, _, _ = deskProcSetWindowPos.Call(h, winHWNDNoTopMost, 0, 0, 0, 0, winSWPNoSize|winSWPNoMove|winSWPNoActivate|winSWPFrameChanged)
	}
}

func setArtifactWindowDragRegions(hwnd unsafe.Pointer, regs []map[string]any) {
	if hwnd == nil {
		return
	}
	parsed := parseDragRects(regs)
	if len(parsed) == 0 {
		clearArtifactWindowDragRegions(hwnd)
		return
	}
	winDragCBOnce.Do(func() {
		winDragCB = syscall.NewCallback(winDragWndProc)
	})
	h := uintptr(hwnd)
	winDragMu.Lock()
	defer winDragMu.Unlock()
	if ent, ok := winDragState[h]; ok {
		ent.regs = parsed
		return
	}
	orig, _, _ := deskProcSetWindowLongPtrW.Call(h, winGWLWndProc, winDragCB)
	if orig == 0 {
		return
	}
	winDragState[h] = &winDragEntry{origProc: orig, regs: parsed}
}

func clearArtifactWindowDragRegions(hwnd unsafe.Pointer) {
	if hwnd == nil {
		return
	}
	h := uintptr(hwnd)
	winDragMu.Lock()
	ent := winDragState[h]
	delete(winDragState, h)
	winDragMu.Unlock()
	if ent != nil && ent.origProc != 0 {
		_, _, _ = deskProcSetWindowLongPtrW.Call(h, winGWLWndProc, ent.origProc)
	}
}

// ourWindow is whether hwnd is one of this process's windows.
func ourWindow(hwnd uintptr) bool {
	var pid uint32
	_, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return err == nil && pid == windows.GetCurrentProcessId()
}

// ownFrontWindow is the window in use when it is one of magpie's, else 0: a
// page's icon and badge go on no other app's.
func ownFrontWindow() uintptr {
	hwnd, _, _ := deskProcGetForegroundWindow.Call()
	if hwnd == 0 || !ourWindow(hwnd) {
		return 0
	}
	return hwnd
}

func nativeSetDockIcon(pngBytes []byte) error {
	var hwnd, hicon uintptr
	if len(pngBytes) > 0 {
		_, w, h, err := buildICOFromPNG(pngBytes)
		if err != nil {
			return err
		}
		if hwnd = ownFrontWindow(); hwnd == 0 {
			return nil
		}
		// CreateIconFromResourceEx directly accepts PNG bytes on Windows Vista+ (fIcon=1, dwVer=0x00030000).
		hicon, _, _ = deskProcCreateIconFromResEx.Call(
			uintptr(unsafe.Pointer(&pngBytes[0])),
			uintptr(len(pngBytes)),
			1,
			0x00030000,
			uintptr(w),
			uintptr(h),
			0,
		)
		if hicon == 0 {
			return nil
		}
	}
	winIconMu.Lock()
	defer winIconMu.Unlock()
	if winIconWin != 0 && winIconWin != hwnd && ourWindow(winIconWin) {
		setWindowIcon(winIconWin, 0)
	}
	if hwnd != 0 {
		setWindowIcon(hwnd, hicon)
	}
	// once no window shows it
	if winIcon != 0 {
		_, _, _ = deskProcDestroyIcon.Call(winIcon)
	}
	winIcon, winIconWin = hicon, hwnd
	return nil
}

func setWindowIcon(hwnd, hicon uintptr) {
	_, _, _ = deskProcSendMessageW.Call(hwnd, winWMSetIcon, winIconSmall, hicon)
	_, _, _ = deskProcSendMessageW.Call(hwnd, winWMSetIcon, winIconBig, hicon)
}

func setArtifactWindowTransparent(hwnd unsafe.Pointer, on bool) {
	if hwnd == nil {
		return
	}
	ex, _, _ := deskProcGetWindowLongPtrW.Call(uintptr(hwnd), winGWLExStyle)
	if on {
		_, _, _ = deskProcSetWindowLongPtrW.Call(uintptr(hwnd), winGWLExStyle, ex|winWSExLayered)
		_, _, _ = deskProcSetLayeredWindowAttrs.Call(uintptr(hwnd), 0, 245, winLWAAlpha)
	} else {
		_, _, _ = deskProcSetLayeredWindowAttrs.Call(uintptr(hwnd), 0, 255, winLWAAlpha)
		_, _, _ = deskProcSetWindowLongPtrW.Call(uintptr(hwnd), winGWLExStyle, ex&^winWSExLayered)
	}
}

func setArtifactWindowOpacity(hwnd unsafe.Pointer, opacity float64) {
	if hwnd == nil {
		return
	}
	ex, _, _ := deskProcGetWindowLongPtrW.Call(uintptr(hwnd), winGWLExStyle)
	if opacity < 1 {
		_, _, _ = deskProcSetWindowLongPtrW.Call(uintptr(hwnd), winGWLExStyle, ex|winWSExLayered)
	}
	alpha := uintptr(uint8(opacity*255 + 0.5))
	_, _, _ = deskProcSetLayeredWindowAttrs.Call(uintptr(hwnd), 0, alpha, winLWAAlpha)
}

// artifactWindowToBack puts the window behind every other, giving no window
// the keyboard.
func artifactWindowToBack(hwnd unsafe.Pointer) {
	if hwnd == nil {
		return
	}
	_, _, _ = deskProcSetWindowPos.Call(uintptr(hwnd), winHWNDBottom, 0, 0, 0, 0, winSWPNoSize|winSWPNoMove|winSWPNoActivate)
}

func nativeCursorScreenPoint() (int, int, bool) {
	var pt winPoint
	r, _, _ := deskProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, false
	}
	return int(pt.X), int(pt.Y), true
}

func nativeSetDockBadge(badge string) error {
	if strings.TrimSpace(badge) == "" {
		return nil
	}
	hwnd := ownFrontWindow()
	if hwnd == 0 {
		return nil
	}
	fi := winFlashInfo{
		CbSize:  uint32(unsafe.Sizeof(winFlashInfo{})),
		HWnd:    hwnd,
		DwFlags: winFlashWAll | winFlashWTimerNoFG,
		UCount:  3,
	}
	_, _, _ = deskProcFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
	return nil
}

func buildWinPopupMenu(items []map[string]any, nextID *uint32, idMap map[uint32]string) uintptr {
	hmenu, _, _ := deskProcCreatePopupMenu.Call()
	if hmenu == 0 {
		return 0
	}
	for _, it := range items {
		typ, _ := it["type"].(string)
		if typ == "separator" {
			_, _, _ = deskProcAppendMenuW.Call(hmenu, winMFSeparator, 0, 0)
			continue
		}
		label, _ := it["label"].(string)
		if label == "" {
			continue
		}
		lblPtr, err := windows.UTF16PtrFromString(label)
		if err != nil {
			continue
		}
		var flags uintptr = winMFString
		if en, ok := it["enabled"].(bool); ok && !en {
			flags |= winMFGrayed
		}
		if sub, ok := it["submenu"].([]any); ok && len(sub) > 0 {
			subItems := make([]map[string]any, 0, len(sub))
			for _, x := range sub {
				if m, ok := x.(map[string]any); ok {
					subItems = append(subItems, m)
				}
			}
			subMenu := buildWinPopupMenu(subItems, nextID, idMap)
			if subMenu != 0 {
				_, _, _ = deskProcAppendMenuW.Call(hmenu, flags|winMFPopup, subMenu, uintptr(unsafe.Pointer(lblPtr)))
			}
			continue
		}
		*nextID++
		cid := *nextID
		if clickID, ok := it["click"].(string); ok && clickID != "" {
			idMap[cid] = clickID
		}
		_, _, _ = deskProcAppendMenuW.Call(hmenu, flags, uintptr(cid), uintptr(unsafe.Pointer(lblPtr)))
	}
	return hmenu
}

// nativePopupMenu opens a menu at the pointer until something in it is picked,
// it is left, or ctx ends.
func nativePopupMenu(ctx context.Context, handleID string, items []map[string]any, sink gateway.DesktopEventSink) error {
	if len(items) == 0 || ctx.Err() != nil {
		return nil
	}
	owner := make(chan w32.HWND, 1)
	picked := make(chan string, 1)
	go func() {
		defer close(picked)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		var nextID uint32 = 100
		idMap := map[uint32]string{}
		hmenu := buildWinPopupMenu(items, &nextID, idMap)
		if hmenu == 0 {
			return
		}
		defer deskProcDestroyMenu.Call(hmenu)
		// Windows opens a menu for a window of the calling thread alone, and
		// closes it on a click elsewhere only while that window is the one in
		// use. So it gets one of its own, which nobody sees.
		was := w32.GetForegroundWindow()
		own := w32.CreateWindowEx(winWSExToolWindow, windows.StringToUTF16Ptr("STATIC"), nil, w32.WS_POPUP, 0, 0, 0, 0, 0, 0, 0, nil)
		if own == 0 {
			return
		}
		defer w32.DestroyWindow(own)
		w32.SetForegroundWindow(own)
		owner <- own
		var pt winPoint
		_, _, _ = deskProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		chosen, _, _ := deskProcTrackPopupMenuEx.Call(hmenu, winTPMReturnCmd|winTPMNonotify, uintptr(pt.X), uintptr(pt.Y), own, 0)
		if was != 0 && w32.GetForegroundWindow() == own {
			w32.SetForegroundWindow(was)
		}
		if clickID := idMap[uint32(chosen)]; clickID != "" {
			picked <- clickID
		}
	}()
	told := func(clickID string) {
		if clickID != "" && sink != nil {
			sink(handleID, "click", map[string]any{"item": clickID})
		}
	}
	select {
	case clickID := <-picked:
		told(clickID)
		return nil
	case <-ctx.Done():
	}
	// what ended it wants the screen: the menu is closed before this returns
	var own w32.HWND
	for range 100 {
		select {
		case own = <-owner:
		case <-picked:
			return nil
		case <-time.After(20 * time.Millisecond):
		}
		if own != 0 {
			w32.PostMessage(own, w32.WM_CANCELMODE, 0, 0)
		}
	}
	return nil
}

// Win32 global hotkey loop (RegisterHotKey must run on the thread that reads WM_HOTKEY).
type winHotkeyEntry struct {
	id       int32
	artID    string
	accel    string
	handleID string
	sink     gateway.DesktopEventSink
}

type winHotkeyOp struct {
	register bool
	id       int32
	vk, mods uint32
	done     chan bool
}

var (
	winHKOnce   sync.Once
	winHKMu     sync.Mutex
	winHKNextID int32 = 1
	winHKByID         = map[int32]*winHotkeyEntry{}
	winHKByKey        = map[string]*winHotkeyEntry{}
	winHKOps    chan winHotkeyOp
	winHKTID    uint32
)

func ensureWinHotkeyLoop() {
	winHKOnce.Do(func() {
		winHKOps = make(chan winHotkeyOp, 32)
		ready := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			tid, _, _ := deskProcGetCurrentThreadID.Call()
			winHKMu.Lock()
			winHKTID = uint32(tid)
			winHKMu.Unlock()
			close(ready)
			var msg winMsg
			for {
				ret, _, _ := deskProcGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					return
				}
				switch msg.Message {
				case winWMHotKey:
					id := int32(msg.WParam)
					winHKMu.Lock()
					e := winHKByID[id]
					winHKMu.Unlock()
					if e != nil && e.sink != nil {
						e.sink(e.handleID, "pressed", e.accel)
					}
				case winWMApp:
					for {
						select {
						case op := <-winHKOps:
							if op.register {
								r, _, _ := deskProcRegisterHotKey.Call(0, uintptr(op.id), uintptr(op.mods), uintptr(op.vk))
								op.done <- (r != 0)
							} else {
								_, _, _ = deskProcUnregisterHotKey.Call(0, uintptr(op.id))
								op.done <- true
							}
						default:
							goto drained
						}
					}
				drained:
				}
			}
		}()
		<-ready
	})
}

func sendWinHotkeyOp(op winHotkeyOp) bool {
	ensureWinHotkeyLoop()
	winHKOps <- op
	winHKMu.Lock()
	tid := winHKTID
	winHKMu.Unlock()
	_, _, _ = deskProcPostThreadMessageW.Call(uintptr(tid), winWMApp, 0, 0)
	return <-op.done
}

func nativeRegisterShortcut(artID, handleID, accel string, sink gateway.DesktopEventSink) bool {
	vk, mods, ok := parseWinAccelerator(accel)
	if !ok {
		return false
	}
	nativeUnregisterShortcut(artID, accel)

	winHKMu.Lock()
	id := winHKNextID
	winHKNextID++
	winHKMu.Unlock()

	if !sendWinHotkeyOp(winHotkeyOp{register: true, id: id, vk: vk, mods: mods, done: make(chan bool, 1)}) {
		return false
	}
	entry := &winHotkeyEntry{id: id, artID: artID, accel: accel, handleID: handleID, sink: sink}
	winHKMu.Lock()
	winHKByID[id] = entry
	winHKByKey[artID+"\x00"+accel] = entry
	winHKMu.Unlock()
	return true
}

func nativeUnregisterShortcut(artID, accel string) {
	key := artID + "\x00" + accel
	winHKMu.Lock()
	e := winHKByKey[key]
	if e != nil {
		delete(winHKByKey, key)
		delete(winHKByID, e.id)
	}
	winHKMu.Unlock()
	if e != nil {
		sendWinHotkeyOp(winHotkeyOp{register: false, id: e.id, done: make(chan bool, 1)})
	}
}

func nativeUnregisterAllShortcuts(artID string) {
	var victims []*winHotkeyEntry
	winHKMu.Lock()
	for k, e := range winHKByKey {
		if e.artID == artID {
			victims = append(victims, e)
			delete(winHKByKey, k)
			delete(winHKByID, e.id)
		}
	}
	winHKMu.Unlock()
	for _, e := range victims {
		sendWinHotkeyOp(winHotkeyOp{register: false, id: e.id, done: make(chan bool, 1)})
	}
}
