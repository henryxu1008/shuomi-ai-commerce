//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

type mixedReviewFileFixture struct {
	asset.DeliveryRepository
	record asset.DeliveryRecord
}

func (f *mixedReviewFileFixture) ReadDelivery(_ context.Context, tenant, action string) (asset.DeliveryRecord, error) {
	if tenant != f.record.TenantID || action != f.record.ActionID {
		return asset.DeliveryRecord{}, asset.ErrDeliveryNotFound
	}
	return f.record, nil
}

func TestMixedImageReviewCompletesExactReadyFileWithoutRewritingIt(t *testing.T) {
	ctx := t.Context()
	db, _ := commercialPostgres(t, "postgres:16-alpine")
	require.NoError(t, workstore.InstallSchema(db))
	store, err := workstore.New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	source := asset.SourceSelectionRequest{ContextKind: "supply", ItemID: uuid.NewString(), OriginalPublicationID: "publication",
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	input := aiworkbench.ImageTaskInput{Source: source, Basis: asset.DeliveryReuseOriginals, Count: 1,
		Consent: &aiworkbench.AutonomousImageConsent{MaximumMicropoints: 1_000_000}}
	key, sha := uuid.NewString(), strings.Repeat("a", 64)
	task, _, err := store.CreateImageTask(ctx, scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		return aiworkbench.ImageTaskIntent{Key: key, Version: aiworkbench.AutonomousImageTaskIntentVersion,
			MemberID: "member", ProductKey: "product", Input: input, Style: &imageagent.ProductImageStyle{
				Template: agentconfig.TemplateRef{TemplateID: uuid.NewString(), Revision: "1"}, TemplateDigest: sha, Background: "white"},
			Plan: asset.DeliveryReusePlan{Requested: 1, Slots: []asset.DeliverySlot{}},
			Autonomous: &aiworkbench.AutonomousImageExecution{
				GenerationKey: uuid.NewString(), ProfileDigest: sha, ModeRevision: "0", ExpiresUnix: time.Now().Add(time.Hour).Unix(),
				Goals: []imageagent.ProductImageGoal{{ID: "front", Group: "carousel", Purpose: "product_identity"}},
				Route: imageagent.ImageRouteSelection{BindingID: "qualified", RevisionID: sha}}}, nil
	})
	require.NoError(t, err)
	review, err := store.BindMixedImageReview(ctx, task, workstore.MixedImageReview{FileActionID: uuid.NewString(),
		Selection: asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec,
			Slots: []asset.DeliverySlot{{Material: asset.DeliveryMaterial{SourceID: "source-1"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}}}},
		Files: []asset.DeliveryFile{{InputSHA256: sha, OutputSHA256: sha, PreviewDigest: sha, Bytes: 500}}})
	require.NoError(t, err)
	confirmation := asset.DeliveryConfirm{ActionID: review.FileActionID, Selection: review.Selection, PreviewDigests: []string{sha}}
	raw, err := json.Marshal(confirmation)
	require.NoError(t, err)
	digest := sha256.Sum256(raw)
	files := &mixedReviewFileFixture{record: asset.DeliveryRecord{TenantID: "org", ActorID: "actor", MemberID: "member",
		ProductKey: "product", ActionID: review.FileActionID, RequestHash: hex.EncodeToString(digest[:]), State: asset.DeliveryReady,
		Selection: review.Selection, Manifest: asset.DeliveryManifest{Files: review.Files}}}
	r := &autonomousImageRuntime{app: &fullImageApplication{imageTasks: &aiWorkbenchApplication{store: store},
		delivery: &asset.ImageDeliveryService{Repository: files, Materials: &deliveryPlanningFixture{source: source}}}}

	type actionRow struct {
		State      aiworkbench.TaskActionState
		FinishedAt *time.Time
	}
	readAction := func() actionRow {
		var rows []actionRow
		require.NoError(t, db.Table("ai_workbench.task_action_receipts").Select("state, finished_at").Where("task_id = ? AND action = ?", task.ID, aiworkbench.TaskActionReview).Find(&rows).Error)
		require.Len(t, rows, 1)
		return rows[0]
	}
	record, _, err := r.readMixedImageFile(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	claimed := actionRow{State: aiworkbench.TaskActionClaimed}
	require.Equal(t, claimed, readAction())

	ready := files.record
	files.record.State = asset.DeliveryQuotaRejected
	record, err = r.completeMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, asset.DeliveryQuotaRejected, record.State)
	require.Equal(t, claimed, readAction())

	files.record = ready
	files.record.RequestHash = strings.Repeat("b", 64)
	_, err = r.completeMixedImageReview(ctx, task, review)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	require.Equal(t, claimed, readAction())

	files.record = ready
	record, err = r.completeMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	finished := readAction()
	require.Equal(t, aiworkbench.TaskActionComplete, finished.State)
	require.NotNil(t, finished.FinishedAt)

	record, err = r.completeMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	require.Equal(t, finished, readAction())
}
