//go:build windows

package winapi

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procSendInput                = user32.NewProc("SendInput")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procGetClipboardSeqNum       = user32.NewProc("GetClipboardSequenceNumber")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procSetWindowsHookExW        = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx      = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx           = user32.NewProc("CallNextHookEx")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW       = user32.NewProc("PostThreadMessageW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
)

const (
	inputKeyboard    = 1
	keyEventKeyUp    = 0x0002
	vkControl        = 0x11
	vkLControl       = 0xA2
	vkRControl       = 0xA3
	vkMenu           = 0x12 // Alt
	vkLMenu          = 0xA4
	vkRMenu          = 0xA5
	vkShift          = 0x10
	vkLShift         = 0xA0
	vkRShift         = 0xA1
	vkLWin           = 0x5B
	vkRWin           = 0x5C
	vkKeyC           = 0x43
	vkBrowserBack    = 0xA6
	vkBrowserForward = 0xA7
	whKeyboardLL     = 13
	whMouseLL        = 14
	wmQuit           = 0x0012
	wmKeyDown        = 0x0100
	wmKeyUp          = 0x0101
	wmSysKeyDown     = 0x0104
	wmSysKeyUp       = 0x0105
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmRButtonDown    = 0x0204
	wmMButtonDown    = 0x0207
	wmMButtonUp      = 0x0208
	wmMouseWheel     = 0x020A
	wmXButtonDown    = 0x020B
	wmXButtonUp      = 0x020C
	xButton1         = 0x0001
	xButton2         = 0x0002
	llmhfInjected    = 0x00000001
	doubleClickMs    = 450
)

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// keyboardInputEvent matches Win32 INPUT on 64-bit & 32-bit Windows.
type keyboardInputEvent struct {
	typ uint32
	ki  keybdInput
	pad [8]byte
}

type point struct {
	X int32
	Y int32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type msllHookStruct struct {
	Pt          point
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type kbdllHookStruct struct {
	VkCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

// ClipboardSequenceNumber returns Windows' monotonic clipboard change counter.
func ClipboardSequenceNumber() uint32 {
	r, _, _ := procGetClipboardSeqNum.Call()
	return uint32(r)
}

// SendCopyShortcut releases currently held modifiers (such as Alt from a global hotkey)
// and synthesizes Ctrl+C into the currently focused window.
func SendCopyShortcut() {
	modifiers := []uint16{
		vkLMenu, vkRMenu, vkMenu,
		vkLShift, vkRShift, vkShift,
		vkLWin, vkRWin,
		vkLControl, vkRControl, vkControl,
	}
	var release []keyboardInputEvent
	for _, vk := range modifiers {
		state, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
		if state&0x8000 != 0 {
			release = append(release, makeKeyEvent(vk, keyEventKeyUp))
		}
	}
	if len(release) > 0 {
		sendInputs(release)
		time.Sleep(20 * time.Millisecond)
	}

	copySeq := []keyboardInputEvent{
		makeKeyEvent(vkControl, 0),
		makeKeyEvent(vkKeyC, 0),
		makeKeyEvent(vkKeyC, keyEventKeyUp),
		makeKeyEvent(vkControl, keyEventKeyUp),
	}
	sendInputs(copySeq)
}

func makeKeyEvent(vk uint16, flags uint32) keyboardInputEvent {
	return keyboardInputEvent{
		typ: inputKeyboard,
		ki: keybdInput{
			wVk:     vk,
			dwFlags: flags,
		},
	}
}

func sendInputs(events []keyboardInputEvent) {
	if len(events) == 0 {
		return
	}
	procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
}

// ForegroundWindowHandle returns the HWND of the currently active window.
func ForegroundWindowHandle() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}

// ForegroundProcessName returns the lowercase executable filename (e.g. "chrome.exe")
// of the currently focused window, or "" if unavailable.
func ForegroundProcessName() string {
	hwnd := ForegroundWindowHandle()
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(handle)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err != nil {
		return ""
	}
	full := windows.UTF16ToString(buf[:size])
	return strings.ToLower(filepath.Base(full))
}

// PointInWindow reports whether physical screen point (x, y) lies inside the visible window hwnd.
func PointInWindow(hwnd uintptr, x, y int32) bool {
	if hwnd == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return false
	}
	var r rect
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return false
	}
	return x >= r.Left && x <= r.Right && y >= r.Top && y <= r.Bottom
}

// MouseButton identifies an auxiliary mouse button (side buttons / middle button).
type MouseButton int32

const (
	MouseButtonNone MouseButton = iota
	MouseButtonX1
	MouseButtonX2
	MouseButtonMiddle
)

// CapturedButtonResult carries the detected button and signal source (e.g. XButton vs VK_BROWSER_BACK).
type CapturedButtonResult struct {
	Button MouseButton
	Detail string
}

func xbuttonFromMouseData(mouseData uint32) MouseButton {
	switch (mouseData >> 16) & 0xFFFF {
	case xButton1:
		return MouseButtonX1
	case xButton2:
		return MouseButtonX2
	default:
		return MouseButtonNone
	}
}

func browserKeyToMouseButton(vk uint32) MouseButton {
	switch vk {
	case vkBrowserBack:
		return MouseButtonX1
	case vkBrowserForward:
		return MouseButtonX2
	default:
		return MouseButtonNone
	}
}

// MouseEventKind identifies what kind of mouse gesture occurred.
type MouseEventKind int

const (
	MouseEventSelect MouseEventKind = iota + 1
	MouseEventDismiss
	MouseEventSideTrigger
)

// MouseEvent carries physical screen coordinates of a selection, dismiss, or side-button event.
type MouseEvent struct {
	Kind   MouseEventKind
	Button MouseButton
	X      int32
	Y      int32
}

// MouseWatcherOptions configures which gestures the low-level hook tracks.
type MouseWatcherOptions struct {
	HoverEnabled     bool
	MinDragPx        int
	TriggerButton    MouseButton
	InterceptTrigger bool
}

// MouseSelectionWatcher installs WH_MOUSE_LL and WH_KEYBOARD_LL hooks on a dedicated OS thread
// to detect mouse side-button triggers (including Logi Options+ injected XButton & VK_BROWSER_BACK/FORWARD)
// and text-selection gestures without blocking the UI.
type MouseSelectionWatcher struct {
	mu               sync.Mutex
	running          bool
	threadID         uint32
	hoverEnabled     atomic.Bool
	minDragPx        atomic.Int32
	triggerButton    atomic.Int32
	interceptTrigger atomic.Bool
	events           chan MouseEvent
	onEvent          func(MouseEvent)
	shouldBypass     func() bool
	stopCh           chan struct{}

	captureMu         sync.Mutex
	captureCh         chan CapturedButtonResult
	capturing         atomic.Bool
	swallowCaptMouse  atomic.Int32 // MouseButton whose mouse UP should be swallowed after capture
	swallowCaptKey    atomic.Uint32 // VK whose key UP should be swallowed after capture
	swallowTrigMouse  atomic.Int32 // MouseButton whose mouse UP should be swallowed after trigger
	swallowTrigKey    atomic.Uint32 // VK whose key UP should be swallowed after trigger
}

var (
	activeWatcherMu sync.Mutex
	activeWatcher   *MouseSelectionWatcher

	mouseDownX   int32
	mouseDownY   int32
	mouseDownSet bool
	lastUpX      int32
	lastUpY      int32
	lastUpMs     int64
)

var (
	lowLevelMouseProcCallback    = syscall.NewCallback(lowLevelMouseProc)
	lowLevelKeyboardProcCallback = syscall.NewCallback(lowLevelKeyboardProc)
)

func lowLevelMouseProc(nCode int32, wParam uintptr, lParam uintptr) uintptr {
	if nCode >= 0 && lParam != 0 {
		info := (*msllHookStruct)(unsafe.Pointer(lParam))
		// Note: Do NOT filter out LLMHF_INJECTED here! Vendor mouse software such as
		// Logitech Logi Options+ (MX Master series), Razer Synapse, and X-Mouse Button Control
		// intercept HID++ reports and re-inject XButton1/XButton2 with LLMHF_INJECTED set.
		w := activeWatcher
		if w != nil {
			if swallow := w.handleMouseHookMessage(wParam, info); swallow {
				return 1
			}
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

func lowLevelKeyboardProc(nCode int32, wParam uintptr, lParam uintptr) uintptr {
	if nCode >= 0 && lParam != 0 {
		info := (*kbdllHookStruct)(unsafe.Pointer(lParam))
		w := activeWatcher
		if w != nil {
			if swallow := w.handleKeyboardHookMessage(wParam, info); swallow {
				return 1
			}
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

func (w *MouseSelectionWatcher) handleMouseHookMessage(wParam uintptr, info *msllHookStruct) (swallow bool) {
	// 1. Auxiliary mouse button down/up (XButton1, XButton2, Middle)
	if btn, isDown, isAux := classifyAuxButton(wParam, info.MouseData); isAux && btn != MouseButtonNone {
		injected := info.Flags&llmhfInjected != 0

		// One-shot button binding capture mode in Settings
		if w.capturing.Load() && isDown {
			w.swallowCaptMouse.Store(int32(btn))
			w.finishCapture(CapturedButtonResult{
				Button: btn,
				Detail: fmt.Sprintf("WM_XBUTTON/MBUTTON (injected=%v)", injected),
			})
			return true
		}
		if !isDown && MouseButton(w.swallowCaptMouse.Load()) == btn {
			w.swallowCaptMouse.Store(int32(MouseButtonNone))
			return true
		}

		// Runtime configured side/middle button trigger
		bound := MouseButton(w.triggerButton.Load())
		if bound != MouseButtonNone && btn == bound {
			if isDown {
				if w.shouldBypass != nil && w.shouldBypass() {
					return false
				}
				if w.interceptTrigger.Load() {
					w.swallowTrigMouse.Store(int32(btn))
					return true
				}
				return false
			}
			// Button UP: trigger translation now that the button is released.
			swallowedDown := MouseButton(w.swallowTrigMouse.Load()) == btn
			if swallowedDown {
				w.swallowTrigMouse.Store(int32(MouseButtonNone))
			}
			if swallowedDown || (w.shouldBypass == nil || !w.shouldBypass()) {
				w.emitNonBlocking(MouseEvent{
					Kind:   MouseEventSideTrigger,
					Button: btn,
					X:      info.Pt.X,
					Y:      info.Pt.Y,
				})
			}
			return swallowedDown
		}
	}

	// 2. Drag / double-click hover selection watcher (only active when hover icon is enabled)
	if !w.hoverEnabled.Load() {
		return false
	}

	switch wParam {
	case wmLButtonDown:
		mouseDownX = info.Pt.X
		mouseDownY = info.Pt.Y
		mouseDownSet = true
		w.emitNonBlocking(MouseEvent{Kind: MouseEventDismiss, X: info.Pt.X, Y: info.Pt.Y})
	case wmLButtonUp:
		nowMs := time.Now().UnixMilli()
		minDrag := float64(w.minDragPx.Load())
		if minDrag <= 0 {
			minDrag = 16
		}
		dragged := false
		if mouseDownSet {
			dist := math.Hypot(float64(info.Pt.X-mouseDownX), float64(info.Pt.Y-mouseDownY))
			dragged = dist >= minDrag
		}
		doubleClicked := lastUpMs > 0 &&
			(nowMs-lastUpMs) <= doubleClickMs &&
			math.Hypot(float64(info.Pt.X-lastUpX), float64(info.Pt.Y-lastUpY)) <= 8

		mouseDownSet = false
		lastUpX = info.Pt.X
		lastUpY = info.Pt.Y
		lastUpMs = nowMs

		if dragged || doubleClicked {
			w.emitNonBlocking(MouseEvent{Kind: MouseEventSelect, X: info.Pt.X, Y: info.Pt.Y})
		}
	case wmRButtonDown, wmMouseWheel:
		mouseDownSet = false
		w.emitNonBlocking(MouseEvent{Kind: MouseEventDismiss, X: info.Pt.X, Y: info.Pt.Y})
	}
	return false
}

// handleKeyboardHookMessage recognizes VK_BROWSER_BACK / VK_BROWSER_FORWARD, which Logitech Logi Options+
// and several mouse drivers emit for thumb Back/Forward buttons instead of raw WM_XBUTTONDOWN.
func (w *MouseSelectionWatcher) handleKeyboardHookMessage(wParam uintptr, info *kbdllHookStruct) (swallow bool) {
	btn := browserKeyToMouseButton(info.VkCode)
	if btn == MouseButtonNone {
		return false
	}
	isDown := wParam == wmKeyDown || wParam == wmSysKeyDown
	isUp := wParam == wmKeyUp || wParam == wmSysKeyUp
	if !isDown && !isUp {
		return false
	}

	// Capture mode
	if w.capturing.Load() && isDown {
		w.swallowCaptKey.Store(info.VkCode)
		keyName := "VK_BROWSER_BACK"
		if info.VkCode == vkBrowserForward {
			keyName = "VK_BROWSER_FORWARD"
		}
		w.finishCapture(CapturedButtonResult{
			Button: btn,
			Detail: keyName,
		})
		return true
	}
	if isUp && w.swallowCaptKey.Load() == info.VkCode {
		w.swallowCaptKey.Store(0)
		return true
	}

	// Runtime side-button trigger
	bound := MouseButton(w.triggerButton.Load())
	if bound == MouseButtonNone || bound != btn {
		return false
	}
	if isDown {
		if w.shouldBypass != nil && w.shouldBypass() {
			return false
		}
		if w.interceptTrigger.Load() {
			w.swallowTrigKey.Store(info.VkCode)
			return true
		}
		return false
	}

	swallowedDown := w.swallowTrigKey.Load() == info.VkCode
	if swallowedDown {
		w.swallowTrigKey.Store(0)
	}
	if swallowedDown || (w.shouldBypass == nil || !w.shouldBypass()) {
		w.emitNonBlocking(MouseEvent{
			Kind:   MouseEventSideTrigger,
			Button: btn,
		})
	}
	return swallowedDown
}

func classifyAuxButton(wParam uintptr, mouseData uint32) (btn MouseButton, isDown bool, ok bool) {
	switch wParam {
	case wmXButtonDown:
		return xbuttonFromMouseData(mouseData), true, true
	case wmXButtonUp:
		return xbuttonFromMouseData(mouseData), false, true
	case wmMButtonDown:
		return MouseButtonMiddle, true, true
	case wmMButtonUp:
		return MouseButtonMiddle, false, true
	default:
		return MouseButtonNone, false, false
	}
}

// NewMouseSelectionWatcher creates a watcher (stopped until Start is called).
func NewMouseSelectionWatcher(opts MouseWatcherOptions, shouldBypass func() bool, onEvent func(MouseEvent)) *MouseSelectionWatcher {
	w := &MouseSelectionWatcher{
		events:       make(chan MouseEvent, 32),
		onEvent:      onEvent,
		shouldBypass: shouldBypass,
	}
	w.Configure(opts)
	return w
}

// Configure updates watcher options atomically while running or stopped.
func (w *MouseSelectionWatcher) Configure(opts MouseWatcherOptions) {
	if opts.MinDragPx <= 0 {
		opts.MinDragPx = 16
	}
	w.hoverEnabled.Store(opts.HoverEnabled)
	w.minDragPx.Store(int32(opts.MinDragPx))
	w.triggerButton.Store(int32(opts.TriggerButton))
	w.interceptTrigger.Store(opts.InterceptTrigger)
}

func (w *MouseSelectionWatcher) finishCapture(res CapturedButtonResult) {
	w.capturing.Store(false)
	w.captureMu.Lock()
	ch := w.captureCh
	w.captureCh = nil
	w.captureMu.Unlock()
	if ch != nil {
		select {
		case ch <- res:
		default:
		}
	}
}

// CaptureNextButton temporarily listens for the next side or middle mouse click (or VK_BROWSER_BACK/FORWARD) and returns it.
func (w *MouseSelectionWatcher) CaptureNextButton(ctx context.Context) (CapturedButtonResult, error) {
	w.mu.Lock()
	wasRunning := w.running
	w.mu.Unlock()
	if !wasRunning {
		w.Start()
		defer w.Stop()
	}

	ch := make(chan CapturedButtonResult, 1)
	w.captureMu.Lock()
	w.captureCh = ch
	w.capturing.Store(true)
	w.captureMu.Unlock()

	defer func() {
		w.capturing.Store(false)
		w.captureMu.Lock()
		if w.captureCh == ch {
			w.captureCh = nil
		}
		w.captureMu.Unlock()
	}()

	select {
	case res := <-ch:
		return res, nil
	case <-ctx.Done():
		return CapturedButtonResult{}, ctx.Err()
	}
}

func (w *MouseSelectionWatcher) emitNonBlocking(ev MouseEvent) {
	select {
	case w.events <- ev:
	default:
	}
}

// Start installs the low-level mouse & keyboard hooks if not already running.
func (w *MouseSelectionWatcher) Start() {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return
	}
	w.running = true
	stopCh := make(chan struct{})
	w.stopCh = stopCh
	ready := make(chan uint32, 1)
	w.mu.Unlock()

	activeWatcherMu.Lock()
	activeWatcher = w
	activeWatcherMu.Unlock()

	// Consumer goroutine keeps callbacks completely off the Win32 hook thread.
	go func() {
		for {
			select {
			case <-stopCh:
				return
			case ev := <-w.events:
				if w.onEvent != nil {
					w.onEvent(ev)
				}
			}
		}
	}()

	// Dedicated OS thread for WH_MOUSE_LL + WH_KEYBOARD_LL message pump.
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		tid := windows.GetCurrentThreadId()
		ready <- tid

		hMod, _, _ := procGetModuleHandleW.Call(0)

		mouseHook, _, mouseErr := procSetWindowsHookExW.Call(whMouseLL, lowLevelMouseProcCallback, hMod, 0)
		if mouseHook == 0 {
			log.Printf("SetWindowsHookExW(WH_MOUSE_LL) failed: %v", mouseErr)
		} else {
			defer procUnhookWindowsHookEx.Call(mouseHook)
		}

		kbdHook, _, kbdErr := procSetWindowsHookExW.Call(whKeyboardLL, lowLevelKeyboardProcCallback, hMod, 0)
		if kbdHook == 0 {
			log.Printf("SetWindowsHookExW(WH_KEYBOARD_LL) failed: %v", kbdErr)
		} else {
			defer procUnhookWindowsHookEx.Call(kbdHook)
		}

		if mouseHook == 0 && kbdHook == 0 {
			return
		}

		var m msg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()

	tid := <-ready
	w.mu.Lock()
	w.threadID = tid
	w.mu.Unlock()
}

// Stop uninstalls the hooks and stops their pump thread.
func (w *MouseSelectionWatcher) Stop() {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return
	}
	w.running = false
	tid := w.threadID
	w.threadID = 0
	stopCh := w.stopCh
	w.mu.Unlock()

	activeWatcherMu.Lock()
	if activeWatcher == w {
		activeWatcher = nil
	}
	activeWatcherMu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
}
