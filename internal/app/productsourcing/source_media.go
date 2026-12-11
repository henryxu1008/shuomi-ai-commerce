package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type sourceMediaObjectReader interface {
	ReadObject(context.Context, string, int64) ([]byte, s3integration.ObjectInspection, error)
	PublicURL(string) string
}
type SourceMediaStorage interface {
	sourceMediaObjectReader
	PutImmutable(context.Context, s3integration.ImmutableObjectPut) error
}
type SourceMedia struct {
	Capacity      *storagecapacity.Meter
	Storage       SourceMediaStorage
	Authorization collection.Authorizer
	TrialURLs     *IsolatedTrialSourceMediaURLPolicy
}

var mediaHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (m SourceMedia) scope(ctx context.Context) (collection.Scope, error) {
	if m.Authorization == nil || m.Storage == nil {
		return collection.Scope{}, collection.ErrUnavailable
	}
	s, e := m.Authorization.Authorize(ctx, collection.PermissionManage)
	if e != nil {
		return s, e
	}
	return s, s.Validate()
}
func mediaKey(scope collection.Scope, id collection.MediaIdentity) string {
	return "product-source/" + collection.Digest([]string{scope.OrganizationID, scope.ActorID}) + "/" + id.Hash
}
func (m SourceMedia) objectURL(scope collection.Scope, id collection.MediaIdentity) (string, error) {
	key := mediaKey(scope, id)
	raw := m.Storage.PublicURL(key)
	if m.TrialURLs != nil {
		return raw, m.TrialURLs.ValidateURL(key, raw)
	}
	return httpimage.ValidatePublicHTTPSURL(raw)
}
func inspectSourceMedia(id collection.MediaIdentity, raw []byte) (collection.MediaImage, error) {
	if !mediaHash.MatchString(id.Hash) || id.Bytes < 1 || id.Bytes > collection.MaxMediaBytes || int64(len(raw)) != id.Bytes {
		return collection.MediaImage{}, collection.ErrInvalid
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != id.Hash {
		return collection.MediaImage{}, collection.ErrConflict
	}
	mime, width, height, err := httpimage.InspectGeneratedArtifact(raw)
	if err != nil || (mime != "image/jpeg" && mime != "image/png") || width > 10000 || height > 10000 || int64(width)*int64(height) > 40000000 {
		return collection.MediaImage{}, collection.ErrInvalid
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		return collection.MediaImage{}, collection.ErrInvalid
	}
	return collection.MediaImage{MediaIdentity: id, MediaType: mime, Width: width, Height: height}, nil
}
func (m SourceMedia) read(ctx context.Context, scope collection.Scope, id collection.MediaIdentity) (collection.MediaImage, []byte, error) {
	raw, meta, err := m.Storage.ReadObject(ctx, mediaKey(scope, id), collection.MaxMediaBytes)
	if err != nil {
		return collection.MediaImage{}, nil, collection.ErrUnavailable
	}
	if !meta.Exists {
		return collection.MediaImage{}, nil, collection.ErrNotFound
	}
	result, err := inspectSourceMedia(id, raw)
	if err != nil {
		return collection.MediaImage{}, nil, collection.ErrConflict
	}
	if meta.ContentLength != id.Bytes || meta.ContentType != result.MediaType {
		return collection.MediaImage{}, nil, collection.ErrConflict
	}
	url, err := m.objectURL(scope, id)
	if err != nil {
		return collection.MediaImage{}, nil, collection.ErrUnavailable
	}
	result.URL = url
	fresh, err := m.scope(ctx)
	if err != nil || fresh != scope {
		return collection.MediaImage{}, nil, collection.ErrForbidden
	}
	return result, raw, nil
}
func (m SourceMedia) Read(ctx context.Context, id collection.MediaIdentity) (collection.MediaImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	scope, err := m.scope(ctx)
	if err != nil {
		return collection.MediaImage{}, err
	}
	if !mediaHash.MatchString(id.Hash) || id.Bytes < 1 || id.Bytes > collection.MaxMediaBytes {
		return collection.MediaImage{}, collection.ErrInvalid
	}
	image, _, err := m.read(ctx, scope, id)
	return image, err
}

// ReadOwnedTaskMedia returns the verified staged bytes to the task that
// authorized the exact owner and object. It never publishes the object.
func (m SourceMedia) ReadOwnedTaskMedia(ctx context.Context, owner collection.Scope, id collection.MediaIdentity) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	current, err := m.scope(ctx)
	if err != nil || current != owner {
		return nil, collection.ErrForbidden
	}
	if !mediaHash.MatchString(id.Hash) || id.Bytes < 1 || id.Bytes > collection.MaxMediaBytes {
		return nil, collection.ErrInvalid
	}
	_, raw, err := m.read(ctx, current, id)
	return raw, err
}

func (m SourceMedia) Upload(ctx context.Context, id collection.MediaIdentity, raw []byte) (collection.MediaImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	scope, err := m.scope(ctx)
	if err != nil {
		return collection.MediaImage{}, err
	}
	result, err := inspectSourceMedia(id, raw)
	if err != nil {
		return collection.MediaImage{}, err
	}
	// Validate the configured public URL before producing an object.
	if _, err = m.objectURL(scope, id); err != nil {
		return collection.MediaImage{}, collection.ErrUnavailable
	}
	var reservation storagecapacity.Reservation
	object := storagecapacity.Object{Key: mediaKey(scope, id), SHA256: id.Hash, SizeBytes: id.Bytes, Category: "product_media"}
	if m.Capacity != nil {
		reservation, err = m.Capacity.Admit(ctx, scope.OrganizationID, "source_media", object.Key, collection.Digest([]string{scope.OrganizationID, scope.ActorID, id.Hash, object.Key}), object)
		if err != nil {
			if errors.Is(err, storagecapacity.ErrExceeded) {
				return collection.MediaImage{}, collection.ErrStorageExceeded
			}
			return collection.MediaImage{}, err
		}
	}
	err = m.Storage.PutImmutable(ctx, s3integration.ImmutableObjectPut{Key: mediaKey(scope, id), Data: raw, ContentType: result.MediaType, SHA256: id.Hash, SizeBytes: id.Bytes})
	verified, _, readErr := m.read(ctx, scope, id)
	if readErr == nil {
		if m.Capacity != nil {
			if e := m.Capacity.Confirm(ctx, scope.OrganizationID, reservation, object); e != nil {
				return collection.MediaImage{}, collection.ErrUnknown
			}
		}
		return verified, nil
	} // including a verified identical immutable pre-existing object
	if err != nil || readErr != nil {
		return collection.MediaImage{}, collection.ErrUnknown
	}
	return verified, nil
}
