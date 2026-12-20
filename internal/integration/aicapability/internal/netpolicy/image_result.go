package netpolicy

import (
	"bytes"
	"context"
	"image"
	"net/http"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
)

// DownloadResult never inherits credentials, the model transport or its pinned
// proxy exceptions. The caller additionally narrows the origin per provider.
func DownloadResult(ctx context.Context, raw string) ([]byte, error) {
	client := httpimage.NewPublicImageHTTPClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = 25 * time.Second
	return httpimage.Download(ctx, client, raw, 16<<20)
}

// ValidImage checks dimensions before decoding pixels. A source must match
// its declared type. A generated result must match the requested square size.
func ValidImage(data []byte, sourceType string) bool {
	mt, w, h, err := httpimage.InspectGeneratedArtifact(data)
	if err != nil || mt != "image/png" && mt != "image/jpeg" {
		return false
	}
	if sourceType != "" {
		if mt != sourceType || w > 8192 || h > 8192 || w*h > 16<<20 {
			return false
		}
	} else if w != 1024 || h != 1024 {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(data))
	return err == nil
}
