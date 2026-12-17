//go:build !windows

package winapi

import (
	"context"
	"errors"
)

func ClipboardSequenceNumber() uint32             { return 0 }
func SendCopyShortcut()                           {}
func ForegroundWindowHandle() uintptr             { return 0 }
func ForegroundProcessName() string               { return "" }
func PointInWindow(hwnd uintptr, x, y int32) bool { return false }

type MouseButton int32

const (
	MouseButtonNone MouseButton = iota
	MouseButtonX1
	MouseButtonX2
	MouseButtonMiddle
)

type CapturedButtonResult struct {
	Button MouseButton
	Detail string
}

type MouseEventKind int

const (
	MouseEventSelect MouseEventKind = iota + 1
	MouseEventDismiss
	MouseEventSideTrigger
)

type MouseEvent struct {
	Kind   MouseEventKind
	Button MouseButton
	X      int32
	Y      int32
}

type MouseWatcherOptions struct {
	HoverEnabled     bool
	MinDragPx        int
	TriggerButton    MouseButton
	InterceptTrigger bool
}

type MouseSelectionWatcher struct{}

func NewMouseSelectionWatcher(opts MouseWatcherOptions, shouldBypass func() bool, onEvent func(MouseEvent)) *MouseSelectionWatcher {
	return &MouseSelectionWatcher{}
}
func (w *MouseSelectionWatcher) Configure(opts MouseWatcherOptions) {}
func (w *MouseSelectionWatcher) CaptureNextButton(ctx context.Context) (CapturedButtonResult, error) {
	return CapturedButtonResult{}, errors.New("unsupported on non-windows")
}
func (w *MouseSelectionWatcher) Start() {}
func (w *MouseSelectionWatcher) Stop()  {}
