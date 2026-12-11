package collection

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

type adoptedTestSnapshots map[uint64]catalog.PublishedSnapshot

func (r adoptedTestSnapshots) GetSnapshot(_ context.Context, identity catalog.SnapshotIdentity, version uint64) (catalog.PublishedSnapshot, error) {
	if result, ok := r[version]; ok && result.Identity == identity {
		return result, nil
	}
	return catalog.PublishedSnapshot{}, catalog.ErrSnapshotNotReady
}

type adoptedTestReview struct{ record review.Record }

func (r adoptedTestReview) ReadAppliedPublication(_ context.Context, scope review.Scope, product string, version uint64, publication string) (review.Record, error) {
	record := r.record
	if record.Org != scope.Org || record.Owner != scope.Actor || record.Input.ProductKey != product ||
		record.Receipt == nil || record.Receipt.ProductVersion != version || record.Receipt.PublicationID != publication {
		return review.Record{}, review.ErrNotFound
	}
	return record, nil
}

func TestReadAdoptedOwnVersionKeepsExactPrivateReceiptAndRechecksAuthority(t *testing.T) {
	ctx := context.Background()
	scope := Scope{"org", "actor", "member"}
	id, rootID := uuid.NewString(), uuid.NewString()
	product := "own-" + rootID
	item := Item{ID: id, BatchID: uuid.NewString(), Source: Source{Kind: "own", ProductKey: product, PublicationID: uuid.NewString(), Version: 3}}
	store := &historyFixture{scope: scope, item: item}
	auth := &testAuth{scope: scope}
	root := historyPublication(t, scope, rootID, product, 1, "")
	identity := catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: product}
	base := catalog.PublishedSnapshot{Identity: identity, Version: 1, PublicationID: rootID, Snapshot: root.Snapshot}
	adopted := base
	adopted.Version, adopted.PublicationID, adopted.Snapshot.Title = 2, "review:adopted", "Adopted title"
	snapshots := adoptedTestSnapshots{1: base, 2: adopted}
	evidence := &historyEvidence{publications: map[string]sourcing.PersistedPublication{rootID: root}}
	service, err := NewService(store, auth, testSources{})
	require.NoError(t, err)
	service.WithSnapshots(snapshots).WithOwnHistory(evidence)
	proposalID := uuid.NewString()
	record := review.Record{
		ID: proposalID, Org: scope.OrganizationID, Owner: scope.ActorID,
		Input:             review.CreateInput{ProductKey: product, BaseVersion: base.Version},
		BasePublicationID: base.PublicationID, Policy: "title-review-v1",
		Before: base.Snapshot.Title, Title: adopted.Snapshot.Title, State: "applied", Revision: 2,
		Original: reviewproposal.Proposal{Changes: []reviewproposal.FieldChange{{Field: "title", Value: adopted.Snapshot.Title, EvidenceIDs: []string{"source"}}}},
		Receipt:  &review.Receipt{ProposalID: proposalID, Revision: 2, ProductVersion: 2, PublicationID: adopted.PublicationID, Actor: scope.ActorID, At: time.Now().UTC()},
	}
	lookup := adoptedTestReview{record: record}
	projected := 0
	project := func(_ context.Context, actual AdoptedOwnVersion) error {
		projected++
		require.Equal(t, adopted.Snapshot, actual.Published.Snapshot)
		return nil
	}
	require.NoError(t, service.ReadAdoptedOwnVersion(ctx, id, 2, lookup, project))
	// The saved Collection reference may still point to the manual root,
	// while Catalog already holds an adopted version with its own receipt.
	store.item.Source.Version, store.item.Source.PublicationID = root.Receipt.CatalogVersion, rootID
	require.NoError(t, service.ReadAdoptedOwnVersion(ctx, id, 2, lookup, project))
	store.item = item
	require.Equal(t, 2, projected)
	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, id, 1, lookup, project), ErrNotFound)
	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, id, 4, lookup, project), ErrNotFound)
	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, uuid.NewString(), 2, lookup, project), ErrNotFound)
	bad := lookup
	bad.record.Owner = "foreign-actor"
	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, id, 2, bad, project), ErrNotFound)
	bad = lookup
	bad.record.BasePublicationID = uuid.NewString()
	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, id, 2, bad, project), ErrUnavailable)
	require.Equal(t, 2, projected)

	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, id, 2, lookup, func(context.Context, AdoptedOwnVersion) error {
		auth.err = ErrForbidden
		return nil
	}), ErrForbidden)
	auth.err = nil
	require.ErrorIs(t, service.ReadAdoptedOwnVersion(ctx, id, 2, lookup, func(context.Context, AdoptedOwnVersion) error {
		store.archived = true
		return nil
	}), ErrNotFound)
}
