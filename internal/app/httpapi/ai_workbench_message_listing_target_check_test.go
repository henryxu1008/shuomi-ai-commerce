package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func TestMessageListingTargetCheckUsesOriginalKeyAndInput(t *testing.T) {
	const key = "983b4bfd-4541-4e71-bb2a-000000000001"
	in := record.TargetInput{SourceID: "source", StoreID: "store", ExpectedRevision: 1, EffectiveVersion: 7}
	stage, err := aiworkbench.NewMessageListingStage(aiworkbench.MessageListingTarget, key,
		messageListingTargetHandoff{SourceID: in.SourceID, StoreID: in.StoreID, Digest: collection.Digest(&in)})
	require.NoError(t, err)
	require.True(t, messageListingTargetMatches(stage, key, in, 7))
	require.False(t, messageListingTargetMatches(stage, "983b4bfd-4541-4e71-bb2a-000000000002", in, 7))
	changed := in
	changed.ExpectedRevision++
	require.False(t, messageListingTargetMatches(stage, key, changed, 7))
	require.False(t, messageListingTargetMatches(stage, key, in, 8))
	view := messageListingView{SourceID: in.SourceID, StoreID: in.StoreID}
	require.Equal(t, "pending", messageListingTargetCheckState(view, stage, key, in, 7))
	require.Equal(t, "superseded", messageListingTargetCheckState(view, stage, "983b4bfd-4541-4e71-bb2a-000000000002", in, 7))
	view.Stale = true
	require.Equal(t, "conflict", messageListingTargetCheckState(view, stage, "983b4bfd-4541-4e71-bb2a-000000000002", in, 7))
}
