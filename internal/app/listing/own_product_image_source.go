package listingapp

import (
	"context"

	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type OwnProductImageSources struct {
	Items interface {
		ReadItemForExecution(context.Context, collection.AuthorizedOwner, string) (collection.ItemDetail, error)
		ReadOwnVersion(context.Context, string, uint64) (collection.OwnVersionDetail, error)
	}
	Authorization collection.ExecutionAuthorizer
	Products      interface {
		ReadEffectiveImageProduct(context.Context, imageagent.ExecutionIdentity, catalog.PublishedSnapshot, uint64, string) (catalog.PublishedSnapshot, error)
	}
	Managed *imageapp.ManagedOriginals
	Write   bool
}

func (r OwnProductImageSources) ReadImageSetSource(ctx context.Context, identity imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	empty := imageagent.ImageSetPreparation{}
	if ctx == nil {
		return empty, imageagent.ErrIdentityRequired
	}
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || r.Items == nil || r.Authorization == nil || r.Products == nil ||
		identity.ScopeProtocol != imageagent.OrganizationScopeProtocol || verified.TenantID != identity.TenantID ||
		verified.EffectiveOrganizationID != identity.TenantID || verified.UserID != identity.UserID ||
		verified.EffectiveMemberID != identity.MemberID || identity.MemberID == "" ||
		input.ContextKind != imageagent.ImageSourceOwnProduct || input.ContextID != identity.BusinessTaskID ||
		!collection.ValidID(input.ContextID) || input.Target.Platform != "product" {
		return empty, imageagent.ErrIdentityRequired
	}
	scope := collection.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.MemberID}
	ctx, cancel := context.WithTimeout(ctx, collection.Timeout)
	defer cancel()
	if err := r.Authorization.AuthorizeExecution(ctx, scope, preparation.PermissionRead); err != nil {
		return empty, err
	}
	if r.Write {
		if err := r.Authorization.AuthorizeExecution(ctx, scope, preparation.PermissionManage); err != nil {
			return empty, err
		}
	}
	proof, err := (collection.ExecutionOwnerAuthority{Authorization: r.Authorization}).AuthorizeExecutionOwner(ctx, scope)
	if err != nil {
		return empty, err
	}
	item, err := r.Items.ReadItemForExecution(ctx, proof, input.ContextID)
	if err != nil {
		return empty, err
	}
	source := item.Item.Source
	if item.Item.ID != input.ContextID || source.Kind != "own" || item.Item.ArchivedAt != nil ||
		source.ProductKey == "" || source.PublicationID == "" || source.Version == 0 || collection.IsResearchFixtureProduct(source.ProductKey) {
		return empty, imageagent.ErrIdentityRequired
	}
	original := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: source.ProductKey},
		Version: source.Version, PublicationID: source.PublicationID, Snapshot: item.Product}
	version := input.EffectiveCatalogVersion
	if version == 0 {
		version = original.Version
	}
	requestedOriginal := input.OriginalCatalogVersion
	if requestedOriginal == 0 && input.ApplyReceiptID == "" {
		requestedOriginal = version
	}
	historical := requestedOriginal != 0 && requestedOriginal != original.Version
	if historical {
		if r.Write || requestedOriginal > original.Version {
			return empty, imageagent.ErrRevisionConflict
		}
		old, err := r.Items.ReadOwnVersion(ctx, input.ContextID, requestedOriginal)
		if err != nil {
			return empty, err
		}
		owner, err := proof.Scope(ctx)
		if err != nil || owner != scope || old.Item.ID != input.ContextID || old.Item.Source.Kind != "own" || old.Item.ArchivedAt != nil ||
			old.Item.Source.ProductKey != source.ProductKey || old.Version.Version != requestedOriginal || old.Version.PublicationID == "" {
			return empty, imageagent.ErrRevisionConflict
		}
		original.Version, original.PublicationID, original.Snapshot = old.Version.Version, old.Version.PublicationID, old.Product
	}
	effective, err := r.Products.ReadEffectiveImageProduct(ctx, identity, original, version, input.ApplyReceiptID)
	if err != nil {
		return empty, err
	}
	prepared, err := prepareProductImageSource(ctx, identity, input, original, effective, true, input.PerSlot == nil, r.Managed)
	prepared.HistoricalSource = historical
	return prepared, err
}
