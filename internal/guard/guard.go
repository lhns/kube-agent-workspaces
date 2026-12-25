// SPDX-License-Identifier: Apache-2.0

// Package guard is what keeps requests to servers that users type away from private networks
// (ADR 0035): the refused ranges of the sandboxes' proxies and the controller's one client for
// such requests.
package guard

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// Denied are the ranges no typed name may lead to. 0.0.0.0/8 and :: are the host itself, and
// behind NAT64 (64:ff9b::/96, 64:ff9b:1::/48) are IPv4 addresses, private ones among them.
var Denied = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16",
	"192.0.0.0/24", "168.63.129.16/32", // where some clouds answer their machines
	"::/128", "::1/128", "64:ff9b::/96", "64:ff9b:1::/48", "fc00::/7", "fe80::/10",
}

var denied = func() (out []netip.Prefix) {
	for _, c := range Denied {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}()

// ErrPrivate is the dial's error for a refused address or port.
var ErrPrivate = errors.New("private address")

// maxRedirects is how many on the same server are followed, as to a repository's ".git" path.
const maxRedirects = 3

// Client is an HTTPS client that reaches public addresses on port 443 only, and the allowed ones,
// the listed private servers. Each address is checked as it is dialled, after the name was looked
// up, so that a later answer of the DNS server can't change it. It takes no proxy from the
// environment, and hands a redirect to another server back instead of following it. roots are the
// CAs to trust; nil means the system's.
func Client(roots *x509.CertPool, allowed ...netip.AddrPort) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		ap = netip.AddrPortFrom(ap.Addr().WithZone("").Unmap(), ap.Port())
		if slices.Contains(allowed, ap) {
			return nil
		}
		if ap.Port() != 443 || slices.ContainsFunc(denied, func(p netip.Prefix) bool { return p.Contains(ap.Addr()) }) {
			return fmt.Errorf("%w: %s", ErrPrivate, ap)
		}
		return nil
	}}
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10,
			TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host || len(via) > maxRedirects {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}
