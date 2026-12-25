// Package podcatalog contains the bounded read-only transport used by POD
// supplier catalog adapters. The adapters own fixed hosts, paths and wire DTOs.
package podcatalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"net/url"
	pathpkg "path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	strict "sigs.k8s.io/json"
)

type Reader struct {
	client               *http.Client
	host, protocol, spec string
	now                  func() time.Time
}

func NewReader(transport http.RoundTripper, host, protocol, spec string, now func() time.Time) (*Reader, error) {
	if transport == nil || now == nil || host == "" || strings.ContainsAny(host, "/:?#@") {
		return nil, pod.ErrInvalid
	}
	return &Reader{client: &http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, host: host, protocol: protocol, spec: spec, now: now}, nil
}

// Get sends only the server-selected catalog endpoint. No response bodies,
// keys, signed URLs, transport errors or raw auth details are returned.
func (r *Reader) Get(ctx context.Context, a pod.CatalogAccess, path string, query url.Values, header http.Header, limit int64, result any) (pod.CatalogEvidence, error) {
	if r == nil {
		return pod.CatalogEvidence{}, pod.ErrUnavailable
	}
	if err := a.Authorize(ctx, a.Connection.Provider); err != nil {
		return pod.CatalogEvidence{}, err
	}
	u := url.URL{Scheme: "https", Host: r.host, Path: path, RawQuery: query.Encode()}
	if header == nil || header.Get("Cookie") != "" || header.Get("Proxy-Authorization") != "" || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\\\x00\r\n") || pathpkg.Clean(path) != path || strings.HasPrefix(path, "//") || limit < 1 || limit > 16<<20 {
		return pod.CatalogEvidence{}, pod.ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return pod.CatalogEvidence{}, pod.ErrInvalid
	}
	req.Header = header.Clone()
	req.Header.Set("Accept", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return pod.CatalogEvidence{}, pod.ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return pod.CatalogEvidence{}, pod.ErrForbidden
	case http.StatusNotFound:
		return pod.CatalogEvidence{}, pod.ErrNotFound
	case http.StatusOK:
	default:
		return pod.CatalogEvidence{}, pod.ErrUnavailable
	}
	content, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || content != "application/json" {
		return pod.CatalogEvidence{}, pod.ErrUnknown
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit || !Decode(data, result) {
		return pod.CatalogEvidence{}, pod.ErrUnknown
	}
	if err = a.Authorize(ctx, a.Connection.Provider); err != nil {
		return pod.CatalogEvidence{}, err
	}
	sum := sha256.Sum256(data)
	return pod.CatalogEvidence{Protocol: r.protocol, SpecificationSHA256: r.spec, Endpoint: path, SHA256: hex.EncodeToString(sum[:]), ObservedAt: r.now().UTC()}, nil
}

func Decode(raw []byte, result any) bool {
	if !utf8.Valid(raw) {
		return false
	}
	problems, err := strict.UnmarshalStrict(raw, result, strict.DisallowDuplicateFields)
	return err == nil && len(problems) == 0
}

// HeaderToken rejects empty, whitespace-contaminated or control-containing
// credential material before constructing a request.
func HeaderToken(value string) bool {
	return value != "" && len(value) <= 4096 && strings.IndexFunc(value, func(r rune) bool { return r <= 32 || r >= 127 }) < 0
}
