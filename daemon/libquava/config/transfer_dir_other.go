//go:build !windows

package config

import (
	"os"
	"path/filepath"
)

// defaultFileTransferDir is ~/quava.
func defaultFileTransferDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "quava")
}
