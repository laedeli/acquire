package endpoint

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Public is the policy for what a site definition's requests reach. An
// admin types a newznab source's address, and may mean an address inside the
// cluster; a definition's requests go where a site's answers say too — a
// row's link, a redirect, a form's action — so a site could otherwise point
// acquire at anything it can reach. They may reach public addresses alone:
// never a loopback, private (RFC 1918), unique local, shared (100.64.0.0/10),
// link-local, multicast, unspecified or reserved address, nor a name without
// a dot or a cluster's service name. Names are checked again on the address
// they resolve to when the connection is made, and the connection goes to
// that very address, so a name cannot resolve to one address for the check
// and another for the connection. Policy (ACQUIRE_ENDPOINT_DENY among it)
// applies on top.
type Public struct {
	Policy Policy
	// Allow lets an address through that is not public, as "host:port" —
	// for tests, whose sites are on the loopback; nil allows none.
	Allow func(hostport string) bool
}

var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 for local use
	netip.MustParsePrefix("2001::/32"),      // Teredo: a tunnel to an IPv4 address
	netip.MustParsePrefix("2001:db8::/32"),
}

var (
	sixToFour      = netip.MustParsePrefix("2002::/16")
	ipv4Compatible = netip.MustParsePrefix("::/96")
	nat64          = netip.MustParsePrefix("64:ff9b::/96")
)

// embeddedIPv4 is the IPv4 address a 6to4 (2002:aabb:ccdd::), an
// IPv4-compatible (::a.b.c.d) or a NAT64 (64:ff9b::a.b.c.d) address carries;
// ok is false for any other.
func embeddedIPv4(a netip.Addr) (netip.Addr, bool) {
	b := a.As16()
	switch {
	case sixToFour.Contains(a):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	case ipv4Compatible.Contains(a), nat64.Contains(a):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	}
	return netip.Addr{}, false
}

// IsPublic reports whether an address is one a site may make acquire reach.
// An IPv6 address that carries an IPv4 one (6to4, IPv4-compatible, NAT64) is
// as public as that one; one that tunnels or translates to IPv4 networks
// acquire cannot see (Teredo, NAT64 for local use) is not.
func IsPublic(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if v4, ok := embeddedIPv4(a); ok && a.Is6() {
		return IsPublic(v4)
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() || Refused(a) {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// clusterName reports whether a host is a name only a cluster's DNS answers.
func (p Public) clusterName(host string) bool {
	for _, suffix := range []string{".svc", ".cluster.local", ".local", ".internal", ".localhost"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return p.Policy.ClusterDomain != "" && strings.HasSuffix(host, "."+p.Policy.ClusterDomain)
}

// checkHost refuses a host that is not public by its name or its literal
// address; a name's addresses are checked when it is dialled.
func (p Public) checkHost(host, port string) error {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if p.Allow != nil && p.Allow(net.JoinHostPort(host, port)) {
		return nil
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if !IsPublic(a) {
			return fmt.Errorf("%s is not a public address", host)
		}
		return nil
	}
	if !strings.Contains(host, ".") {
		return fmt.Errorf("%s is not a public name (it has no dot)", host)
	}
	if p.clusterName(host) {
		return fmt.Errorf("%s is a name inside a cluster or a network, not a public one", host)
	}
	return nil
}

// Check validates an address a definition's request goes to, without the
// network: Policy's rules, and a public name or address.
func (p Public) Check(raw string) error {
	u, err := p.Policy.Check(raw)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443"}[strings.ToLower(u.Scheme)]
		if port == "" {
			port = "80"
		}
	}
	return p.checkHost(u.Hostname(), port)
}

// HTTPClient is a client whose every connection goes to a public address
// alone — checked on the address a name resolves to, and made to that
// address — and whose redirects are checked as the first address was. A
// redirect to a magnet ends in ErrMagnetRedirect, as with Policy's client.
func (p Public) HTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: dialControl}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if p.Allow != nil && p.Allow(net.JoinHostPort(strings.ToLower(host), port)) {
			return dialer.DialContext(ctx, network, address)
		}
		if err := p.checkHost(host, port); err != nil {
			return nil, err
		}
		var addrs []netip.Addr
		if a, err := netip.ParseAddr(host); err == nil {
			addrs = []netip.Addr{a}
		} else if addrs, err = p.Policy.resolve(ctx, host); err != nil {
			return nil, err
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%s has no address", host)
		}
		for _, a := range addrs {
			if !IsPublic(a) {
				return nil, fmt.Errorf("refusing to connect to %s: it resolves to %s, which is not a public address", host, a)
			}
		}
		var last error
		for _, a := range addrs {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		return nil, last
	}
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           dial,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if strings.EqualFold(req.URL.Scheme, "magnet") {
				return &ErrMagnetRedirect{Magnet: req.URL.String()}
			}
			if !strings.EqualFold(req.URL.Scheme, via[0].URL.Scheme) {
				return errors.New("refusing a redirect to another scheme")
			}
			if err := p.Check(req.URL.String()); err != nil {
				return fmt.Errorf("refusing redirect: %w", err)
			}
			return nil
		},
	}
}
