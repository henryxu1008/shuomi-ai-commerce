package httpapi

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestChatGalleryOriginMustMatchTheFrozenGeneratedInput(t *testing.T) {
	want := asset.GalleryInput{OriginalID: "original-for-this-role", SHA256: strings.Repeat("a", 64),
		Candidate: &asset.GalleryCandidate{RunID: uuid.NewString(), PlanRevision: 1, ResultDigest: strings.Repeat("b", 64),
			SlotID: "usage_scene", Attempt: 1, AssetID: "exact-generated-asset"}}
	require.True(t, matchesGalleryOrigin(want, &want))
	require.False(t, matchesGalleryOrigin(want, nil))
	changes := map[string]func(*asset.GalleryInput){
		"original": func(in *asset.GalleryInput) { in.OriginalID += "-other" },
		"bytes":    func(in *asset.GalleryInput) { in.SHA256 = strings.Repeat("c", 64) },
		"run":      func(in *asset.GalleryInput) { in.Candidate.RunID = uuid.NewString() },
		"revision": func(in *asset.GalleryInput) { in.Candidate.PlanRevision++ },
		"result":   func(in *asset.GalleryInput) { in.Candidate.ResultDigest = strings.Repeat("d", 64) },
		"slot":     func(in *asset.GalleryInput) { in.Candidate.SlotID = "product_identity" },
		"attempt":  func(in *asset.GalleryInput) { in.Candidate.Attempt++ },
		"asset":    func(in *asset.GalleryInput) { in.Candidate.AssetID += "-other" },
	}
	for label, change := range changes {
		t.Run(label, func(t *testing.T) {
			other, candidate := want, *want.Candidate
			other.Candidate = &candidate
			change(&other)
			require.False(t, matchesGalleryOrigin(want, &other))
		})
	}
}
