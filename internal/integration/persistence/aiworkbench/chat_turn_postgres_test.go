//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func chatTurnTestTarget(t *testing.T, db *gorm.DB) ChatTurnTarget {
	t.Helper()
	var target ChatTurnTarget
	require.NoError(t, db.Raw("SELECT current_database() AS database, host(inet_server_addr()) AS address, inet_server_port() AS port").Scan(&target).Error)
	require.NotEmpty(t, target.Address)
	return target
}

func TestChatTurnSchemaUpgradeKeepsExistingRequestsAndHasBoundedGrants(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime NOLOGIN").Error)
	require.NoError(t, GrantRuntime(db, "ai_workbench_runtime"))
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	chat, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member"}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	require.NoError(t, db.Exec(`ALTER TABLE ai_workbench.messages DROP CONSTRAINT ai_workbench_message_turn,DROP CONSTRAINT ai_workbench_message_presentation,DROP COLUMN turn_key;
	ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_turn_authoring,DROP CONSTRAINT ai_workbench_turn_tool,DROP CONSTRAINT ai_workbench_command_shape,DROP COLUMN turn_input,DROP COLUMN tool_state,DROP COLUMN tool_key`).Error)
	require.NoError(t, db.Exec(chatTurnOriginalChecks).Error)
	require.False(t, store.CanChatTurns(ctx))
	require.NoError(t, InstallChatTurnSchema(ctx, db, "ai_workbench_runtime", chatTurnTestTarget(t, db)))
	require.NoError(t, InstallChatTurnSchema(ctx, db, "ai_workbench_runtime", chatTurnTestTarget(t, db)))
	require.True(t, store.CanChatTurns(ctx))
	retained, err := store.Get(ctx, scope, chat.ID)
	require.NoError(t, err)
	require.Equal(t, chat.ID, retained.ID)

	require.NoError(t, validateBoundedWorkbenchPrivileges(db, "ai_workbench_runtime"))
	var allowed bool
	require.NoError(t, db.Raw("SELECT has_column_privilege('ai_workbench_runtime','ai_workbench.commands','turn_input','UPDATE')").Scan(&allowed).Error)
	require.False(t, allowed)
	require.NoError(t, db.Raw("SELECT has_column_privilege('ai_workbench_runtime','ai_workbench.commands','tool_key','UPDATE')").Scan(&allowed).Error)
	require.True(t, allowed)
	require.True(t, store.CanPrepareDirectContent(ctx))
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape,ADD CONSTRAINT ai_workbench_command_shape "+priorChatTurnCommandShape).Error)
	require.True(t, store.CanChatTurns(ctx), "existing V2 Chat turns retain their original schema contract")
	require.False(t, store.CanPrepareDirectContent(ctx))
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_turn_tool,ADD CONSTRAINT ai_workbench_turn_tool CHECK (true)").Error)
	require.False(t, store.CanChatTurns(ctx), "same-named weakened constraint cannot enable new Chat traffic")
}

// Reproduce the installed predicate from before the current V1/V2 constraint.
const installV1ChatTurnInputCheck = `ALTER TABLE ai_workbench.commands
	DROP CONSTRAINT commands_turn_input_check,
	ADD CONSTRAINT commands_turn_input_check CHECK (turn_input IS NULL OR
		(jsonb_typeof(turn_input)='object' AND turn_input->>'version'='1' AND octet_length(turn_input::text)<=98304))`

func chatTurnInputConstraintOID(t *testing.T, db *gorm.DB) uint32 {
	t.Helper()
	return chatTurnConstraintOID(t, db, "commands_turn_input_check")
}

func chatTurnConstraintOID(t *testing.T, db *gorm.DB, name string) uint32 {
	t.Helper()
	var oid uint32
	require.NoError(t, db.Raw(`SELECT oid FROM pg_constraint
		WHERE conrelid='ai_workbench.commands'::regclass AND conname=?`, name).Scan(&oid).Error)
	require.NotZero(t, oid)
	return oid
}

func TestChatTurnSchemaUpgradesV1WithoutRewritingOriginalTurn(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime NOLOGIN").Error)
	require.NoError(t, GrantRuntime(db, "ai_workbench_runtime"))
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	createKey := uuid.NewString()
	chat, _, err := store.CreateScoped(ctx, scope, createKey, aiworkbench.CreateInput{MemberID: "member"}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	ref := &aiworkbench.ChatSkillReference{Version: 2, Digest: strings.Repeat("a", 64)}
	key := uuid.NewString()
	envelope := aiworkbench.ChatTurnEnvelope{Version: 1, Input: aiworkbench.ChatTurnInput{Content: "保留已核实的商品型号", Skill: ref}, Creator: ref, GeneralScope: true,
		Authoring: &aiworkbench.ChatTurnAuthoringBinding{ProfileDigest: strings.Repeat("d", 64), BillingMode: aicapability.ModelUsageOnly}}
	request := aiworkbench.StoreRouteRequest{MemberID: "member", Content: envelope.Input.Content}
	original, _, err := store.BeginChatTurn(ctx, scope, chat.ID, key, envelope, request)
	require.NoError(t, err)
	for _, body := range []string{`{}`, `{"version":3}`} {
		require.Error(t, db.Exec("UPDATE ai_workbench.commands SET turn_input=?::jsonb WHERE idempotency_key=?", body, key).Error)
	}
	require.NoError(t, db.Exec(installV1ChatTurnInputCheck).Error)
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape, ADD CONSTRAINT ai_workbench_command_shape "+priorChatTurnCommandShape).Error)
	require.False(t, store.CanChatTurns(ctx))
	oldConstraint := chatTurnInputConstraintOID(t, db)
	oldCommandConstraint := chatTurnConstraintOID(t, db, "ai_workbench_command_shape")
	target := chatTurnTestTarget(t, db)

	planningKey := uuid.NewString()
	_, _, err = store.BeginStoreRoute(ctx, scope, chat.ID, planningKey, aiworkbench.StoreRouteRequest{
		MemberID: "member", Content: "Planned before preparation", InputHash: strings.Repeat("a", 64),
		ModelProfile: []byte(`{"version":"fixture"}`), ModelTimeout: time.Minute,
	})
	require.NoError(t, err)
	// The prior shape did not reserve this marker for direct content. A
	// synthetic planning command with the marker must abort both upgrades.
	var originalScope string
	require.NoError(t, db.Raw("SELECT work_scope::text FROM ai_workbench.commands WHERE idempotency_key=?", planningKey).Scan(&originalScope).Error)
	require.NotEmpty(t, originalScope)
	var incompatibleScope string
	require.NoError(t, db.Raw(`UPDATE ai_workbench.commands SET work_scope= '{"direct_content_version":"saved-product-content-v1"}'::jsonb
		WHERE idempotency_key=? RETURNING work_scope::text`, planningKey).Scan(&incompatibleScope).Error)
	require.JSONEq(t, `{"direct_content_version":"saved-product-content-v1"}`, incompatibleScope)
	var state interface{ SQLState() string }
	require.ErrorAs(t, InstallChatTurnSchema(ctx, db, "ai_workbench_runtime", target), &state)
	require.Equal(t, "23514", state.SQLState())
	require.Equal(t, oldConstraint, chatTurnInputConstraintOID(t, db))
	require.Equal(t, oldCommandConstraint, chatTurnConstraintOID(t, db, "ai_workbench_command_shape"))
	var retainedScope string
	require.NoError(t, db.Raw("SELECT work_scope::text FROM ai_workbench.commands WHERE idempotency_key=?", planningKey).Scan(&retainedScope).Error)
	require.Equal(t, incompatibleScope, retainedScope)
	require.NoError(t, db.Exec("UPDATE ai_workbench.commands SET work_scope=?::jsonb WHERE idempotency_key=?", originalScope, planningKey).Error)

	var originalWire string
	require.NoError(t, db.Raw("SELECT turn_input::text FROM ai_workbench.commands WHERE idempotency_key=?", key).Scan(&originalWire).Error)
	messages, _, err := store.ListMessagesPage(ctx, scope, chat.ID, 0, 50)
	require.NoError(t, err)

	// Concurrent approved owner calls collapse to one upgrade.
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- InstallChatTurnSchema(ctx, db, "ai_workbench_runtime", target) }()
	}
	for range 2 {
		require.NoError(t, <-results)
	}
	require.True(t, store.CanChatTurns(ctx))
	require.True(t, store.CanPrepareDirectContent(ctx), "a single preparation advances both recognized old checks")
	newConstraint := chatTurnInputConstraintOID(t, db)
	commandConstraint := chatTurnConstraintOID(t, db, "ai_workbench_command_shape")
	require.NotEqual(t, oldConstraint, newConstraint)
	require.NoError(t, InstallChatTurnSchema(ctx, db, "ai_workbench_runtime", target))
	require.Equal(t, newConstraint, chatTurnInputConstraintOID(t, db), "a current installation must not replace the constraint")
	require.Equal(t, commandConstraint, chatTurnConstraintOID(t, db, "ai_workbench_command_shape"))
	var currentWire string
	require.NoError(t, db.Raw("SELECT turn_input::text FROM ai_workbench.commands WHERE idempotency_key=?", key).Scan(&currentWire).Error)
	require.Equal(t, originalWire, currentWire)
	var sqlNull bool
	require.NoError(t, db.Raw("SELECT turn_input IS NULL FROM ai_workbench.commands WHERE idempotency_key=?", createKey).Scan(&sqlNull).Error)
	require.True(t, sqlNull, "existing non-turn commands keep SQL NULL")
	currentMessages, _, err := store.ListMessagesPage(ctx, scope, chat.ID, 0, 50)
	require.NoError(t, err)
	require.Equal(t, messages, currentMessages)
	restored, replay, err := store.ReplayChatTurn(ctx, scope, chat.ID, key, "member", envelope.Input)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, original, restored)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE ai_workbench_runtime").Error; err != nil {
			return err
		}
		envelope.Version = aiworkbench.ChatTurnSharedBudgetVersion
		envelope.TaskBudget = aicapability.TextTaskBudget{Tokens: 3000, ModelCalls: 1}
		command, _, err := (&Store{db: tx}).BeginChatTurn(ctx, scope, chat.ID, uuid.NewString(), envelope, request)
		require.NoError(t, err)
		require.Equal(t, envelope, command.Envelope)
		return nil
	}))
}

func TestChatTurnSchemaUpgradeRefusesUnapprovedOrDriftingTargets(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime NOLOGIN").Error)
	require.NoError(t, GrantRuntime(db, role))
	target := chatTurnTestTarget(t, db)
	require.NoError(t, db.Exec(installV1ChatTurnInputCheck).Error)
	original := chatTurnInputConstraintOID(t, db)
	// Name, server address, and server port are checked independently.
	for _, wrong := range []ChatTurnTarget{
		{Database: target.Database + "_other", Address: target.Address, Port: target.Port},
		{Database: target.Database, Address: "192.0.2.1", Port: target.Port},
		{Database: target.Database, Address: target.Address, Port: target.Port - 1},
	} {
		require.ErrorIs(t, InstallChatTurnSchema(ctx, db, role, wrong), aiworkbench.ErrInvalid)
		require.Equal(t, original, chatTurnInputConstraintOID(t, db))
	}
	require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE ai_workbench_runtime").Error)
		return InstallChatTurnSchema(ctx, tx, role, target)
	}), aiworkbench.ErrInvalid)

	for _, tc := range []struct {
		name, change string
		failure      error
	}{
		{"extra input check", `ALTER TABLE ai_workbench.commands ADD CONSTRAINT another_turn_check CHECK (turn_input IS NULL OR turn_input->>'version'='1')`, aiworkbench.ErrUnavailable},
		{"additional work scope check blocks direct content", `ALTER TABLE ai_workbench.commands ADD CONSTRAINT extra_scope_check CHECK (work_scope->'direct_content_version' IS NULL)`, aiworkbench.ErrUnavailable},
		{"modified work scope check blocks direct content", `ALTER TABLE ai_workbench.commands DROP CONSTRAINT commands_work_scope_check, ADD CONSTRAINT commands_work_scope_check CHECK (work_scope->'direct_content_version' IS NULL)`, aiworkbench.ErrUnavailable},
		{"additional invocation check blocks direct content", `ALTER TABLE ai_workbench.commands ADD CONSTRAINT extra_invocation_check CHECK (operation <> 'chat_message_plan' OR planner_invocation_id IS NOT NULL)`, aiworkbench.ErrUnavailable},
		{"unexpected commands trigger", `CREATE FUNCTION ai_workbench.reject_new_turn() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN RAISE EXCEPTION 'unexpected commands trigger'; END $$;
			CREATE TRIGGER reject_new_turn BEFORE INSERT ON ai_workbench.commands FOR EACH ROW EXECUTE FUNCTION ai_workbench.reject_new_turn()`, aiworkbench.ErrUnavailable},
		{"altered input check", `ALTER TABLE ai_workbench.commands DROP CONSTRAINT commands_turn_input_check, ADD CONSTRAINT commands_turn_input_check CHECK (true)`, aiworkbench.ErrUnavailable},
		{"altered command check", `ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape, ADD CONSTRAINT ai_workbench_command_shape CHECK (true)`, aiworkbench.ErrUnavailable},
		{"unvalidated command check", `ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape, ADD CONSTRAINT ai_workbench_command_shape ` + priorChatTurnCommandShape + " NOT VALID", aiworkbench.ErrUnavailable},
		{"missing original tool uniqueness", `DO $$ DECLARE constraint_name text; BEGIN
			SELECT conname INTO STRICT constraint_name FROM pg_constraint
				WHERE conrelid='ai_workbench.commands'::regclass AND pg_get_constraintdef(oid)='UNIQUE (organization_id, actor_id, conversation_id, tool_key)';
			EXECUTE format('ALTER TABLE ai_workbench.commands DROP CONSTRAINT %I', constraint_name); END $$`, aiworkbench.ErrUnavailable},
		{"cross-owner read grant", `CREATE TABLE public.other_owner_records (id int); GRANT SELECT ON public.other_owner_records TO ai_workbench_runtime`, aiworkbench.ErrInvalid},
		{"unexpected write grant", `GRANT UPDATE(turn_input) ON ai_workbench.commands TO ai_workbench_runtime`, aiworkbench.ErrInvalid},
		{"unsafe runtime role", `ALTER ROLE ai_workbench_runtime CREATEDB`, aiworkbench.ErrInvalid},
		{"wrong runtime membership", `CREATE ROLE chat_turn_extra NOLOGIN; GRANT chat_turn_extra TO ai_workbench_runtime`, aiworkbench.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
				require.NoError(t, tx.Exec(tc.change).Error)
				return InstallChatTurnSchema(ctx, tx, role, target)
			}), tc.failure)
			require.Equal(t, original, chatTurnInputConstraintOID(t, db))
		})
	}

	t.Run("commands lock timeout rolls back", func(t *testing.T) {
		locker := db.Begin()
		require.NoError(t, locker.Error)
		defer locker.Rollback()
		require.NoError(t, locker.Exec("LOCK TABLE ai_workbench.commands IN ACCESS SHARE MODE").Error)
		var state interface{ SQLState() string }
		err := InstallChatTurnSchema(ctx, db, role, target)
		require.ErrorAs(t, err, &state)
		require.Equal(t, "55P03", state.SQLState())
		require.Equal(t, original, chatTurnInputConstraintOID(t, db))
	})
	require.NoError(t, InstallChatTurnSchema(ctx, db, role, target))
	require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE ai_workbench_runtime").Error)
		return InstallChatTurnSchema(ctx, tx, role, target)
	}), aiworkbench.ErrInvalid, "the runtime role cannot verify a current layout through the owner operation")
}

func TestChatTurnSchemaUpgradeValidatesAllExistingRows(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime NOLOGIN").Error)
	require.NoError(t, GrantRuntime(db, role))
	target := chatTurnTestTarget(t, db)
	store, err := New(db)
	require.NoError(t, err)
	key := uuid.NewString()
	_, _, err = store.CreateScoped(ctx, aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}, key, aiworkbench.CreateInput{MemberID: "member"},
		&aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	require.NoError(t, db.Exec(installV1ChatTurnInputCheck).Error)
	original := chatTurnInputConstraintOID(t, db)
	for _, invalid := range []string{`{}`, `{"version": null}`} {
		require.NoError(t, db.Exec("UPDATE ai_workbench.commands SET turn_input=?::jsonb WHERE idempotency_key=?", invalid, key).Error,
			"the original CHECK allowed an unknown result")
		var state interface{ SQLState() string }
		err := InstallChatTurnSchema(ctx, db, role, target)
		require.ErrorAs(t, err, &state)
		require.Equal(t, "23514", state.SQLState())
		require.Equal(t, original, chatTurnInputConstraintOID(t, db))
		var retained string
		require.NoError(t, db.Raw("SELECT turn_input::text FROM ai_workbench.commands WHERE idempotency_key=?", key).Scan(&retained).Error)
		require.JSONEq(t, invalid, retained)
	}
	require.NoError(t, db.Exec("UPDATE ai_workbench.commands SET turn_input=NULL WHERE idempotency_key=?", key).Error)
	require.NoError(t, InstallChatTurnSchema(ctx, db, role, target))
	require.True(t, store.CanChatTurns(ctx))
}

func TestChatTurnReplayDuringInitialLookup(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	ref := &aiworkbench.ChatSkillReference{Version: 2, Digest: strings.Repeat("a", 64)}
	snapshot, err := json.Marshal(aiworkbench.TitleSkillDraft{Name: "title", DisplayName: "Title", Description: "Title rules", Instructions: "保留型号"})
	require.NoError(t, err)
	input := aiworkbench.ChatTurnInput{Content: "更新标题技能", Skill: ref,
		Revision: &aiworkbench.ChatTurnRevision{Root: uuid.NewString(), BaseRevision: uuid.NewString(), Snapshot: snapshot}}
	envelope := aiworkbench.ChatTurnEnvelope{Version: 1, Input: input, Creator: ref, GeneralScope: true}

	// Pause only this reader after PostgreSQL has returned an empty command
	// lookup. The writer must finish committing before replay can classify it.
	type afterMiss struct{}
	require.NoError(t, store.db.Callback().Query().After("gorm:query").Register("test:chat-turn-key-miss", func(tx *gorm.DB) {
		wait, ok := tx.Statement.Context.Value(afterMiss{}).(func())
		if _, command := tx.Statement.Dest.(*commandRow); ok && command && errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			wait()
		}
	}))
	for _, name := range []string{"identical", "changed_content", "changed_skill", "changed_snapshot"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			conversation, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member"}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
			require.NoError(t, err)
			key := uuid.NewString()
			request := input
			switch name {
			case "changed_content":
				request.Content = "修改标题技能"
			case "changed_skill":
				request.Skill = &aiworkbench.ChatSkillReference{Version: 2, Digest: strings.Repeat("b", 64)}
			case "changed_snapshot":
				revision := *request.Revision
				revision.Snapshot = json.RawMessage(strings.ReplaceAll(string(snapshot), "Title rules", "Other rules"))
				request.Revision = &revision
			}
			missed, committed := make(chan struct{}), make(chan struct{})
			reader := context.WithValue(ctx, afterMiss{}, sync.OnceFunc(func() {
				close(missed)
				select {
				case <-committed:
				case <-ctx.Done():
				}
			}))
			type result struct {
				command aiworkbench.ChatTurnCommand
				replay  bool
				err     error
			}
			done := make(chan result, 1)
			go func() {
				command, replay, err := store.ReplayChatTurn(reader, scope, conversation.ID, key, "member", request)
				done <- result{command, replay, err}
			}()
			select {
			case <-missed:
			case got := <-done:
				t.Fatalf("replay finished before the initial miss: %v", got.err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			winner, replay, err := store.BeginChatTurn(ctx, scope, conversation.ID, key, envelope, aiworkbench.StoreRouteRequest{MemberID: "member", Content: input.Content})
			close(committed)
			require.NoError(t, err)
			require.False(t, replay)
			got := <-done
			if name == "identical" {
				require.NoError(t, got.err)
				require.True(t, got.replay)
				require.Equal(t, winner, got.command)
			} else {
				require.ErrorIs(t, got.err, aiworkbench.ErrIdempotencyConflict)
				require.False(t, got.replay)
				require.Zero(t, got.command)
			}
			current, err := store.ReadChatTurn(ctx, scope, conversation.ID, key, "member")
			require.NoError(t, err)
			require.Equal(t, winner, current)
			require.Empty(t, current.Route.InvocationID)
			require.Equal(t, "PENDING", current.ToolState)
			require.Empty(t, current.ToolKey)
			messages, err := store.ListMessages(ctx, scope, conversation.ID, 50)
			require.NoError(t, err)
			require.Len(t, messages, 2)
			require.Equal(t, aiworkbench.AuthorUser, messages[0].Author)
			require.Equal(t, winner.Route.UserMessageID, messages[0].ID)
			require.Equal(t, aiworkbench.AuthorAssistant, messages[1].Author)
		})
	}
}

func TestChatTurnManualBindingIsAtomicScopedAndExpiresOnlyBeforeBinding(t *testing.T) {
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	ctx := context.Background()
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	conversation, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member"}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	ref := &aiworkbench.ChatSkillReference{Version: 2, Digest: strings.Repeat("a", 64)}
	envelope := aiworkbench.ChatTurnEnvelope{Version: 1, Input: aiworkbench.ChatTurnInput{Content: "创建一个保留型号的标题技能", Skill: ref}, Creator: ref, GeneralScope: true,
		Authoring: &aiworkbench.ChatTurnAuthoringBinding{ProfileDigest: strings.Repeat("d", 64), BillingMode: aicapability.ModelUsageOnly}}
	key := uuid.NewString()
	command, _, err := store.BeginChatTurn(ctx, scope, conversation.ID, key, envelope, aiworkbench.StoreRouteRequest{MemberID: "member", Content: envelope.Input.Content})
	require.NoError(t, err)
	require.Equal(t, "COMPLETE", command.Route.State, "manual selection completes routing without a model")
	require.Empty(t, command.Route.InvocationID)
	require.Equal(t, "PENDING", command.ToolState)
	_, _, err = store.ReplayChatTurn(ctx, scope, conversation.ID, key, "other-member", envelope.Input)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	changed := envelope.Input
	changed.Skill = &aiworkbench.ChatSkillReference{Version: 2, Digest: strings.Repeat("b", 64)}
	_, _, err = store.ReplayChatTurn(ctx, scope, conversation.ID, key, "member", changed)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	candidate := func() AuthoringDraft {
		id, e := uuid.NewV7()
		require.NoError(t, e)
		deadline := time.Now().UTC().Add(time.Minute)
		return AuthoringDraft{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, ConversationID: conversation.ID, Key: id.String(), MemberID: "member", Requirement: envelope.Input.Content, SkillVersion: 2, SkillDigest: ref.Digest, InputHash: strings.Repeat("c", 64), ProfileDigest: envelope.Authoring.ProfileDigest, InvocationID: strings.ReplaceAll(id.String(), "-", "") + strings.ReplaceAll(id.String(), "-", ""), ExpiresAt: time.Now().UTC().Add(4 * time.Minute), Deadline: &deadline, FormatVersion: 2}
	}
	switched := candidate()
	switched.ProfileDigest = strings.Repeat("e", 64)
	_, err = store.BindChatTurnAuthoring(ctx, command, switched)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid, "a child cannot switch the originally selected route")
	charged := candidate()
	charged.MaximumPoints = 1000
	_, err = store.BindChatTurnAuthoring(ctx, command, charged)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid, "a child cannot charge points for the frozen owned route")
	first, second := candidate(), candidate()
	results := make(chan aiworkbench.ChatTurnCommand, 2)
	errors := make(chan error, 2)
	var wg sync.WaitGroup
	for _, child := range []AuthoringDraft{first, second} {
		wg.Add(1)
		go func(row AuthoringDraft) {
			defer wg.Done()
			result, e := store.BindChatTurnAuthoring(ctx, command, row)
			results <- result
			errors <- e
		}(child)
	}
	wg.Wait()
	close(results)
	close(errors)
	for e := range errors {
		require.NoError(t, e)
	}
	var childKey string
	for result := range results {
		require.Equal(t, "BOUND", result.ToolState)
		if childKey != "" {
			require.Equal(t, childKey, result.ToolKey)
		}
		childKey = result.ToolKey
	}
	var count int64
	require.NoError(t, db.Model(&AuthoringDraft{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	history, _, err := store.ListMessagesPage(ctx, scope, conversation.ID, 0, 50)
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, "AGENT_SKILL_REF", history[1].Kind)
	require.Equal(t, key, history[1].TurnKey)
	read, err := store.ReadChatTurn(ctx, scope, conversation.ID, key, "member")
	require.NoError(t, err)
	require.Equal(t, childKey, read.ToolKey)
	_, err = store.ReadChatTurn(ctx, aiworkbench.Scope{OrganizationID: "other", ActorID: scope.ActorID}, conversation.ID, key, "member")
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	// Moving the database-clock fence cannot turn an already bound child absent.
	require.NoError(t, db.Exec(`UPDATE ai_workbench.commands SET created_at=clock_timestamp()-interval '6 minutes' WHERE idempotency_key=?`, key).Error)
	read, err = store.BindChatTurnAuthoring(ctx, command, candidate())
	require.NoError(t, err)
	require.Equal(t, childKey, read.ToolKey)
	expiredKey := uuid.NewString()
	expired, _, err := store.BeginChatTurn(ctx, scope, conversation.ID, expiredKey, envelope, aiworkbench.StoreRouteRequest{MemberID: "member", Content: envelope.Input.Content})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`UPDATE ai_workbench.commands SET created_at=clock_timestamp()-interval '6 minutes' WHERE idempotency_key=?`, expiredKey).Error)
	expired, err = store.BindChatTurnAuthoring(ctx, expired, candidate())
	require.NoError(t, err)
	require.Equal(t, "NOT_STARTED", expired.ToolState)
	require.Empty(t, expired.ToolKey)
	require.NoError(t, db.Model(&AuthoringDraft{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	raw, _ := json.Marshal(read.Envelope.Input)
	require.Contains(t, string(raw), envelope.Input.Content)

	legacy := envelope
	legacy.Authoring = nil
	legacyKey := uuid.NewString()
	unbound, _, err := store.BeginChatTurn(ctx, scope, conversation.ID, legacyKey, legacy, aiworkbench.StoreRouteRequest{MemberID: "member", Content: legacy.Input.Content})
	require.NoError(t, err)
	_, err = store.BindChatTurnAuthoring(ctx, unbound, charged)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid, "a legacy parent without a frozen route cannot start a new paid child")
	read, err = store.ReadChatTurn(ctx, scope, conversation.ID, legacyKey, "member")
	require.NoError(t, err)
	require.Empty(t, read.ToolKey)
}

func TestChatTurnRevisionReplaysTheOriginalSnapshotFromPostgreSQL(t *testing.T) {
	ctx := context.Background()
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	conversation, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member"}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	ref := &aiworkbench.ChatSkillReference{Version: 2, Digest: strings.Repeat("a", 64)}
	draft := aiworkbench.TitleSkillDraft{
		Name: "title", DisplayName: "Title", Description: "Title rules",
		Instructions: strings.Repeat("中", 16384),
		Script:       &aiworkbench.TitleSkillScript{Description: "Format title"},
	}
	raw, err := json.Marshal(draft)
	require.NoError(t, err)
	draft.Script.Source = strings.Repeat("a", 65536-len(raw))
	raw, err = json.Marshal(draft)
	require.NoError(t, err)
	require.Len(t, raw, 65536)
	input := aiworkbench.ChatTurnInput{
		Content: "保留型号",
		Skill:   ref,
		Revision: &aiworkbench.ChatTurnRevision{
			Root:         uuid.NewString(),
			BaseRevision: uuid.NewString(),
			Snapshot:     raw,
		},
	}
	key := uuid.NewString()
	envelope := aiworkbench.ChatTurnEnvelope{Version: 1, Input: input, Creator: ref, GeneralScope: true}
	command, _, err := store.BeginChatTurn(ctx, scope, conversation.ID, key, envelope, aiworkbench.StoreRouteRequest{MemberID: "member", Content: input.Content})
	var storedSize int
	require.NoError(t, db.Raw("SELECT octet_length((turn_input->'input'->'revision'->'snapshot')::text) FROM ai_workbench.commands WHERE idempotency_key=?", key).Scan(&storedSize).Error)
	require.Greater(t, storedSize, 65536, "JSONB rendering adds whitespace to a valid snapshot")
	require.NoError(t, err)
	require.Equal(t, input.Revision.Snapshot, command.Envelope.Input.Revision.Snapshot)
	require.Equal(t, "PENDING", command.ToolState)
	replayed, found, err := store.ReplayChatTurn(ctx, scope, conversation.ID, key, "member", input)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, command.Route.Fingerprint, replayed.Route.Fingerprint)
	changed := *input.Revision
	changed.Snapshot = json.RawMessage(strings.ReplaceAll(string(changed.Snapshot), "Title rules", "Other rules"))
	input.Revision = &changed
	_, _, err = store.ReplayChatTurn(ctx, scope, conversation.ID, key, "member", input)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
}

func TestChatTurnRequiresCompleteMessageChecks(t *testing.T) {
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	ready := func() bool { return store.CanChatTurns(t.Context()) }
	require.True(t, ready(), "the current intake-aware schema must admit ordinary Chat")
	replace := func(name, definition string) {
		t.Helper()
		require.NoError(t, db.Exec("ALTER TABLE ai_workbench.messages DROP CONSTRAINT "+name+", ADD CONSTRAINT "+name+" "+definition).Error)
	}
	const kind = "messages_message_kind_check"
	const presentation = "ai_workbench_message_presentation"
	replace(kind, oldIntakeKindCheck)
	require.False(t, ready(), "mixed message checks")
	replace(presentation, oldIntakePresentation)
	require.True(t, ready(), "the retained Chat contract must remain usable")
	replace(kind, intakeKindCheck)
	require.False(t, ready(), "partial intake change")
	replace(presentation, "CHECK (true)")
	require.False(t, ready(), "weak presentation")
	replace(presentation, intakePresentation+" NOT VALID")
	require.False(t, ready(), "unvalidated presentation")
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.messages VALIDATE CONSTRAINT ai_workbench_message_presentation").Error)
	require.True(t, ready())
}
