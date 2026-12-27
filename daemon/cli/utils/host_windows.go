package utils

// Help and error text that differs per OS.
const (
	// DefaultTransferDir is how help text names the default folder for
	// received files.
	DefaultTransferDir = `Downloads\Quava`

	// MountDirHelp is advice on choosing a folder to mount phones in.
	MountDirHelp = `The folder must be yours.`

	// stuckHint says what to do about a daemon that stopped answering.
	stuckHint = "end quavad.exe in Task Manager and start it again"
)
