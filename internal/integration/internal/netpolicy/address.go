// Package netpolicy classifies IP addresses for outbound integration clients.
// Each transport still owns host restrictions, DNS resolution, TLS and dialing.
package netpolicy

import (
	"fmt"
	"net"
	"net/netip"
)

var nonPublicSpecialUseNetworks = mustParseCIDRs([]string{
	"0.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"100::/64",
	"2001:2::/48",
	"2001:10::/28",
	"2001:db8::/32",
	"3fff::/20",
	"fec0::/10",
})

func mustParseCIDRs(rawCIDRs []string) []*net.IPNet {
	networks := make([]*net.IPNet, 0, len(rawCIDRs))
	for _, rawCIDR := range rawCIDRs {
		_, network, err := net.ParseCIDR(rawCIDR)
		if err != nil {
			panic(fmt.Sprintf("parse non-public special-use CIDR %q: %v", rawCIDR, err))
		}
		networks = append(networks, network)
	}
	return networks
}

// IsPrivateIP also excludes the reserved and special-use networks above.
func IsPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	for _, network := range nonPublicSpecialUseNetworks {
		if network.Contains(ip) {
			return true
		}
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	return false
}

var publicIPv6Space = netip.MustParsePrefix("2000::/3")
var transitionIPv6 = netip.MustParsePrefix("2002::/16")
var specialIPv6 = netip.MustParsePrefix("2001::/23")

// PublicChannelIP is the stricter rule used by model and public pricing clients.
// Deployment-specific document exceptions do not belong to the model client.
func PublicChannelIP(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && ip.Zone() == "" && !IsPrivateIP(ip.AsSlice()) &&
		(!ip.Is6() || publicIPv6Space.Contains(ip) && !transitionIPv6.Contains(ip) && !specialIPv6.Contains(ip))
}
