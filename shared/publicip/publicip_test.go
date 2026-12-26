package publicip

import (
	"net/netip"
	"testing"
)

func TestIs(t *testing.T) {
	for _, public := range []string{"1.1.1.1", "8.8.8.8", "::ffff:8.8.8.8", "2606:4700:4700::1111", "2a00:1450::1", "192.0.1.1", "223.255.255.254"} {
		if !Is(netip.MustParseAddr(public)) {
			t.Errorf("%s is refused", public)
		}
	}
	for _, other := range []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "127.0.0.1", "169.254.169.254", "172.16.0.1", "192.0.0.8", "192.0.2.1",
		"192.88.99.1", "192.168.1.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "64:ff9b:1::1", "100::1", "2001::1", "2001:db8::1", "2002:a00:1::1",
		"3fff::1", "5f00::1", "fc00::1", "fe80::1", "ff02::1", "2606:4700:4700::1111%eth0",
	} {
		if Is(netip.MustParseAddr(other)) {
			t.Errorf("%s passes for the public internet", other)
		}
	}
	if Is(netip.Addr{}) {
		t.Error("no address at all passes for the public internet")
	}
}
