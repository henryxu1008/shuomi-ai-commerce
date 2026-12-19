package testrates

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func docRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", target, nil)
	require.NoError(t, err)
	req.Header.Set("Accept", "text/markdown")
	req.Header.Set("Cache-Control", "no-cache")
	return req
}

func TestDocumentOnlyAnonymousRequests(t *testing.T) {
	for _, ip := range []string{"", "198.18.0.0", "198.19.255.255", "198.18.2.42"} {
		require.True(t, ValidDocumentIP(ip))
	}
	for _, ip := range []string{"127.0.0.1", "198.20.2.42", "198.18.2.42 ", "198.18.2.42/32", "198.18.2.042", "::ffff:198.18.2.42", "198.18.2.42,198.18.2.43", "8.8.8.8"} {
		require.False(t, ValidDocumentIP(ip))
	}
	tr := newDocumentTransport("", func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error("unexpected resolution")
		return nil, errors.New("test")
	}, nil)
	for _, target := range []string{
		openAIURL + "?", openAIURL + "#x", openAIURL + "?key=a", bailianURL + "/x",
		"https://user@developers.openai.com/api/docs/pricing.md", "http://developers.openai.com/api/docs/pricing.md",
		"https://developers.openai.com:8080/api/docs/pricing.md", "https://api.openai.com/api/docs/pricing.md",
		"https://developers.openai.com/api/docs/models/../a.md", "https://developers.openai.com/api/docs/models/%61.md",
		"https://developers.openai.com/api/docs/models/a/b.md",
	} {
		_, err := tr.RoundTrip(docRequest(t, target))
		require.Error(t, err)
	}
	for _, modify := range []func(*http.Request){
		func(r *http.Request) { r.Method = "POST" },
		func(r *http.Request) { r.Host = "other.test" },
		func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("x")) },
		func(r *http.Request) { r.Header.Set("Authorization", "test") },
		func(r *http.Request) { r.Header.Set("Cookie", "test") },
		func(r *http.Request) { r.Header.Add("Accept", "test") },
		func(r *http.Request) { r.Header.Set("Cache-Control", "test") },
		func(r *http.Request) { r.Trailer = http.Header{"X-Key": {"test"}} },
	} {
		req := docRequest(t, openAIURL)
		modify(req)
		_, err := tr.RoundTrip(req)
		require.Error(t, err)
	}
}

func TestDocumentDialScopeAndPin(t *testing.T) {
	const synthetic = "198.18.2.42"
	for _, tt := range []struct{ conf, url, answer, want string }{
		{synthetic, openAIURL, synthetic, synthetic + ":443"},
		{synthetic, bailianURL, synthetic, ""},
		{"", openAIURL, synthetic, ""},
		{synthetic, openAIURL, "198.18.2.43", ""},
		{synthetic, openAIURL, "198.18.2.42 198.18.2.43", ""},
		{synthetic, openAIURL, "8.8.8.8 198.18.2.42", ""},
		{"", bailianURL, "8.8.8.8 10.0.0.1", ""},
		{"", openAIURL, "8.8.8.8 ::ffff:8.8.8.8", ""},
		{"", openAIURL, "2001::1", ""},
		{"", openAIURL, "2002::1", ""},
		{"", bailianURL, "8.8.8.8 8.8.4.4", "8.8.8.8:443"},
		{"", "https://developers.openai.com/api/docs/models/gpt-5.4-mini.md", "2606:4700:4700::1111", "[2606:4700:4700::1111]:443"},
	} {
		req := docRequest(t, tt.url)
		calls := 0
		dest := ""
		tr := newDocumentTransport(tt.conf, func(_ context.Context, network, host string) ([]netip.Addr, error) {
			calls++
			if network != "ip" || host != req.URL.Host {
				t.Error("unexpected lookup")
			}
			var ips []netip.Addr
			for _, s := range strings.Fields(tt.answer) {
				ips = append(ips, netip.MustParseAddr(s))
			}
			return ips, nil
		}, func(_ context.Context, _, address string) (net.Conn, error) {
			dest = address
			return nil, errors.New("offline")
		})
		_, err := tr.RoundTrip(req)
		require.Error(t, err)
		require.Equal(t, 1, calls)
		require.Equal(t, tt.want, dest, tt)
	}
}

func documentTLSFixture(t *testing.T, host, status string) *documentTransport {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{host}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(nil, cert, cert, pub, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	client, server := net.Pipe()
	t.Cleanup(func() { server.Close(); client.Close() })
	require.NoError(t, server.SetDeadline(time.Now().Add(4*time.Second)))
	go func() {
		defer server.Close()
		conn := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
		r, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}
		if r.Host != "developers.openai.com" || r.Method != "GET" || r.URL.RequestURI() != "/api/docs/pricing.md" || r.Header.Get("Accept") != "text/markdown" || r.Header.Get("Cache-Control") != "no-cache" {
			t.Error("unexpected document request")
		}
		for key := range r.Header {
			if key != "Accept" && key != "Cache-Control" && key != "Connection" {
				t.Errorf("unexpected header %s", key)
			}
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 "+status+"\r\nLocation: "+bailianURL+"\r\nContent-Length: 0\r\n\r\n")
	}()
	tr := newDocumentTransport("198.18.2.42", func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("198.18.2.42")}, nil
	}, func(context.Context, string, string) (net.Conn, error) { return client, nil })
	require.Nil(t, tr.inner.Proxy)
	require.True(t, tr.inner.DisableKeepAlives)
	require.Empty(t, tr.inner.TLSClientConfig.Certificates)
	tr.inner.TLSClientConfig.RootCAs = x509.NewCertPool()
	tr.inner.TLSClientConfig.RootCAs.AddCert(parsed)
	return tr
}

func TestDocumentChecksOriginalTLSHost(t *testing.T) {
	tr := documentTLSFixture(t, "wrong.example", "200 OK")
	_, err := tr.RoundTrip(docRequest(t, openAIURL))
	var hostErr x509.HostnameError
	require.ErrorAs(t, err, &hostErr)
	require.Equal(t, "developers.openai.com", hostErr.Host)
	tr = documentTLSFixture(t, "developers.openai.com", "200 OK")
	res, err := tr.RoundTrip(docRequest(t, openAIURL))
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	tr = documentTLSFixture(t, "developers.openai.com", "302 Found")
	_, err = tr.RoundTrip(docRequest(t, openAIURL))
	require.ErrorContains(t, err, "redirect blocked")
}
