package imageagentapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// ManagedOriginals reads immutable SourceMedia only after the caller has
// authorized the exact product, publication and effective version.
type ManagedOriginals struct {
	Publications      sourcing.PublicationReadStore
	IdentifyOriginals func(catalog.PublishedSnapshot) []asset.SourceImage
	OwnedReference    func(context.Context, string, string) (handled, exact bool)
	OwnedSource       func(context.Context, string, string, int64) ([]byte, bool, error)
}

func verifiedManagedOriginalSource(ctx context.Context, identity imageagent.ExecutionIdentity, bound imageagent.ImageSourceBinding) (asset.SourceSelection, error) {
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.ScopeProtocol != imageagent.OrganizationScopeProtocol || identity.TenantID == "" || identity.UserID == "" || identity.MemberID == "" ||
		verified.EffectiveOrganizationID != identity.TenantID || verified.TenantID != identity.TenantID || verified.UserID != identity.UserID || verified.EffectiveMemberID != identity.MemberID ||
		bound.ContextKind != imageagent.ImageSourceListing || !bound.OwnProduct || bound.OperationID != identity.BusinessTaskID ||
		bound.ProductID == "" || bound.OriginalPublicationID == "" || bound.OriginalVersion == 0 || bound.EffectiveVersion < bound.OriginalVersion {
		return asset.SourceSelection{}, imageagent.ErrIdentityRequired
	}
	return asset.SourceSelection{TenantID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.MemberID, ItemID: bound.OperationID,
		ProductKey: bound.ProductID, OriginalPublicationID: bound.OriginalPublicationID, OriginalSnapshotVersion: bound.OriginalVersion, EffectiveCatalogVersion: bound.EffectiveVersion}, nil
}

func (r *ManagedOriginals) Catalog(ctx context.Context, identity imageagent.ExecutionIdentity, bound imageagent.ImageSourceBinding, published []asset.SourceImage) (map[string]imageagent.AuthorizedAsset, error) {
	managed := make(map[string]imageagent.AuthorizedAsset)
	if r == nil {
		return managed, nil
	}
	source, err := verifiedManagedOriginalSource(ctx, identity, bound)
	if err != nil {
		return nil, err
	}
	for _, original := range published {
		if handled, exact := r.OwnedReference(ctx, source.ActorID, original.URL); handled {
			managed[original.ID] = imageagent.AuthorizedAsset{}
			if exact {
				managed[original.ID] = imageagent.ManagedProductOriginal(original.ID, original.ReferenceHash, original.Width, original.Height)
			}
		}
	}
	if len(managed) == 0 {
		return managed, nil
	}
	// Re-read the independently verified own-product receipt before treating
	// anything in the current listing as a managed upload.
	verified, err := readOwnPublishedOriginals(ctx, r.Publications, r.IdentifyOriginals, source)
	if err != nil {
		return nil, err
	}
	exact := make(map[string]string, len(verified))
	for _, original := range verified {
		exact[original.ID] = original.ReferenceHash
	}
	for id, original := range managed {
		if exact[id] != original.ManagedProductOriginalDigest() {
			managed[id] = imageagent.AuthorizedAsset{}
		}
	}
	return managed, nil
}

func (r *ManagedOriginals) Read(ctx context.Context, identity imageagent.ExecutionIdentity, bound imageagent.ImageSourceBinding, original imageagent.AuthorizedAsset, maximum int64) ([]byte, error) {
	if r == nil || original.ManagedProductOriginalDigest() == "" || maximum <= 0 {
		return nil, imageagent.ErrCommandBlocked
	}
	source, err := verifiedManagedOriginalSource(ctx, identity, bound)
	if err != nil {
		return nil, err
	}
	images, err := readOwnPublishedOriginals(ctx, r.Publications, r.IdentifyOriginals, source)
	if err != nil {
		return nil, err
	}
	for _, image := range images {
		if image.ID != original.ID || image.ReferenceHash != original.ManagedProductOriginalDigest() {
			continue
		}
		raw, handled, err := r.OwnedSource(ctx, source.ActorID, image.URL, min(maximum, aicapability.GRSaiProductImageMaxSourceBytes))
		if err != nil || !handled {
			return nil, imageagent.ErrRevisionConflict
		}
		return raw, nil
	}
	return nil, imageagent.ErrRevisionConflict
}
