package config

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// defaultFileTransferDir is the Quava folder in Downloads, wherever the user
// has moved Downloads to.
func defaultFileTransferDir() string {
	if downloads, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DEFAULT); err == nil {
		return filepath.Join(downloads, "Quava")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Downloads", "Quava")
}
