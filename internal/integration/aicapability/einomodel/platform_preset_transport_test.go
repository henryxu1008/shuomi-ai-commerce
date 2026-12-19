package einomodel

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPresetAddressChangeIsUnsentButOtherFailuresAreUnknown(t *testing.T) {
	const id = "anthropic-official-messages-v1"
	p, _ := providerpreset.PlatformTextProfile(id)
	w, ok := NewPresetTextTestWire(id, p.BaseURL(), "future-model", 64)
	require.True(t, ok)
	attempts := 0
	answer := netip.MustParseAddr("8.8.8.8")
	client := presetHTTPS{platformPresetTransport(map[string]string{"api.anthropic.com": "198.18.7.1"}, func(context.Context, string, string) ([]netip.Addr, error) { return []netip.Addr{answer}, nil }, func(context.Context, string, string) (net.Conn, error) { attempts++; return nil, net.ErrClosed })}
	call := func(id string) OpenAITextProbeObservation {
		return SendPlatformTest(t.Context(), w, ai.TextTestInvocationID(id), "synthetic", time.Now().Add(time.Minute), func(context.Context) bool { return true }, client)
	}
	require.False(t, call("first").Sent)
	require.Zero(t, attempts)
	answer = netip.MustParseAddr("198.18.7.1")
	out := call("second")
	require.True(t, out.Sent)
	require.Equal(t, "probe_unknown", out.Status)
	require.Equal(t, 1, attempts)
}

func TestPlatformPresetPinsAreExactAndScoped(t *testing.T) {
	const host, ip = "api.anthropic.com", "198.18.7.1"
	pins := map[string]string{host: ip}
	for _, wrong := range []map[string]string{{host: ""}, {host: "127.0.0.1"}, {host: "8.8.8.8"}, {host: "198.19.1.1/32"}, {"platform.claude.com": ip}, {"example.org": ip}, {"api.anthropic.com.": ip}, {host: ip, "openrouter.ai": ip}} {
		require.False(t, ValidPlatformPresetPins(wrong))
	}
	require.True(t, ValidPlatformPresetPins(pins))
	var answer []netip.Addr
	var dialed string
	tr := platformPresetTransport(pins, func(_ context.Context, network, h string) ([]netip.Addr, error) { return answer, nil }, func(_ context.Context, n, addr string) (net.Conn, error) { dialed = addr; return nil, net.ErrClosed })
	pins[host] = "198.18.8.2"
	require.Nil(t, tr.Proxy)
	require.Nil(t, tr.DialTLSContext)
	require.True(t, tr.DisableKeepAlives)
	require.False(t, tr.TLSClientConfig.InsecureSkipVerify)
	for _, tc := range []struct {
		addr    string
		answers []string
		want    string
	}{
		{host + ":443", []string{ip}, ip + ":443"}, {host + ":443", nil, ""}, {host + ":443", []string{"198.18.8.2"}, ""}, {host + ":443", []string{"8.8.8.8"}, ""}, {host + ":443", []string{ip, "::1"}, ""}, {host + ":443", []string{ip, ip}, ""}, {host + ":80", []string{ip}, ""}, {"openrouter.ai:443", []string{ip}, ""}, {"api.deepseek.com:443", []string{"8.8.8.8"}, "8.8.8.8:443"}, {"other.com:443", []string{"8.8.8.8"}, ""}, {ip + ":443", []string{ip}, ""},
	} {
		answer = nil
		dialed = ""
		for _, v := range tc.answers {
			answer = append(answer, netip.MustParseAddr(v))
		}
		_, _ = tr.DialContext(context.Background(), "tcp", tc.addr)
		require.Equal(t, tc.want, dialed, tc.addr)
	}
	client := NewPlatformPresetTransport(map[string]string{host: ip})
	req, _ := http.NewRequest("GET", "http://api.anthropic.com:443/v1/models", nil)
	_, err := client.RoundTrip(req)
	require.ErrorIs(t, err, errRegisteredAddressBlocked)
}
