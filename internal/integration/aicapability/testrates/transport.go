package testrates

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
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
	if !ValidDocumentIP(openAIDocsIP) {
		return &documentTransport{}
	}
	public6 := netip.MustParsePrefix("2000::/3")
	transition6 := netip.MustParsePrefix("2002::/16")
	special6 := netip.MustParsePrefix("2001::/23")
	tr := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSClientConfig:     &tls.Config{NextProtos: []string{"http/1.1"}},
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		blocked := errors.New("document address unavailable")
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" || (host != "developers.openai.com" && host != "help.aliyun.com") {
			return nil, blocked
		}
		ips, err := lookup(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, blocked
		}
		for _, ip := range ips {
			if host == "developers.openai.com" && len(ips) == 1 && ip.Is4() && ip.String() == openAIDocsIP {
				continue
			}
			if !ip.IsGlobalUnicast() || ip.Zone() != "" || httpimage.IsPrivateIP(ip.AsSlice()) ||
				ip.Is6() && (!public6.Contains(ip) || transition6.Contains(ip) || special6.Contains(ip)) {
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
		len(r.Header) != 2 || !slices.Equal(r.Header["Accept"], []string{"text/markdown"}) ||
		!slices.Equal(r.Header["Cache-Control"], []string{"no-cache"}) {
		return false
	}
	u := r.URL
	if u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return false
	}
	switch u.String() {
	case openAIURL, bailianURL:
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
