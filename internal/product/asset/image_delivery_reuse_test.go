package asset

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

type reusableDeliveryTestMaterials struct {
	deliveryTestMaterials
	eligible []DeliveryMaterial
	denied   error
	reads    int
}

func (m *reusableDeliveryTestMaterials) VerifyDeliveryControl(context.Context, SourceSelection, DeliverySelection) error {
	return m.denied
}

func (m *reusableDeliveryTestMaterials) ReadReusableDeliveryMaterials(context.Context, SourceSelection, DeliveryReuseSource) ([]DeliveryMaterial, error) {
	m.reads++
	return m.eligible, nil
}

func TestPlanReusableDeliveryKeepsOrderAndReportsMissingImages(t *testing.T) {
	source := SourceSelectionRequest{ContextKind: "supply", ItemID: "source", OriginalPublicationID: "publication",
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	materials := &reusableDeliveryTestMaterials{}
	for i := 1; i <= 5; i++ {
		materials.eligible = append(materials.eligible, DeliveryMaterial{SourceID: fmt.Sprintf("original-%d", i)})
	}
	app := &ImageDeliveryService{Materials: materials, BatchEnabled: true}

	for _, count := range []int{2, 5, 6} {
		plan, err := app.PlanReuse(t.Context(), source, DeliveryReuseOriginals, count)
		require.NoError(t, err)
		require.Equal(t, count, plan.Requested)
		require.Equal(t, min(count, 5), len(plan.Slots))
		for i, slot := range plan.Slots {
			require.Equal(t, materials.eligible[i], slot.Material)
			require.Equal(t, DeliveryPad, slot.Edit.Operation)
		}
	}

	materials.denied = ErrSourceApprovalForbidden
	_, err := app.PlanReuse(t.Context(), source, DeliveryReuseOriginals, 2)
	require.ErrorIs(t, err, ErrSourceApprovalForbidden)
	require.Equal(t, 3, materials.reads, "an unauthorized request must not read the eligible materials")
}

func TestPlanReusableDeliveryNeverUsesUnapprovedCandidates(t *testing.T) {
	source := SourceSelectionRequest{ContextKind: "supply", ItemID: "source", OriginalPublicationID: "publication",
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	materials := &reusableDeliveryTestMaterials{eligible: []DeliveryMaterial{
		{ApprovalActionID: "approved-action", AssetID: "approved-asset"},
		{SourceID: "original"},
	}}
	app := &ImageDeliveryService{Materials: materials, BatchEnabled: true}
	_, err := app.PlanReuse(t.Context(), source, DeliveryReuseApproved, 2)
	require.ErrorIs(t, err, ErrSourceApprovalForbidden)
}

func TestReusableDeliveryPublishesOnlyTheReviewedSelection(t *testing.T) {
	ctx := t.Context()
	source := SourceSelectionRequest{ContextKind: "supply", ItemID: "source", OriginalPublicationID: "publication",
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	materials := &reusableDeliveryTestMaterials{
		deliveryTestMaterials: deliveryTestMaterials{
			source: SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: "source",
				ProductKey: "product", OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1},
			raw: deliveryFixture(t, 1100, 1200),
		},
		eligible: []DeliveryMaterial{{SourceID: "first"}, {SourceID: "second"}},
	}
	repo, storage := &deliveryTestRepository{}, &deliveryTestStorage{}
	app := &ImageDeliveryService{Materials: materials, Repository: repo, Storage: storage, BatchEnabled: true}
	plan, err := app.PlanReuse(ctx, source, DeliveryReuseOriginals, 3)
	require.NoError(t, err)
	require.Equal(t, 3, plan.Requested)
	require.Len(t, plan.Slots, 2)
	require.Empty(t, repo.record)
	require.Zero(t, storage.published)
	selection := DeliverySelection{Spec: ImageDeliveryBatchSpec, Source: source, Slots: plan.Slots}
	input := DeliveryConfirm{ActionID: "00000000-0000-4000-8000-000000000003", Selection: selection}
	for i := range selection.Slots {
		preview, err := app.Preview(ctx, selection, i)
		require.NoError(t, err)
		input.PreviewDigests = append(input.PreviewDigests, preview.File.PreviewDigest)
	}
	require.Empty(t, repo.record)
	record, err := app.Confirm(ctx, input)
	require.NoError(t, err)
	require.Equal(t, DeliveryReady, record.State)
	require.Len(t, record.Manifest.Files, len(plan.Slots))
	replay, err := app.Confirm(ctx, input)
	require.NoError(t, err)
	require.Equal(t, record, replay)
	require.Equal(t, 1, storage.published)
	raw, spec, err := app.Download(ctx, source, record.ActionID)
	require.NoError(t, err)
	require.Equal(t, ImageDeliveryBatchSpec, spec)
	require.Equal(t, record.Manifest.SHA256, deliveryHash(raw))
}
