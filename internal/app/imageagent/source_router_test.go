package imageagentapp

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
	"testing"
)

type routedSourceFixture struct {
	kind   imageagent.ImageSourceContextKind
	calls  int
	denied bool
}

func (f *routedSourceFixture) ReadImageSetSource(context.Context, imageagent.ExecutionIdentity, imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	f.calls++
	if f.denied {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	return imageagent.ImageSetPreparation{Source: imageagent.ImageSourceBinding{ContextKind: f.kind}}, nil
}
func TestImageSetSourceRouterNeverTriesAnotherOwnerAfterDenial(t *testing.T) {
	a := &routedSourceFixture{kind: imageagent.ImageSourceAcquisition, denied: true}
	s := &routedSourceFixture{kind: imageagent.ImageSourceListing}
	r := ImageSetSourceRouter{Acquisition: a, Supply: s}
	_, err := r.ReadImageSetSource(context.Background(), imageagent.ExecutionIdentity{}, imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceAcquisition})
	require.Error(t, err)
	require.Equal(t, 1, a.calls)
	require.Zero(t, s.calls)
	_, err = r.ReadImageSetSource(context.Background(), imageagent.ExecutionIdentity{}, imageagent.PrepareImageSetInput{ContextKind: "unknown"})
	require.Error(t, err)
	require.Zero(t, s.calls)
	_, err = r.ReadImageSetSource(context.Background(), imageagent.ExecutionIdentity{}, imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceListing})
	require.NoError(t, err)
	require.Equal(t, 1, s.calls)
	s.kind = imageagent.ImageSourceAcquisition
	_, err = r.ReadImageSetSource(context.Background(), imageagent.ExecutionIdentity{}, imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceListing})
	require.Error(t, err, "the selected owner must attest the same explicit context")
}

func TestOwnProductImageSourceDoesNotUseRetainedSupply(t *testing.T) {
	const ownProduct imageagent.ImageSourceContextKind = "own_product"
	collection := &routedSourceFixture{kind: ownProduct}
	supply := &routedSourceFixture{kind: imageagent.ImageSourceListing}
	r := ImageSetSourceRouter{Supply: supply, OwnProduct: collection}
	input := imageagent.PrepareImageSetInput{ContextKind: ownProduct}
	prepared, err := r.ReadImageSetSource(t.Context(), imageagent.ExecutionIdentity{}, input)
	require.NoError(t, err)
	require.Equal(t, ownProduct, prepared.Source.ContextKind)
	collection.denied = true
	_, err = r.ReadImageSetSource(t.Context(), imageagent.ExecutionIdentity{}, input)
	require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
	require.Equal(t, 2, collection.calls)
	require.Zero(t, supply.calls)
}
