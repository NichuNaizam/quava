package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

const createNoWindow = 0x08000000 // CREATE_NO_WINDOW

// startDaemon runs the quavad.exe next to this program unless a daemon already
// answers on socket, and waits briefly for it. Windows has no systemd to do
// this. The daemon keeps running after the app closes, as it does on Linux.
func startDaemon(socket string) error {
	if daemonAnswers(socket) {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	// shortcut: only the latest run's log is kept, rotate if older ones are needed.
	logFile, err := os.Create(filepath.Join(filepath.Dir(socket), "quavad.log"))
	if err != nil {
		return err
	}
	defer func() { _ = logFile.Close() }()

	cmd := exec.Command(filepath.Join(filepath.Dir(self), "quavad.exe"))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	// Without this wait the window would open on "can't reach the daemon".
	for range 40 {
		select {
		case err := <-exited:
			return err
		case <-time.After(50 * time.Millisecond):
		}
		if daemonAnswers(socket) {
			break
		}
	}
	return nil
}

func daemonAnswers(socket string) bool {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// openFile calls the shell directly: Wails' Browser.OpenFile goes through
// rundll32, which silently fails on names outside the system's code page.
func openFile(path string) error {
	// Mark it as downloaded, like a browser does, so Windows warns before
	// running a program. Best effort: only NTFS can store the mark.
	_ = os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644)
	return w32.ShellExecute(0, "", path, "", "", w32.SW_SHOWNORMAL)
}
