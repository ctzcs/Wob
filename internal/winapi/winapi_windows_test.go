//go:build windows

package winapi

import (
	"testing"
	"unsafe"
)

func TestKeyboardInputStructSize(t *testing.T) {
	// Win32 INPUT on 64-bit Windows is strictly 40 bytes (28 bytes on 32-bit).
	got := unsafe.Sizeof(keyboardInputEvent{})
	want := uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 28
	}
	if got != want {
		t.Fatalf("keyboardInputEvent size = %d, want %d", got, want)
	}
}

func TestClassifyAuxMouseButtons(t *testing.T) {
	btn, down, ok := classifyAuxButton(wmXButtonDown, xButton1<<16)
	if !ok || !down || btn != MouseButtonX1 {
		t.Fatalf("expected XButton1 down, got (%v, %v, %v)", btn, down, ok)
	}
	btn, down, ok = classifyAuxButton(wmXButtonUp, xButton2<<16)
	if !ok || down || btn != MouseButtonX2 {
		t.Fatalf("expected XButton2 up, got (%v, %v, %v)", btn, down, ok)
	}
	btn, down, ok = classifyAuxButton(wmMButtonDown, 0)
	if !ok || !down || btn != MouseButtonMiddle {
		t.Fatalf("expected Middle down, got (%v, %v, %v)", btn, down, ok)
	}
	if browserKeyToMouseButton(vkBrowserBack) != MouseButtonX1 {
		t.Fatalf("expected VK_BROWSER_BACK -> MouseButtonX1")
	}
	if browserKeyToMouseButton(vkBrowserForward) != MouseButtonX2 {
		t.Fatalf("expected VK_BROWSER_FORWARD -> MouseButtonX2")
	}
}
