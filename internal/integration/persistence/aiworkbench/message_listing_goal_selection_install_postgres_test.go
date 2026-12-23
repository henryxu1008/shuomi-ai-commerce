//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestInstallMessageListingGoalSelectionsRetainedDatabase(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	const table = "ai_workbench.message_listing_goal_selections"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN").Error)
	require.NoError(t, GrantRuntime(db, role))
	target := chatTurnTestTarget(t, db)
	asRuntime := func(f func(*gorm.DB) error) error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL ROLE " + role).Error; err != nil {
				return err
			}
			return f(tx)
		})
	}
	ready := func(tx *gorm.DB) error { return VerifyMessageListingGoalSelections(ctx, tx) }
	install := func() error { return InstallMessageListingGoalSelections(ctx, db, role, target) }
	require.NoError(t, asRuntime(ready), "fresh installation")
	require.Error(t, ready(db), "an owner connection is not a serving login")

	require.NoError(t, db.Exec("DROP TABLE "+table).Error)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	owner, err := New(db)
	require.NoError(t, err)
	chat, _, err := owner.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	newMessage := func(seq uint64) string {
		id := uuid.NewString()
		require.NoError(t, db.Create(&messageRow{ID: id, OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID, ConversationID: chat.ID, Sequence: seq, AuthorKind: "USER", Kind: "TEXT", Content: "synthetic product goal"}).Error)
		return id
	}
	historical, first, second := newMessage(1), newMessage(2), newMessage(3)
	selection := aiworkbench.MessageListingSelection{ItemID: uuid.NewString(), ItemVersion: 1, StoreID: uuid.NewString(), StoreVersion: 1}
	require.Error(t, asRuntime(ready))
	require.NoError(t, asRuntime(func(tx *gorm.DB) error {
		require.NoError(t, VerifyMessageListings(ctx, tx))
		runtime, err := New(tx)
		require.NoError(t, err)
		_, created, err := runtime.BindMessageListing(ctx, scope, chat.ID, historical, "member", uuid.NewString(), selection)
		require.True(t, created)
		return err
	}))
	require.Error(t, InstallMessageListingGoalSelections(ctx, db, "postgres", target))
	for _, wrong := range []ChatTurnTarget{{Database: "not_fixture", Address: target.Address, Port: target.Port}, {Database: target.Database, Address: "192.0.2.1", Port: target.Port}, {Database: target.Database, Address: target.Address, Port: 1}} {
		require.Error(t, InstallMessageListingGoalSelections(ctx, db, role, wrong))
	}
	require.False(t, db.Migrator().HasTable(table))
	require.NoError(t, db.Exec("CREATE TABLE "+table+" (message_id uuid PRIMARY KEY)").Error)
	require.Error(t, install(), "a partial installation must not be repaired")
	require.NoError(t, db.Exec("DROP TABLE "+table).Error)
	require.NoError(t, install())
	require.NoError(t, install())
	require.NoError(t, asRuntime(ready))
	var count int64
	require.NoError(t, db.Table(table).Count(&count).Error)
	require.Zero(t, count, "no backfill")
	require.NoError(t, asRuntime(func(tx *gorm.DB) error {
		runtime, err := New(tx)
		require.NoError(t, err)
		rows, err := runtime.MessageListingsPage(ctx, scope, chat.ID, "member", []string{historical})
		require.Len(t, rows, 1)
		require.Equal(t, selection, rows[historical].Selection)
		return err
	}))
	insert := func(id, org, actor, chatID, member, key string) error {
		return asRuntime(func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO "+table+"(message_id,organization_id,owner_user_id,conversation_id,member_id,item_id,store_id,request_key) VALUES(?,?,?,?,?,?,?,?)", id, org, actor, chatID, member, selection.ItemID, selection.StoreID, key).Error
		})
	}
	key := uuid.NewString()
	require.NoError(t, insert(first, scope.OrganizationID, scope.ActorID, chat.ID, "member", key))
	require.Error(t, insert(first, scope.OrganizationID, scope.ActorID, chat.ID, "member", uuid.NewString()))
	require.Error(t, insert(second, scope.OrganizationID, scope.ActorID, chat.ID, "member", key))
	require.Error(t, insert(second, "other", scope.ActorID, chat.ID, "member", uuid.NewString()))
	require.Error(t, insert(second, scope.OrganizationID, "other", chat.ID, "member", uuid.NewString()))
	require.Error(t, insert(second, scope.OrganizationID, scope.ActorID, uuid.NewString(), "member", uuid.NewString()))
	require.Error(t, insert(second, scope.OrganizationID, scope.ActorID, chat.ID, "", uuid.NewString()))
	for _, sql := range []string{"UPDATE " + table + " SET member_id='other'", "DELETE FROM " + table, "UPDATE ai_workbench.message_listing_bindings SET member_id='other'", "UPDATE ai_workbench.messages SET content='changed'"} {
		require.Error(t, asRuntime(func(tx *gorm.DB) error { return tx.Exec(sql).Error }))
	}
	require.NoError(t, db.Table(table).Count(&count).Error)
	require.EqualValues(t, 1, count)
	for _, pair := range [][2]string{
		{"GRANT UPDATE (member_id) ON " + table + " TO " + role, "REVOKE UPDATE (member_id) ON " + table + " FROM " + role},
		{"GRANT SELECT ON " + table + " TO PUBLIC", "REVOKE SELECT ON " + table + " FROM PUBLIC"},
		{"REVOKE INSERT ON " + table + " FROM " + role, "GRANT INSERT ON " + table + " TO " + role},
		{"ALTER TABLE " + table + " ADD CONSTRAINT unexpected CHECK(true)", "ALTER TABLE " + table + " DROP CONSTRAINT unexpected"},
	} {
		require.NoError(t, db.Exec(pair[0]).Error)
		require.Error(t, install())
		require.Error(t, asRuntime(ready))
		require.NoError(t, asRuntime(func(tx *gorm.DB) error { return VerifyMessageListings(ctx, tx) }))
		require.NoError(t, db.Exec(pair[1]).Error)
	}
	require.NoError(t, db.Exec("CREATE ROLE fixture_other_owner").Error)
	require.NoError(t, db.Exec("ALTER TABLE "+table+" OWNER TO fixture_other_owner").Error)
	require.Error(t, install(), "do not adopt a differently owned table")
	require.Error(t, asRuntime(ready))
}
