package forwardproxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"
)

var errRestrictedIP = errors.New("destination IP is restricted")

// RestrictToPublicIPs must be called before serving any requests.
func (p *Proxy) RestrictToPublicIPs() {
	p.transport.DialContext = dialPublic
}

func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	// Match the HTTP transport timeout. CONNECT sets a shorter context deadline.
	d := net.Dialer{Timeout: 30 * time.Second}
	// Go can race multiple candidate IPs and return only the first error.
	// Remember any denied attempt so a failed dial reports the policy decision.
	var denied atomic.Bool
	d.Control = func(_, candidate string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(candidate)
		if err != nil || !publicIP(target.Addr()) {
			denied.Store(true)
			return errRestrictedIP
		}
		return nil
	}
	conn, err := d.DialContext(ctx, network, address)
	if err != nil && denied.Load() {
		return nil, errRestrictedIP
	}
	return conn, err
}

// IsGlobalUnicast includes several reserved ranges and translation prefixes.
var restrictedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	// Limit IPv6 to currently allocated global unicast space (2000::/3).
	if ip.Is6() && ip.As16()[0]>>5 != 1 {
		return false
	}
	for _, prefix := range restrictedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func upstreamError(w http.ResponseWriter, err error) {
	if errors.Is(err, errRestrictedIP) {
		http.Error(w, errRestrictedIP.Error(), http.StatusForbidden)
		return
	}
	http.Error(w, "upstream unavailable", http.StatusBadGateway)
}
