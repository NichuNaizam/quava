//go:build linux

package linux

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"libquava/media"
	lq "libquava/models"
)

// mpris controls media players over MPRIS. Until Start succeeds, and after
// Stop, everything else reports that the service is unavailable.
type mpris struct {
	mu      sync.RWMutex
	service *media.MPRISService
}

// Start connects to the session bus and finds the running players. A failure
// is returned so that it can stay non-fatal to the rest of the daemon.
func (m *mpris) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.service != nil {
		return nil
	}

	service := media.NewMPRISService()
	if err := service.Start(ctx); err != nil {
		return err
	}
	m.service = service
	return nil
}

// Stop releases the MPRIS connection and player cache.
func (m *mpris) Stop() error {
	m.mu.Lock()
	service := m.service
	m.service = nil
	m.mu.Unlock()
	if service == nil {
		return nil
	}
	return service.Stop()
}

// running is the started service, or an error if there is none.
func (m *mpris) running() (*media.MPRISService, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.service == nil {
		return nil, errors.New("mpris: service is unavailable")
	}
	return m.service, nil
}

func (m *mpris) Players() ([]lq.MPRISMediaPlayer, error) {
	service, err := m.running()
	if err != nil {
		return nil, err
	}
	return service.ListPlayers(), nil
}

func (m *mpris) Active() (lq.MPRISMediaPlayer, error) {
	service, err := m.running()
	if err != nil {
		return lq.MPRISMediaPlayer{}, err
	}
	return service.ActivePlayer()
}

func (m *mpris) SetActive(busName string) (lq.MPRISMediaPlayer, error) {
	service, err := m.running()
	if err != nil {
		return lq.MPRISMediaPlayer{}, err
	}

	busName = strings.TrimSpace(busName)
	if busName == "" {
		return lq.MPRISMediaPlayer{}, errors.New("media: bus name is required")
	}
	if err := service.SetActivePlayer(busName); err != nil {
		return lq.MPRISMediaPlayer{}, err
	}
	return service.GetPlayer(busName)
}

func (m *mpris) Auto() error {
	service, err := m.running()
	if err != nil {
		return err
	}
	service.UseAutomaticPlayer()
	return nil
}

func (m *mpris) Pinned() bool {
	service, err := m.running()
	return err == nil && service.PinnedPlayer() != ""
}

func (m *mpris) Icon(player lq.MPRISMediaPlayer) []byte {
	return media.AppIconPNG(player.DesktopEntry, player.Identity)
}

func (m *mpris) Subscribe() (<-chan lq.MediaEvent, func(), error) {
	service, err := m.running()
	if err != nil {
		return nil, nil, err
	}
	events, unsubscribe := service.Subscribe()
	return events, unsubscribe, nil
}

// Control validates the command, resolves the target player and executes the
// MPRIS action.
func (m *mpris) Control(command lq.MediaCommand) error {
	service, err := m.running()
	if err != nil {
		return err
	}

	busName := strings.TrimSpace(command.BusName)
	if busName == "" {
		player, err := service.ActivePlayer()
		if err != nil {
			return err
		}
		busName = player.BusName
	}

	var actionErr error
	switch command.Command {
	case "media-play-pause":
		actionErr = service.PlayPause(busName)

	case "media-next":
		actionErr = service.Next(busName)

	case "media-previous":
		actionErr = service.Previous(busName)

	case "media-play":
		actionErr = service.Play(busName)

	case "media-pause":
		actionErr = service.Pause(busName)

	case "media-stop":
		actionErr = service.StopPlayback(busName)

	case "media-seek":
		actionErr = service.Seek(busName, time.Duration(command.OffsetMS)*time.Millisecond)

	case "media-seek-to":
		actionErr = service.SeekTo(busName, time.Duration(command.PositionMS)*time.Millisecond)

	case "media-shuffle":
		actionErr = service.SetShuffle(busName, command.Enabled)

	case "media-loop":
		if command.LoopStatus != "None" && command.LoopStatus != "Track" && command.LoopStatus != "Playlist" {
			return fmt.Errorf("media: invalid loop status %q (use None, Track, or Playlist)", command.LoopStatus)
		}

		actionErr = service.SetLoopStatus(busName, command.LoopStatus)

	case "media-volume":
		if command.Volume < 0 || command.Volume > 1 {
			return errors.New("media: volume must be between 0.0 and 1.0")
		}

		actionErr = service.SetPlayerVolume(busName, command.Volume)

	default:
		return fmt.Errorf("media: unsupported command %q", command.Command)
	}

	return actionErr
}

// audio controls outputs through PipeWire (wpctl) or PulseAudio (pactl).
type audio struct{}

func (audio) State() (lq.SystemAudioState, error)      { return media.SystemAudioState() }
func (audio) Devices() ([]lq.AudioOutputDevice, error) { return media.ListAudioOutputDevices() }
func (audio) SetMuted(device string, muted bool) error {
	return media.SetOutputDeviceMuted(device, muted)
}
func (audio) SetDefault(device string) error { return media.SetDefaultOutputDevice(device) }

func (audio) SetVolume(device string, volume float64) error {
	return media.SetOutputDeviceVolume(device, volume)
}
