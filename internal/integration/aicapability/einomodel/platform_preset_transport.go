package einomodel

import (
	"context"
	"crypto/tls"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/internal/netpolicy"
)

func ValidPlatformPresetPins(pins map[string]string) bool {
	seen := map[string]bool{}
	for host, v := range pins {
		switch host {
		case "api.anthropic.com", "generativelanguage.googleapis.com", "openrouter.ai", "grsaiapi.com":
		default:
			return false
		}
		ip, err := netip.ParseAddr(v)
		if err != nil || !ip.Is4() || ip.String() != v || seen[v] || !netip.MustParsePrefix("198.18.0.0/15").Contains(ip) {
			return false
		}
		seen[v] = true
	}
	return true
}

type presetHTTPS struct{ inner *http.Transport }

func (p presetHTTPS) RoundTrip(r *http.Request) (*http.Response, error) {
	if r == nil || r.URL == nil || r.URL.Scheme != "https" || r.URL.Host != r.Host || r.Host != r.URL.Hostname() || r.URL.User != nil || r.URL.Opaque != "" || r.URL.Fragment != "" || r.URL.RawPath != "" || r.RequestURI != "" {
		return nil, errRegisteredAddressBlocked
	}
	return p.inner.RoundTrip(r)
}

// NewPlatformPresetTransport is only for the operator-enabled preset client.
// Each provider adapter owns the method, credentials, request and URL path.
func NewPlatformPresetTransport(pins map[string]string) http.RoundTripper {
	res := &net.Resolver{StrictErrors: true}
	d := &net.Dialer{Timeout: 10 * time.Second}
	return presetHTTPS{platformPresetTransport(pins, res.LookupNetIP, d.DialContext)}
}

// NewOwnedPresetTransport limits synthetic-address grants to the three
// approved official domains. A missing pin is never a public-DNS fallback.
func NewOwnedPresetTransport(pins map[string]string) http.RoundTripper {
	res := &net.Resolver{StrictErrors: true}
	d := &net.Dialer{Timeout: 10 * time.Second}
	return presetHTTPS{ownedPresetTransport(pins, res.LookupNetIP, d.DialContext)}
}

func ownedPresetTransport(pins map[string]string, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) *http.Transport {
	return scopedPresetTransport(pins, true, lookup, dial)
}

func platformPresetTransport(pins map[string]string, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) *http.Transport {
	return scopedPresetTransport(pins, false, lookup, dial)
}

func scopedPresetTransport(pins map[string]string, owned bool, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) *http.Transport {
	pins = maps.Clone(pins)
	allowed := map[string]bool{}
	if ValidPlatformPresetPins(pins) {
		for _, id := range append(providerpreset.Templates(), providerpreset.PlatformGRSaiTextSetup) {
			if p, ok := providerpreset.PlatformTextProfile(id); ok {
				allowed[p.Origin] = true
			}
		}
	}
	return &http.Transport{
		DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second,
		TLSNextProto:    map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSClientConfig: &tls.Config{NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || port != "443" || !allowed["https://"+host] {
				return nil, errRegisteredAddressBlocked
			}
			if owned {
				switch host {
				case "api.anthropic.com", "generativelanguage.googleapis.com", "openrouter.ai":
					if pins[host] == "" {
						return nil, errRegisteredAddressBlocked
					}
				case "grsaiapi.com":
					return nil, errRegisteredAddressBlocked
				}
			}
			ips, err := lookup(ctx, "ip", host)
			if err != nil || len(ips) == 0 {
				return nil, errRegisteredAddressBlocked
			}
			if pin, ok := pins[host]; ok {
				if len(ips) != 1 || !ips[0].Is4() || ips[0].String() != pin {
					return nil, errRegisteredAddressBlocked
				}
			} else {
				for _, ip := range ips {
					if !netpolicy.PublicChannelIP(ip) {
						return nil, errRegisteredAddressBlocked
					}
				}
			}
			return dial(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}
}
