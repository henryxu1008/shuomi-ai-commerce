package productsourcing

import (
	"context"
	"io"
	"mime"
	"net"
	"net/http"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type shopifyTrialSourceMediaReader struct {
	client *http.Client
}

// NewShopifyTrialSourceMediaReader consumes only the existing local trial's
// anonymous object reads. The shared published-source port verifies ownership
// and content integrity before these bytes can reach a Shopify request.
func NewShopifyTrialSourceMediaReader(base string) (func(context.Context, string, string, int64) ([]byte, bool, error), error) {
	reader, err := newShopifyTrialSourceMediaReader(base)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, owner, rawURL string, maximum int64) ([]byte, bool, error) {
		return readAuthorizedPublishedSourceMedia(ctx, reader, owner, rawURL, maximum)
	}, nil
}

func newShopifyTrialSourceMediaReader(base string) (*shopifyTrialSourceMediaReader, error) {
	if base != config.ShopifyTrialSourceMediaBase {
		return nil, collection.ErrUnavailable
	}
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" || address != "localhost:36520" {
				return nil, collection.ErrUnavailable
			}
			return dialer.DialContext(ctx, network, "127.0.0.1:36520")
		},
		DisableCompression: true,
	}
	return &shopifyTrialSourceMediaReader{client: &http.Client{
		Transport: transport, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (*shopifyTrialSourceMediaReader) PublicURL(key string) string {
	return config.ShopifyTrialSourceMediaBase + "/" + key
}

func (r *shopifyTrialSourceMediaReader) ReadObject(ctx context.Context, key string, maximum int64) ([]byte, s3integration.ObjectInspection, error) {
	var absent s3integration.ObjectInspection
	if ctx == nil || !sourceTrialKey.MatchString(key) || maximum < 1 || maximum > collection.MaxMediaBytes {
		return nil, absent, collection.ErrInvalid
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.PublicURL(key), nil)
	if err != nil {
		return nil, absent, collection.ErrInvalid
	}
	reply, err := r.client.Do(request)
	if err != nil {
		return nil, absent, collection.ErrUnavailable
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK || reply.ContentLength < 1 || reply.ContentLength > maximum ||
		reply.Header.Get("Content-Encoding") != "" || reply.Header.Get("Content-Range") != "" {
		return nil, absent, collection.ErrUnavailable
	}
	contentType, _, err := mime.ParseMediaType(reply.Header.Get("Content-Type"))
	if err != nil || contentType != "image/png" && contentType != "image/jpeg" {
		return nil, absent, collection.ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(reply.Body, maximum+1))
	if err != nil || int64(len(raw)) != reply.ContentLength {
		return nil, absent, collection.ErrUnavailable
	}
	return raw, s3integration.ObjectInspection{Exists: true, ContentLength: reply.ContentLength, ContentType: contentType}, nil
}
