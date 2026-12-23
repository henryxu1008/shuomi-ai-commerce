package listingapp

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"reflect"
)

// Only the exact title Review.Apply receipt can select a non-original Catalog
// version. A Catalog key/version alone is neither access nor approval.
type EffectiveProductReader struct {
	Reviews   review.Store
	Snapshots catalog.VersionedSnapshotReader
}

func (r EffectiveProductReader) ReadEffectiveTargetProduct(ctx context.Context, selected preparation.AuthorizedSource, version uint64, applyID string) (catalog.PublishedSnapshot, error) {
	scope, source, original, err := selected.Read(ctx)
	if err != nil {
		return catalog.PublishedSnapshot{}, err
	}
	if applyID == "" {
		if version != original.Version {
			return catalog.PublishedSnapshot{}, record.ErrNotReady
		}
		return original, nil
	}
	if r.Reviews == nil || r.Snapshots == nil || !collection.ValidID(applyID) || version <= original.Version {
		return catalog.PublishedSnapshot{}, record.ErrNotReady
	}
	current, err := r.Snapshots.GetSnapshot(ctx, original.Identity, version)
	if err != nil || current.Identity != original.Identity || current.Version != version {
		return catalog.PublishedSnapshot{}, record.ErrNotReady
	}
	lookup, ok := r.Reviews.(review.AppliedPublicationLookup)
	if !ok {
		return catalog.PublishedSnapshot{}, record.ErrNotReady
	}
	lineage, err := review.ResolveAppliedSnapshot(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, current, r.Snapshots, lookup)
	if err != nil || len(lineage.Applied) == 0 || lineage.Applied[0].ProposalID != applyID || lineage.Original.Identity != original.Identity || lineage.Original.Version != original.Version || lineage.Original.PublicationID != original.PublicationID || !reflect.DeepEqual(lineage.Original.Snapshot, original.Snapshot) || current.Identity.ProductKey != source.Source.ProductKey {
		return catalog.PublishedSnapshot{}, record.ErrNotReady
	}
	return current, nil
}

type AdoptedSourceContent struct {
	ApplyReceiptID string `json:"applyReceiptId"`
	PublicationID  string `json:"-"`
	Version        uint64 `json:"version,string"`
	Title          string `json:"title"`
	Description    string `json:"description,omitempty"`
}

// AdoptedContent returns an already approved Catalog head only when the original
// Listing source and the current member's Review lineage identify the same item.
func (r EffectiveProductReader) AdoptedContent(ctx context.Context, scope collection.Scope, original catalog.PublishedSnapshot) (*AdoptedSourceContent, error) {
	snapshots, ok := r.Snapshots.(catalog.CompleteSnapshotReader)
	lookup, canRead := r.Reviews.(review.AppliedPublicationLookup)
	if !ok || !canRead {
		return nil, record.ErrUnavailable
	}
	head, err := snapshots.GetCurrentSnapshot(ctx, original.Identity)
	if err != nil {
		return nil, record.ErrNotReady
	}
	if head.Version == original.Version && head.PublicationID == original.PublicationID {
		return nil, nil
	}
	lineage, err := review.ResolveAppliedSnapshot(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, head, snapshots, lookup)
	if err != nil || len(lineage.Applied) == 0 || !reflect.DeepEqual(lineage.Original, original) {
		return nil, record.ErrNotReady
	}
	return &AdoptedSourceContent{ApplyReceiptID: lineage.Applied[0].ProposalID, PublicationID: head.PublicationID, Version: head.Version, Title: head.Snapshot.Title, Description: head.Snapshot.Description}, nil
}

// ItemContent uses the same lineage check as the listing source, keeping the
// title paired with the version from which it was read.
func (r EffectiveProductReader) ItemContent(ctx context.Context, scope collection.Scope, item collection.Item) (version uint64, title string, err error) {
	original, err := r.Snapshots.GetSnapshot(ctx, catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: item.Source.ProductKey}, item.Source.Version)
	if err != nil {
		return 0, "", err
	}
	if original.PublicationID != item.Source.PublicationID {
		return 0, "", record.ErrConflict
	}
	adopted, err := r.AdoptedContent(ctx, scope, original)
	if err != nil {
		return 0, "", err
	}
	if adopted != nil {
		return adopted.Version, adopted.Title, nil
	}
	return original.Version, original.Snapshot.Title, nil
}

type SourceImageReader struct {
	Sources       record.TargetSourceSelector
	Products      record.EffectiveTargetProductReader
	Authorization preparation.Authorizer
	OriginalOnly  bool
}

func (r SourceImageReader) ReadSourceSelection(ctx context.Context, input asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	if ctx == nil || r.Sources == nil || r.Products == nil || r.Authorization == nil || input.TargetPlatform != "shein" && input.TargetPlatform != "temu" && input.TargetPlatform != "tiktokshop" && input.TargetPlatform != "product" && input.TargetPlatform != "walmart" {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	if r.OriginalOnly && (input.ContextKind != "" || input.TargetPlatform != "product" || input.ApplyReceiptID != "" || input.EffectiveCatalogVersion != input.OriginalSnapshotVersion) {
		return asset.SourceSelection{}, asset.ErrApprovalConflict
	}
	scope, err := r.Authorization.Authorize(ctx, preparation.PermissionManage)
	if err != nil {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	selected, err := r.Sources.Select(ctx, input.ItemID)
	if err != nil {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	owner, source, original, err := selected.Read(ctx)
	if err != nil || owner != scope || source.ID != input.ItemID || original.PublicationID != input.OriginalPublicationID || original.Version != input.OriginalSnapshotVersion {
		return asset.SourceSelection{}, asset.ErrApprovalConflict
	}
	if _, err = r.Products.ReadEffectiveTargetProduct(ctx, selected, input.EffectiveCatalogVersion, input.ApplyReceiptID); err != nil {
		return asset.SourceSelection{}, asset.ErrApprovalConflict
	}
	result := asset.SourceSelection{TenantID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: scope.MemberID, ItemID: source.ID, ProductKey: source.Source.ProductKey, OriginalPublicationID: original.PublicationID, OriginalSnapshotVersion: original.Version, EffectiveCatalogVersion: input.EffectiveCatalogVersion, TargetPlatform: input.TargetPlatform, Images: SourceImages(original)}
	result.ApplyReceiptID = input.ApplyReceiptID
	result.OwnProduct = source.Source.Kind == "own"
	for _, source := range original.Snapshot.Sources {
		if source.Type == "agent_generated" || source.Platform == "pod_artwork" || source.ReferenceType == "pod-artwork-v1" {
			result.GeneratedArtwork = true
		}
	}
	if r.OriginalOnly && result.GeneratedArtwork {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	return result, nil
}
func (r SourceImageReader) RequireCurrentUploadedOriginal(ctx context.Context, input asset.SourceSelectionRequest) error {
	scope, err := r.Authorization.Authorize(ctx, preparation.PermissionManage)
	if err != nil {
		return asset.ErrSourceApprovalForbidden
	}
	selected, err := r.Sources.Select(ctx, input.ItemID)
	if err != nil {
		return asset.ErrSourceApprovalForbidden
	}
	owner, source, original, err := selected.Read(ctx)
	if err != nil || owner != scope || source.ID != input.ItemID || source.Source.Kind != "own" ||
		original.PublicationID != input.OriginalPublicationID || original.Version != input.OriginalSnapshotVersion {
		return asset.ErrApprovalConflict
	}
	effective, ok := r.Products.(EffectiveProductReader)
	if !ok {
		return asset.ErrRepositoryUnavailable
	}
	snapshots, ok := effective.Snapshots.(catalog.CompleteSnapshotReader)
	if !ok {
		return asset.ErrRepositoryUnavailable
	}
	current, err := snapshots.GetCurrentSnapshot(ctx, original.Identity)
	if err != nil {
		return asset.ErrRepositoryUnavailable
	}
	if current.Identity == original.Identity && current.Version > input.EffectiveCatalogVersion {
		return asset.ErrUploadedOriginalsChanged
	}
	frozen, err := effective.ReadEffectiveTargetProduct(ctx, selected, input.EffectiveCatalogVersion, input.ApplyReceiptID)
	if err != nil || current.Identity != frozen.Identity || current.Version != frozen.Version || current.PublicationID != frozen.PublicationID {
		return asset.ErrApprovalConflict
	}
	return nil
}

func SourceImages(snapshot catalog.PublishedSnapshot) []asset.SourceImage {
	result := make([]asset.SourceImage, 0, len(snapshot.Snapshot.Images))
	seen := map[string]bool{}
	images := append([]catalog.Image(nil), snapshot.Snapshot.Images...)
	for _, variant := range snapshot.Snapshot.Variants {
		images = append(images, variant.Images...)
	}
	for _, image := range images {
		if image.URL == "" || seen[image.URL] {
			continue
		}
		seen[image.URL] = true
		id := collection.StableID(snapshot.Identity.TenantID, snapshot.PublicationID, "source-image", image.URL)
		result = append(result, asset.SourceImage{ID: id, URL: image.URL, Width: image.Width, Height: image.Height, ReferenceHash: asset.ReferenceHash(id, image.URL)})
	}
	return result
}

var _ record.EffectiveTargetProductReader = EffectiveProductReader{}
var _ asset.SourceSelectionReader = SourceImageReader{}
