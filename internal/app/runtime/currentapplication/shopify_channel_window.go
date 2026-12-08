package currentapplication

import (
	"context"
	"io"
	"os"

	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	sigjson "sigs.k8s.io/json"
)

// ReadShopifyChannelWindowFile re-reads the Store-owner attestation for each
// verification. Removing or replacing it immediately removes the old window.
func ReadShopifyChannelWindowFile(path string) storeapp.ShopifyChannelWindowReader {
	if path == "" {
		return nil
	}
	return func(ctx context.Context) (storeapp.ShopifyChannelWindow, error) {
		if ctx == nil || ctx.Err() != nil || coreconfig.VerifyPrivateFiles(ctx, []string{path}) != nil {
			return storeapp.ShopifyChannelWindow{}, storeapp.ErrProductAccessChanged
		}
		file, err := os.Open(path)
		if err != nil {
			return storeapp.ShopifyChannelWindow{}, storeapp.ErrProductAccessChanged
		}
		defer file.Close()
		const maxWindowBytes = 8192
		raw, err := io.ReadAll(io.LimitReader(file, maxWindowBytes+1))
		var value storeapp.ShopifyChannelWindow
		if err != nil || len(raw) == 0 || len(raw) > maxWindowBytes {
			return value, storeapp.ErrProductAccessChanged
		}
		strict, err := sigjson.UnmarshalStrict(raw, &value, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
		if err != nil || len(strict) != 0 || value.Subject.Purpose != storecenter.ProductPurposeShopifyChannel {
			return storeapp.ShopifyChannelWindow{}, storeapp.ErrProductAccessChanged
		}
		return value, nil
	}
}
