// SPDX-License-Identifier: Apache-2.0

package config

// Git servers that users open by typing their address (ADR 0035).

import (
	"cmp"
	"crypto/x509"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// GitServer is a server the administrator lists.
type GitServer struct {
	// URL is https://HOST[:PORT].
	URL string `json:"url"`
	// Addresses are where the name leads if that is private, or if the port isn't 443: exactly
	// these are allowed, on that port only.
	Addresses []string `json:"addresses,omitempty"`
	// CA in PEM, if the certificate isn't from a public one.
	CA string `json:"ca,omitempty"`
}

// HostPort splits the address of a server: "HOST" or "HOST:PORT", as Workspaces name it.
func HostPort(server string) (host string, port int) {
	host, p, found := strings.Cut(server, ":")
	port = 443
	if found {
		port, _ = strconv.Atoi(p)
	}
	return host, port
}

func joinHostPort(host string, port int) string {
	if port == 443 {
		return host
	}
	return host + ":" + strconv.Itoa(port)
}

// Name is the server as Workspaces name it: "HOST" or "HOST:PORT". The entry was validated.
func (g GitServer) Name() string {
	u, err := url.Parse(g.URL)
	if err != nil {
		return ""
	}
	return joinHostPort(HostPort(strings.ToLower(u.Host)))
}

// Listed is the administrator's entry for a server's name.
func (c *Config) Listed(name string) (GitServer, bool) {
	i := slices.IndexFunc(c.GitServers, func(g GitServer) bool { return g.Name() == name })
	if i < 0 {
		return GitServer{}, false
	}
	return c.GitServers[i], true
}

var errNotHTTPS = errors.New("use the address that starts with https://")

// GitServerName reads what a user wants to open, "host" or "host:port", and returns it as
// Workspaces name it, or says why it can't be opened. This is for good texts and keeps the
// platform's own name shut; what keeps private networks shut is that the proxy and the
// controller check every address they connect to.
func (c *Config) GitServerName(server string) (string, error) {
	if strings.Contains(server, "://") || strings.Contains(server, "@") {
		return "", errNotHTTPS
	}
	host, port, found := strings.Cut(strings.ToLower(server), ":")
	n := 443
	if found {
		v, err := strconv.Atoi(port)
		if err != nil || v < 1 || v > 65535 || strconv.Itoa(v) != port {
			return "", fmt.Errorf("%q is not a server's name", server)
		}
		n = v
	}
	labels := strings.Split(host, ".")
	last := labels[len(labels)-1]
	switch {
	case len(validation.IsDNS1123Subdomain(host)) > 0:
		// Wildcards, IPv6 addresses, a trailing dot and everything else no host name has.
		return "", fmt.Errorf("%q is not a server's name", server)
	case last != "" && last[0] >= '0' && last[0] <= '9':
		// Also the ways of writing an IPv4 address in hex or short.
		return "", errors.New("use the server's name, not its IP address")
	case strings.EqualFold(host, c.Home.PublicHost):
		return "", errors.New("this is the address of this platform itself")
	}
	name := joinHostPort(host, n)
	if _, ok := c.Listed(name); ok {
		return name, nil
	}
	switch {
	case len(labels) < 2:
		return "", fmt.Errorf("%q needs a domain, as in %s.example.com", host, host)
	case last == "local" || last == "internal" || last == "svc" || last == "localhost" || slices.Contains(labels[1:], "svc"):
		return "", fmt.Errorf("%s is a name inside a private network: the administrator has to list such a server", host)
	case n != 443:
		return "", errors.New("only port 443 can be opened: the administrator has to list another one")
	}
	return name, nil
}

// IsServerName reports whether host is a name, not an address, in lower case.
func IsServerName(host string) bool {
	last := host[strings.LastIndex(host, ".")+1:]
	return len(validation.IsDNS1123Subdomain(host)) == 0 && last != "" && (last[0] < '0' || last[0] > '9')
}

// GitRepository reads the address of a repository a user typed, and the server it is on.
func (c *Config) GitRepository(address string) (*url.URL, string, error) {
	u, err := url.Parse(address)
	if err != nil || len(address) > 2048 || u.Scheme != "https" || u.Host == "" || strings.Trim(u.Path, "/") == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, "", errNotHTTPS
	}
	if u.User != nil {
		return nil, "", errors.New("use an address without a user name or token in it")
	}
	server, err := c.GitServerName(u.Host)
	return u, server, err
}

func validateGitServers(servers []GitServer) []error {
	var errs []error
	seen := map[string]bool{}
	for _, g := range servers {
		fail := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("gitServers %q: "+format, append([]any{g.URL}, args...)...))
		}
		u, err := url.Parse(g.URL)
		// With a domain, as the CRD wants it of an opened server.
		if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" ||
			!IsServerName(strings.ToLower(u.Hostname())) || !strings.Contains(u.Hostname(), ".") {
			fail("url must be https://HOST[:PORT]")
			continue
		}
		_, port := HostPort(strings.ToLower(u.Host))
		if port < 1 || port > 65535 {
			fail("invalid port")
		}
		name := g.Name()
		if host, _ := HostPort(name); host == "github.com" {
			fail("github.com can't be listed")
		}
		if seen[name] {
			fail("listed twice")
		}
		seen[name] = true
		for _, a := range g.Addresses {
			if ip, err := netip.ParseAddr(a); err != nil || ip.Zone() != "" || ip.Is4In6() {
				fail("address %q is not an IP address", a)
			}
		}
		if port != 443 && len(g.Addresses) == 0 {
			fail("another port than 443 needs addresses")
		}
		if ca := strings.TrimSpace(g.CA); ca != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(ca)) {
			fail("ca holds no certificate in PEM")
		}
	}
	return errs
}

// AddrPorts are the addresses a listed server may be reached at.
func (g GitServer) AddrPorts() []netip.AddrPort {
	_, port := HostPort(g.Name())
	var out []netip.AddrPort
	for _, a := range g.Addresses {
		if ip, err := netip.ParseAddr(a); err == nil {
			out = append(out, netip.AddrPortFrom(ip, uint16(cmp.Or(port, 443))))
		}
	}
	return out
}
