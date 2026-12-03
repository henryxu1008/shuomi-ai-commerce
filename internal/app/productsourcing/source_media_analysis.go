package productsourcing

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"net/url"
	"path"
	"strings"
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
	if maximum < 1 || maximum > collection.MaxMediaBytes {
		return nil, true, collection.ErrUnavailable
	}
	raw, meta, err := storage.ReadObject(ctx, key, maximum)
	if err != nil {
		return nil, true, collection.ErrUnavailable
	}
	if !meta.Exists || meta.ContentLength != int64(len(raw)) || len(raw) == 0 || int64(len(raw)) > maximum {
		return nil, true, collection.ErrConflict
	}
	image, err := inspectSourceMedia(collection.MediaIdentity{Hash: path.Base(key), Bytes: meta.ContentLength}, raw)
	if err != nil || image.MediaType != meta.ContentType {
		return nil, true, collection.ErrConflict
	}
	return append([]byte(nil), raw...), true, nil
}
