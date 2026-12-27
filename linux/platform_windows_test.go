package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain also plays the daemon: the test copies its own binary to quavad.exe.
func TestMain(m *testing.M) {
	self, _ := os.Executable()
	if filepath.Base(self) != "quavad.exe" {
		os.Exit(m.Run())
	}
	fmt.Println("daemon started")
	listener, err := net.Listen("unix", os.Getenv("QUAVA_TEST_SOCKET"))
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	time.AfterFunc(20*time.Second, func() { os.Exit(1) })
	for {
		conn, err := listener.Accept()
		if err != nil {
			os.Exit(1)
		}
		if n, _ := conn.Read(make([]byte, 1)); n == 1 { // the test's signal to stop
			os.Exit(0)
		}
	}
}

func TestStartDaemon(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "quava", "quavad.sock") // folder doesn't exist yet
	t.Setenv("QUAVA_TEST_SOCKET", socket)

	if err := startDaemon(socket); err == nil {
		t.Fatal("no error although quavad.exe is missing")
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	daemon := filepath.Join(filepath.Dir(self), "quavad.exe")
	if err := os.WriteFile(daemon, program, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(daemon) })

	// The second call must leave the running daemon and its log alone.
	for range 2 {
		if err := startDaemon(socket); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal("daemon isn't reachable:", err)
	}
	defer func() { _ = conn.Close() }()
	logged, err := os.ReadFile(filepath.Join(filepath.Dir(socket), "quavad.log"))
	if err != nil || strings.Count(string(logged), "daemon started") != 1 {
		t.Errorf("log = %q, %v; want one start", logged, err)
	}

	_, _ = conn.Write([]byte("q"))
	_, _ = conn.Read(make([]byte, 1))  // returns once the daemon is gone
	time.Sleep(200 * time.Millisecond) // Windows frees its files slightly later
}
