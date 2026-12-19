package testrates

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStrictProviderDocumentPins(t *testing.T) {
	frozen := []string{"8.8.8.1", "8.8.8.2", "8.8.8.3", "8.8.8.4", "8.8.8.5", "8.8.8.6", "8.8.8.7", "8.8.8.8", "198.18.3.8", "198.18.3.8"}
	pins := map[string]string{"platform.claude.com": "198.18.3.9"}
	require.True(t, ValidMiniMaxDocumentSet(frozen))
	require.False(t, ValidMiniMaxDocumentSet(frozen[:9]))
	require.False(t, ValidMiniMaxDocumentSet(append(slices.Clone(frozen[:9]), "198.18.3.7")))
	require.False(t, ValidMiniMaxDocumentSet(append([]string{"198.18.3.8"}, frozen[:9]...)))
	require.False(t, ValidMiniMaxDocumentSet(append([]string{"127.0.0.1"}, frozen[1:]...)))
	require.False(t, ValidDocumentPins(map[string]string{"api.anthropic.com": "198.18.3.9"}))
	require.False(t, ValidDocumentPins(map[string]string{"openrouter.ai": "198.18.3.9", "platform.claude.com": "198.18.3.9"}))
	var answers []netip.Addr
	var called string
	tr := pinnedDocumentTransport("198.18.3.7", pins, frozen, func(_ context.Context, network, h string) ([]netip.Addr, error) { return answers, nil }, func(_ context.Context, n, addr string) (net.Conn, error) { called = addr; return nil, net.ErrClosed })
	slices.Reverse(frozen)
	pins["platform.claude.com"] = "198.18.4.0"
	for _, tc := range []struct {
		host string
		ips  []string
		dest string
	}{
		{"platform.minimax.cn", frozen, "8.8.8.1:443"},
		{"platform.minimax.cn", frozen[1:], ""},
		{"platform.minimax.cn", append(slices.Clone(frozen), "::1"), ""},
		{"platform.minimax.cn", append([]string{"8.8.8.1"}, frozen[1:]...), ""},
		{"platform.minimax.cn", append([]string{"198.18.4.1"}, frozen[1:]...), ""},
		{"platform.claude.com", []string{"198.18.3.9"}, "198.18.3.9:443"},
		{"platform.claude.com", []string{"8.8.8.8"}, ""},
		{"platform.claude.com", []string{"198.18.4.0"}, ""},
		{"platform.claude.com", frozen, ""},
		{"developers.openai.com", []string{"8.8.8.8"}, ""},
	} {
		answers = nil
		called = ""
		for _, ip := range tc.ips {
			answers = append(answers, netip.MustParseAddr(ip))
		}
		_, _ = tr.inner.DialContext(context.Background(), "tcp", tc.host+":443")
		require.Equal(t, tc.dest, called)
	}
}
