//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRetainedOwnDraftInstallerTargetsOnlyExpectedDatabaseAndRejectsDrift(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN").Error)
	require.NoError(t, db.Exec("DROP TABLE "+draftTable).Error)
	require.NoError(t, GrantRuntime(db, role))
	target := chatTurnTestTarget(t, db)
	wrong := target
	wrong.Database = "different"
	require.Error(t, PrepareOwnDrafts(ctx, db, role, wrong))
	require.False(t, db.Migrator().HasTable(draftTable))
	require.NoError(t, PrepareOwnDrafts(ctx, db, role, target))
	var oid int64
	require.NoError(t, db.Raw("SELECT to_regclass(?)::oid", draftTable).Scan(&oid).Error)
	require.NoError(t, PrepareOwnDrafts(ctx, db, role, target))
	var after int64
	require.NoError(t, db.Raw("SELECT to_regclass(?)::oid", draftTable).Scan(&after).Error)
	require.Equal(t, oid, after)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE "+role).Error)
		return VerifyOwnDrafts(ctx, tx)
	}))
	require.NoError(t, db.Exec("GRANT UPDATE ON "+draftTable+" TO "+role).Error)
	require.Error(t, PrepareOwnDrafts(ctx, db, role, target))
	require.NoError(t, db.Exec("REVOKE UPDATE ON "+draftTable+" FROM "+role).Error)
	require.NoError(t, db.Exec("DROP INDEX ai_workbench.own_product_intake_one_claim").Error)
	require.Error(t, PrepareOwnDrafts(ctx, db, role, target))
	require.False(t, db.Migrator().HasIndex(draftTable, "own_product_intake_one_claim"))
}

func TestOwnDraftSerializedWithClaimsAndFreeze(t *testing.T) {
	ctx := context.Background()
	db := workbenchDB(t)
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	require.NoError(t, GrantRuntime(db, "ai_workbench_runtime"))
	var leastPrivilege bool
	require.NoError(t, db.Raw(`SELECT has_table_privilege('ai_workbench_runtime',?, 'SELECT')
 AND has_table_privilege('ai_workbench_runtime',?, 'INSERT')
 AND NOT has_table_privilege('ai_workbench_runtime',?, 'UPDATE, DELETE, TRUNCATE')`, draftTable, draftTable, draftTable).Scan(&leastPrivilege).Error)
	require.True(t, leastPrivilege)
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "user"}
	chat, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	card := OwnDraftCard{Scope: scope, Member: "m", Conversation: chat.ID, Message: uuid.NewString()}
	require.NoError(t, store.OpenOwnIntake(ctx, scope, chat.ID, card.Message))
	hash := strings.Repeat("a", 64)
	first := OwnDraftAction{Key: uuid.NewString(), Kind: "edit", CommandHash: hash, ModelHash: hash, Data: `{"zero":0,"brand":"","removed":["x"]}`}
	rev, created, err := store.AppendOwnDraft(ctx, card, first)
	require.NoError(t, err)
	require.True(t, created)
	require.EqualValues(t, 1, rev.Revision)
	same, created, err := store.AppendOwnDraft(ctx, card, first)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, rev, same)
	bad := first
	bad.Data = "{}"
	_, _, err = store.AppendOwnDraft(ctx, card, bad)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	foreign := card
	foreign.Member = "other"
	_, err = store.OwnDraft(ctx, foreign)
	require.Error(t, err)
	foreign = card
	foreign.Scope.OrganizationID = "other"
	_, err = store.OwnDraft(ctx, foreign)
	require.Error(t, err)
	var owners atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claim := first
			claim.Key = uuid.NewString()
			claim.Expected = 1
			claim.Kind = "claim"
			_, won, _ := store.AppendOwnDraft(ctx, card, claim)
			if won {
				owners.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, owners.Load())
	current, err := store.OwnDraft(ctx, card)
	require.NoError(t, err)
	require.EqualValues(t, 2, current.Revision)
	require.NotEmpty(t, current.Request)
	next := first
	next.Key = uuid.NewString()
	next.Expected = 2
	next.SaveHash = hash
	changed, _, err := store.AppendOwnDraft(ctx, card, next)
	require.NoError(t, err)
	require.Equal(t, current.Request, changed.Request)
	repeat := next
	repeat.Key = uuid.NewString()
	repeat.Kind = "claim"
	repeat.Expected = 3
	_, won, err := store.AppendOwnDraft(ctx, card, repeat)
	require.Error(t, err)
	require.False(t, won)
	other := next
	other.Key, other.Expected, other.ModelHash, other.SaveHash = uuid.NewString(), 3, strings.Repeat("b", 64), ""
	revised, _, err := store.AppendOwnDraft(ctx, card, other)
	require.NoError(t, err)
	require.Empty(t, revised.Request)
	back := next
	back.Key, back.Expected = uuid.NewString(), 4
	restored, _, err := store.AppendOwnDraft(ctx, card, back)
	require.NoError(t, err)
	require.Equal(t, current.Request, restored.Request)
	require.Equal(t, current.ModelRevision, restored.ModelRevision)
	repeat.Expected = 5
	_, won, err = store.AppendOwnDraft(ctx, card, repeat)
	require.Error(t, err)
	require.False(t, won)
	proof := aiworkbench.OwnAnalysis{Protocol: aiworkbench.OwnProposalV2, Material: hash, Previous: current.Request, Run: "old-run", Invocation: "old-invocation", Confirmed: true}
	retry := first
	retry.Expected = 5
	retry.Kind = "claim"
	retry.ModelHash = aiworkbench.OwnAnalysisHash(hash)
	retry.Receipt = proof.Receipt()
	owners.Store(0)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := retry
			r.Key = uuid.NewString()
			_, ok, _ := store.AppendOwnDraft(ctx, card, r)
			if ok {
				owners.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, owners.Load())
	latest, e := store.OwnDraft(ctx, card)
	require.NoError(t, e)
	require.NotEqual(t, current.Request, latest.Request)
	require.Equal(t, &proof, latest.Analysis)
	other.Key, other.Expected = uuid.NewString(), 6
	_, _, err = store.AppendOwnDraft(ctx, card, other)
	require.NoError(t, err)
	back.Key, back.Expected = uuid.NewString(), 7
	last, _, err := store.AppendOwnDraft(ctx, card, back)
	require.NoError(t, err)
	require.Equal(t, latest.Request, last.Request)
	require.Equal(t, latest.ModelHash, last.ModelHash)
	require.Equal(t, latest.ModelRevision, last.ModelRevision)
	require.Equal(t, &proof, last.Analysis)
	restoredAgain, readErr := store.OwnDraft(ctx, card)
	require.NoError(t, readErr)
	require.Equal(t, last, restoredAgain)
	retry.Key, retry.Expected = uuid.NewString(), 8
	_, won, err = store.AppendOwnDraft(ctx, card, retry)
	require.Error(t, err)
	require.False(t, won)
	manual := retry
	manual.ModelHash = aiworkbench.OwnManualRetryHash(last.ModelHash)
	receipt := aiworkbench.OwnAnalysis{Protocol: aiworkbench.OwnProposalV2, Material: hash, Previous: latest.Request, Confirmed: true, ManualRetry: true}
	manual.Receipt = receipt.Receipt()
	owners.Store(0)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := manual
			r.Key = uuid.NewString()
			_, ok, _ := store.AppendOwnDraft(ctx, card, r)
			if ok {
				owners.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, owners.Load())
	history, e := store.OwnDraft(ctx, card)
	require.NoError(t, e)
	require.Equal(t, &receipt, history.Analysis)
	require.NotEqual(t, latest.Request, history.Request)
	currentClaim, err := store.DispatchableOwnDraft(ctx, card)
	require.NoError(t, err)
	require.Equal(t, history, currentClaim)
	archive, restore := true, false
	archived, err := store.SetMetadata(ctx, scope, chat.ID, chat.MetadataRevision, aiworkbench.MetadataChange{Archived: &archive})
	require.NoError(t, err)
	_, err = store.DispatchableOwnDraft(ctx, card)
	require.ErrorIs(t, err, aiworkbench.ErrConversationArchived)
	_, err = store.SetMetadata(ctx, scope, chat.ID, archived.MetadataRevision, aiworkbench.MetadataChange{Archived: &restore})
	require.NoError(t, err)
	other.Key, other.Expected = uuid.NewString(), 9
	_, _, err = store.AppendOwnDraft(ctx, card, other)
	require.NoError(t, err)
	back.Key, back.Expected = uuid.NewString(), 10
	backAgain, _, err := store.AppendOwnDraft(ctx, card, back)
	require.NoError(t, err)
	require.Equal(t, history.Request, backAgain.Request)
	require.Equal(t, history.ModelHash, backAgain.ModelHash)
	require.Equal(t, history.ModelRevision, backAgain.ModelRevision)
	require.Equal(t, &receipt, backAgain.Analysis)
	reloaded, already, err := store.AppendOwnDraft(ctx, card, back)
	require.NoError(t, err)
	require.False(t, already)
	require.Equal(t, backAgain, reloaded)
	manual.Expected, manual.Key = 11, uuid.NewString()
	_, won, err = store.AppendOwnDraft(ctx, card, manual)
	require.Error(t, err)
	require.False(t, won)
	save := OwnIntakeRecord{Key: uuid.NewString(), InputHash: hash, Input: "{}"}
	for _, expected := range []int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10} {
		_, won, err := store.FreezeOwnIntakeRevision(ctx, scope, chat.ID, card.Message, "m", save, expected)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		require.False(t, won)
	}
	_, won, err = store.FreezeOwnIntakeRevision(ctx, scope, chat.ID, card.Message, "m", save, 11)
	require.NoError(t, err)
	require.True(t, won)
	_, err = store.DispatchableOwnDraft(ctx, card)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	recorded, err := store.OwnDraft(ctx, card)
	require.NoError(t, err)
	require.Equal(t, backAgain, recorded)
	_, won, err = store.FreezeOwnIntake(ctx, scope, chat.ID, card.Message, "m", save)
	require.NoError(t, err)
	require.False(t, won)
	next.Expected = 11
	next.Key = uuid.NewString()
	_, _, err = store.AppendOwnDraft(ctx, card, next)
	require.Error(t, err)
}
