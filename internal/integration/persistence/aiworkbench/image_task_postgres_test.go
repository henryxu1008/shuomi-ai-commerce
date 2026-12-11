//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDirectImageTaskStartRecoversOriginalPlanAndRejectsTextActions(t *testing.T) {
	db := workbenchDB(t)
	require.NoError(t, InstallSchema(db), "installation must be repeatable")
	store, err := New(db)
	require.NoError(t, err)

	ctx := t.Context()
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	input := aiworkbench.ImageTaskInput{Source: asset.SourceSelectionRequest{ContextKind: "supply", ItemID: uuid.NewString(),
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"},
		Basis: asset.DeliveryReuseOriginals, Count: 2}
	key := uuid.NewString()
	style := imageagent.ProductImageStyle{
		Template:       agentconfig.TemplateRef{TemplateID: uuid.NewString(), Revision: "2"},
		TemplateDigest: strings.Repeat("f", 64), Background: "暖色工作室",
	}
	first, replay, err := store.CreateImageTask(ctx, scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		return aiworkbench.ImageTaskIntent{Key: key, Version: aiworkbench.ImageTaskIntentVersion,
			MemberID: "member", ProductKey: "product", Input: input, Style: &style,
			Plan: asset.DeliveryReusePlan{Requested: input.Count, Slots: []asset.DeliverySlot{
				{Material: asset.DeliveryMaterial{SourceID: "original"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
			}}}, nil
	})
	require.NoError(t, err)
	require.False(t, replay)

	unexpected := func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		t.Fatal("same request must reuse the persisted plan before resolving new configuration")
		return aiworkbench.ImageTaskIntent{}, nil
	}
	got, replay, err := store.CreateImageTask(ctx, scope, key, "member", input, unexpected)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, first, got)
	recoveredIntent, _, err := aiworkbench.DecodeImageTaskIntent(got.ExecutionRequest)
	require.NoError(t, err)
	require.Equal(t, &style, recoveredIntent.Style)

	change := input
	change.Count++
	_, _, err = store.CreateImageTask(ctx, scope, key, "member", change, unexpected)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	_, _, err = store.CreateImageTask(ctx, scope, key, "other-member", input, unexpected)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	foreign := aiworkbench.Scope{OrganizationID: "foreign", ActorID: scope.ActorID}
	_, err = store.ReadImageTask(ctx, foreign, first.ID)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	tasks, _, err := store.ListTasks(ctx, scope, "", 5)
	require.NoError(t, err)
	require.Equal(t, []aiworkbench.BusinessTask{first}, tasks)
	conversation, proposal := readyTaskFixture(t, store, scope)
	confirmKey := uuid.NewString()
	text, _, err := store.Confirm(ctx, scope, conversation.ID, proposal.ID, confirmKey, preparedTaskFixture(t, proposal, confirmKey))
	require.NoError(t, err)
	_, err = store.ReadImageTask(ctx, scope, text.ID)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	_, _, err = store.ListImageTasks(ctx, scope, text.ID, 5)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	images, _, err := store.ListImageTasks(ctx, scope, "", 5)
	require.NoError(t, err)
	require.Equal(t, []aiworkbench.BusinessTask{first}, images)
	_, _, err = store.BeginTaskAction(ctx, scope, aiworkbench.TaskActionInput{TaskID: first.ID, Key: uuid.NewString(), Action: aiworkbench.TaskActionStart})
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)

	digests := []string{strings.Repeat("a", 64)}
	_, err = store.ConfirmImageTaskSelection(ctx, scope, first.ID, "member", nil)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	review, err := store.ConfirmImageTaskSelection(ctx, scope, first.ID, "member", digests)
	require.NoError(t, err)
	recovered, err := store.ConfirmImageTaskSelection(ctx, scope, first.ID, "member", nil)
	require.NoError(t, err)
	require.Equal(t, review, recovered)
	require.Equal(t, digests, recovered.PreviewDigests)
	require.NotEqual(t, first.ID, recovered.FileActionID)
	require.NotEqual(t, review.Action.Key, recovered.FileActionID)
	_, err = store.ConfirmImageTaskSelection(ctx, scope, first.ID, "member", []string{strings.Repeat("b", 64)})
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)

	var action imageTaskActionRow
	require.NoError(t, db.Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?", scope.OrganizationID, scope.ActorID, key).Take(&action).Error)
	require.Equal(t, first.ID, action.Base.TaskID)
	require.Equal(t, string(aiworkbench.TaskActionComplete), action.Base.State)
	require.JSONEq(t, `{"version":"workbench-image-reuse-v1","intentDigest":"`+first.ExecutionRequestDigest+`"}`, string(action.ImagePayload))
}

func TestRetainedImageTaskInstallerChecksExactTarget(t *testing.T) {
	ctx := t.Context()
	db := workbenchDB(t)
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	require.NoError(t, GrantRuntime(db, role))
	// Restore the original schema in this empty scratch database to exercise
	// the same additive path and old action writes during phased deployment.
	require.NoError(t, db.Exec(`
ALTER TABLE ai_workbench.task_action_receipts DROP COLUMN image_payload;
ALTER TABLE ai_workbench.business_tasks
 DROP CONSTRAINT ai_workbench_image_task_kind, DROP CONSTRAINT ai_workbench_task_source, DROP CONSTRAINT ai_workbench_task_capability,
 ALTER COLUMN proposal_digest SET NOT NULL,
 ADD CONSTRAINT business_tasks_source_kind_check CHECK (source_kind IN ('CHAT_PROPOSAL','SCHEDULE_OCCURRENCE')),
 ADD CONSTRAINT business_tasks_check CHECK ((source_kind='CHAT_PROPOSAL' AND conversation_id IS NOT NULL AND source_message_id IS NOT NULL AND proposal_id IS NOT NULL AND scheduled_occurrence_id IS NULL) OR
 (source_kind='SCHEDULE_OCCURRENCE' AND conversation_id IS NULL AND source_message_id IS NULL AND proposal_id IS NULL AND scheduled_occurrence_id IS NOT NULL)),
 ADD CONSTRAINT ai_workbench_task_capability CHECK ((kind='product.title.optimize' AND target_platform IN ('shein','temu','amazon')) OR
 (kind='product.content.localize' AND target_platform='product'));`).Error)
	store, err := New(db)
	require.NoError(t, err)
	require.False(t, store.CanReadImageTasks(ctx))
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "operator"}
	conversation, proposal := readyTaskFixture(t, store, scope)
	key := uuid.NewString()
	task, _, err := store.Confirm(ctx, scope, conversation.ID, proposal.ID, key, preparedTaskFixture(t, proposal, key))
	require.NoError(t, err)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE " + role).Error; err != nil {
			return err
		}
		require.NoError(t, VerifySchema(ctx, tx))
		runtime, err := New(tx)
		if err != nil {
			return err
		}
		_, _, err = runtime.BeginTaskAction(ctx, scope, aiworkbench.TaskActionInput{TaskID: task.ID, Key: uuid.NewString(), Action: aiworkbench.TaskActionStart})
		return err
	}))
	var target ChatTurnTarget
	require.NoError(t, db.Raw("SELECT current_database() AS database,host(inet_server_addr()) AS address,inet_server_port() AS port").Scan(&target).Error)
	require.NotEmpty(t, target.Database)
	require.NotEmpty(t, target.Address)
	wrong := target
	wrong.Database += "-other"
	require.ErrorIs(t, InstallImageTasks(ctx, db, role, wrong), aiworkbench.ErrInvalid)
	require.NoError(t, InstallImageTasks(ctx, db, role, target))
	require.True(t, store.CanReadImageTasks(ctx))
	require.NoError(t, InstallImageTasks(ctx, db, role, target))
	_, err = store.ReadTask(ctx, scope, task.ID)
	require.NoError(t, err)
}
