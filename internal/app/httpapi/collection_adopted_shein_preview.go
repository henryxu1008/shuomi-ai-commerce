package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/draft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

func adoptedSheinPreviewReader(service *collection.Service, applied review.AppliedPublicationLookup) collectionhttp.ReadAdoptedSheinPreview {
	if applied == nil {
		return nil
	}
	return func(ctx context.Context, id string, version uint64) (collectionhttp.AdoptedSheinPreview, error) {
		var preview collectionhttp.AdoptedSheinPreview
		err := service.ReadAdoptedOwnVersion(ctx, id, version, applied, func(ctx context.Context, snapshot catalog.ProductSnapshot) error {
			var err error
			preview, err = projectAdoptedSheinPreview(ctx, id, version, snapshot)
			return err
		})
		if err != nil {
			return collectionhttp.AdoptedSheinPreview{}, err
		}
		return preview, nil
	}
}

func projectAdoptedSheinPreview(ctx context.Context, id string, version uint64, snapshot catalog.ProductSnapshot) (collectionhttp.AdoptedSheinPreview, error) {
	raw, err := (draft.Builder{}).Build(ctx, snapshot, asset.ApprovedAssetInventory{}, record.Input{Country: "US", Language: "en", SnapshotVersion: version, Action: "save_draft"})
	if err != nil {
		return collectionhttp.AdoptedSheinPreview{}, collection.ErrUnavailable
	}
	pkg, err := offlinepackage.DecodePersistedPackageStrict(raw)
	if err != nil {
		return collectionhttp.AdoptedSheinPreview{}, collection.ErrUnavailable
	}
	result := collectionhttp.AdoptedSheinPreview{
		ItemID: id, Version: version, Title: pkg.ProductNameEn,
		SellingPoints: append([]string{}, pkg.SellingPoints...),
		SKUs:          make([]collectionhttp.AdoptedSheinSKU, 0, len(snapshot.Variants)),
	}
	for _, variant := range snapshot.Variants {
		if !variant.Packaging.Valid() {
			return collectionhttp.AdoptedSheinPreview{}, collection.ErrUnavailable
		}
		result.SKUs = append(result.SKUs, collectionhttp.AdoptedSheinSKU{Label: variant.SKU, Packaging: variant.Packaging})
	}
	return result, nil
}
