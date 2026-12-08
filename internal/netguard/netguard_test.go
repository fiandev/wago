package netguard

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestIsGloballyRoutable(t *testing.T) {
	for _, pub := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !IsGloballyRoutable(netip.MustParseAddr(pub)) {
			t.Errorf("%s should be globally routable", pub)
		}
	}
	for _, priv := range []string{
		"127.0.0.1", "169.254.169.254", "10.0.0.5", "172.16.0.1", "192.168.1.1",
		"100.64.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255",
		"::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
	} {
		if IsGloballyRoutable(netip.MustParseAddr(priv)) {
			t.Errorf("%s should NOT be globally routable", priv)
		}
	}
}

func TestValidatePublicURLAndClientBlocksLoopback(t *testing.T) {
	for _, bad := range []string{
		"file:///etc/passwd",
		"ftp://example.com/a",
		"gopher://127.0.0.1:70/",
		"http://127.0.0.1:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://[::1]/hook",
	} {
		if _, err := ValidatePublicURL(t.Context(), bad); err == nil {
			t.Errorf("ValidatePublicURL(%q) should have failed", bad)
		}
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	c := NewSafeHTTPClient(2 * time.Second)
	if _, err := c.Get(ts.URL); err == nil {
		t.Fatal("SafeHTTPClient should refuse dialing 127.0.0.1")
	}
}

func TestValidateURLAndInternalClientAllowsLoopback(t *testing.T) {
	if _, err := ValidateURL("http://127.0.0.1:8080/hook"); err != nil {
		t.Fatalf("ValidateURL should allow loopback http URL: %v", err)
	}
	if _, err := ValidateURL("ftp://127.0.0.1/hook"); err == nil {
		t.Fatal("ValidateURL should reject non-http/https scheme")
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	c := NewInternalHTTPClient(2 * time.Second)
	resp, err := c.Get(ts.URL)
	if err != nil {
		t.Fatalf("InternalHTTPClient should allow dialing 127.0.0.1: %v", err)
	}
	_ = resp.Body.Close()
}
