// Package netpolicy classifies IP addresses for outbound integration clients.
// Each transport still owns host restrictions, DNS resolution, TLS and dialing.
package netpolicy

import (
	"net/netip"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
)

var publicIPv6Space = netip.MustParsePrefix("2000::/3")
var transitionIPv6 = netip.MustParsePrefix("2002::/16")
var specialIPv6 = netip.MustParsePrefix("2001::/23")

// PublicChannelIP is the stricter rule used by model and public pricing clients.
// Deployment-specific document exceptions do not belong to the model client.
func PublicChannelIP(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && ip.Zone() == "" && !httpimage.IsPrivateIP(ip.AsSlice()) &&
		(!ip.Is6() || publicIPv6Space.Contains(ip) && !transitionIPv6.Contains(ip) && !specialIPv6.Contains(ip))
}
