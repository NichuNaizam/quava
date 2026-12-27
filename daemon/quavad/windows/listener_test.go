//go:build windows

package windows

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"quavad/models"
)

// configDir is a short temporary folder: t.TempDir's paths can exceed the
// 108 bytes an AF_UNIX address holds.
func configDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "qv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestSecondListenLeavesTheFirstReachable(t *testing.T) {
	dir := configDir(t)
	_, release, err := listen(dir)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := listen(dir); !errors.Is(err, errAlreadyRunning) {
		t.Fatalf("second listen: got %v, want errAlreadyRunning", err)
	}
	conn, err := net.Dial("unix", filepath.Join(dir, models.ControlSocketName))
	if err != nil {
		t.Fatalf("first daemon unreachable after a second start: %v", err)
	}
	_ = conn.Close()

	release()
	_, release, err = listen(dir)
	if err != nil {
		t.Fatalf("listen after release: %v", err)
	}
	release()
}

func TestListenReplacesStaleSocket(t *testing.T) {
	dir := configDir(t)
	if err := os.WriteFile(filepath.Join(dir, models.ControlSocketName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, release, err := listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	release()
}
