//go:build !windows

package utils

// Help and error text that differs per OS.
const (
	// DefaultTransferDir is how help text names the default folder for
	// received files.
	DefaultTransferDir = "~/quava"

	// MountDirHelp is advice on choosing a folder to mount phones in.
	MountDirHelp = `The folder must be yours: for a system place
like /mnt, first run: sudo mkdir -p /mnt/phones && sudo chown "$USER" /mnt/phones
File managers list mounts in their sidebar only under your home folder.`

	// stuckHint says what to do about a daemon that stopped answering.
	stuckHint = "see systemctl --user status quavad and journalctl --user -u quavad"
)
