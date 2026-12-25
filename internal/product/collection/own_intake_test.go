package collection

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

type intakeMediaFixture struct {
	SourceMedia
	items map[MediaIdentity]MediaImage
}

func (f intakeMediaFixture) Read(_ context.Context, identity MediaIdentity) (MediaImage, error) {
	image, ok := f.items[identity]
	if !ok {
		return MediaImage{}, ErrNotFound
	}
	return image, nil
}

func TestPrepareOwnIntakeRequiresExactManagedImagesBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	key := uuid.NewString()
	productURL := "https://product.example.test/photo.png"
	skuURL := "https://product.example.test/variant.png"
	first := MediaIdentity{Hash: "product", Bytes: 10}
	second := MediaIdentity{Hash: "variant", Bytes: 20}
	auth := &testAuth{scope: Scope{"org", "actor", "member"}}
	repo := &testStore{}
	service, err := NewService(repo, auth, testSources{})
	require.NoError(t, err)
	service.WithMedia(intakeMediaFixture{items: map[MediaIdentity]MediaImage{
		first:  {MediaIdentity: first, URL: productURL},
		second: {MediaIdentity: second, URL: skuURL},
	}})
	input := Mutation{Action: "create_product", Product: &OwnProduct{
		Title: "Tray", Images: []string{productURL},
		Variants: []OwnVariant{{SourceID: uuid.NewString(), SKU: "BLUE", Currency: "USD", Price: 9.90, Images: []string{skuURL}}},
	}}
	images := []OwnIntakeImage{{Hash: first.Hash, Bytes: first.Bytes, URL: productURL}, {Hash: second.Hash, Bytes: second.Bytes, URL: skuURL}}
	hash, err := service.PrepareOwnIntake(ctx, key, input, images)
	require.NoError(t, err)
	require.Equal(t, Digest(input), hash)

	for _, bad := range [][]OwnIntakeImage{images[:1], {images[0], {Hash: first.Hash, Bytes: first.Bytes, URL: skuURL}}, {images[0], images[0]}} {
		_, err := service.PrepareOwnIntake(ctx, key, input, bad)
		require.ErrorIs(t, err, ErrInvalid)
	}
	auth.err = ErrForbidden
	_, err = service.PrepareOwnIntake(ctx, key, input, images)
	require.ErrorIs(t, err, ErrForbidden)
	require.Empty(t, repo.commands)
}

func TestPrepareOwnTextIntakeUsesExplicitCombinationAndExistingOwnerLimits(t *testing.T) {
	ctx := context.Background()
	key := uuid.NewString()
	repo := &testStore{}
	service, e := NewService(repo, &testAuth{scope: Scope{"org", "actor", "member"}}, testSources{})
	require.NoError(t, e)
	p := OwnProduct{Title: "Explicit product", Images: []string{}}
	command := Mutation{Action: "create_product", Product: &p}
	_, e = service.PrepareOwnTextIntake(ctx, key, command)
	require.NoError(t, e)
	for i := range 256 {
		id := fmt.Sprintf("SKU-%d", i)
		p.Variants = append(p.Variants, OwnVariant{SourceID: id, SKU: id, Currency: "USD", Price: 1, Attributes: map[string]string{"Size": id}})
	}
	digest, e := service.PrepareOwnTextIntake(ctx, key, command)
	require.NoError(t, e)
	require.Equal(t, Digest(command), digest)
	p.Variants = append(p.Variants, OwnVariant{SourceID: "EXTRA", SKU: "EXTRA", Currency: "USD", Price: 1, Attributes: map[string]string{"Size": "EXTRA"}})
	_, e = service.PrepareOwnTextIntake(ctx, key, command)
	require.ErrorIs(t, e, ErrInvalid)
	p.Variants = p.Variants[:2]
	for _, bad := range []OwnVariant{
		{SourceID: "SKU-1", SKU: "sku-0", Currency: "USD", Price: 1, Attributes: map[string]string{"Size": "B"}},
		{SourceID: "SKU-1", SKU: "SKU-1", Currency: "USD", Price: 1, Attributes: map[string]string{"Size": "SKU-0"}},
		{SourceID: "SKU-1", SKU: "SKU-1", Currency: "USD", Price: 1, Attributes: map[string]string{"Other": "B"}},
		{SourceID: "SKU-1", SKU: "SKU-1", Currency: "USD", Price: 1, Attributes: map[string]string{"Size": ""}},
	} {
		p.Variants[1] = bad
		_, e = service.PrepareOwnTextIntake(ctx, key, command)
		require.ErrorIs(t, e, ErrInvalid)
	}
	require.Empty(t, repo.commands, "preparation never writes Collection data")
}

type currentOwnCreateFixture struct {
	*historyFixture
	key, digest string
	receipt     Receipt
}

func (r currentOwnCreateFixture) ReadOwnCreate(_ context.Context, scope Scope, key, digest string) (Receipt, error) {
	if scope != r.scope || key != r.key {
		return Receipt{}, ErrNotFound
	}
	if digest != r.digest {
		return Receipt{}, ErrConflict
	}
	return r.receipt, nil
}

func TestCurrentOwnCreateProofPreservesOriginalIdentityAcrossAuthorizedRevision(t *testing.T) {
	ctx := context.Background()
	scope := Scope{"org", "actor", "member"}
	key := uuid.NewString()
	op := StableID(scope.OrganizationID, scope.ActorID, key)
	itemID := StableID(scope.OrganizationID, scope.ActorID, op, "item")
	input := Mutation{Action: "create_product", Product: &OwnProduct{Title: "Tray", Images: []string{}}}
	original := Item{ID: itemID, BatchID: uuid.NewString(), Source: Source{Kind: "own", ProductKey: "own-" + op, PublicationID: op, Version: 1}, Revision: 1}
	history := &historyFixture{scope: scope, item: original}
	repo := &currentOwnCreateFixture{historyFixture: history, key: key, digest: Digest(input), receipt: Receipt{OperationID: op, ItemID: itemID, Revision: 1}}
	auth := &testAuth{scope: scope}
	service, e := NewService(repo, auth, testSources{})
	require.NoError(t, e)
	root := historyPublication(t, scope, op, original.Source.ProductKey, 1, "")
	p2 := uuid.NewString()
	revised := original
	revised.Revision = 2
	revised.Source.PublicationID = p2
	revised.Source.Version = 2
	second := historyPublication(t, scope, p2, original.Source.ProductKey, 2, op)
	identity := catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: original.Source.ProductKey}
	snapshots := adoptedTestSnapshots{1: {Identity: identity, Version: 1, PublicationID: op, Snapshot: root.Snapshot}, 2: {Identity: identity, Version: 2, PublicationID: p2, Snapshot: second.Snapshot}}
	evidence := &historyEvidence{publications: map[string]sourcing.PersistedPublication{op: root, p2: second}, refs: []sourcing.OwnHistoryReference{{PublicationID: p2, Version: 2}, {PublicationID: op, Version: 1}}}
	service.WithSnapshots(snapshots).WithOwnHistory(evidence)
	initial, e := service.ReadCurrentOwnCreateProof(ctx, key, input)
	require.NoError(t, e)
	require.NotNil(t, initial.Item)
	require.Equal(t, original.Source, initial.Item.Source)
	history.item = revised
	legacy, e := service.ReadOwnCreateProof(ctx, key, input)
	require.NoError(t, e)
	require.Nil(t, legacy.Item)
	current, e := service.ReadCurrentOwnCreateProof(ctx, key, input)
	require.NoError(t, e)
	require.NotNil(t, current.Item)
	require.Equal(t, revised.Source, current.Item.Source)
	require.Equal(t, initial.Receipt, current.Receipt)
	for _, mutate := range []func(){
		func() { history.archived = true },
		func() { evidence.refs = []sourcing.OwnHistoryReference{{PublicationID: p2, Version: 2}} },
		func() { repo.receipt.ItemID = uuid.NewString() },
		func() { auth.scope.MemberID = "different-member" },
		func() { history.item.Source.ProductKey = "own-" + uuid.NewString() },
		func() { evidence.after = func() { history.item.Source.PublicationID = uuid.NewString() } },
	} {
		history.item, history.archived, repo.receipt, auth.scope = revised, false, initial.Receipt, scope
		evidence.refs = []sourcing.OwnHistoryReference{{PublicationID: p2, Version: 2}, {PublicationID: op, Version: 1}}
		evidence.after = nil
		mutate()
		bad, err := service.ReadCurrentOwnCreateProof(ctx, key, input)
		require.True(t, err != nil || bad.Item == nil)
	}
}
