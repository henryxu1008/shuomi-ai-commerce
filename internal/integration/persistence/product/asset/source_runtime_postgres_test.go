//go:build integration

package assetpersistence

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSourceRuntimeUsesExistingAssetOwnerWithNarrowPermissions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	owner, _ := openApprovedAssetPostgres(t, ctx)
	require.NoError(t, InstallSourceApprovalSchema(owner))
	require.NoError(t, VerifySourceApprovalSchema(ctx, owner))
	require.NoError(t, owner.Exec(`CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'isolated_asset' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	require.NoError(t, GrantSourceRuntimePermissions(ctx, owner))
	dsn, err := url.Parse(owner.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	dsn.User = url.UserPassword(SourceRuntimeRole, "isolated_asset")
	runtimeDB, err := gorm.Open(postgres.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := runtimeDB.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, VerifySourceRuntimePermissions(ctx, runtimeDB))
	repository, err := NewRepository(runtimeDB)
	require.NoError(t, err)
	_, err = repository.CommitApproval(ctx, repositoryTestCommit("org", "product", "approve", "asset"))
	require.NoError(t, err)
	source, original := setSelectionFixture()
	checkUploadedOriginalApproval(t, ctx, repository, source, original)
	require.NoError(t, owner.Exec(`GRANT UPDATE(payload_json) ON product_approved_assets TO supply_asset_runtime`).Error)
	require.Error(t, VerifySourceRuntimePermissions(ctx, runtimeDB), "immutable assets cannot gain column writes")
	require.NoError(t, owner.Exec(`REVOKE UPDATE(payload_json) ON product_approved_assets FROM supply_asset_runtime`).Error)
	require.NoError(t, VerifySourceRuntimePermissions(ctx, runtimeDB))
	require.NoError(t, owner.Exec(`CREATE TABLE foreign_fact(id text)`).Error)
	require.NoError(t, owner.Exec(`GRANT SELECT ON foreign_fact TO supply_asset_runtime`).Error)
	require.Error(t, VerifySourceRuntimePermissions(ctx, runtimeDB), "foreign owner access must close module admission")
}
func TestImageDeliveryAssetRuntimeUsesStateOnlyGrant(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	owner, _ := openApprovedAssetPostgres(t, ctx)
	require.NoError(t, InstallSourceApprovalSchema(owner))
	require.NoError(t, InstallImageDeliverySchema(ctx, owner))
	require.NoError(t, owner.Exec(`CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'isolated_asset' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	require.NoError(t, GrantSourceRuntimePermissions(ctx, owner))
	dsn, err := url.Parse(owner.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	dsn.User = url.UserPassword(SourceRuntimeRole, "isolated_asset")
	runtimeDB, err := gorm.Open(postgres.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := runtimeDB.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, VerifySourceRuntimePermissions(ctx, runtimeDB))
	repository, err := NewImageDeliveryRepository(ctx, runtimeDB)
	require.NoError(t, err)
	proposed := asset.DeliveryRecord{TenantID: "org", ActorID: "actor", MemberID: "member", ProductKey: "product",
		ActionID: "00000000-0000-4000-8000-000000000001", RequestHash: strings.Repeat("a", 64), Fingerprint: strings.Repeat("b", 64), State: asset.DeliveryPending}
	_, err = repository.BeginDelivery(ctx, proposed)
	require.ErrorIs(t, err, asset.ErrDeliveryInput, "an empty selection cannot be delivered")
	proposed.Selection = asset.DeliverySelection{
		Spec: asset.ImageDeliveryBatchSpec,
		Source: asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource, ItemID: "source", OriginalPublicationID: "public",
			OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"},
		Slots: []asset.DeliverySlot{{Material: asset.DeliveryMaterial{SourceID: "source-photo"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}}},
	}
	digest := strings.Repeat("d", 64)
	proposed.Manifest = asset.DeliveryManifest{Spec: asset.ImageDeliveryBatchSpec, Renderer: "go-square-v1", Bytes: 200, SHA256: digest,
		Files: []asset.DeliveryFile{{InputSHA256: digest, OutputSHA256: digest, PreviewDigest: digest, Bytes: 100}}}
	stored, err := repository.BeginDelivery(ctx, proposed)
	require.NoError(t, err)
	require.Equal(t, proposed, stored)
	_, err = repository.ReadDelivery(ctx, "other", proposed.ActionID)
	require.ErrorIs(t, err, asset.ErrDeliveryNotFound)
	second := proposed
	second.RequestHash = strings.Repeat("c", 64)
	stored, err = repository.BeginDelivery(ctx, second)
	require.NoError(t, err)
	require.Equal(t, proposed, stored)
	closed, err := repository.ChangeDeliveryState(ctx, proposed, asset.DeliveryClosing)
	require.NoError(t, err)
	require.Equal(t, asset.DeliveryClosing, closed.State)
	require.Error(t, runtimeDB.Exec(`UPDATE product_image_deliveries SET payload_json='{}'`).Error)
	require.NoError(t, owner.Exec(`GRANT UPDATE (payload_json) ON product_image_deliveries TO supply_asset_runtime`).Error)
	require.Error(t, VerifySourceRuntimePermissions(ctx, runtimeDB))
}

func TestSourceSchemaRejectsSameNamedUniqueIndexWithWrongKeys(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	owner, _ := openApprovedAssetPostgres(t, ctx)
	require.NoError(t, InstallSourceApprovalSchema(owner))
	require.NoError(t, VerifySourceApprovalSchema(ctx, owner))
	require.NoError(t, owner.Exec(`DROP INDEX ux_product_approval_origin`).Error)
	require.NoError(t, owner.Exec(`CREATE UNIQUE INDEX ux_product_approval_origin ON product_approved_assets(tenant_id)`).Error)
	require.Error(t, VerifySourceApprovalSchema(ctx, owner), "origin deduplication needs exact tenant action kind identity keys")
}
