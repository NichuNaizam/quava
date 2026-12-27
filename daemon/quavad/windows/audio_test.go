//go:build windows

package windows

import (
	"errors"
	"math"
	"testing"
)

// These run against the computer's real outputs, so they only read, or set a
// value it already has.

func TestAudioState(t *testing.T) {
	state, err := audio{}.State()
	if errors.Is(err, errNoOutputs) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if state.Volume < 0 || state.Volume > 1 {
		t.Errorf("volume %v is outside 0.0-1.0", state.Volume)
	}
	for _, device := range state.AvailableOutputDevices {
		if device.Name == "" || device.Description == "" {
			t.Errorf("output without a name: %+v", device)
		}
	}

	if state.OutputDevice == "" {
		t.Skip("no default output")
	}
	if err := (audio{}).SetVolume(state.OutputDevice, state.Volume); err != nil {
		t.Errorf("set volume: %v", err)
	}
	after, err := audio{}.State()
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(after.Volume-state.Volume) > 0.01 {
		t.Errorf("volume went from %v to %v", state.Volume, after.Volume)
	}
}

func TestAudioRefusesBadRequests(t *testing.T) {
	for name, err := range map[string]error{
		"volume above 1":  audio{}.SetVolume("", 1.5),
		"volume below 0":  audio{}.SetVolume("", -0.1),
		"volume NaN":      audio{}.SetVolume("", math.NaN()),
		"unknown output":  audio{}.SetVolume("no such output", 0.5),
		"mute unknown":    audio{}.SetMuted("no such output", true),
		"default unknown": audio{}.SetDefault("no such output"),
		"default unnamed": audio{}.SetDefault(""),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
