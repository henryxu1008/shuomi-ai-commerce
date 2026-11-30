package storecenter

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestShopifyMediaTrialAdmitsOnlyExactCurrentUnpaidStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, db.Exec("ATTACH DATABASE ':memory:' AS public").Error)
	require.NoError(t, db.Exec(`CREATE TABLE public.workbench_store_shopify_lifecycle_events
		(organization_id TEXT, shop_key TEXT, generation INTEGER, status TEXT)`).Error)
	require.NoError(t, db.AutoMigrate(&workbenchStoreRecord{}, &storeMemberGrantRow{}, &storeServiceChargeRow{},
		&shopifyShopRow{}, &shopifyAuthorizationRow{}, &ShopifyPairing{}))

	now := time.Now().UTC()
	binding := ShopifyBinding{OrganizationID: "org", StoreID: uuid.NewString(), ShopKey: uuid.NewString(), Generation: 1,
		ShopifyInstallation: ShopifyInstallation{AppID: "gid://shopify/App/100", ShopID: "gid://shopify/Shop/200",
			InstallationID: "gid://shopify/AppInstallation/300", Domain: "media-trial.myshopify.com"}}
	subject := ProductExecutionSubject{OrganizationID: "org", ActorID: "actor", MemberID: "member", Purpose: ProductPurposePublish}
	window := ShopifyMediaTrialWindow{Subject: subject, Binding: binding, StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute)}
	pending := string(ServiceStatusPendingActivation)
	require.NoError(t, db.Create(&workbenchStoreRecord{ID: binding.StoreID, OrganizationID: "org", Platform: "shopify",
		RecordStatus: "active", ServiceStatus: &pending, ConnectionRef: binding.ShopKey, Version: 3}).Error)
	require.NoError(t, db.Create(&shopifyShopRow{OrganizationID: "org", StoreID: binding.StoreID, ShopKey: binding.ShopKey,
		AppID: binding.AppID, ShopID: binding.ShopID, Generation: binding.Generation}).Error)
	require.NoError(t, db.Create(&shopifyAuthorizationRow{OrganizationID: "org", ShopKey: binding.ShopKey, Generation: binding.Generation,
		InstallationID: binding.InstallationID, Domain: binding.Domain, Currency: "USD", ApprovedAt: now}).Error)
	require.NoError(t, db.Create(&ShopifyPairing{OrganizationID: "org", StoreID: binding.StoreID, AttemptID: uuid.NewString(), ActorID: "actor",
		MemberID: "member", State: "confirmed", ShopifyInstallation: ShopifyInstallation{AppID: binding.AppID}, Generation: binding.Generation,
		ShopKey: &binding.ShopKey}).Error)
	repo := &MemberScopedStoreRepository{db: db, shopifyLifecycle: true}
	auth := &productExecutionAccess{value: ProductExecutionAuthorization{Allowed: true,
		Access: StoreMemberAccess{OrganizationID: "org", ActorID: "actor", MemberID: "member", Administrator: true, CanWrite: true}}}

	require.NoError(t, VerifyShopifyMediaTrialStartup(ctx, db, window, now))
	otherPairing := window
	otherPairing.Subject.MemberID = "different-pairing-member"
	require.ErrorIs(t, VerifyShopifyMediaTrialStartup(ctx, db, otherPairing, now), ErrNotFound)
	_, err = repo.ReadProductExecution(ctx, subject, binding.StoreID, auth, now)
	require.ErrorIs(t, err, ErrNotFound, "paid Store path must still reject the unpaid Store")
	otherTenantWindow := window
	otherTenantWindow.Subject.OrganizationID = "other-org"
	otherTenant := &productExecutionAccess{value: ProductExecutionAuthorization{Allowed: true,
		Access: StoreMemberAccess{OrganizationID: "other-org", ActorID: "actor", MemberID: "member", Administrator: true, CanWrite: true}}}
	_, err = repo.ShopifyMediaTrialReader(otherTenantWindow).ReadProductExecution(ctx, otherTenantWindow.Subject, binding.StoreID, otherTenant, now)
	require.ErrorIs(t, err, ErrNotFound, "a miswired actor cannot read another tenant's Store")
	reader := repo.ShopifyMediaTrialReader(window)
	material, err := reader.ReadProductExecution(ctx, subject, binding.StoreID, auth, now)
	require.NoError(t, err)
	require.Equal(t, window.ExpiresAt, material.ServiceExpiresAt)
	require.Equal(t, binding.InstallationID, material.Shopify.InstallationID)

	wrongPurpose := subject
	wrongPurpose.Purpose = ProductPurposeRules
	_, err = reader.ReadProductExecution(ctx, wrongPurpose, binding.StoreID, auth, now)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = reader.ReadProductExecution(ctx, subject, binding.StoreID, auth, window.ExpiresAt)
	require.ErrorIs(t, err, ErrNotFound)
	auth.value.Access.Administrator = false
	_, err = reader.ReadProductExecution(ctx, subject, binding.StoreID, auth, now)
	require.ErrorIs(t, err, ErrNotFound, "request requires current member grant or administrator")
	auth.value.Access.Administrator = true

	require.NoError(t, db.Exec("INSERT INTO public.workbench_store_shopify_lifecycle_events VALUES (?, ?, ?, 'pending')", "org", binding.ShopKey, binding.Generation).Error)
	_, err = reader.ReadProductExecution(ctx, subject, binding.StoreID, auth, now)
	require.ErrorIs(t, err, ErrNotFound, "pending Shopify revocation closes the trial")
	require.ErrorIs(t, VerifyShopifyMediaTrialStartup(ctx, db, window, now), ErrNotFound)
	require.NoError(t, db.Exec("UPDATE public.workbench_store_shopify_lifecycle_events SET status='healthy'").Error)
	require.NoError(t, db.Create(&storeServiceChargeRow{OrganizationID: "org", OperationID: uuid.NewString(), StoreID: binding.StoreID,
		State: "admitted", IntentJSON: "{}", CreatedAt: now, UpdatedAt: now}).Error)
	_, err = reader.ReadProductExecution(ctx, subject, binding.StoreID, auth, now)
	require.ErrorIs(t, err, ErrNotFound, "paid activation in progress cannot coexist")
}
