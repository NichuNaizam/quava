package session

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"libquava/models"
	"libquava/protocol"
)

var errNoPlayers = errors.New("no media players here")

// fakeMedia is a host with the given players; with none, media is unavailable.
type fakeMedia struct {
	players []models.MPRISMediaPlayer
	events  chan models.MediaEvent
	command models.MediaCommand
}

func (f *fakeMedia) Players() ([]models.MPRISMediaPlayer, error) {
	if len(f.players) == 0 {
		return nil, errNoPlayers
	}
	return f.players, nil
}

func (f *fakeMedia) Active() (models.MPRISMediaPlayer, error) {
	if len(f.players) == 0 {
		return models.MPRISMediaPlayer{}, errNoPlayers
	}
	return f.players[0], nil
}

func (f *fakeMedia) SetActive(string) (models.MPRISMediaPlayer, error) { return f.Active() }
func (f *fakeMedia) Auto() error                                       { return nil }
func (f *fakeMedia) Pinned() bool                                      { return true }
func (f *fakeMedia) Icon(models.MPRISMediaPlayer) []byte               { return []byte("icon") }

func (f *fakeMedia) Control(command models.MediaCommand) error {
	f.command = command
	return nil
}

func (f *fakeMedia) Subscribe() (<-chan models.MediaEvent, func(), error) {
	if len(f.players) == 0 {
		return nil, nil, errNoPlayers
	}
	return f.events, func() {}, nil
}

type fakeAudio struct {
	device string
	volume float64
}

func (f *fakeAudio) State() (models.SystemAudioState, error) {
	return models.SystemAudioState{Volume: 0.5, OutputDevice: "speakers"}, nil
}

func (f *fakeAudio) SetVolume(device string, volume float64) error {
	f.device, f.volume = device, volume
	return nil
}
func (f *fakeAudio) SetMuted(string, bool) error { return nil }
func (f *fakeAudio) SetDefault(string) error     { return errors.New("cannot switch outputs") }

// newTestSession returns a session and the phone's end of its connection.
func newTestSession(t *testing.T) (*Session, func() protocol.Message) {
	t.Helper()
	host, phone := net.Pipe()
	t.Cleanup(func() { _ = host.Close(); _ = phone.Close() })
	conn := protocol.NewConn(phone)
	return &Session{conn: protocol.NewConn(host)}, func() protocol.Message {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		msg, err := conn.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("phone: read: %v", err)
		}
		return msg
	}
}

func command(payload map[uint64]any) protocol.Message {
	return protocol.NewMessage(protocol.MessageTypeMultimedia, make([]byte, 16), payload)
}

func TestMediaCommandsReachTheHost(t *testing.T) {
	tests := []struct {
		name    string
		payload map[uint64]any
		wantOK  bool
		check   func(*fakeMedia, *fakeAudio) bool
	}{
		{"volume", map[uint64]any{1: "system-volume", 2: "speakers", 6: 0.25}, true,
			func(_ *fakeMedia, a *fakeAudio) bool { return a.device == "speakers" && a.volume == 0.25 }},
		{"failed command is refused", map[uint64]any{1: "system-audio-default", 2: "x"}, false, nil},
		{"player command", map[uint64]any{1: "play-pause", 2: "player"}, true,
			func(m *fakeMedia, _ *fakeAudio) bool {
				return m.command.Command == "media-play-pause" && m.command.BusName == "player"
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, read := newTestSession(t)
			media, audio := &fakeMedia{}, &fakeAudio{}
			s.SetHostMedia(media, audio)
			go func() { _ = s.handleMultimediaCommand(context.Background(), command(test.payload)) }()

			ack := read()
			if ok, _ := ack.Payload[0].(bool); ack.Type != protocol.MessageTypeMultimediaAck || ok != test.wantOK {
				t.Fatalf("ack = %+v, want ok=%t", ack, test.wantOK)
			}
			if test.check != nil && !test.check(media, audio) {
				t.Fatalf("host got media=%+v audio=%+v", media.command, audio)
			}
		})
	}
}

func TestMediaCommandWithoutHostMediaIsRefused(t *testing.T) {
	s, read := newTestSession(t)
	go func() { _ = s.handleMultimediaCommand(context.Background(), command(map[uint64]any{1: "state"})) }()
	if ok, _ := read().Payload[0].(bool); ok {
		t.Fatal("command accepted without any host media")
	}
}

func TestMultimediaSync(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, read := newTestSession(t)
	player := models.MPRISMediaPlayer{BusName: "player", Identity: "Player"}
	media := &fakeMedia{players: []models.MPRISMediaPlayer{player}, events: make(chan models.MediaEvent, 1)}
	s.SetHostMedia(media, &fakeAudio{})
	go s.startMultimediaSync(ctx)

	state := read()
	if state.Payload[2] != "player" || state.Payload[30] != 0.5 || state.Payload[41] != true {
		t.Fatalf("initial state = %+v", state.Payload)
	}
	if icon, _ := read().Payload[4].([]byte); string(icon) != "icon" {
		t.Fatalf("icon = %q", icon)
	}

	player.Position = 42
	media.events <- models.MediaEvent{Type: models.MediaEventPositionChanged, PlayerID: "player", State: &player}
	if position, err := protocol.PayloadUint(read().Payload, 10); err != nil || position != 42 {
		t.Fatalf("position = %d, %v", position, err)
	}
}

// A computer without media control (Windows, for now) still reports its volume.
func TestMultimediaSyncWithoutPlayersStillSendsAudio(t *testing.T) {
	s, read := newTestSession(t)
	s.SetHostMedia(&fakeMedia{}, &fakeAudio{})
	go s.startMultimediaSync(context.Background())

	state := read().Payload
	if _, hasPlayers := state[40]; hasPlayers || state[30] != 0.5 {
		t.Fatalf("state = %+v", state)
	}
}

func TestClearNotification(t *testing.T) {
	msg := protocol.NewMessage(protocol.MessageTypeClearNotification, make([]byte, 16), map[uint64]any{1: uint64(7)})
	for _, installed := range []bool{true, false} {
		s, read := newTestSession(t)
		var closed uint32
		if installed {
			s.SetCloseNotificationHandler(func(id uint32) error { closed = id; return nil })
		}
		go func() { _ = s.handleClearNotification(context.Background(), msg) }()
		if ack := read(); ack.Type != protocol.MessageTypeClearNotificationAck {
			t.Fatalf("installed=%t: got message %#x, want an ack", installed, ack.Type)
		}
		if installed && closed != 7 {
			t.Fatalf("closed notification %d, want 7", closed)
		}
	}
}
