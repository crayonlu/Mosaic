// Package tools builds the tools a bot may call in a chat run: built-in memo
// and diary tools, remote MCP servers and uploaded skills.
package tools

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

var errBlockedAddress = errors.New("the address is not reachable from the server")

// blockedAddr reports addresses a server-side request must not reach:
// loopback, private, link-local (where cloud metadata services live), CGNAT,
// multicast and unspecified.
func blockedAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() ||
		ip.IsUnspecified() || cgnat.Contains(ip)
}

// ValidateServerURL checks an MCP server URL before it is stored. Unless
// allowPrivate is set (local development), it must use https and must not name
// a loopback or private host; resolved addresses are checked again at dial time.
func ValidateServerURL(raw string, allowPrivate bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", domain.InvalidInput("The server URL is not valid")
	}
	if u.User != nil {
		return "", domain.InvalidInput("Put credentials in headers, not in the URL")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowPrivate {
			return "", domain.InvalidInput("The server URL must use https")
		}
	default:
		return "", domain.InvalidInput("The server URL must use https")
	}
	if !allowPrivate {
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return "", domain.InvalidInput("The server URL must be a public address")
		}
		if ip, err := netip.ParseAddr(host); err == nil && blockedAddr(ip) {
			return "", domain.InvalidInput("The server URL must be a public address")
		}
	}
	u.Fragment = ""
	out := u.String()
	if len(out) > 2048 {
		return "", domain.InvalidInput("The server URL is too long")
	}
	return out, nil
}

// NewHTTPClient returns the client MCP requests go through. Unless
// allowPrivate is set, its dialer refuses blocked addresses after DNS
// resolution, so a hostname that resolves (or rebinds) to a private address is
// refused too. Proxy settings are ignored for the same reason.
func NewHTTPClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || blockedAddr(ip) {
				return errBlockedAddress
			}
			return nil
		}
	}
	return &http.Client{Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: toolCallTimeout,
		MaxIdleConns:          32,
		IdleConnTimeout:       90 * time.Second,
	}}
}

// headerTransport adds a server's configured headers to every request.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(t.headers) > 0 {
		req = req.Clone(req.Context())
		for k, v := range t.headers {
			req.Header.Set(k, v)
		}
	}
	return t.base.RoundTrip(req)
}
