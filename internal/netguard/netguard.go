package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var (
	docV4A = netip.MustParsePrefix("192.0.2.0/24")
	docV4B = netip.MustParsePrefix("198.51.100.0/24")
	docV4C = netip.MustParsePrefix("203.0.113.0/24")
	cgnat  = netip.MustParsePrefix("100.64.0.0/10")
	thisNet = netip.MustParsePrefix("0.0.0.0/8")
	docV6  = netip.MustParsePrefix("2001:db8::/32")
	ulaV6  = netip.MustParsePrefix("fc00::/7")
)

// IsGloballyRoutable returns true iff ip is a public unicast address.
func IsGloballyRoutable(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if ip.Is4() {
		if ip == netip.MustParseAddr("255.255.255.255") {
			return false
		}
		if thisNet.Contains(ip) || cgnat.Contains(ip) ||
			docV4A.Contains(ip) || docV4B.Contains(ip) || docV4C.Contains(ip) {
			return false
		}
		return true
	}
	if ulaV6.Contains(ip) || docV6.Contains(ip) {
		return false
	}
	return true
}

// ValidateURL validates that rawURL is a syntactically valid http/https URL with a host.
// Unlike ValidatePublicURL, it does not resolve the host or reject non-public IPs.
func ValidateURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q, only http/https are allowed", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, errors.New("URL has no host")
	}
	return u, nil
}

// ValidatePublicURL validates scheme is http/https, resolves host, and rejects non-public IPs.
func ValidatePublicURL(ctx context.Context, rawURL string) (*url.URL, error) {
	u, err := ValidateURL(rawURL)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()

	if ip, err := netip.ParseAddr(host); err == nil {
		if !IsGloballyRoutable(ip) {
			return nil, fmt.Errorf("%q resolves to a non-public address (%s), refusing", host, ip)
		}
		return u, nil
	}

	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve host %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("host %q did not resolve to any address", host)
	}
	for _, addr := range addrs {
		if !IsGloballyRoutable(addr) {
			return nil, fmt.Errorf("%q resolves to a non-public address (%s), refusing", host, addr)
		}
	}
	return u, nil
}

// NewSafeHTTPClient builds an HTTP client whose DialContext validates resolved IPs
// on every connection and redirect hop, closing DNS-rebind and redirect-to-internal bypasses.
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	return newHTTPClient(timeout, false)
}

// NewInternalHTTPClient builds an HTTP client with the same timeouts and redirect
// restrictions as NewSafeHTTPClient, but allows connections to non-public IPs.
func NewInternalHTTPClient(timeout time.Duration) *http.Client {
	return newHTTPClient(timeout, true)
}

func newHTTPClient(timeout time.Duration, allowInternal bool) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	}
	if !allowInternal {
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			var addrs []netip.Addr
			if ip, err := netip.ParseAddr(host); err == nil {
				addrs = []netip.Addr{ip}
			} else {
				addrs, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil {
					return nil, err
				}
			}
			if len(addrs) == 0 {
				return nil, fmt.Errorf("host %q did not resolve to any address", host)
			}
			for _, ip := range addrs {
				if !IsGloballyRoutable(ip) {
					return nil, fmt.Errorf("refusing to connect: %q resolves to non-public address %s", host, ip)
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(addrs[0].String(), port))
		}
	} else {
		tr.DialContext = dialer.DialContext
	}

	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return fmt.Errorf("refusing redirect to unsupported scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
}
