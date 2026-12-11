package productsourcing

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"net/url"
	"path"
	"strings"
	"time"
)

// ReadOwnIntake reads an upload owned by the current authorized actor before
// the first product publication. The existing URL and byte checks stay shared.
func (m SourceMedia) ReadOwnIntake(ctx context.Context, rawURL string, maximum int64) ([]byte, bool, error) {
	scope, err := m.scope(ctx)
	if err != nil {
		return nil, false, err
	}
	return m.ReadAuthorizedPublished(ctx, scope.ActorID, rawURL, maximum)
}

// ReadAuthorizedPublished extracts the existing immutable media read for
// an already-authorized exact Catalog/ApprovedAsset fact. The caller derives
// originalActor from that fact, never HTTP input. No upload/manage grant,
// storage accounting or public-URL fallback is acquired by this read port.
func (m SourceMedia) ReadAuthorizedPublished(ctx context.Context, originalActor, rawURL string, maximum int64) ([]byte, bool, error) {
	return readAuthorizedPublishedSourceMedia(ctx, m.Storage, originalActor, rawURL, maximum)
}

// MatchesPublishedReference checks an already-authorized publication's exact
// upload reference without downloading its bytes.
func (m SourceMedia) MatchesPublishedReference(ctx context.Context, originalActor, rawURL string) bool {
	_, exact := m.ClassifyPublishedReference(ctx, originalActor, rawURL)
	return exact
}

func (m SourceMedia) ClassifyPublishedReference(ctx context.Context, originalActor, rawURL string) (handled, exact bool) {
	key, handled, err := publishedSourceMediaKey(ctx, m.Storage, originalActor, rawURL)
	return handled, err == nil && key != ""
}

func publishedSourceMediaKey(ctx context.Context, storage sourceMediaObjectReader, originalActor, rawURL string) (string, bool, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", true, collection.ErrInvalid
	}
	if !strings.Contains(u.Path, "/product-source/") {
		return "", false, nil
	}
	if ctx == nil || storage == nil {
		return "", true, collection.ErrUnavailable
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || i.TenantID != i.EffectiveOrganizationID || i.EffectiveMemberID == "" {
		return "", true, collection.ErrForbidden
	}
	owner := collection.Scope{OrganizationID: i.TenantID, ActorID: originalActor, MemberID: i.EffectiveMemberID}
	if owner.Validate() != nil {
		return "", true, collection.ErrForbidden
	}
	parts := strings.Split(u.Path, "/")
	hash := parts[len(parts)-1]
	if !mediaHash.MatchString(hash) {
		return "", true, collection.ErrInvalid
	}
	key := mediaKey(owner, collection.MediaIdentity{Hash: hash})
	if storage.PublicURL(key) != rawURL {
		return "", true, collection.ErrForbidden
	}
	return key, true, nil
}

// readAuthorizedPublishedSourceMedia consumes the original owner proof through
// a port that does not grant a caller permission to write source media.
func readAuthorizedPublishedSourceMedia(ctx context.Context, storage sourceMediaObjectReader, originalActor, rawURL string, maximum int64) ([]byte, bool, error) {
	key, handled, err := publishedSourceMediaKey(ctx, storage, originalActor, rawURL)
	if !handled || err != nil {
		return nil, handled, err
	}
	raw, _, err := readPublishedMediaObject(ctx, storage, key, maximum)
	return raw, true, err
}

// ReadApprovedManualMedia reads the exact locally managed file in an already
// authorized, frozen Asset inventory. The execution scope is obtained from the
// saved Listing operation, and the upload owner is obtained from the approval.
func (m SourceMedia) ReadApprovedManualMedia(ctx context.Context, execution collection.Scope, approved asset.ApprovedAsset, maximum int64) ([]byte, error) {
	if ctx == nil || m.Storage == nil || execution.Validate() != nil {
		return nil, collection.ErrUnavailable
	}
	proof := approved.SourceApproval
	if proof == nil || proof.ManualMedia == nil || !proof.ManualMedia.Valid() ||
		approved.SourceAssetID != "source-media-"+proof.ManualMedia.Hash ||
		proof.ReferenceHash != asset.ReferenceHash(approved.SourceAssetID, approved.URL) {
		return nil, collection.ErrForbidden
	}
	owner := collection.Scope{OrganizationID: execution.OrganizationID, ActorID: proof.ActorID, MemberID: proof.MemberID}
	if owner.Validate() != nil {
		return nil, collection.ErrForbidden
	}
	identity := collection.MediaIdentity{Hash: proof.ManualMedia.Hash, Bytes: proof.ManualMedia.Bytes}
	key := mediaKey(owner, identity)
	if m.Storage.PublicURL(key) != approved.URL {
		return nil, collection.ErrForbidden
	}
	if identity.Bytes > maximum {
		return nil, collection.ErrConflict
	}
	raw, _, err := readPublishedMediaObject(ctx, m.Storage, key, identity.Bytes)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != identity.Bytes {
		return nil, collection.ErrConflict
	}
	return raw, nil
}

// ReadOwnedTaskMedia reads a staged source-media object for an already
// authorized task, without publishing it or granting access to another actor.
func (m SourceMedia) ReadOwnedTaskMedia(ctx context.Context, owner collection.Scope, ref asset.ManualImageReference) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	current, err := m.scope(ctx)
	if err != nil || current != owner || !ref.Valid() {
		return nil, collection.ErrForbidden
	}
	key := mediaKey(owner, collection.MediaIdentity{Hash: ref.Hash, Bytes: ref.Bytes})
	raw, _, err := readPublishedMediaObject(ctx, m.Storage, key, ref.Bytes)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != ref.Bytes {
		return nil, collection.ErrConflict
	}
	current, err = m.scope(ctx)
	if err != nil || current != owner {
		return nil, collection.ErrForbidden
	}
	return raw, nil
}

// ReadUploadedOriginal proves the saved image belongs to the authorized
// source uploader and reports metadata from its verified JPEG/PNG bytes.
func (m SourceMedia) ReadUploadedOriginal(ctx context.Context, uploader, savedURL string) (asset.UploadedOriginal, error) {
	key, handled, err := publishedSourceMediaKey(ctx, m.Storage, uploader, savedURL)
	if err != nil || !handled {
		return asset.UploadedOriginal{}, asset.ErrSourceApprovalForbidden
	}
	_, image, err := readPublishedMediaObject(ctx, m.Storage, key, collection.MaxMediaBytes)
	if err != nil {
		return asset.UploadedOriginal{}, err
	}
	return asset.UploadedOriginal{
		Media: asset.ManualImageReference{Hash: image.Hash, Bytes: image.Bytes},
		Width: image.Width, Height: image.Height,
	}, nil
}

func readPublishedMediaObject(ctx context.Context, storage sourceMediaObjectReader, key string, maximum int64) ([]byte, collection.MediaImage, error) {
	if maximum < 1 || maximum > collection.MaxMediaBytes {
		return nil, collection.MediaImage{}, collection.ErrUnavailable
	}
	raw, meta, err := storage.ReadObject(ctx, key, maximum)
	if err != nil {
		return nil, collection.MediaImage{}, collection.ErrUnavailable
	}
	if !meta.Exists || meta.ContentLength != int64(len(raw)) || len(raw) == 0 || int64(len(raw)) > maximum {
		return nil, collection.MediaImage{}, collection.ErrConflict
	}
	image, err := inspectSourceMedia(collection.MediaIdentity{Hash: path.Base(key), Bytes: meta.ContentLength}, raw)
	if err != nil || image.MediaType != meta.ContentType {
		return nil, collection.MediaImage{}, collection.ErrConflict
	}
	return append([]byte(nil), raw...), image, nil
}
