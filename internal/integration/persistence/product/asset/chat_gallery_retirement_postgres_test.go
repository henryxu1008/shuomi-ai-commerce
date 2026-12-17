//go:build integration

package assetpersistence

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestChatGalleryRetirementInstallerIsExplicitAndRuntimeCannotWeakenFence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	owner, _ := openApprovedAssetPostgres(t, ctx)
	require.NoError(t, InstallSourceApprovalSchema(owner))
	require.NoError(t, InstallChatGallerySchema(ctx, owner))
	require.NoError(t, owner.Exec(`CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'isolated_asset' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	require.NoError(t, GrantSourceRuntimePermissions(ctx, owner))
	dsn, err := url.Parse(owner.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	dsn.User = url.UserPassword(SourceRuntimeRole, "isolated_asset")
	db, err := gorm.Open(postgres.Open(dsn.String()))
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = pool.Close() })

	repo, err := NewChatGalleryRepository(ctx, db)
	require.NoError(t, err)
	scope := asset.GalleryScope{TenantID: "synthetic-tenant", ActorID: "synthetic-actor", MemberID: "synthetic-member",
		ConversationID: uuid.NewString(), MessageID: uuid.NewString()}
	witness := asset.GalleryRetirementRecord{ActionID: uuid.NewString(), BasisDigest: strings.Repeat("a", 64), RequestHash: strings.Repeat("b", 64)}
	require.ErrorIs(t, repo.RetireGallery(ctx, scope, witness), asset.ErrGalleryRetirementUnavailable)
	require.NoError(t, InstallChatGalleryRetirement(ctx, owner))
	require.NoError(t, InstallChatGalleryRetirement(ctx, owner))
	require.NoError(t, GrantSourceRuntimePermissions(ctx, owner))
	var enabled string
	require.NoError(t, owner.Raw("SELECT tgenabled::text FROM pg_catalog.pg_trigger WHERE tgrelid='public.product_chat_gallery_deliveries'::regclass AND tgname='guard_chat_gallery_retirements'").Scan(&enabled).Error)
	require.Equal(t, "A", enabled)
	require.NoError(t, repo.RetireGallery(ctx, scope, witness))
	require.NoError(t, repo.RetireGallery(ctx, scope, witness))
	different := witness
	different.RequestHash = strings.Repeat("c", 64)
	require.ErrorIs(t, repo.RetireGallery(ctx, scope, different), asset.ErrGalleryChanged)
	_, err = repo.ReadGalleryHead(ctx, scope)
	require.ErrorIs(t, err, asset.ErrGalleryNotFound)
	for _, attempt := range []string{
		"DELETE FROM public.product_chat_gallery_retirements",
		"TRUNCATE public.product_chat_gallery_retirements",
		"ALTER TABLE public.product_chat_gallery_deliveries DISABLE TRIGGER guard_chat_gallery_retirements",
		"SET session_replication_role=replica",
	} {
		require.Error(t, db.Exec(attempt).Error, attempt)
	}
	require.NoError(t, owner.Exec("ALTER TABLE public.product_chat_gallery_deliveries ENABLE TRIGGER guard_chat_gallery_retirements").Error)
	require.ErrorIs(t, repo.RetireGallery(ctx, scope, witness), asset.ErrGalleryRetirementUnavailable)
	require.Error(t, InstallChatGalleryRetirement(ctx, owner), "installer must refuse unexpected existing objects")
}
