package models

type SystemAudioState struct {
	Volume                 float64             `json:"volume"`
	Muted                  bool                `json:"muted"`
	OutputDevice           string              `json:"output_device"`
	AvailableOutputDevices []AudioOutputDevice `json:"available_output_devices"`
}

type AudioOutputDevice struct {
	Name        string  `json:"name"`        // pactl sink name
	Description string  `json:"description"` // Human-readable name
	Volume      float64 `json:"volume"`      // Normalized 0.0–1.0
	Muted       bool    `json:"muted"`
	IsDefault   bool    `json:"is_default"`
}

// MediaCommand completely describes a host-media operation. An empty BusName
// targets the active player, which the host's media service chooses.
type MediaCommand struct {
	Command    string
	BusName    string
	OffsetMS   int64 // relative offset for media-seek
	PositionMS int64 // absolute target for media-seek-to
	Enabled    bool
	LoopStatus string
	Volume     float64
}

// MediaEventType identifies a change in the host's media players.
type MediaEventType int

const (
	MediaEventStateChanged MediaEventType = iota
	MediaEventActivePlayerChanged
	MediaEventPlayersChanged
	MediaEventPositionChanged
)

// MediaEvent is a snapshot of the affected player. State is nil when a player
// was removed or when there is no active player.
type MediaEvent struct {
	Type     MediaEventType
	PlayerID string
	State    *MPRISMediaPlayer
}

// MPRISMediaPlayer represents a media player registered on the user's D-Bus session bus.
type MPRISMediaPlayer struct {
	BusName      string `json:"bus_name"`    // e.g. org.mpris.MediaPlayer2.spotify
	ObjectPath   string `json:"object_path"` // Usually /org/mpris/MediaPlayer2
	Identity     string `json:"identity"`    // e.g. Spotify
	DesktopEntry string `json:"desktop_entry,omitempty"`
	Owner        string `json:"owner,omitempty"` // Current unique D-Bus owner

	// 64x64 PNG resolved from the player's desktop entry, base64-encoded by
	// encoding/json. Populated by IPC handlers for local clients (the GUI);
	// left unset over the phone protocol, which sends icons as their own
	// one-shot message instead (see session.sendNewPlayerIcons).
	IconPNG []byte `json:"icon,omitempty"`

	// Playback state
	PlaybackStatus string  `json:"playback_status"` // Playing, Paused, Stopped
	Position       int64   `json:"position"`        // Microseconds
	Rate           float64 `json:"rate,omitempty"`

	// Capabilities
	CanControl    bool `json:"can_control"`
	CanPlay       bool `json:"can_play"`
	CanPause      bool `json:"can_pause"`
	CanGoNext     bool `json:"can_go_next"`
	CanGoPrevious bool `json:"can_go_previous"`
	CanSeek       bool `json:"can_seek"`
	CanQuit       bool `json:"can_quit"`
	CanRaise      bool `json:"can_raise"`

	// Playback options
	LoopStatus string  `json:"loop_status,omitempty"` // None, Track, Playlist
	Shuffle    bool    `json:"shuffle"`
	Volume     float64 `json:"volume,omitempty"` // Player-specific volume, not system volume

	// Current track
	Metadata MediaMetadata `json:"metadata"`

	// Selection state managed by Quava
	IsActive bool `json:"is_active"`
}

type MediaMetadata struct {
	TrackID     string   `json:"track_id"`
	Title       string   `json:"title"`
	Artists     []string `json:"artists,omitempty"`
	Album       string   `json:"album,omitempty"`
	AlbumArtist []string `json:"album_artist,omitempty"`
	ArtworkURL  string   `json:"artwork_url,omitempty"`
	Duration    int64    `json:"duration,omitempty"` // MPRIS uses microseconds, nice.
	TrackNumber int32    `json:"track_number,omitempty"`
}
