package collection

import (
	"context"
	"errors"
	"math"
	"reflect"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

type AdoptedOwnVersion struct {
	Scope     Scope
	Item      Item
	Published catalog.PublishedSnapshot
	ApplyID   string
}

// ReadAdoptedOwnVersion projects an exact adopted snapshot under the original
// private collection scope. The projection must stay read-only, and its result
// may be returned to the caller only when the final live check succeeds.
func (s *Service) ReadAdoptedOwnVersion(ctx context.Context, id string, version uint64, applied review.AppliedPublicationLookup, project func(context.Context, AdoptedOwnVersion) error) error {
	if ctx == nil || s == nil {
		return ErrForbidden
	}
	if !ValidID(id) || version == 0 || version > math.MaxInt64 {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.authorize(ctx, PermissionRead)
	if err != nil {
		return err
	}
	item, err := s.historyItem(ctx, scope, id)
	if err != nil {
		return err
	}
	if item.ArchivedAt != nil {
		return ErrNotFound
	}
	if applied == nil || s.snapshots == nil || s.history == nil || project == nil {
		return ErrUnavailable
	}
	identity := catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: item.Source.ProductKey}
	selected, err := s.snapshots.GetSnapshot(ctx, identity, version)
	if errors.Is(err, catalog.ErrSnapshotNotReady) {
		return ErrNotFound
	}
	if err != nil || selected.Identity != identity || selected.Version != version {
		return ErrUnavailable
	}

	lineage, err := review.ResolveAppliedSnapshot(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, selected, s.snapshots, applied)
	if errors.Is(err, review.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return ErrUnavailable
	}
	if len(lineage.Applied) == 0 {
		return ErrNotFound
	}
	root := lineage.Original
	manual, err := s.historyVersion(ctx, scope, item, sourcing.OwnHistoryReference{Version: root.Version, PublicationID: root.PublicationID})
	if err != nil || !reflect.DeepEqual(root.Snapshot, manual.Product) {
		return ErrUnavailable
	}

	if err = project(ctx, AdoptedOwnVersion{Scope: scope, Item: item, Published: selected, ApplyID: lineage.Applied[0].ProposalID}); err != nil {
		return err
	}
	latest, err := s.finishHistory(ctx, scope, item)
	if err == nil && latest.ArchivedAt != nil {
		return ErrNotFound
	}
	return err
}
