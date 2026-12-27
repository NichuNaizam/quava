package session

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	qcrypto "libquava/crypto"
	"libquava/models"
	"libquava/protocol"

	"golang.org/x/image/draw"
)

// Media is the host's media players, as a session shows and controls them.
// The host supplies it (see SetHostMedia); nothing here calls the OS.
type Media interface {
	Players() ([]models.MPRISMediaPlayer, error)
	Active() (models.MPRISMediaPlayer, error)
	SetActive(busName string) (models.MPRISMediaPlayer, error)
	// Auto drops a selection made with SetActive, so the active player follows
	// playback again. Pinned reports whether there is such a selection.
	Auto() error
	Pinned() bool
	Control(command models.MediaCommand) error
	// Icon is a player's app icon as a small PNG, or nil. It is asked for once
	// per player and connection (see sendNewPlayerIcons).
	Icon(player models.MPRISMediaPlayer) []byte
	// Subscribe reports changes until unsubscribe is called. It fails when the
	// host has no media control; the phone then only gets the audio state.
	Subscribe() (events <-chan models.MediaEvent, unsubscribe func(), err error)
}

// Audio is the host's audio outputs. An empty device name means the default.
type Audio interface {
	State() (models.SystemAudioState, error)
	SetVolume(device string, volume float64) error
	SetMuted(device string, muted bool) error
	SetDefault(device string) error
}

// SetHostMedia installs the host's media players and audio outputs. It must
// be installed before the session is exposed. Without them the phone gets no
// media state and its media commands are refused.
func (s *Session) SetHostMedia(media Media, audio Audio) {
	s.media, s.audio = media, audio
}

// startMultimediaSync sends the session's initial state and relays subsequent
// media events until the connection-specific context is cancelled.
func (s *Session) startMultimediaSync(ctx context.Context) {
	s.multimediaOnce.Do(func() {
		s.startMultimediaSyncOnce(ctx)
	})
}

func (s *Session) startMultimediaSyncOnce(ctx context.Context) {
	if err := ctx.Err(); err != nil {
		return
	}

	if s.media == nil || s.audio == nil {
		return
	}

	events, unsubscribe, err := s.media.Subscribe()
	if err != nil {
		// Media support is optional; the initial state still included any system
		// audio information that was available.
		if err := s.sendMultimediaState(ctx); err != nil {
			log.Printf("session: send initial multimedia state: %v", err)
		}
		return
	}

	if err := ctx.Err(); err != nil {
		unsubscribe()
		return
	}
	// Subscribe before the initial snapshot so changes in this initialization
	// window remain buffered and are sent only after the full state.
	if err := s.sendMultimediaState(ctx); err != nil {
		unsubscribe()
		log.Printf("session: send initial multimedia state: %v", err)
		return
	}

	s.multimediaWG.Add(1)
	go func() {
		defer s.multimediaWG.Done()
		defer unsubscribe()
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-events:
				if !ok {
					return
				}
				if err := s.sendMultimediaEvent(ctx, event); err != nil {
					log.Printf("session: send multimedia update: %v", err)
					return
				}
			}
		}
	}()
}

func (s *Session) waitMultimediaSync() {
	s.multimediaWG.Wait()
}

func (s *Session) sendMultimediaEvent(ctx context.Context, event models.MediaEvent) error {
	if event.Type == models.MediaEventPositionChanged {
		// Compare against the live active player: the event's snapshot may
		// predate an active-player change and carry a stale IsActive flag.
		active, err := s.media.Active()
		if event.State == nil || err != nil || active.BusName != event.PlayerID {
			// No active player (or a different one) means there is no position to send.
			return nil //nolint:nilerr
		}
		return s.sendMultimediaPosition(ctx, event.State.Position)
	}
	return s.sendMultimediaState(ctx)
}

// handleMultimediaCommand accepts the compact Android control payload and
// delegates every policy decision to the host's Media and Audio.
func (s *Session) handleMultimediaCommand(ctx context.Context, msg protocol.Message) error {
	command, err := protocol.PayloadString(msg.Payload, 1)
	if err != nil {
		log.Printf("session: malformed multimedia command: %v", err)
		return s.ackMultimedia(ctx, msg, err)
	}

	log.Printf("session: received multimedia command=%q", command)
	if s.media == nil || s.audio == nil {
		return s.ackMultimedia(ctx, msg, errors.New("media: not available on this computer"))
	}
	if command == "select-player" {
		busName, _ := msg.Payload[2].(string)
		var selectErr error
		if strings.TrimSpace(busName) == "" {
			selectErr = s.media.Auto()
		} else {
			_, selectErr = s.media.SetActive(busName)
		}
		if err := s.ackMultimedia(ctx, msg, selectErr); err != nil {
			return err
		}
		return s.sendMultimediaState(ctx)
	}

	if command == "state" {
		if err := s.ackMultimedia(ctx, msg, nil); err != nil {
			return err
		}
		return s.sendMultimediaState(ctx)
	}

	if command == "system-state" || command == "system-audio-state" ||
		command == "system-volume" || command == "system-mute" ||
		command == "system-audio-volume" || command == "system-audio-mute" ||
		command == "system-audio-default" {
		deviceName, _ := msg.Payload[2].(string)
		var commandErr error

		switch command {
		case "system-volume", "system-audio-volume":
			value, ok := msg.Payload[6].(float64)
			if !ok {
				commandErr = errors.New("audio: missing or invalid volume")
			} else {
				commandErr = s.audio.SetVolume(deviceName, value)
			}

		case "system-mute", "system-audio-mute":
			value, ok := msg.Payload[4].(bool)
			if !ok {
				commandErr = errors.New("audio: missing or invalid mute value")
			} else {
				commandErr = s.audio.SetMuted(deviceName, value)
			}

		case "system-audio-default":
			commandErr = s.audio.SetDefault(deviceName)
		}

		return s.ackMultimedia(ctx, msg, commandErr)
	}
	request := models.MediaCommand{Command: "media-" + command}
	if value, ok := msg.Payload[2].(string); ok {
		request.BusName = value
	}

	if value, ok := msg.Payload[3].(int64); ok {
		request.OffsetMS, request.PositionMS = value, value
	} else if value, ok := msg.Payload[3].(uint64); ok {
		request.OffsetMS, request.PositionMS = int64(value), int64(value)
	}

	if value, ok := msg.Payload[4].(bool); ok {
		request.Enabled = value
	}

	if value, ok := msg.Payload[5].(string); ok {
		request.LoopStatus = value
	}

	if value, ok := msg.Payload[6].(float64); ok {
		request.Volume = value
	}

	commandErr := s.media.Control(request)
	if commandErr != nil {
		return s.ackMultimedia(ctx, msg, commandErr)
	}

	if err := s.ackMultimedia(ctx, msg, nil); err != nil {
		return err
	}
	return nil
}

func (s *Session) sendMultimediaState(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.sendMultimediaStateFrame(ctx); err != nil {
		return err
	}
	s.sendNewPlayerIcons(ctx)
	return nil
}

// sendNewPlayerIcons sends each player's icon once per connection, as its
// own small message. Failures only cost the icon, never the state.
func (s *Session) sendNewPlayerIcons(ctx context.Context) {
	players, err := s.media.Players()
	if err != nil {
		return
	}
	for _, player := range players {
		s.iconsMutex.Lock()
		if s.iconsSent == nil {
			s.iconsSent = make(map[string]struct{})
		}
		_, done := s.iconsSent[player.BusName]
		s.iconsSent[player.BusName] = struct{}{}
		s.iconsMutex.Unlock()
		if done {
			continue
		}

		icon := s.media.Icon(player)
		if len(icon) == 0 {
			continue
		}
		transactionID, err := qcrypto.GenerateTransactionID()
		if err != nil {
			return
		}
		msg := protocol.NewMessage(protocol.MessageTypeMultimediaState, transactionID, map[uint64]any{
			protocol.MultimediaStateUpdateType: protocol.MultimediaStateIcon,
			2:                                  player.BusName,
			4:                                  icon,
		})
		s.pingMutex.Lock()
		err = s.conn.WriteMessage(ctx, msg)
		s.pingMutex.Unlock()
		if err != nil {
			log.Printf("session: send player icon: %v", err)
			return
		}
	}
}

func (s *Session) sendMultimediaStateFrame(ctx context.Context) error {
	payload := map[uint64]any{
		protocol.MultimediaStateUpdateType: protocol.MultimediaStateFull,
	}

	// Media player state (optional)
	if player, err := s.media.Active(); err == nil {
		payload[2] = player.BusName
		payload[3] = player.Identity
		payload[4] = player.PlaybackStatus
		payload[5] = player.Metadata.Title
		payload[6] = player.Metadata.Artists
		payload[7] = player.Metadata.Album
		payload[8] = player.Metadata.ArtworkURL
		payload[9] = player.Metadata.Duration
		payload[10] = player.Position
		payload[11] = player.Volume
		payload[12] = player.Shuffle
		payload[13] = player.LoopStatus
		payload[14] = player.CanGoPrevious
		payload[15] = player.CanGoNext
		payload[16] = player.CanSeek
		payload[17] = player.CanPlay
		payload[18] = player.CanPause

		if artwork, err := mediaArtwork(ctx, player.Metadata.ArtworkURL); err == nil {
			payload[19] = artwork
		}
	}

	// Available players, so the client can offer a selector. Sent even with
	// no active player (empty list).
	if players, err := s.media.Players(); err == nil {
		list := make([]any, 0, len(players))
		for _, p := range players {
			list = append(list, map[uint64]any{
				0: p.BusName,
				1: p.Identity,
				2: p.PlaybackStatus,
				3: p.IsActive,
			})
		}
		payload[40] = list
		payload[41] = s.media.Pinned()
	}

	// System audio state (independent of media player)
	if audio, err := s.audio.State(); err == nil {
		payload[30] = audio.Volume
		payload[31] = audio.Muted
		payload[32] = audio.OutputDevice

		devices := make([]any, 0, len(audio.AvailableOutputDevices))
		for _, device := range audio.AvailableOutputDevices {
			devices = append(devices, map[uint64]any{
				0: device.Name,
				1: device.Description,
				2: device.Volume,
				3: device.Muted,
				4: device.IsDefault,
			})
		}
		payload[33] = devices
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	transactionID, err := qcrypto.GenerateTransactionID()
	if err != nil {
		return err
	}

	msg := protocol.NewMessage(protocol.MessageTypeMultimediaState, transactionID, payload)

	s.pingMutex.Lock()
	err = s.conn.WriteMessage(ctx, msg)
	s.pingMutex.Unlock()

	if err != nil {
		return fmt.Errorf("session: send multimedia state: %w", err)
	}

	return nil
}

// sendMultimediaPosition sends only the active player's current position. The
// explicit update kind prevents receivers from treating this as a partial full
// state update and clearing metadata or capabilities.
func (s *Session) sendMultimediaPosition(ctx context.Context, position int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	transactionID, err := qcrypto.GenerateTransactionID()
	if err != nil {
		return err
	}

	msg := protocol.NewMessage(protocol.MessageTypeMultimediaState, transactionID, map[uint64]any{
		protocol.MultimediaStateUpdateType: protocol.MultimediaStatePosition,
		10:                                 position,
	})

	s.pingMutex.Lock()
	err = s.conn.WriteMessage(ctx, msg)
	s.pingMutex.Unlock()
	if err != nil {
		return fmt.Errorf("session: send multimedia position: %w", err)
	}

	return nil
}

func (s *Session) ackMultimedia(ctx context.Context, msg protocol.Message, commandErr error) error {
	payload := map[uint64]any{
		0: commandErr == nil,
	}

	if commandErr != nil {
		payload[1] = commandErr.Error()
	}

	ack := protocol.NewMessage(
		protocol.MessageTypeMultimediaAck,
		msg.TransactionID,
		payload,
	)

	s.pingMutex.Lock()
	err := s.conn.WriteMessage(ctx, ack)
	s.pingMutex.Unlock()

	if err != nil {
		return fmt.Errorf("session: send multimedia acknowledgement: %w", err)
	}

	return commandErr
}

func mediaArtwork(ctx context.Context, rawURL string) ([]byte, error) {
	// State is resent on every player event; serve known artwork without
	// re-reading the file or refetching the URL. Only already-compliant
	// (<= 48 KiB) results are ever cached.
	if cached, ok := compressedArtworkCache.Get(rawURL); ok {
		return cached, nil
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("artwork: invalid URL")
	}

	var data []byte
	switch u.Scheme {
	case "file":
		data, err = os.ReadFile(u.Path)

	case "http", "https":
		client := &http.Client{Timeout: 5 * time.Second}
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if requestErr != nil {
			return nil, requestErr
		}
		response, requestErr := client.Do(request)
		if requestErr != nil {
			return nil, requestErr
		}

		defer func() {
			if err := response.Body.Close(); err != nil {
				log.Printf("artwork: close response body: %v", err)
			}
		}()

		if response.StatusCode < 200 || response.StatusCode > 299 {
			return nil, fmt.Errorf("artwork: request returned %s", response.Status)
		}

		data, err = io.ReadAll(io.LimitReader(response.Body, 512*1024+1))

	default:
		return nil, errors.New("artwork: unsupported URL scheme")
	}

	if err != nil {
		return nil, err
	}

	// compressArtwork keeps a small LRU of results keyed by artwork URL, so
	// repeated state sends do not decode or recompress the same image.
	data, err = compressArtwork(rawURL, data)
	if err != nil {
		return nil, err
	}

	// fmt.Printf("artwork size: %d\n", len(data)/int(reflect.TypeOf(data).Size()))

	// The session protocol caps an entire frame at 64 KiB. Leave room for
	// metadata and CBOR overhead; Android can load an oversized HTTP(S) URL
	// itself, while local file artwork simply falls back to the placeholder.
	if len(data) > protocol.MaxArtworkBytes {
		return nil, errors.New("artwork: exceeds transfer limit")
	}

	return data, nil
}

const artworkCacheCapacity = 5

type artworkCacheEntry struct {
	key  string
	data []byte
}

type artworkLRU struct {
	mu    sync.Mutex
	items map[string]*list.Element
	order *list.List
}

func newArtworkLRU() *artworkLRU {
	return &artworkLRU{
		items: make(map[string]*list.Element, artworkCacheCapacity),
		order: list.New(),
	}
}

func (c *artworkLRU) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	element, ok := c.items[key]
	if !ok {
		return nil, false
	}

	c.order.MoveToFront(element)
	return element.Value.(*artworkCacheEntry).data, true
}

func (c *artworkLRU) Add(key string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if element, ok := c.items[key]; ok {
		c.order.MoveToFront(element)
		element.Value.(*artworkCacheEntry).data = data
		return
	}

	element := c.order.PushFront(&artworkCacheEntry{
		key:  key,
		data: data,
	})

	c.items[key] = element

	if c.order.Len() > artworkCacheCapacity {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.items, oldest.Value.(*artworkCacheEntry).key)
	}
}

var compressedArtworkCache = newArtworkLRU()

func compressArtwork(cacheKey string, data []byte) ([]byte, error) {
	const (
		maxDimension = 512
		maxSize      = protocol.MaxArtworkBytes
		minDimension = 64
	)

	// Return cached artwork without decoding or recompressing.
	if cached, ok := compressedArtworkCache.Get(cacheKey); ok {
		return cached, nil
	}

	// Inspect dimensions before decoding the full image.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("artwork: decode config: %w", err)
	}

	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.New("artwork: invalid dimensions")
	}

	// Fast path: already-compliant JPEG.
	if format == "jpeg" && cfg.Width <= maxDimension && cfg.Height <= maxDimension && len(data) <= maxSize {
		compressedArtworkCache.Add(cacheKey, data)
		return data, nil
	}
	// Protect against excessively large decoded images.
	const maxPixels = 16_000_000

	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, errors.New("artwork: dimensions exceed pixel limit")
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("artwork: decode: %w", err)
	}

	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()

	// Resize to maximum dimensions once, if needed.
	if width > maxDimension || height > maxDimension {
		scale := float64(maxDimension) /
			float64(max(width, height))

		width = max(1, int(float64(width)*scale))
		height = max(1, int(float64(height)*scale))

		resized := image.NewRGBA(image.Rect(0, 0, width, height))

		draw.CatmullRom.Scale(resized, resized.Bounds(), img, bounds, draw.Over, nil)

		img = resized
	}

	for {
		for _, quality := range []int{75, 60, 45, 35} {
			var buf bytes.Buffer

			if err := jpeg.Encode(&buf, img, &jpeg.Options{
				Quality: quality,
			}); err != nil {
				return nil, fmt.Errorf("artwork: encode: %w", err)
			}

			if buf.Len() <= maxSize {
				result := buf.Bytes()
				compressedArtworkCache.Add(cacheKey, result)
				return result, nil
			}
		}

		bounds := img.Bounds()
		width, height := bounds.Dx(), bounds.Dy()

		if width <= minDimension && height <= minDimension {
			return nil, errors.New("artwork: cannot fit transfer limit")
		}

		width = max(minDimension, width*3/4)
		height = max(minDimension, height*3/4)

		resized := image.NewRGBA(image.Rect(0, 0, width, height))

		// Repeat shrinks are only 25% steps from an already-resized image, so
		// the cheap ApproxBiLinear is enough. CatmullRom allocates a large
		// temporary buffer per call (it dominated the heap/alloc profiles).
		draw.ApproxBiLinear.Scale(resized, resized.Bounds(), img, bounds, draw.Src, nil)

		img = resized
	}
}
