//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestOwnIntakeFreezesOnlyOneInputForTheAuthorizedMessage(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	require.NoError(t, GrantRuntime(db, role))
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	conversation, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE "+role).Error)
		require.NoError(t, VerifyOwnIntakes(ctx, tx))
		runtime, err := New(tx)
		require.NoError(t, err)
		message := uuid.NewString()
		require.NoError(t, runtime.OpenOwnIntake(ctx, scope, conversation.ID, message))
		require.NoError(t, runtime.OpenOwnIntake(ctx, scope, conversation.ID, message))
		hash := sha256.Sum256([]byte("typed input"))
		intake := OwnIntakeRecord{Key: uuid.NewString(), InputHash: hex.EncodeToString(hash[:]), Input: `{"product":"test"}`}
		frozen, won, err := runtime.FreezeOwnIntake(ctx, scope, conversation.ID, message, "member-a", intake)
		require.NoError(t, err)
		require.True(t, won)
		require.Equal(t, intake, frozen)
		_, won, err = runtime.FreezeOwnIntake(ctx, scope, conversation.ID, message, "member-a", intake)
		require.NoError(t, err)
		require.False(t, won)
		_, _, err = runtime.FreezeOwnIntake(ctx, scope, conversation.ID, message, "member-b", intake)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		intake.Key = uuid.NewString()
		_, _, err = runtime.FreezeOwnIntake(ctx, scope, conversation.ID, message, "member-a", intake)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		record, err := runtime.ReadOwnIntake(ctx, scope, conversation.ID, message, "member-a")
		require.NoError(t, err)
		require.Equal(t, frozen, *record)
		return nil
	}))
}

func TestOwnIntakeInstallerRetainsMessagesAndRestoresNothingOnFailure(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN").Error)
	require.NoError(t, db.Exec("DROP TABLE ai_workbench.message_own_product_intakes").Error)
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.messages DROP CONSTRAINT messages_message_kind_check, DROP CONSTRAINT ai_workbench_message_presentation, ADD CONSTRAINT messages_message_kind_check "+oldIntakeKindCheck+", ADD CONSTRAINT ai_workbench_message_presentation "+oldIntakePresentation).Error)
	require.NoError(t, GrantRuntime(db, role))
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	conversation, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	message := messageRow{ID: uuid.NewString(), OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
		ConversationID: conversation.ID, Sequence: 1, AuthorKind: "USER", Content: "既有会话", Kind: "TEXT"}
	require.NoError(t, db.Create(&message).Error)
	target := chatTurnTestTarget(t, db)
	wrong := target
	wrong.Database = "wrong"
	require.Error(t, InstallOwnIntake(ctx, db, role, wrong))
	require.False(t, db.Migrator().HasTable("ai_workbench.message_own_product_intakes"))
	require.True(t, ownsIntakeMessageChecks(db, false))
	require.NoError(t, db.Exec("CREATE TYPE ai_workbench.message_own_product_intakes AS ENUM ('fixture')").Error)
	require.Error(t, InstallOwnIntake(ctx, db, role, target))
	require.True(t, ownsIntakeMessageChecks(db, false))
	require.NoError(t, db.Exec("DROP TYPE ai_workbench.message_own_product_intakes").Error)

	require.NoError(t, InstallOwnIntake(ctx, db, role, target))
	var oid int64
	require.NoError(t, db.Raw("SELECT 'ai_workbench.message_own_product_intakes'::regclass::oid").Scan(&oid).Error)
	require.NoError(t, InstallOwnIntake(ctx, db, role, target))
	var after int64
	require.NoError(t, db.Raw("SELECT 'ai_workbench.message_own_product_intakes'::regclass::oid").Scan(&after).Error)
	require.Equal(t, oid, after)
	var retained messageRow
	require.NoError(t, db.Where("id = ?", message.ID).Take(&retained).Error)
	require.Equal(t, message.Content, retained.Content)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE "+role).Error)
		require.NoError(t, VerifyOwnIntakes(ctx, tx))
		return nil
	}))
	require.NoError(t, db.Exec("GRANT UPDATE ON ai_workbench.message_own_product_intakes TO "+role).Error)
	require.Error(t, InstallOwnIntake(ctx, db, role, target))
}

func TestOwnIntakeKeepsAnExistingProposalCurrent(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	conversation, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	source := messageRow{ID: uuid.NewString(), OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
		ConversationID: conversation.ID, Sequence: 1, AuthorKind: "USER", Content: "生成标题", Kind: "TEXT"}
	require.NoError(t, db.Create(&source).Error)
	require.NoError(t, db.Model(&conversationRow{}).Where("id = ?", conversation.ID).Update("next_sequence", 2).Error)
	require.NoError(t, store.OpenOwnIntake(ctx, scope, conversation.ID, uuid.NewString()))

	proposal := proposalRow{ConversationID: conversation.ID, SourceUserMessageID: source.ID, SourceSequence: source.Sequence}
	current, err := isCurrentProposalSource(db, scope, proposal)
	require.NoError(t, err)
	require.True(t, current, "opening a product intake is not a new proposal request")

	newer := source
	newer.ID, newer.Sequence, newer.Content = uuid.NewString(), 3, "改为生成卖点"
	require.NoError(t, db.Create(&newer).Error)
	current, err = isCurrentProposalSource(db, scope, proposal)
	require.NoError(t, err)
	require.False(t, current, "a newer text request still supersedes the older proposal")
}

func TestOwnIntakeIsExcludedFromProductHistoryAtAdmissionAndReplay(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	conversation, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	require.NoError(t, store.OpenOwnIntake(ctx, scope, conversation.ID, uuid.NewString()))

	input := aiworkbench.MessageInput{Content: "请根据商品生成标题。", OperationID: "operation-1", TargetPlatform: "shein"}
	key := uuid.NewString()
	var admitted []aiworkbench.Message
	command, _, err := store.AppendUser(ctx, scope, conversation.ID, key, input,
		func(history []aiworkbench.Message, invocationID string) (aiworkbench.PreparedPlan, error) {
			admitted = history
			plan, err := testPlanPreparer(history, invocationID)
			plan.ProductTaskContext = true
			return plan, err
		})
	require.NoError(t, err)
	require.Len(t, admitted, 1)
	require.EqualValues(t, 2, command.SourceSequence)
	require.Equal(t, command.UserMessageID, admitted[0].ID)

	require.NoError(t, store.OpenOwnIntake(ctx, scope, conversation.ID, uuid.NewString()))
	recovered, _, err := store.HistoryForCommand(ctx, scope, key)
	require.NoError(t, err)
	require.Equal(t, admitted, recovered)
}
