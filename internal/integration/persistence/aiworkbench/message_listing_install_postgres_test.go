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

func TestInstallMessageListingsPreservesRetainedWorkbench(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	const bindings = "ai_workbench.message_listing_bindings"
	const stages = "ai_workbench.message_listing_stages"

	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN").Error)
	require.NoError(t, GrantRuntime(db, role))
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	createKey := uuid.NewString()
	chat, _, err := store.Create(ctx, scope, createKey, aiworkbench.CreateInput{})
	require.NoError(t, err)
	message := messageRow{
		ID: uuid.NewString(), OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
		ConversationID: chat.ID, Sequence: 1, AuthorKind: "USER", Content: "请核对这件商品", Kind: "TEXT",
	}
	require.NoError(t, db.Create(&message).Error)

	target := chatTurnTestTarget(t, db)
	require.NoError(t, db.Exec("DROP TABLE "+stages).Error)
	require.Error(t, InstallMessageListings(ctx, db, role, target))
	require.True(t, db.Migrator().HasTable(bindings))
	require.False(t, db.Migrator().HasTable(stages))
	require.NoError(t, db.Exec("DROP TABLE "+bindings).Error)

	wrong := target
	wrong.Database = "wrong_database"
	require.Error(t, InstallMessageListings(ctx, db, role, wrong))
	require.False(t, db.Migrator().HasTable(bindings))
	require.False(t, db.Migrator().HasTable(stages))

	// The second CREATE TABLE collides with this enum name. The first must roll back.
	require.NoError(t, db.Exec("CREATE TYPE ai_workbench.message_listing_stages AS ENUM ('fixture')").Error)
	require.Error(t, InstallMessageListings(ctx, db, role, target))
	require.False(t, db.Migrator().HasTable(bindings))
	require.False(t, db.Migrator().HasTable(stages))
	require.NoError(t, db.Exec("DROP TYPE ai_workbench.message_listing_stages").Error)

	require.NoError(t, InstallMessageListings(ctx, db, role, target))
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE "+role).Error)
		require.NoError(t, VerifyMessageListings(ctx, tx))
		runtime, err := New(tx)
		require.NoError(t, err)
		original, found, err := runtime.ReplayCreate(ctx, scope, createKey, aiworkbench.CreateInput{})
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, chat.ID, original.ID)
		selection := aiworkbench.MessageListingSelection{ItemID: uuid.NewString(), ItemVersion: 1, StoreID: uuid.NewString(), StoreVersion: 1}
		_, created, err := runtime.BindMessageListing(ctx, scope, chat.ID, message.ID, "member-a", uuid.NewString(), selection)
		require.NoError(t, err)
		require.True(t, created)
		return nil
	}))

	require.NoError(t, InstallMessageListings(ctx, db, role, target))
	var count int64
	require.NoError(t, db.Table(bindings).Where("message_id = ?", message.ID).Count(&count).Error)
	require.EqualValues(t, 1, count)

	require.NoError(t, db.Exec("GRANT SELECT ON "+stages+" TO PUBLIC").Error)
	require.Error(t, InstallMessageListings(ctx, db, role, target))
	require.NoError(t, db.Exec("REVOKE SELECT ON "+stages+" FROM PUBLIC").Error)
	require.NoError(t, db.Exec("CREATE COLLATION ai_workbench.fixture_member_case_fold (provider=icu, locale='und-u-ks-level2', deterministic=false)").Error)
	require.NoError(t, db.Exec("ALTER TABLE "+bindings+" ALTER COLUMN member_id TYPE text COLLATE ai_workbench.fixture_member_case_fold").Error)
	var foldedIdentityMatches bool
	require.NoError(t, db.Raw("SELECT count(*)=1 FROM "+bindings+" WHERE member_id='MEMBER-A'").Scan(&foldedIdentityMatches).Error)
	require.True(t, foldedIdentityMatches)
	require.Error(t, InstallMessageListings(ctx, db, role, target), "member identity must retain its original equality")
	require.NoError(t, db.Exec("ALTER TABLE "+bindings+" ALTER COLUMN member_id TYPE text COLLATE pg_catalog.\"default\"").Error)
	require.NoError(t, db.Exec("ALTER TABLE "+stages+" ADD CONSTRAINT drift_check CHECK (true)").Error)
	require.Error(t, InstallMessageListings(ctx, db, role, target))
	require.NoError(t, db.Exec("ALTER TABLE "+stages+" DROP CONSTRAINT drift_check").Error)
	require.NoError(t, InstallMessageListings(ctx, db, role, target))
	require.Error(t, InstallMessageDelivery(ctx, db, role, wrong))
	for range 2 {
		require.NoError(t, InstallMessageDelivery(ctx, db, role, target))
	}
	require.NoError(t, InstallMessageListings(ctx, db, role, target))
	require.NoError(t, db.Exec("ALTER TABLE "+stages+" ADD COLUMN drift text").Error)
	require.NoError(t, db.Exec("ALTER TABLE "+stages+" DROP COLUMN drift").Error)
	require.Error(t, InstallMessageListings(ctx, db, role, target), "a dropped column is still a layout change")
}
