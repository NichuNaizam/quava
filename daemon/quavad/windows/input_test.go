//go:build windows

package windows

import (
	"testing"
	"unsafe"

	lq "libquava/models"
)

// Nothing here injects input: it would land in whatever window has the focus.

func TestEveryAcceptedInputIsTranslated(t *testing.T) {
	for code := range uint32(1000) {
		event := lq.RemoteInput{Type: lq.InputKey, Action: lq.InputActionDown, KeyCode: code}
		if _, ok := virtualKeys[code]; ok != (event.Validate() == nil) {
			t.Errorf("Android key %d: translated=%t, but accepted=%t", code, ok, !ok)
		}
	}
	for number := range uint8(255) {
		event := lq.RemoteInput{Type: lq.InputPointerButton, Action: lq.InputActionDown, Button: number}
		if _, ok := mouseButtons[number]; ok != (event.Validate() == nil) {
			t.Errorf("mouse button %d: translated=%t, but accepted=%t", number, ok, !ok)
		}
	}
}

// Windows refuses every event if the size is not exactly that of INPUT.
func TestInputSize(t *testing.T) {
	want := uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 28
	}
	if mouse, key := unsafe.Sizeof(mouseInput{}), unsafe.Sizeof(keyInput{}); mouse != want || key != want {
		t.Errorf("mouseInput is %d bytes and keyInput %d, want %d", mouse, key, want)
	}
}
