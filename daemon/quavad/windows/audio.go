//go:build windows

package windows

import (
	"errors"
	"fmt"

	lq "libquava/models"
)

// audio controls outputs through Core Audio. A device's name is its Windows
// endpoint ID, which stays the same across restarts.
type audio struct{}

func (a audio) State() (lq.SystemAudioState, error) {
	devices, err := a.Devices()
	if err != nil {
		return lq.SystemAudioState{}, err
	}

	state := lq.SystemAudioState{AvailableOutputDevices: devices}
	for _, device := range devices {
		if device.IsDefault {
			state.OutputDevice, state.Volume, state.Muted = device.Name, device.Volume, device.Muted
			break
		}
	}
	return state, nil
}

func (audio) Devices() ([]lq.AudioOutputDevice, error) {
	var devices []lq.AudioOutputDevice
	err := withCOM(func() error {
		enumerator, err := newDeviceEnumerator()
		if err != nil {
			return err
		}
		defer enumerator.release()

		defaultID, err := defaultOutputID(enumerator)
		if err != nil {
			return err
		}
		return enumerator.outputs(func(device audioDevice) (bool, error) {
			output, err := describeOutput(device)
			if err != nil {
				return false, err
			}
			output.IsDefault = output.Name == defaultID
			devices = append(devices, output)
			return true, nil
		})
	})
	if err != nil {
		return nil, fmt.Errorf("audio: list outputs: %w", err)
	}
	if len(devices) == 0 {
		return nil, errNoOutputs
	}
	return devices, nil
}

func (audio) SetVolume(device string, volume float64) error {
	// Written so that NaN, which a phone could send, is refused as well.
	if !(volume >= 0 && volume <= 1) {
		return errors.New("audio: volume must be between 0.0 and 1.0")
	}
	return withOutput(device, func(output audioDevice) error {
		endpoint, err := output.endpointVolume()
		if err != nil {
			return err
		}
		defer endpoint.release()
		return endpoint.setLevel(float32(volume))
	})
}

func (audio) SetMuted(device string, muted bool) error {
	return withOutput(device, func(output audioDevice) error {
		endpoint, err := output.endpointVolume()
		if err != nil {
			return err
		}
		defer endpoint.release()
		return endpoint.setMuted(muted)
	})
}

func (audio) SetDefault(device string) error {
	if device == "" {
		return errors.New("audio: output device name is required")
	}
	// Looked up first, so that only a real output can become the default.
	return withOutput(device, func(audioDevice) error { return setDefaultOutput(device) })
}

var errNoOutputs = errors.New("audio: this computer has no audio outputs")

// withOutput runs fn on the output with this name, or on the default output
// when the name is empty.
func withOutput(name string, fn func(audioDevice) error) error {
	return withCOM(func() error {
		enumerator, err := newDeviceEnumerator()
		if err != nil {
			return fmt.Errorf("audio: %w", err)
		}
		defer enumerator.release()

		if name == "" {
			device, err := enumerator.defaultOutput()
			if errors.Is(err, errNotFound) {
				return errNoOutputs
			}
			if err != nil {
				return fmt.Errorf("audio: find default output: %w", err)
			}
			defer device.release()
			return wrapOutputError(fn(device))
		}

		found := false
		err = enumerator.outputs(func(device audioDevice) (bool, error) {
			id, err := device.id()
			if err != nil || id != name {
				return true, err
			}
			found = true
			return false, fn(device)
		})
		if err == nil && !found {
			return fmt.Errorf("audio: output device %q not found", name)
		}
		return wrapOutputError(err)
	})
}

func wrapOutputError(err error) error {
	if err != nil {
		return fmt.Errorf("audio: change output: %w", err)
	}
	return nil
}

// defaultOutputID is the default output's name, or "" if there is none.
func defaultOutputID(enumerator deviceEnumerator) (string, error) {
	device, err := enumerator.defaultOutput()
	if errors.Is(err, errNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer device.release()
	return device.id()
}

func describeOutput(device audioDevice) (lq.AudioOutputDevice, error) {
	var output lq.AudioOutputDevice
	var err error
	if output.Name, err = device.id(); err != nil {
		return output, err
	}
	if output.Description, err = device.friendlyName(); err != nil {
		return output, err
	}
	if output.Description == "" {
		output.Description = output.Name
	}

	endpoint, err := device.endpointVolume()
	if err != nil {
		return output, err
	}
	defer endpoint.release()
	level, err := endpoint.level()
	if err != nil {
		return output, err
	}
	output.Volume = float64(level)
	output.Muted, err = endpoint.muted()
	return output, err
}
