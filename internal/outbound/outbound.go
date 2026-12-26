// Package outbound sends HTTP requests to addresses that people enter, such as webhook
// URLs, without access to the server's internal network.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked is the error for a request to an address that is not on the public internet.
var ErrBlocked = errors.New("the address is on an internal network")

// reserved lists the ranges that are not public, but that netip reports as global unicast.
// The IPv6 ranges can hold an IPv4 address, which a gateway may then connect to.
var reserved = parsePrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fec0::/10",
)

// Policy decides which addresses outgoing requests may reach.
type Policy struct {
	allowed []netip.Prefix
}

// NewPolicy returns a policy that permits public addresses, and the networks in allowed,
// which is a comma-separated list of CIDR ranges and IP addresses.
func NewPolicy(allowed string) (*Policy, error) {
	p := &Policy{}
	for entry := range strings.SplitSeq(allowed, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			addr, addrErr := netip.ParseAddr(entry)
			if addrErr != nil {
				return nil, fmt.Errorf("invalid network %q: %w", entry, err)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		p.allowed = append(p.allowed, prefix.Masked())
	}
	return p, nil
}

// Permits reports whether requests may reach addr.
func (p *Policy) Permits(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	contains := func(prefix netip.Prefix) bool { return prefix.Contains(addr) }
	if slices.ContainsFunc(p.allowed, contains) {
		return true
	}
	return addr.IsGlobalUnicast() && !addr.IsPrivate() && !slices.ContainsFunc(reserved, contains)
}

// CheckURL finds URLs that can never work, so that a form can reject them. It does not
// look up host names, because the transport checks the address of each connection.
func (p *Policy) CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("the address must start with http:// or https://")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		host = "127.0.0.1"
	}
	if addr, err := netip.ParseAddr(host); err == nil && !p.Permits(addr) {
		return ErrBlocked
	}
	return nil
}

// Transport returns an HTTP transport that connects only to addresses that the policy
// permits. It checks the address after the DNS lookup and for each redirect, so a host
// name cannot hide an internal address. It ignores HTTP_PROXY, because a proxy would do
// the DNS lookup where the policy cannot check it.
func (p *Policy) Transport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if !p.Permits(target.Addr()) {
				return fmt.Errorf("connect to %s: %w", target.Addr(), ErrBlocked)
			}
			return nil
		},
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dialer.DialContext
	return transport
}

func parsePrefixes(ranges ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(ranges))
	for _, r := range ranges {
		out = append(out, netip.MustParsePrefix(r))
	}
	return out
}
