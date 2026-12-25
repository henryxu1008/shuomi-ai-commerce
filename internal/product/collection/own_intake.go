package collection

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type OwnIntakeImage struct {
	Hash  string `json:"hash"`
	Bytes int64  `json:"bytes"`
	URL   string `json:"url"`
}

// OwnCreateProof identifies the original Collection operation and, when still
// verifiable, the original product eligible for handoff to Listing.
type OwnCreateProof struct {
	Receipt Receipt `json:"receipt"`
	Item    *Item   `json:"item,omitempty"`
}

type ownCreateReader interface {
	ReadOwnCreate(context.Context, Scope, string, string) (Receipt, error)
}

func ownIntakeDigest(scope Scope, key string, input Mutation) (string, error) {
	if !ValidID(key) || input.Action != "create_product" || input.Product == nil || !validMutationShape(input) {
		return "", ErrInvalid
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > MaxPayloadBytes {
		return "", ErrInvalid
	}
	if _, err := OwnEnvelope(StableID(scope.OrganizationID, scope.ActorID, key), *input.Product); err != nil {
		return "", err
	}
	return Digest(input), nil
}

// PrepareOwnIntake validates an explicit Chat product save without writing a
// product. Generic Collection mutations retain their existing image contract.
func (s *Service) PrepareOwnIntake(ctx context.Context, key string, input Mutation, images []OwnIntakeImage) (string, error) {
	scope, err := s.authorize(ctx, PermissionManage)
	if err != nil {
		return "", err
	}
	hash, err := ownIntakeDigest(scope, key, input)
	if err != nil {
		return "", err
	}
	required := make(map[string]bool)
	for _, url := range input.Product.Images {
		required[url] = true
	}
	for _, variant := range input.Product.Variants {
		for _, url := range variant.Images {
			required[url] = true
		}
	}
	if len(required) == 0 || len(images) != len(required) {
		return "", ErrInvalid
	}
	for _, image := range images {
		if !required[image.URL] {
			return "", ErrInvalid
		}
		identity := MediaIdentity{Hash: image.Hash, Bytes: image.Bytes}
		owned, err := s.ReadMedia(ctx, identity)
		if err != nil {
			return "", err
		}
		if owned.MediaIdentity != identity || owned.URL != image.URL {
			return "", ErrInvalid
		}
		delete(required, image.URL)
	}
	return hash, nil
}

// PrepareOwnTextIntake uses the original create digest and authoritative
// product envelope, restricted to a text-only own product and at most one SKU.
// It never reads media or writes a business object.
func (s *Service) PrepareOwnTextIntake(ctx context.Context, key string, input Mutation) (string, error) {
	scope, err := s.authorize(ctx, PermissionManage)
	if err != nil {
		return "", err
	}
	hash, err := ownIntakeDigest(scope, key, input)
	if err != nil {
		return "", err
	}
	p := input.Product
	if input.BatchID != "" || len(p.Images) != 0 || len(p.Variants) > 1 || p.DescriptionFormat != "" {
		return "", ErrInvalid
	}
	for _, v := range p.Variants {
		if strings.TrimSpace(v.SKU) == "" || len(v.Images) != 0 || v.Currency == "" || v.Packaging != nil {
			return "", ErrInvalid
		}
	}
	return hash, nil
}

func (s *Service) ReadOwnCreateProof(ctx context.Context, key string, input Mutation) (OwnCreateProof, error) {
	scope, err := s.authorize(ctx, PermissionRead)
	if err != nil {
		return OwnCreateProof{}, err
	}
	hash, err := ownIntakeDigest(scope, key, input)
	if err != nil {
		return OwnCreateProof{}, err
	}
	reader, ok := s.store.(ownCreateReader)
	if !ok {
		return OwnCreateProof{}, ErrUnavailable
	}
	receipt, err := reader.ReadOwnCreate(ctx, scope, key, hash)
	if err != nil {
		return OwnCreateProof{}, err
	}
	id := StableID(scope.OrganizationID, scope.ActorID, key)
	if receipt.OperationID != id || !ValidID(receipt.ItemID) || receipt.Revision != 1 {
		return OwnCreateProof{}, ErrUnavailable
	}
	proof := OwnCreateProof{Receipt: receipt}
	detail, err := s.ReadItem(ctx, receipt.ItemID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return proof, nil
		}
		return OwnCreateProof{}, err
	}
	item := detail.Item
	// The original producer uses the create operation as the publication ID.
	// Source.OperationID is populated by the acquisition path, not own products.
	if item.ID == receipt.ItemID && item.ArchivedAt == nil && item.Source.Kind == "own" &&
		item.Source.PublicationID == id && item.Source.Version == 1 {
		item.Title = detail.Product.Title
		proof.Item = &item
	}
	return proof, nil
}
