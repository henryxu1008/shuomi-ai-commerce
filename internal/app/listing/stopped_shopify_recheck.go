package listingapp

import (
	"context"
	"errors"
	"reflect"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

// RequireNoShopifyDraft uses the original stable product/store fence. To keep
// rechecks local, it does not run the Shopify status/recovery service.
func (a *Application) RequireNoShopifyDraft(ctx context.Context, source, store string) error {
	if a.ShopifyStatus == nil || a.ShopifyStatus.Attempts == nil {
		return record.ErrUnavailable
	}
	view, err := a.Publication(ctx, source, store)
	if err != nil {
		return err
	}
	if view.shopifyTarget.Platform != "shopify" || view.ReceiptID != "" || view.Shopify != nil {
		return record.ErrConflict
	}
	_, err = a.ShopifyStatus.Attempts.ReadShopifyAttempt(ctx, submission.ExecutionScope{OrganizationID: view.shopifyScope.OrganizationID}, view.shopifyTarget)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return record.ErrConflict
}

func (a *Application) ContentImageTarget(ctx context.Context, sourceID string, version uint64, applyID string) (asset.SourceSelectionRequest, error) {
	selected, err := a.Sources.Select(ctx, sourceID)
	if err != nil {
		return asset.SourceSelectionRequest{}, err
	}
	_, source, original, err := selected.Read(ctx)
	if err != nil {
		return asset.SourceSelectionRequest{}, err
	}
	if source.Source.Kind != "own" || applyID == "" || version <= original.Version {
		return asset.SourceSelectionRequest{}, asset.ErrSourceApprovalForbidden
	}
	return asset.SourceSelectionRequest{ContextKind: "supply", ItemID: sourceID, OriginalPublicationID: original.PublicationID,
		OriginalSnapshotVersion: original.Version, EffectiveCatalogVersion: version, ApplyReceiptID: applyID, TargetPlatform: "product"}, nil
}

func (a *Application) CurrentContentImageReuse(ctx context.Context, target asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error) {
	var out asset.ContentImageReuseSource
	reader, ok := a.Products.(EffectiveProductReader)
	if !ok {
		return out, record.ErrUnavailable
	}
	snapshots, ok := reader.Snapshots.(catalog.CompleteSnapshotReader)
	lookup, hasReview := reader.Reviews.(review.AppliedPublicationLookup)
	if !ok || !hasReview {
		return out, record.ErrUnavailable
	}
	selected, err := a.Sources.Select(ctx, target.ItemID)
	if err != nil {
		return out, err
	}
	scope, source, original, err := selected.Read(ctx)
	if err != nil {
		return out, err
	}
	if source.Source.Kind != "own" || target.OriginalPublicationID != original.PublicationID || target.OriginalSnapshotVersion != original.Version {
		return out, asset.ErrSourceApprovalForbidden
	}
	current, err := snapshots.GetCurrentSnapshot(ctx, original.Identity)
	if err != nil {
		return out, err
	}
	if current.Version != target.EffectiveCatalogVersion {
		return out, asset.ErrApprovalConflict
	}
	lineage, err := review.ResolveAppliedSnapshot(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, current, snapshots, lookup)
	if err != nil {
		return out, err
	}
	if len(lineage.Applied) == 0 || !reflect.DeepEqual(lineage.Original, original) || lineage.Applied[0].ProposalID != target.ApplyReceiptID {
		return out, asset.ErrApprovalConflict
	}
	// ResolveAppliedSnapshot replays each allowed content patch against its
	// actual base and verifies the complete published result.
	return asset.ContentImageReuseSource{Target: target, PriorVersion: lineage.Applied[0].BaseVersion,
		PublicationID: current.PublicationID, LineageDigest: collection.Digest(lineage)}, nil
}

func (a *Application) CheckStoppedShopifyPlan(ctx context.Context, in preparation.StoppedShopifyPlanInput) (string, error) {
	fingerprint, err := a.UploadPlans.ReadStoppedShopifyPlan(ctx, in)
	if err != nil {
		return "", err
	}
	if err = a.RequireNoShopifyDraft(ctx, in.SourceID, in.StoreID); err != nil {
		return "", err
	}
	return fingerprint, nil
}
