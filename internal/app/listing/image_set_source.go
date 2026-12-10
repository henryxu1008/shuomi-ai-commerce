package listingapp

import (
	"context"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type ImageSetSources struct {
	Permission             string
	Sources                record.TargetSourceSelector
	Authorization          preparation.Authorizer
	ExecutionSources       record.TargetExecutionSourceSelector
	ExecutionAuthorization collection.ExecutionAuthorizer
	Products               record.EffectiveTargetProductReader
	Managed                *imageapp.ManagedOriginals
	deliverFiles           bool
}

// ForDeliveryWrite retains the manage permission and allows a description of
// an upload-only source. The file delivery owner resolves its managed images.
func (r ImageSetSources) ForDeliveryWrite() ImageSetSources {
	r.Permission = preparation.PermissionManage
	r.deliverFiles = true
	return r
}

func (r ImageSetSources) ReadImageSetSource(ctx context.Context, identity imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	if ctx == nil || r.Products == nil {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.ScopeProtocol != imageagent.OrganizationScopeProtocol || verified.TenantID != identity.TenantID || verified.EffectiveOrganizationID != identity.TenantID || verified.UserID != identity.UserID || verified.EffectiveMemberID != identity.MemberID || identity.MemberID == "" || input.ContextID != identity.BusinessTaskID || input.ContextID == "" {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	scope := collection.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.MemberID}
	permission := r.Permission
	if permission == "" {
		permission = preparation.PermissionManage
	}
	if permission != preparation.PermissionManage && permission != preparation.PermissionRead {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	var selected preparation.AuthorizedSource
	var err error
	// Browser and durable execution authorities are explicitly assembled.
	// There is no fallback from a denied browser read to service authority.
	if r.Sources != nil && r.ExecutionSources == nil && r.Authorization != nil && r.ExecutionAuthorization == nil {
		current, authErr := r.Authorization.Authorize(ctx, permission)
		if authErr != nil || current != scope {
			return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
		}
		selected, err = r.Sources.Select(ctx, input.ContextID)
	} else if r.Sources == nil && r.ExecutionSources != nil && r.Authorization == nil && r.ExecutionAuthorization != nil {
		if err = r.ExecutionAuthorization.AuthorizeExecution(ctx, scope, permission); err != nil {
			return imageagent.ImageSetPreparation{}, err
		}
		selected, err = r.ExecutionSources.SelectForExecution(ctx, scope, input.ContextID)
	} else {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	if err != nil {
		return imageagent.ImageSetPreparation{}, err
	}
	owner, source, original, err := selected.Read(ctx)
	if err != nil || owner != scope || source.ID != input.ContextID {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	version := input.EffectiveCatalogVersion
	if version == 0 {
		version = original.Version
	}
	effective, err := r.Products.ReadEffectiveTargetProduct(ctx, selected, version, input.ApplyReceiptID)
	if err != nil {
		return imageagent.ImageSetPreparation{}, err
	}
	owned := source.Source.Kind == "own"
	describe := permission == preparation.PermissionRead || r.deliverFiles ||
		input.DescribeOriginalSource && r.Managed != nil && owned && input.Target.Platform == "product"
	input.ContextKind = imageagent.ImageSourceListing
	return prepareProductImageSource(ctx, identity, input, original, effective, owned, describe, r.Managed)
}

func prepareProductImageSource(ctx context.Context, identity imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput,
	original, effective catalog.PublishedSnapshot, owned, describe bool, managedOriginals *imageapp.ManagedOriginals) (imageagent.ImageSetPreparation, error) {
	assets := make([]imageagent.AuthorizedAsset, 0)
	originals := SourceImages(original)
	var managed map[string]imageagent.AuthorizedAsset
	if managedOriginals != nil && owned && input.Target.Platform == "product" && (input.PerSlot != nil || input.ListManagedOriginals) {
		bound := imageagent.ImageSourceBinding{OwnProduct: true, ContextKind: input.ContextKind, ProductID: original.Identity.ProductKey,
			OperationID: input.ContextID, OriginalPublicationID: original.PublicationID, OriginalVersion: original.Version, EffectiveVersion: effective.Version}
		var err error
		managed, err = managedOriginals.Catalog(ctx, identity, bound, originals)
		if err != nil {
			return imageagent.ImageSetPreparation{}, err
		}
	}
	byURL := make(map[string]string, len(originals))
	positions := make(map[string]int, len(originals))
	for index, image := range originals {
		if entry, managed := managed[image.ID]; managed {
			if entry.ID != "" {
				assets = append(assets, entry)
				byURL[image.URL] = entry.ID
				positions[entry.ID] = index + 1
			}
			continue
		}
		url, safe := imageagent.ValidateSafeImageURL(image.URL)
		if safe != nil {
			continue
		}
		assets = append(assets, imageagent.AuthorizedAsset{ID: image.ID, Type: imageagent.AuthorizedAssetSource, URL: url, SourceURL: url, DisplayURL: url, Label: "商品原始素材", Width: image.Width, Height: image.Height})
		byURL[url] = image.ID
		positions[image.ID] = index + 1
	}
	prepare := imageapp.PrepareImageProduct
	if describe {
		prepare = imageapp.DescribeImageProduct
	}
	prepared, err := prepare(input.ContextID, original, effective, input.ApplyReceiptID, assets)
	prepared.Source.ContextKind = input.ContextKind
	prepared.OwnProduct = owned
	if err == nil && prepared.OwnProduct && input.Target.Platform == "product" {
		prepared.ColorOptions = listingImageColorOptions(original, byURL)
		prepared.OriginalPositions = positions
	}
	return prepared, err
}
