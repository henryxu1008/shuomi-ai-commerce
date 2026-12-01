package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type shopifyTrialMediaRoundTrip func(*http.Request) (*http.Response, error)

func (f shopifyTrialMediaRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestShopifyTrialSourceMediaReadsOnlyMatchingPublishedObject(t *testing.T) {
	reader, err := newShopifyTrialSourceMediaReader(config.ShopifyTrialSourceMediaBase)
	require.NoError(t, err)
	_, err = NewShopifyTrialSourceMediaReader("https://127.0.0.1:36520/source-media-assets/source-media-trial")
	require.Error(t, err)

	var pngBuffer bytes.Buffer
	require.NoError(t, png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	raw := pngBuffer.Bytes()
	hash := sha256.Sum256(raw)
	owner := collection.Scope{OrganizationID: "isolated", ActorID: "actor", MemberID: "member"}
	key := mediaKey(owner, collection.MediaIdentity{Hash: hex.EncodeToString(hash[:])})
	published := reader.PublicURL(key)
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
		UserID: "actor", TenantID: "isolated", EffectiveOrganizationID: "isolated", EffectiveMemberID: "member",
	})
	client := reader.client
	transport := client.Transport.(*http.Transport)
	require.Nil(t, transport.Proxy)
	require.True(t, transport.DisableCompression)
	_, err = transport.DialContext(ctx, "tcp", "localhost:36521")
	require.Error(t, err)
	redirectURL, err := url.Parse("https://example.test/another-image")
	require.NoError(t, err)
	require.ErrorIs(t, client.CheckRedirect(&http.Request{URL: redirectURL}, nil), http.ErrUseLastResponse)

	calls := 0
	status := http.StatusOK
	length := int64(len(raw))
	body := raw
	client.Transport = shopifyTrialMediaRoundTrip(func(request *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, request.Method)
		require.Equal(t, published, request.URL.String())
		require.Empty(t, request.Header.Get("Authorization"))
		return &http.Response{StatusCode: status, ContentLength: length,
			Header: http.Header{"Content-Type": {"image/png"}, "Location": {redirectURL.String()}},
			Body:   io.NopCloser(bytes.NewReader(body)), Request: request}, nil
	})
	got, handled, err := readAuthorizedPublishedSourceMedia(ctx, reader, "actor", published, 1024)
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, raw, got)
	require.Equal(t, 1, calls)

	_, _, err = readAuthorizedPublishedSourceMedia(ctx, reader, "different-actor", published, 1024)
	require.ErrorIs(t, err, collection.ErrForbidden)
	_, _, err = readAuthorizedPublishedSourceMedia(ctx, reader, "actor", published+"?unexpected=true", 1024)
	require.ErrorIs(t, err, collection.ErrForbidden)
	require.Equal(t, 1, calls, "authorization and URL mismatch must precede network I/O")

	status = http.StatusFound
	_, _, err = readAuthorizedPublishedSourceMedia(ctx, reader, "actor", published, 1024)
	require.Error(t, err)
	require.Equal(t, 2, calls, "redirect must never dispatch a second request")

	status, length = http.StatusOK, 1025
	_, _, err = readAuthorizedPublishedSourceMedia(ctx, reader, "actor", published, 1024)
	require.Error(t, err)
	length, body = 3, []byte("bad")
	_, _, err = readAuthorizedPublishedSourceMedia(ctx, reader, "actor", published, 1024)
	require.ErrorIs(t, err, collection.ErrConflict)
}
