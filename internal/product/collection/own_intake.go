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
// product envelope, restricted to text-only, explicitly edited SKU combinations.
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
	if input.BatchID != "" || len(p.Images) != 0 || p.DescriptionFormat != "" {
		return "", ErrInvalid
	}
	// Only the native text confirmation requires complete, uniquely
	// identified explicit combinations. Do not change legacy owner rules.
	// Missing combinations are permitted: never expand the axes Cartesianly.
	var axes map[string]string
	skus, combinations := map[string]bool{}, map[string]bool{}
	for _, v := range p.Variants {
		sku := strings.ToLower(strings.TrimSpace(v.SKU))
		if sku == "" || skus[sku] || len(v.Images) != 0 || v.Currency == "" || v.Packaging != nil || (len(p.Variants) > 1 && len(v.Attributes) == 0) {
			return "", ErrInvalid
		}
		skus[sku] = true
		if axes == nil {
			axes = v.Attributes
		}
		if len(v.Attributes) != len(axes) {
			return "", ErrInvalid
		}
		for name, value := range v.Attributes {
			_, known := axes[name]
			if !known || strings.TrimSpace(name) == "" || name != strings.TrimSpace(name) || strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
				return "", ErrInvalid
			}
		}
		combination, _ := json.Marshal(v.Attributes)
		if combinations[string(combination)] {
			return "", ErrInvalid
		}
		combinations[string(combination)] = true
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

// ReadCurrentOwnCreateProof keeps the native saved-product handoff attached to
// the original create receipt across intentional revisions. Legacy callers
// keep ReadOwnCreateProof's exact original-version semantics.
func (s *Service) ReadCurrentOwnCreateProof(ctx context.Context, key string, input Mutation) (OwnCreateProof, error) {
	if ctx == nil || s == nil {
		return OwnCreateProof{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.authorize(ctx, PermissionRead)
	if err != nil {
		return OwnCreateProof{}, err
	}
	proof, err := s.ReadOwnCreateProof(ctx, key, input)
	if err != nil {
		return OwnCreateProof{}, err
	}
	op := proof.Receipt.OperationID
	id := StableID(scope.OrganizationID, scope.ActorID, op, "item")
	if op != StableID(scope.OrganizationID, scope.ActorID, key) || proof.Receipt.ItemID != id {
		return OwnCreateProof{}, ErrUnavailable
	}
	matches := func(i Item) bool {
		return i.ID == id && i.ArchivedAt == nil && i.Source.Kind == "own" && i.Source.ProductKey == "own-"+op
	}
	if proof.Item == nil {
		// Only the Collection owner's original version history can establish
		// that an edited item belongs to this exact original create.
		root, err := s.ReadOwnVersion(ctx, id, 1)
		if errors.Is(err, ErrNotFound) {
			return proof, nil
		}
		if err != nil {
			return OwnCreateProof{}, err
		}
		if root.Version.Version != 1 || root.Version.PublicationID != op || !matches(root.Item) || root.Item.Source.Version <= 1 {
			return OwnCreateProof{}, ErrUnavailable
		}
		current, err := s.ReadItem(ctx, id)
		if err != nil || !matches(current.Item) || current.Item.Source != root.Item.Source || current.Item.Revision != root.Item.Revision {
			return OwnCreateProof{}, ErrUnavailable
		}
		current.Item.Title = current.Product.Title
		proof.Item = &current.Item
	}
	if !matches(*proof.Item) {
		return OwnCreateProof{}, ErrUnavailable
	}
	if fresh, err := s.authorize(ctx, PermissionRead); err != nil || fresh != scope {
		return OwnCreateProof{}, ErrForbidden
	}
	return proof, nil
}
