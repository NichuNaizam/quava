//go:build windows

// Package windows is quavad's Windows platform. It is incomplete so far: the
// control socket, clipboard sync, remote input and system audio work; every
// other feature reports common.ErrUnsupported or is left out.
package windows

import (
	"libquava/config"
	"quavad/common"
	"quavad/shared"
)

// New builds the Windows platform.
func New(_ *config.Store, hooks common.Hooks) common.Platform {
	return common.Platform{
		Listen:    listen,
		Clipboard: shared.NewClipboard(hooks.ClipboardChanged),
		NewInput:  newInput,
		Media:     unsupported{},
		Audio:     audio{},
		Mounter:   unsupported{},
		HostFiles: unsupported{},
	}
}

// Compile-time checks that every piece fits the interface it fills.
var (
	_ common.Clipboard = shared.Clipboard{}
	_ common.Media     = unsupported{}
	_ common.Audio     = audio{}
	_ common.Mounter   = unsupported{}
	_ common.HostFiles = unsupported{}
)
