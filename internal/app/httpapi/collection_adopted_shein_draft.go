package httpapi

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"gorm.io/gorm"
)

type adoptedSheinApplication struct {
	items          *collection.Service
	applied        review.AppliedPublicationLookup
	drafts         record.AdoptedSheinDraftStore
	collectionAuth collection.Authorizer
	listingAuth    preparation.Authorizer
}

func buildAdoptedSheinHandlers(items *collection.Service, applied review.AppliedPublicationLookup, db *gorm.DB, access *productReviewLiveOrganizationAccess, permissions *authz.ListingKitAuthorizer, save bool) (collectionhttp.AdoptedSheinHandlers, error) {
	a := adoptedSheinApplication{items: items, applied: applied}
	handlers := collectionhttp.AdoptedSheinHandlers{Preview: a.preview}
	if !save {
		return handlers, nil
	}
	collectionAuth, err := collection.NewContextAuthorizer(access, permissions)
	if err != nil {
		return collectionhttp.AdoptedSheinHandlers{}, err
	}
	listingAuth, err := preparation.NewContextAuthorizer(access, permissions)
	if err != nil {
		return collectionhttp.AdoptedSheinHandlers{}, err
	}
	a.collectionAuth, a.listingAuth = collectionAuth, listingAuth
	a.drafts = recordstore.NewAdoptedSheinDraftRepository(db)
	return collectionhttp.AdoptedSheinHandlers{Preview: a.preview, Read: a.read, Save: a.save}, nil
}

func adoptedDraftSource(proof collection.AdoptedOwnVersion) record.AdoptedSheinSource {
	return record.AdoptedSheinSource{Scope: proof.Scope, ItemID: proof.Item.ID, BatchID: proof.Item.BatchID,
		ProductKey: proof.Published.Identity.ProductKey, Version: proof.Published.Version, PublicationID: proof.Published.PublicationID, ApplyID: proof.ApplyID}
}

func (a adoptedSheinApplication) preview(ctx context.Context, id string, version uint64) (collectionhttp.AdoptedSheinPreviewResponse, error) {
	var result collectionhttp.AdoptedSheinPreviewResponse
	err := a.items.ReadAdoptedOwnVersion(ctx, id, version, a.applied, func(ctx context.Context, proof collection.AdoptedOwnVersion) error {
		preview, err := projectAdoptedSheinPreview(ctx, id, version, proof.Published.Snapshot)
		if err != nil {
			return err
		}
		result.AdoptedSheinPreview = preview
		if a.drafts == nil {
			return nil
		}
		if current, err := a.listingAuth.Authorize(ctx, preparation.PermissionRead); err == nil && current == proof.Scope {
			result.CanOpenDraft = true
		}
		if current, err := a.listingAuth.Authorize(ctx, preparation.PermissionManage); err == nil && current == proof.Scope {
			source := adoptedDraftSource(proof)
			// A fresh page can only offer saving after checking the original
			// local record. Existing records are opened through the read route.
			if _, err := a.drafts.ReadAdoptedSheinDraft(ctx, source); !errors.Is(err, record.ErrNotFound) {
				return nil
			}
			result.SaveDigest, err = record.AdoptedSheinDigest(source, preview)
			return err
		}
		return nil
	})
	if err != nil {
		return collectionhttp.AdoptedSheinPreviewResponse{}, collectionDraftError(err)
	}
	return result, nil
}

func (a adoptedSheinApplication) authorize(ctx context.Context, source record.AdoptedSheinSource, permission string) error {
	scope, err := a.collectionAuth.Authorize(ctx, collection.PermissionRead)
	if err != nil || scope != source.Scope {
		return collection.ErrForbidden
	}
	scope, err = a.listingAuth.Authorize(ctx, permission)
	if err != nil || scope != source.Scope {
		return collection.ErrForbidden
	}
	return nil
}

func (a adoptedSheinApplication) read(ctx context.Context, id string, version uint64) (record.AdoptedSheinDraft, error) {
	var result record.AdoptedSheinDraft
	err := a.items.ReadAdoptedOwnVersion(ctx, id, version, a.applied, func(ctx context.Context, proof collection.AdoptedOwnVersion) error {
		source := adoptedDraftSource(proof)
		if err := a.authorize(ctx, source, preparation.PermissionRead); err != nil {
			return err
		}
		var err error
		result, err = a.drafts.ReadAdoptedSheinDraft(ctx, source)
		if err != nil {
			return err
		}
		return a.authorize(ctx, source, preparation.PermissionRead)
	})
	if err != nil {
		return record.AdoptedSheinDraft{}, collectionDraftError(err)
	}
	return result, nil
}

func (a adoptedSheinApplication) save(ctx context.Context, id string, version uint64, digest string) (record.AdoptedSheinDraft, error) {
	ctx, cancel := context.WithTimeout(ctx, collection.Timeout)
	defer cancel()
	var source record.AdoptedSheinSource
	var snapshot catalog.ProductSnapshot
	err := a.items.ReadAdoptedOwnVersion(ctx, id, version, a.applied, func(_ context.Context, proof collection.AdoptedOwnVersion) error {
		source, snapshot = adoptedDraftSource(proof), proof.Published.Snapshot
		return nil
	})
	if err != nil {
		return record.AdoptedSheinDraft{}, collectionDraftError(err)
	}
	draft, err := a.drafts.SaveAdoptedSheinDraft(ctx, source, digest, func(ctx context.Context) error {
		return a.authorize(ctx, source, preparation.PermissionManage)
	}, func(ctx context.Context) (record.AdoptedSheinCopy, error) {
		return projectAdoptedSheinPreview(ctx, id, version, snapshot)
	})
	return draft, collectionDraftError(err)
}

func collectionDraftError(err error) error {
	switch {
	case errors.Is(err, record.ErrNotFound):
		return collection.ErrNotFound
	case errors.Is(err, record.ErrForbidden):
		return collection.ErrForbidden
	case errors.Is(err, record.ErrConflict):
		return collection.ErrConflict
	default:
		return err
	}
}
