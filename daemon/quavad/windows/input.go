//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"math"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	lq "libquava/models"
	"quavad/common"
)

var procSendInput = windows.NewLazySystemDLL("user32.dll").NewProc("SendInput")

// input injects events with SendInput. Windows ignores them while a program
// running as administrator has the focus, because the daemon doesn't. The
// daemon never calls Apply and Reset at the same time.
type input struct {
	heldKeys    map[uint32]bool // Android key codes
	heldButtons map[uint8]bool
}

func newInput() (common.Input, error) {
	return &input{heldKeys: map[uint32]bool{}, heldButtons: map[uint8]bool{}}, nil
}

func (in *input) Apply(ctx context.Context, event lq.RemoteInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	down := event.Action == lq.InputActionDown
	switch event.Type {
	case lq.InputKey:
		if err := sendKey(event.KeyCode, down); err != nil {
			return err
		}
		in.heldKeys[event.KeyCode] = down
		return nil
	case lq.InputPointerButton:
		if err := sendButton(event.Button, down); err != nil {
			return err
		}
		in.heldButtons[event.Button] = down
		return nil
	case lq.InputPointerMove:
		return sendInput(newMouseInput(mouseMove, 0, math.Round(event.X), math.Round(event.Y)))
	case lq.InputScroll:
		// The phone sends fractions of a wheel notch, which Windows accepts.
		var events []mouseInput
		if y := int32(math.Round(event.Y * wheelDelta)); y != 0 {
			events = append(events, newMouseInput(mouseWheel, y, 0, 0))
		}
		if x := int32(math.Round(event.X * wheelDelta)); x != 0 {
			events = append(events, newMouseInput(mouseHWheel, x, 0, 0))
		}
		return sendInput(events...)
	case lq.InputText:
		return sendText(event.Text)
	}
	return fmt.Errorf("remote input: unsupported event type %d", event.Type)
}

// Reset releases whatever the phone still holds down.
func (in *input) Reset(context.Context) error {
	var errs []error
	for code, down := range in.heldKeys {
		if down {
			errs = append(errs, sendKey(code, false))
		}
	}
	for button, down := range in.heldButtons {
		if down {
			errs = append(errs, sendButton(button, false))
		}
	}
	clear(in.heldKeys)
	clear(in.heldButtons)
	return errors.Join(errs...)
}

const (
	inputMouse    = 0
	inputKeyboard = 1

	keyExtended = 0x1
	keyUp       = 0x2
	keyUnicode  = 0x4

	mouseMove   = 0x0001
	mouseWheel  = 0x0800
	mouseHWheel = 0x1000
	wheelDelta  = 120 // one notch
)

// mouseInput and keyInput are the two forms of the INPUT union, padded to the
// same size.
type mouseInput struct {
	kind uint32
	mi   struct {
		dx, dy            int32
		data, flags, time uint32
		extra             uintptr
	}
}

type keyInput struct {
	kind uint32
	ki   struct {
		vk, scan    uint16
		flags, time uint32
		extra       uintptr
		_           [8]byte
	}
}

func newMouseInput(flags uint32, data int32, dx, dy float64) mouseInput {
	event := mouseInput{kind: inputMouse}
	event.mi.flags, event.mi.data = flags, uint32(data)
	event.mi.dx, event.mi.dy = int32(dx), int32(dy)
	return event
}

func newKeyInput(vk, scan uint16, flags uint32) keyInput {
	event := keyInput{kind: inputKeyboard}
	event.ki.vk, event.ki.scan, event.ki.flags = vk, scan, flags
	return event
}

// sendInput injects the events together, so nothing else gets in between.
func sendInput[T mouseInput | keyInput](events ...T) error {
	if len(events) == 0 {
		return nil
	}
	sent, _, err := procSendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
	if int(sent) != len(events) {
		return fmt.Errorf("remote input: Windows refused the event: %w", err)
	}
	return nil
}

// virtualKeys translates the Android key codes that RemoteInput.Validate
// accepts. Other characters arrive as text.
var virtualKeys = map[uint32]struct {
	vk    uint16
	flags uint32
}{
	4:   {windows.VK_ESCAPE, 0}, // Back
	19:  {windows.VK_UP, keyExtended},
	20:  {windows.VK_DOWN, keyExtended},
	21:  {windows.VK_LEFT, keyExtended},
	22:  {windows.VK_RIGHT, keyExtended},
	23:  {windows.VK_RETURN, 0}, // D-pad centre
	61:  {windows.VK_TAB, 0},
	62:  {windows.VK_SPACE, 0},
	66:  {windows.VK_RETURN, 0},
	67:  {windows.VK_BACK, 0},
	111: {windows.VK_ESCAPE, 0},
	112: {windows.VK_DELETE, keyExtended},
}

func sendKey(androidCode uint32, down bool) error {
	key, ok := virtualKeys[androidCode]
	if !ok {
		return fmt.Errorf("remote input: unsupported Android key code %d", androidCode)
	}
	if !down {
		key.flags |= keyUp
	}
	return sendInput(newKeyInput(key.vk, 0, key.flags))
}

// mouseButtons has the flags for pressing and releasing each button, and which
// extra button (back or forward) it is.
var mouseButtons = map[uint8]struct {
	down, up uint32
	data     int32
}{
	1: {0x0002, 0x0004, 0}, // left
	2: {0x0020, 0x0040, 0}, // middle
	3: {0x0008, 0x0010, 0}, // right
	4: {0x0080, 0x0100, 1}, // back
	5: {0x0080, 0x0100, 2}, // forward
}

func sendButton(number uint8, down bool) error {
	button, ok := mouseButtons[number]
	if !ok {
		return fmt.Errorf("remote input: unsupported mouse button %d", number)
	}
	flags := button.up
	if down {
		flags = button.down
	}
	return sendInput(newMouseInput(flags, button.data, 0, 0))
}

// sendText types any Unicode text, whatever the keyboard layout.
func sendText(text string) error {
	var events []keyInput
	for _, unit := range utf16.Encode([]rune(text)) {
		events = append(events, newKeyInput(0, unit, keyUnicode), newKeyInput(0, unit, keyUnicode|keyUp))
	}
	return sendInput(events...)
}
