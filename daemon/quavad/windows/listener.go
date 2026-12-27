//go:build windows

package windows

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"quavad/models"
)

// lockName is the file a running daemon keeps locked in its config folder.
const lockName = "quavad.lock"

var errAlreadyRunning = errors.New("already running for this user")

// listen opens the control socket in the config folder, as on Linux:
// Windows 10 1803 and later have AF_UNIX sockets, so the CLI dials the same
// path on both. The socket file takes the folder's permissions; the config
// folder is under %AppData%, which only this user can open.
//
// Nothing like systemd keeps a second daemon from starting here, and one that
// replaced the socket would leave the first running but unreachable. So the
// socket is only touched while holding the lock.
func listen(configDir string) (net.Listener, func(), error) {
	unlock, err := lockInstance(filepath.Join(configDir, lockName))
	if err != nil {
		return nil, nil, err
	}

	path := filepath.Join(configDir, models.ControlSocketName)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		unlock()
		return nil, nil, err
	}

	listener, err := net.Listen("unix", path)
	if err != nil {
		unlock()
		return nil, nil, err
	}

	return listener, func() {
		_ = listener.Close()
		_ = os.Remove(path)
		unlock()
	}, nil
}

// lockInstance locks the file at path, or fails with errAlreadyRunning if
// another daemon holds it. Windows drops the lock when the process ends,
// however it ends, so a crash never blocks the next start. The file itself is
// left in place.
func lockInstance(path string) (unlock func(), err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}

	const flags = windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY
	err = windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
	if err != nil {
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errAlreadyRunning
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}

	return func() { _ = file.Close() }, nil
}
