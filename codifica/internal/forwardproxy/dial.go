package forwardproxy

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

var errRestrictedIP = errors.New("destination IP is restricted")

// RestrictToPublicIPs must be called before serving any requests.
func (p *Proxy) RestrictToPublicIPs() {
	p.transport.DialContext = outboundDialer(true).DialContext
}

func outboundDialer(publicOnly bool) *net.Dialer {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if publicOnly {
		// Control sees the actual numeric address of each connection attempt,
		// including fallback addresses. Never resolve a checked name a second time.
		d.Control = func(_, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil || !publicIP(target.Addr()) {
				return errRestrictedIP
			}
			return nil
		}
	}
	return d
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
