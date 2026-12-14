package storecenter_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type shopifyPreviewAuthorizer func(context.Context, storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error)

func (a shopifyPreviewAuthorizer) AuthorizeProductExecution(ctx context.Context, subject storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error) {
	return a(ctx, subject)
}

func TestShopifyAmazonAndGoogleStoreSchemasComposeOnEmptyStore(t *testing.T) {
	for _, order := range []string{"Amazon first", "Shopify first"} {
		t.Run(order, func(t *testing.T) {
			ctx := context.Background()
			db := newTikTokStoreDatabase(t)
			pool, err := db.DB()
			require.NoError(t, err)
			tx, err := pool.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer tx.Rollback()
			if order == "Amazon first" {
				require.NoError(t, storecenter.InstallAmazonAuthorizationSchemaTx(ctx, tx))
				require.NoError(t, storecenter.InstallGoogleMerchantSchemaTx(ctx, tx))
				require.NoError(t, storecenter.InstallShopifySchemaTx(ctx, tx))
			} else {
				require.NoError(t, storecenter.InstallShopifySchemaTx(ctx, tx))
				require.NoError(t, storecenter.InstallAmazonAuthorizationSchemaTx(ctx, tx))
				require.NoError(t, storecenter.InstallGoogleMerchantSchemaTx(ctx, tx))
			}
			require.NoError(t, tx.Commit())
			require.NoError(t, storecenter.VerifyCurrentSchemaForCapabilities(ctx, db,
				storecenter.RuntimeCapabilities{TikTokShop: true, WalmartUS: true, AmazonAuthorization: true, Shopify: true, GoogleMerchant: true}))
		})
	}
}

func shopifyReader(t *testing.T, repo *storecenter.MemberScopedStoreRepository, appID string) *storeapp.OfficialConnections {
	t.Helper()
	// No transport, platform credentials or token issuer is configured for a local read.
	registry, err := storeapp.WithShopifyApplication(nil, storeapp.ShopifyApplication{
		AppID: appID, InstallURL: "https://admin.shopify.com/store/fixture", OAuth: &wire.OAuthClient{}, Admin: &wire.AdminClient{}, Issuer: &wire.AppTokenIssuer{}, Protection: &wire.PairingProtection{},
	})
	require.NoError(t, err)
	reader, err := storeapp.NewOfficialConnections(repo, registry)
	require.NoError(t, err)
	return reader
}

func TestShopifyPairingIsConsumedOnceAndShopRemainsExclusive(t *testing.T) {
	ctx := context.Background()
	db := newTikTokStoreDatabase(t)
	shopifyCapability := storecenter.RuntimeCapabilities{Shopify: true}
	showsLifecycle, err := storecenter.ShopifyLifecycleInstalled(ctx, db, false)
	require.NoError(t, err)
	require.False(t, showsLifecycle)
	_, err = storecenter.ShopifyLifecycleInstalled(ctx, db, true)
	require.Error(t, err)

	require.Error(t, storecenter.VerifyCurrentSchemaForCapabilities(ctx, db, shopifyCapability))
	pool, err := db.DB()
	require.NoError(t, err)
	tx, err := pool.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	require.NoError(t, storecenter.InstallShopifySchemaTx(ctx, tx))
	require.NoError(t, tx.Commit())
	require.NoError(t, storecenter.VerifyCurrentSchemaForCapabilities(ctx, db, shopifyCapability))
	authorizer := &storeMemberAuthorizer{member: "member-original", admin: true}
	repo, err := storecenter.NewMemberScopedStoreRepository(db, authorizer)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Microsecond)
	provider := storecenter.ShopifyInstallation{
		AppID: "gid://shopify/App/812", ShopID: "gid://shopify/Shop/19",
		InstallationID: "gid://shopify/AppInstallation/27", Domain: "fixture.myshopify.com", Currency: "USD",
	}
	session := strings.Repeat("a", 64)
	state := strings.Repeat("b", 64)
	start := func(org string) storecenter.ShopifyPairing {
		input := validCreateStoreInput()
		input.ID = uuid.NewString()
		input.Platform = "shopify"
		input.ExternalStoreID = ""
		input.Region = "US"
		input.OrganizationID = org
		input.ActorSubject = "subject-create"
		input.CreateIdempotencyKey = uuid.NewString()
		store, err := storecenter.NewStore(input)
		require.NoError(t, err)
		saved, _, err := repo.CreateOrReplay(ctx, org, store)
		require.NoError(t, err)
		command := storecenter.OfficialConnectionCommand{OrganizationID: org, StoreID: saved.ID(), AttemptID: uuid.NewString(), ExpectedStoreVersion: saved.Version()}
		pairing, err := repo.BeginShopifyPairing(ctx, command, provider.AppID, session, state, now)
		require.NoError(t, err)
		return pairing
	}

	a := start("org-a")
	_, err = repo.ClaimShopifyPairing(ctx, a.Key(), strings.Repeat("c", 64), state, now)
	require.ErrorIs(t, err, storecenter.ErrNotFound)
	claimed, err := repo.ClaimShopifyPairing(ctx, a.Key(), session, state, now)
	require.NoError(t, err)
	_, err = repo.ClaimShopifyPairing(ctx, a.Key(), session, state, now)
	require.ErrorIs(t, err, storecenter.ErrVersionConflict)
	staged, err := repo.StageShopifyPairing(ctx, claimed.Key(), session, provider, 0, "fixture-key", "fixture-ciphertext", now)
	require.NoError(t, err)
	authorizer.member = "replacement-member"
	_, err = repo.ConfirmShopifyPairing(ctx, staged.Key(), session, provider, now, 0)
	require.ErrorIs(t, err, storecenter.ErrNotFound)
	authorizer.member = "member-original"
	result, err := repo.ConfirmShopifyPairing(ctx, staged.Key(), session, provider, now, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), result.Generation)
	require.NotEmpty(t, result.ShopKey)
	reader := shopifyReader(t, repo, provider.AppID)
	initial, err := reader.Read(ctx, result.OrganizationID, result.StoreID)
	require.NoError(t, err)
	require.Equal(t, storecenter.ConnectionStatusConnected, initial.Status)
	require.Equal(t, a.StoreVersion+1, initial.Version)
	require.Equal(t, &now, initial.ObservedAt)
	wrongApp, err := shopifyReader(t, repo, "gid://shopify/App/999").Read(ctx, result.OrganizationID, result.StoreID)
	require.NoError(t, err)
	require.Equal(t, storecenter.ConnectionStatusUnavailable, wrongApp.Status)
	require.Nil(t, wrongApp.ObservedAt)

	t.Run("a read holds one binding through version and timestamp verification", func(t *testing.T) {
		tx := db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		locked, err := storecenter.NewMemberScopedStoreRepository(tx, authorizer)
		require.NoError(t, err)
		got, err := shopifyReader(t, locked, provider.AppID).Read(ctx, result.OrganizationID, result.StoreID)
		require.NoError(t, err)
		require.Equal(t, initial, got)
		// Other sessions cannot move this shop or replace its authorization mid-read.
		for _, table := range []string{"workbench_store_shopify_shops", "workbench_store_shopify_authorizations"} {
			var generation int64
			err := pool.QueryRowContext(ctx, "SELECT generation FROM "+table+" WHERE organization_id=$1 AND shop_key=$2 FOR UPDATE NOWAIT", result.OrganizationID, result.ShopKey).Scan(&generation)
			var lockErr interface{ SQLState() string }
			require.ErrorAs(t, err, &lockErr)
			require.Equal(t, "55P03", lockErr.SQLState())
		}
	})
	t.Run("zero authorization time does not manufacture an observation", func(t *testing.T) {
		tx := db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		require.NoError(t, tx.Exec("UPDATE workbench_store_shopify_authorizations SET approved_at=? WHERE organization_id=? AND shop_key=?", time.Time{}, result.OrganizationID, result.ShopKey).Error)
		isolated, err := storecenter.NewMemberScopedStoreRepository(tx, authorizer)
		require.NoError(t, err)
		empty, err := shopifyReader(t, isolated, provider.AppID).Read(ctx, result.OrganizationID, result.StoreID)
		require.NoError(t, err)
		require.NotEqual(t, storecenter.ConnectionStatusConnected, empty.Status)
		require.Nil(t, empty.ObservedAt)
	})
	pairedAgain, err := repo.ConfirmShopifyPairing(ctx, staged.Key(), session, provider, now, 0)
	require.NoError(t, err)
	require.Equal(t, result, pairedAgain)
	var storedCiphertext string
	require.NoError(t, db.Raw("SELECT ciphertext FROM workbench_store_shopify_pairings WHERE organization_id=? AND attempt_id=?", a.OrganizationID, a.AttemptID).Row().Scan(&storedCiphertext))
	require.Empty(t, storedCiphertext)

	state = storecenter.ShopifyInventoryPairingPrefix + strings.Repeat("c", 60)
	b := start("org-b")
	b, err = repo.ClaimShopifyPairing(ctx, b.Key(), session, state, now)
	require.NoError(t, err)
	_, err = repo.StageShopifyPairing(ctx, b.Key(), session, provider, 1, "fixture-key", "fixture-ciphertext", now)
	require.ErrorIs(t, err, storecenter.ErrAlreadyExists)

	t.Run("free draft admission stays scoped to each enterprise's own Shopify installation", func(t *testing.T) {
		other := provider
		other.ShopID, other.InstallationID, other.Domain = "gid://shopify/Shop/20", "gid://shopify/AppInstallation/28", "other-fixture.myshopify.com"
		_, err := repo.StageShopifyPairing(ctx, b.Key(), session, other, 0, "fixture-key", "fixture-ciphertext", now)
		require.NoError(t, err)
		bound, err := repo.ConfirmShopifyPairing(ctx, b.Key(), session, other, now, 0)
		require.NoError(t, err)
		limited, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		authorize := shopifyPreviewAuthorizer(func(_ context.Context, subject storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error) {
			access := storecenter.StoreMemberAccess{OrganizationID: subject.OrganizationID, ActorID: subject.ActorID, MemberID: subject.MemberID, Administrator: true, CanWrite: true}
			return storecenter.ProductExecutionAuthorization{Allowed: true, Access: access}, nil
		})
		for _, stores := range [][2]storecenter.ShopifyBinding{{result, bound}, {bound, result}} {
			own, foreign := stores[0], stores[1]
			subject := storecenter.ProductExecutionSubject{OrganizationID: own.OrganizationID, ActorID: "subject-create", MemberID: authorizer.member}
			for _, purpose := range []string{storecenter.ProductPurposeListingTarget, storecenter.ProductPurposePlannedUpload, storecenter.ProductPurposeShopifyDraftWrite, storecenter.ProductPurposeShopifyDraftRead} {
				subject.Purpose = purpose
				material, err := repo.ReadProductExecution(limited, subject, own.StoreID, authorize, now)
				require.NoError(t, err)
				require.Equal(t, &own, material.Shopify)
				require.True(t, material.ServiceExpiresAt.IsZero())
				got, inventoryErr := repo.ReadShopifyInventoryExecution(limited, subject, own.StoreID, authorize, now)
				if own == bound {
					require.NoError(t, inventoryErr)
					require.Equal(t, material, got)
				} else {
					require.ErrorIs(t, inventoryErr, storecenter.ErrNotFound)
				}
				_, inventoryErr = repo.ReadShopifyInventoryExecution(limited, subject, foreign.StoreID, authorize, now)
				require.ErrorIs(t, inventoryErr, storecenter.ErrNotFound)
				_, err = repo.ReadProductExecution(limited, subject, foreign.StoreID, authorize, now)
				require.ErrorIs(t, err, storecenter.ErrNotFound)
			}
		}
	})

	addon, err := pool.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer addon.Rollback()
	require.NoError(t, storecenter.InstallShopifyLifecycleSchemaTx(ctx, addon))
	require.NoError(t, addon.Commit())
	showsLifecycle, err = storecenter.ShopifyLifecycleInstalled(ctx, db, false)
	require.NoError(t, err)
	require.True(t, showsLifecycle)
	shopifyCapability.ShopifyLifecycle = true
	require.NoError(t, storecenter.VerifyCurrentSchemaForCapabilities(ctx, db, shopifyCapability))
	readback, err := repo.WithShopifyLifecycle(showsLifecycle).ReadShopifyBinding(ctx, result.OrganizationID, result.StoreID)
	require.NoError(t, err)
	require.Equal(t, result, readback, "provisioning an empty receipt table does not rewrite existing approval")

	destination := start(result.OrganizationID)
	for _, storeID := range []string{result.StoreID, destination.StoreID} {
		require.NoError(t, repo.SetMemberGrant(ctx, storecenter.MemberStoreGrantCommand{
			OrganizationID: result.OrganizationID, StoreID: storeID, MemberID: authorizer.member,
			OperationID: uuid.NewString(), Active: true,
		}))
	}
	authorizer.admin = false
	_, err = repo.ClaimShopifyPairing(ctx, destination.Key(), session, state, now)
	require.NoError(t, err)
	_, err = repo.StageShopifyPairing(ctx, destination.Key(), session, provider, result.Generation, "fixture-key", "fixture-ciphertext", now)
	require.NoError(t, err)
	oldGrantRead, err := pool.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer oldGrantRead.Rollback()
	var active bool
	require.NoError(t, oldGrantRead.QueryRowContext(ctx, `SELECT active FROM workbench_store_member_grants
		WHERE organization_id=$1 AND store_id=$2 AND member_id=$3 FOR SHARE`, result.OrganizationID, result.StoreID, authorizer.member).Scan(&active))
	require.True(t, active)
	limited, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	moved, err := repo.WithShopifyLifecycle(true).ConfirmShopifyPairing(limited, destination.Key(), session, provider, now, 0)
	require.NoError(t, err, "a concurrent permission check on the old Store must not block the rebind")
	require.Equal(t, destination.StoreID, moved.StoreID)
	require.Equal(t, result.Generation+1, moved.Generation)
	require.NoError(t, oldGrantRead.Rollback())
	t.Run("the same local store can receive a different shop at the original generation", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		old, err := reader.Read(ctx, result.OrganizationID, result.StoreID)
		require.NoError(t, err)
		require.Equal(t, storecenter.ConnectionStatusDisconnected, old.Status)
		require.Nil(t, old.ObservedAt)
		next := provider
		next.ShopID = "gid://shopify/Shop/419"
		next.InstallationID = "gid://shopify/AppInstallation/427"
		next.Domain = "replacement.myshopify.com"
		at := now.Add(time.Minute)
		cmd := storecenter.OfficialConnectionCommand{OrganizationID: result.OrganizationID, StoreID: result.StoreID, AttemptID: uuid.NewString(), ExpectedStoreVersion: initial.Version}
		pair, err := repo.BeginShopifyPairing(ctx, cmd, next.AppID, session, state, at)
		require.NoError(t, err)
		_, err = repo.ClaimShopifyPairing(ctx, pair.Key(), session, state, at)
		require.NoError(t, err)
		_, err = repo.StageShopifyPairing(ctx, pair.Key(), session, next, 0, "fixture-key", "fixture-ciphertext", at)
		require.NoError(t, err)
		replacement, err := repo.WithShopifyLifecycle(true).ConfirmShopifyPairing(ctx, pair.Key(), session, next, at, 0)
		require.NoError(t, err)
		require.Equal(t, result.Generation, replacement.Generation)
		require.NotEqual(t, result.ShopKey, replacement.ShopKey)
		view, err := reader.Read(ctx, result.OrganizationID, result.StoreID)
		require.NoError(t, err)
		require.Greater(t, view.Version, initial.Version)
		require.Equal(t, &at, view.ObservedAt)
	})

	t.Run("reads the granted Shopify installation without admitting sends or revoked members", func(t *testing.T) {
		require.NoError(t, db.Exec("UPDATE workbench_stores SET service_status='active',service_started_at=?,service_expires_at=? WHERE organization_id=? AND id=?", now.Add(-time.Hour), now.Add(time.Hour), moved.OrganizationID, moved.StoreID).Error)
		limited, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		subject := storecenter.ProductExecutionSubject{OrganizationID: moved.OrganizationID, ActorID: "subject-create", MemberID: authorizer.member, Purpose: storecenter.ProductPurposeStatus}
		authorize := shopifyPreviewAuthorizer(func(_ context.Context, subject storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error) {
			return storecenter.ProductExecutionAuthorization{Allowed: true, Access: storecenter.StoreMemberAccess{OrganizationID: subject.OrganizationID, ActorID: subject.ActorID, MemberID: subject.MemberID}}, nil
		})
		read := func(check func(storecenter.ProductExecutionReader)) {
			require.NoError(t, db.WithContext(limited).Transaction(func(tx *gorm.DB) error {
				readonly, err := storecenter.NewMemberScopedStoreRepository(tx, authorizer)
				require.NoError(t, err)
				check(readonly.WithShopifyLifecycle(true).ShopifyPreviewReader())
				return nil
			}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}))
		}
		read(func(reader storecenter.ProductExecutionReader) {
			material, err := reader.ReadProductExecution(limited, subject, moved.StoreID, authorize, now)
			require.NoError(t, err)
			require.Equal(t, &moved, material.Shopify)
			rules := subject
			rules.Purpose = storecenter.ProductPurposeRules
			material, err = reader.ReadProductExecution(limited, rules, moved.StoreID, authorize, now)
			require.NoError(t, err)
			require.Equal(t, &moved, material.Shopify)
			publish := subject
			publish.Purpose = storecenter.ProductPurposePublish
			_, err = reader.ReadProductExecution(limited, publish, moved.StoreID, authorize, now)
			require.ErrorIs(t, err, storecenter.ErrNotFound)
		})
		require.NoError(t, db.Exec("UPDATE workbench_store_member_grants SET active=false WHERE organization_id=? AND store_id=? AND member_id=?", moved.OrganizationID, moved.StoreID, subject.MemberID).Error)
		denied, err := reader.Read(ctx, moved.OrganizationID, moved.StoreID)
		require.ErrorIs(t, err, storecenter.ErrNotFound)
		require.NotEqual(t, storecenter.ConnectionStatusConnected, denied.Status)
		require.Nil(t, denied.ObservedAt)
		read(func(reader storecenter.ProductExecutionReader) {
			_, err := reader.ReadProductExecution(limited, subject, moved.StoreID, authorize, now)
			require.ErrorIs(t, err, storecenter.ErrNotFound)
		})
	})
}
