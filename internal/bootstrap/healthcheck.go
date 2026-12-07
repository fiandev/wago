package bootstrap

import (
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Healthcheck connects to 127.0.0.1:<port> and returns true iff GET /health answers HTTP 200.
func Healthcheck(port int) bool {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	timeout := 4 * time.Second
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := io.WriteString(conn, "GET /health HTTP/1.0\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n"); err != nil {
		return false
	}

	var buf [32]byte
	n, _ := conn.Read(buf[:])
	return isOKStatusLine(buf[:n])
}

func isOKStatusLine(head []byte) bool {
	fields := strings.Fields(string(head))
	if len(fields) < 2 {
		return false
	}
	return strings.HasPrefix(fields[0], "HTTP/") && fields[1] == "200"
}
