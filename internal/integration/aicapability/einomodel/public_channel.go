package einomodel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/internal/netpolicy"
)

// This proof is emitted only when the registered transport rejects an address
// before calling the provider dialer. Generic network failures remain unknown.
var errRegisteredAddressBlocked = errors.New("registered channel public address blocked")

func NewRegisteredChannelTransport() *http.Transport {
	transport := NewSingleSendHTTPTransport()
	transport.Proxy = nil
	transport.DialTLSContext = nil
	transport.DialTLS = nil
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport.DialContext = publicChannelDial(net.DefaultResolver.LookupNetIP, dialer.DialContext)
	return transport
}

func publicChannelDial(
	resolve func(context.Context, string, string) ([]netip.Addr, error),
	dial func(context.Context, string, string) (net.Conn, error),
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		unavailable := errors.New("registered channel public address unavailable")
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" {
			return nil, unavailable
		}
		ips := []netip.Addr{}
		if literal, parseErr := netip.ParseAddr(host); parseErr == nil {
			ips = append(ips, literal)
		} else {
			ips, err = resolve(ctx, "ip", host)
		}
		if err != nil || len(ips) == 0 {
			return nil, unavailable
		}
		for _, ip := range ips {
			if !netpolicy.PublicChannelIP(ip) {
				return nil, errRegisteredAddressBlocked
			}
		}
		// TLS still receives the requested URL host from the HTTP transport.
		return dial(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
}
