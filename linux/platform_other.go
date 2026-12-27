//go:build !windows

package main

import "os/exec"

// startDaemon does nothing: systemd runs quavad here.
func startDaemon(string) error { return nil }

func openFile(path string) error {
	cmd := exec.Command("xdg-open", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap it, so it doesn't linger as a zombie
	return nil
}
