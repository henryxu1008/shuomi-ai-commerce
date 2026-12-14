package asset

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContentImageReuseCommitRequiresExactOriginalMain(t *testing.T) {
	old := SourceSelectionRequest{ContextKind: "supply", ItemID: "source", OriginalPublicationID: "original", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	target := old
	target.EffectiveCatalogVersion = 2
	target.ApplyReceiptID = "adoption"
	image := ApprovedAsset{ID: "new-choice", URL: "https://managed.example/image.png", Role: RoleMain,
		RunID: "original-run", PlanRevision: 1, SlotID: "slot", Attempt: 1, Width: 100, Height: 100,
		GenerationEvidence: &GenerationEvidence{ArtifactHash: approvalDigest("original-artifact"), IntentID: approvalDigest("intent"), Fingerprint: approvalDigest("fingerprint"), ProviderUsageProofDigest: approvalDigest("usage")},
		Presentation:       &ImagePresentation{Group: "carousel", Order: 1}, SelectionReceipt: &SelectionReceipt{ActionID: "old-action", AssetID: "old-choice"}}
	proof := ContentImageReuseProof{OldVersion: 1, OldActionID: "old-action", OldAssetID: "old-choice",
		TargetPublicationID: "review:adoption", LineageDigest: approvalDigest("lineage")}
	commit := ApprovalCommit{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 2, ActionID: "new-action",
		Assets: []ApprovedAsset{image}, ImageSet: &ImageSetSelection{Schema: ImageSetSelectionSchema, Source: target,
			ExpectedHead: ImageInventoryHead{ActionID: "old-action", PayloadHash: approvalDigest("head")}, RequestDigest: approvalDigest("request"), ContentImageReuse: &proof}}
	commit.ImageSet.Digest = ImageSetSelectionDigest(commit)
	require.NoError(t, ValidateImageSetCommit(commit))
	for _, mutate := range []func(*ApprovalCommit){
		func(c *ApprovalCommit) { c.ImageSet.ContentImageReuse.OldVersion = 2 },
		func(c *ApprovalCommit) { c.Assets[0].SelectionReceipt.AssetID = "different" },
		func(c *ApprovalCommit) { c.Assets[0].GenerationEvidence = nil },
		func(c *ApprovalCommit) { c.Assets[0].Role = RoleGallery },
		func(c *ApprovalCommit) { c.ImageSet.ExpectedHead = ImageInventoryHead{} },
	} {
		altered := CloneApprovalCommit(commit)
		mutate(&altered)
		altered.ImageSet.Digest = ImageSetSelectionDigest(altered)
		require.ErrorIs(t, ValidateImageSetCommit(altered), ErrInvalidApproval)
	}
}
