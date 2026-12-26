// Package publicip tells the public internet from everything else.
package publicip

import "net/netip"

// special are the blocks of the IANA special-purpose address registries that a
// research destination must never lie in and that net/netip does not know. An address
// that carries another one inside (NAT64, 6to4, Teredo) counts as well: the network
// may take it to the inner one.
var special = parse(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
)

// globalV6 is all that IANA has given out for the public internet so far.
var globalV6 = netip.MustParsePrefix("2000::/3")

func parse(blocks ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(blocks))
	for i, b := range blocks {
		out[i] = netip.MustParsePrefix(b)
	}
	return out
}

// Is reports whether ip is an address of the public internet.
func Is(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !globalV6.Contains(ip) {
		return false
	}
	for _, block := range special {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}
