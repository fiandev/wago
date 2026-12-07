package bootstrap

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestParseRunAs(t *testing.T) {
	if uid, gid, ok := parseRunAs("1000:1000"); !ok || uid != 1000 || gid != 1000 {
		t.Fatalf("got (%d, %d, %v), want (1000, 1000, true)", uid, gid, ok)
	}
	for _, bad := range []string{"", "1000", "0:1000", "1000:0", "0:0", "a:b", "-1:5"} {
		if _, _, ok := parseRunAs(bad); ok {
			t.Errorf("expected parseRunAs(%q) = false", bad)
		}
	}
}

func TestIsOKStatusLine(t *testing.T) {
	if !isOKStatusLine([]byte("HTTP/1.1 200 OK\r\n")) {
		t.Error("expected 200 OK to be healthy")
	}
	for _, bad := range [][]byte{
		[]byte("HTTP/1.1 503 Service Unavailable\r\n"),
		[]byte("HTTP/1.1 401 Unauthorized\r\n"),
		[]byte("200 OK"),
		nil,
	} {
		if isOKStatusLine(bad) {
			t.Errorf("expected %q to be unhealthy", string(bad))
		}
	}
}

func TestHealthcheckPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var buf [256]byte
		_, _ = conn.Read(buf[:])
		_, _ = conn.Write([]byte("HTTP/1.0 200 OK\r\nContent-Length: 2\r\n\r\nOK"))
	}()

	if !Healthcheck(port) {
		t.Errorf("Healthcheck(%d) = false, want true", port)
	}
	_ = ln.Close()
	if Healthcheck(port) {
		t.Errorf("Healthcheck(%d) after close = true, want false", port)
	}
}

func TestInstanceLock(t *testing.T) {
	dir := t.TempDir()
	lock, err := AcquireInstanceLock(dir)
	if err != nil {
		t.Fatalf("AcquireInstanceLock: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}

	// Stale PID should be reclaimed.
	lockPath := filepath.Join(dir, ".waxum.lock")
	if err := os.WriteFile(lockPath, []byte(fmt.Sprintf("%d", 99999999)), 0o640); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	lock2, err := AcquireInstanceLock(dir)
	if err != nil {
		t.Fatalf("AcquireInstanceLock stale PID: %v", err)
	}
	_ = lock2.Release()
}
