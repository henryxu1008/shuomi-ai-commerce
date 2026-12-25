package collection

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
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
