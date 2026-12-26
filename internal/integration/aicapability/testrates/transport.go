package testrates

import (
	"context"
	"crypto/tls"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/internal/netpolicy"
)

// ValidDocumentIP admits one explicit synthetic DNS answer or no exception.
func ValidDocumentIP(s string) bool {
	if s == "" {
		return true
	}
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Is4() && ip.String() == s && netip.MustParsePrefix("198.18.0.0/15").Contains(ip)
}

// NewDocumentTransport is exclusively for public Markdown. Never attach it to
// a model client. It cannot inherit a default proxy, client certificate or dialer.
func NewDocumentTransport(openAIDocsIP string) http.RoundTripper {
	resolver := &net.Resolver{StrictErrors: true}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return newDocumentTransport(openAIDocsIP, resolver.LookupNetIP, dialer.DialContext)
}

type documentTransport struct{ inner *http.Transport }

func newDocumentTransport(openAIDocsIP string,
	lookup func(context.Context, string, string) ([]netip.Addr, error),
	dial func(context.Context, string, string) (net.Conn, error),
) *documentTransport {
	return pinnedDocumentTransport(openAIDocsIP, nil, nil, lookup, dial)
}

// NewPinnedDocumentTransport can bind a small set of fixed public document
// hosts to the operator's synthetic DNS answers. TLS still verifies the
// original host and redirects and cross-host pin reuse are not allowed.
func NewPinnedDocumentTransport(openAIDocsIP string, pins map[string]string, mini []string) http.RoundTripper {
	resolver := &net.Resolver{StrictErrors: true}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return pinnedDocumentTransport(openAIDocsIP, pins, mini, resolver.LookupNetIP, dialer.DialContext)
}

// Only the public MiniMax price sheet has a mixed answer set. The first
// configured address is the sole dial target and must be public. A synthetic
// answer is checked for drift but is never used as a dial target.
func ValidMiniMaxDocumentSet(addrs []string) bool {
	if len(addrs) == 0 {
		return true
	}
	if len(addrs) != 10 {
		return false
	}
	synthetic := 0
	var alias string
	seen := map[string]bool{}
	for i, s := range addrs {
		ip, e := netip.ParseAddr(s)
		if e != nil || !ip.Is4() || ip.String() != s || seen[s] && s != alias {
			return false
		}
		seen[s] = true
		if !netpolicy.PublicChannelIP(ip) {
			if i == 0 || !ValidDocumentIP(s) || alias != "" && s != alias {
				return false
			}
			alias = s
			synthetic++
		}
	}
	return synthetic == 2
}

func ValidDocumentPins(pins map[string]string) bool {
	seen := map[string]bool{}
	for host, ip := range pins {
		switch host {
		case "platform.claude.com", "aistudio.google.com", "grsai.com", "openrouter.ai":
			if ip == "" || seen[ip] || !ValidDocumentIP(ip) {
				return false
			}
			seen[ip] = true
		default:
			return false
		}
	}
	return true
}

func pinnedDocumentTransport(openAIDocsIP string, pins map[string]string, mini []string,
	lookup func(context.Context, string, string) ([]netip.Addr, error),
	dial func(context.Context, string, string) (net.Conn, error),
) *documentTransport {
	pins = maps.Clone(pins)
	mini = slices.Clone(mini)
	if !ValidDocumentIP(openAIDocsIP) || !ValidDocumentPins(pins) || !ValidMiniMaxDocumentSet(mini) {
		return &documentTransport{}
	}
	tr := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSClientConfig:     &tls.Config{NextProtos: []string{"http/1.1"}},
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		blocked := errors.New("document address unavailable")
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" || !allowedDocumentHost(host) {
			return nil, blocked
		}
		ips, err := lookup(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, blocked
		}
		if host == "platform.minimax.cn" && len(mini) > 0 {
			if len(ips) != len(mini) {
				return nil, blocked
			}
			remaining := map[string]int{}
			for _, s := range mini {
				remaining[s]++
			}
			for _, ip := range ips {
				if !ip.Is4() || remaining[ip.String()] <= 0 {
					return nil, blocked
				}
				remaining[ip.String()]--
			}
			return dial(ctx, network, net.JoinHostPort(mini[0], port))
		}
		pin := pins[host]
		if host == "developers.openai.com" {
			pin = openAIDocsIP
		}
		if pin != "" && (len(ips) != 1 || !ips[0].Is4() || ips[0].String() != pin) {
			return nil, blocked
		}
		for _, ip := range ips {
			if len(ips) == 1 && ip.Is4() && ip.String() == pin {
				continue
			}
			if !netpolicy.PublicChannelIP(ip) {
				return nil, blocked
			}
		}
		// Leave the URL host intact for TLS, dialing only this validated IP.
		return dial(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
	return &documentTransport{inner: tr}
}

func documentRequestAllowed(r *http.Request) bool {
	if r == nil || r.URL == nil || r.Method != http.MethodGet || r.Body != nil || r.GetBody != nil || r.ContentLength != 0 ||
		len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 || r.RequestURI != "" || r.Host != r.URL.Host ||
		len(r.Header) != 2 || !slices.Equal(r.Header["Accept"], []string{documentType(r.URL.String())}) ||
		!slices.Equal(r.Header["Cache-Control"], []string{"no-cache"}) {
		return false
	}
	u := r.URL
	if u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.RawPath != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return false
	}
	if allowedPresetSource(u.String()) {
		return true
	}
	if u.RawQuery != "" {
		return false
	}
	switch u.String() {
	case openAIURL, openAICacheGuideURL, bailianURL, bailianVisionURL:
		return true
	}
	stem, ok := strings.CutPrefix(u.Path, "/api/docs/models/")
	slug, md := strings.CutSuffix(stem, ".md")
	return u.Host == "developers.openai.com" && ok && md && len(slug) <= 128 && openAISlug.MatchString(slug)
}

func (tr *documentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if tr.inner == nil || !documentRequestAllowed(req) {
		return nil, errors.New("document request blocked")
	}
	safe := req.Clone(req.Context())
	safe.Header["User-Agent"] = nil // suppress Go's automatic user agent
	res, err := tr.inner.RoundTrip(safe)
	if err == nil && res.StatusCode >= 300 && res.StatusCode < 400 {
		res.Body.Close()
		return nil, errors.New("document redirect blocked")
	}
	return res, err
}
