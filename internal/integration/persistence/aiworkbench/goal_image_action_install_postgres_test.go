//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGoalImageActionsRetainedSchemaAndScopedReplay(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	const table = "ai_workbench.message_listing_goal_image_actions"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN").Error)
	require.NoError(t, GrantRuntime(db, role))
	target := chatTurnTestTarget(t, db)
	install := func() error { return InstallMessageListingGoalImageActions(ctx, db, role, target) }
	run := func(f func(*gorm.DB) error) error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL ROLE " + role).Error; err != nil {
				return err
			}
			return f(tx)
		})
	}
	verify := func(tx *gorm.DB) error { return VerifyMessageListingGoalImageActions(ctx, tx) }
	owner, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "test-org", ActorID: "test-actor"}
	chat, _, err := owner.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	const member = "test-member"
	createGoal := func(seq uint64) string {
		message := uuid.NewString()
		require.NoError(t, db.Create(&messageRow{ID: message, OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID, ConversationID: chat.ID, Sequence: seq, AuthorKind: "USER", Kind: "TEXT", Content: "Synthetic listing goal"}).Error)
		require.NoError(t, run(func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO "+goalTable+" (message_id,organization_id,owner_user_id,conversation_id,member_id,item_id,store_id,request_key) VALUES (?,?,?,?,?,?,?,?)", message, scope.OrganizationID, scope.ActorID, chat.ID, member, uuid.NewString(), uuid.NewString(), uuid.NewString()).Error
		}))
		return message
	}
	root := createGoal(1)
	prepare := GoalImageAction{Stage: "prepare", RequestKey: uuid.NewString(), Input: `{"b":2,"a":1}`}
	confirm := GoalImageAction{Stage: "confirm", RequestKey: uuid.NewString(), Input: `{"identity":"test"}`}
	approve := GoalImageAction{Stage: "approve", RequestKey: uuid.NewString(), Input: `{"identity":"test"}`}
	claim := func(s aiworkbench.Scope, c, m, mem string, v uint64, input GoalImageAction) (created bool, err error) {
		err = run(func(tx *gorm.DB) error {
			st, e := New(tx)
			if e != nil {
				return e
			}
			created, e = st.ClaimGoalImageAction(ctx, s, c, m, mem, v, input)
			return e
		})
		return
	}
	read := func(s aiworkbench.Scope, c, m, mem string, v uint64, stage string) (out GoalImageAction, found bool, err error) {
		err = run(func(tx *gorm.DB) error {
			st, e := New(tx)
			if e != nil {
				return e
			}
			out, found, e = st.GoalImageAction(ctx, s, c, m, mem, v, stage)
			return e
		})
		return
	}
	_, found, err := read(scope, chat.ID, root, member, 1, "prepare")
	require.NoError(t, err)
	require.False(t, found)
	_, err = claim(scope, chat.ID, root, member, 1, prepare)
	require.Error(t, err)
	require.Error(t, run(verify))
	require.NoError(t, run(func(tx *gorm.DB) error { return VerifyMessageListingGoalSelections(ctx, tx) }))
	badTarget := target
	badTarget.Database = "other_fixture"
	require.Error(t, InstallMessageListingGoalImageActions(ctx, db, role, badTarget))
	require.Error(t, InstallMessageListingGoalImageActions(ctx, db, "postgres", target))
	require.NoError(t, db.Exec("CREATE TABLE "+table+" (message_id uuid NOT NULL PRIMARY KEY)").Error)
	require.Error(t, install())
	require.NoError(t, db.Exec("DROP TABLE "+table).Error)
	require.NoError(t, install())
	require.NoError(t, install())
	require.Error(t, verify(db))
	require.NoError(t, run(verify))
	var count int64
	require.NoError(t, db.Table(table).Count(&count).Error)
	require.Zero(t, count)
	for _, s := range []aiworkbench.Scope{{OrganizationID: "other", ActorID: scope.ActorID}, {OrganizationID: scope.OrganizationID, ActorID: "other"}} {
		_, e := claim(s, chat.ID, root, member, 1, prepare)
		require.Error(t, e)
	}
	_, err = claim(scope, uuid.NewString(), root, member, 1, prepare)
	require.Error(t, err)
	_, err = claim(scope, chat.ID, root, "other", 1, prepare)
	require.Error(t, err)
	_, err = claim(scope, chat.ID, uuid.NewString(), member, 1, prepare)
	require.Error(t, err)
	_, err = claim(scope, chat.ID, root, member, 0, prepare)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	for _, bad := range []GoalImageAction{{"generate", uuid.NewString(), "{}"}, {"prepare", uuid.NewString(), "[]"}, {"approve", "not-uuid", "{}"}} {
		_, e := claim(scope, chat.ID, root, member, 1, bad)
		require.ErrorIs(t, e, aiworkbench.ErrInvalid)
	}
	created, err := claim(scope, chat.ID, root, member, 1, prepare)
	require.NoError(t, err)
	require.True(t, created)
	created, err = claim(scope, chat.ID, root, member, 1, prepare)
	require.NoError(t, err)
	require.False(t, created)
	prior, found, err := read(scope, chat.ID, root, member, 1, "prepare")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, prepare, prior)
	_, found, err = read(scope, chat.ID, root, "other", 1, "prepare")
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = read(scope, chat.ID, root, member, 2, "prepare")
	require.NoError(t, err)
	require.False(t, found)
	changed := prepare
	changed.Input = `{"a":1,"b":2}`
	_, err = claim(scope, chat.ID, root, member, 1, changed)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	changed = prepare
	changed.RequestKey = uuid.NewString()
	_, err = claim(scope, chat.ID, root, member, 1, changed)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	second := createGoal(2)
	_, err = claim(scope, chat.ID, second, member, 1, prepare)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	_, err = claim(scope, chat.ID, root, member, 2, prepare)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	wrongStage := confirm
	wrongStage.RequestKey = prepare.RequestKey
	_, err = claim(scope, chat.ID, root, member, 1, wrongStage)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	for _, invisible := range []struct {
		s aiworkbench.Scope
		c string
	}{
		{aiworkbench.Scope{OrganizationID: "other", ActorID: scope.ActorID}, chat.ID},
		{aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: "other"}, chat.ID},
		{scope, uuid.NewString()},
	} {
		_, seen, e := read(invisible.s, invisible.c, root, member, 1, "prepare")
		require.NoError(t, e)
		require.False(t, seen)
	}
	require.Error(t, run(func(tx *gorm.DB) error {
		return tx.Exec("INSERT INTO "+table+" (message_id,item_version,stage,request_key,input) VALUES(?,1,'prepare',?,'{}')", uuid.NewString(), uuid.NewString()).Error
	}))
	created, err = claim(scope, chat.ID, root, member, 1, confirm)
	require.NoError(t, err)
	require.True(t, created)
	created, err = claim(scope, chat.ID, root, member, 1, approve)
	require.NoError(t, err)
	require.True(t, created)
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			a := prepare
			a.RequestKey = uuid.NewString()
			c, e := claim(scope, chat.ID, second, member, 2, a)
			if e == nil && !c {
				e = errors.New("unexpected replay")
			}
			results <- e
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	wins, conflicts := 0, 0
	for e := range results {
		if e == nil {
			wins++
		} else {
			require.ErrorIs(t, e, aiworkbench.ErrIdempotencyConflict)
			conflicts++
		}
	}
	require.Equal(t, 1, wins)
	require.Equal(t, 1, conflicts)
	require.NoError(t, db.Exec("INSERT INTO ai_workbench.message_listing_bindings (message_id,organization_id,owner_user_id,conversation_id,member_id,request_key,selection) VALUES(?,?,?,?,?,?,?::jsonb)", root, scope.OrganizationID, scope.ActorID, chat.ID, member, uuid.NewString(), "{}").Error)
	_, err = claim(scope, chat.ID, root, member, 1, prepare)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	prior, found, err = read(scope, chat.ID, root, member, 1, "prepare")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, prepare, prior)
	require.NoError(t, db.Exec("UPDATE ai_workbench.conversations SET lifecycle='ARCHIVED' WHERE id=?", chat.ID).Error)
	_, err = claim(scope, chat.ID, second, member, 2, confirm)
	require.ErrorIs(t, err, aiworkbench.ErrConversationArchived)
	require.Error(t, run(func(tx *gorm.DB) error { return tx.Exec("DELETE FROM " + table).Error }))
	require.Error(t, run(func(tx *gorm.DB) error { return tx.Exec("UPDATE " + table + " SET input='{}'").Error }))
	for _, p := range [][2]string{
		{"GRANT UPDATE(input) ON " + table + " TO " + role, "REVOKE UPDATE(input) ON " + table + " FROM " + role},
		{"GRANT SELECT ON " + table + " TO PUBLIC", "REVOKE SELECT ON " + table + " FROM PUBLIC"},
		{"REVOKE INSERT ON " + table + " FROM " + role, "GRANT INSERT ON " + table + " TO " + role},
		{"ALTER TABLE " + table + " DROP CONSTRAINT message_listing_goal_image_actions_request_key_key", "ALTER TABLE " + table + " ADD UNIQUE(request_key)"},
	} {
		require.NoError(t, db.Exec(p[0]).Error)
		require.Error(t, run(verify))
		require.Error(t, install())
		require.NoError(t, db.Exec(p[1]).Error)
	}
	require.NoError(t, db.Exec("REVOKE SELECT ON "+table+" FROM "+role).Error)
	_, _, err = read(scope, chat.ID, root, member, 1, "prepare")
	require.Error(t, err)
	require.NoError(t, run(func(tx *gorm.DB) error { return VerifyMessageListingGoalSelections(ctx, tx) }))
	require.NoError(t, db.Exec("GRANT SELECT ON "+table+" TO "+role).Error)
	require.NoError(t, run(verify))
	require.NoError(t, db.Exec("CREATE ROLE fixture_goal_image_owner").Error)
	require.NoError(t, db.Exec("ALTER TABLE "+table+" OWNER TO fixture_goal_image_owner").Error)
	require.Error(t, install())
	require.Error(t, run(verify))
}
