package storecenterapp

import (
	"context"
	"strings"
	"testing"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

func TestShopifyChannelWriterChecksRevocationImmediatelyBeforeEachSend(t *testing.T) {
	ctx := context.Background()
	checks := 0
	writer := guardedShopifyChannelWriter{check: func(checked context.Context) error {
		require.Equal(t, ctx, checked)
		checks++
		return ErrProductAccessChanged
	}}
	// No wire writer exists here. An attempted send would panic.
	require.ErrorIs(t, writer.Activate(ctx), ErrProductAccessChanged)
	require.ErrorIs(t, writer.Publish(ctx), ErrProductAccessChanged)
	require.Equal(t, 2, checks)
}

func TestShopifyDeliverySourceWindowBindsRegistrationContent(t *testing.T) {
	now := time.Now().UTC()
	subject := storecenter.ProductExecutionSubject{OrganizationID: "org", ActorID: "actor", MemberID: "member", Purpose: storecenter.ProductPurposeShopifyChannel}
	binding := MerchantBinding{StoreID: "store", OrganizationID: "org", StoreVersion: 15, ConnectionRevision: 4}
	installation := storecenter.ShopifyInstallation{
		ShopID: "gid://shopify/Shop/1", AppID: "gid://shopify/App/2", InstallationID: "gid://shopify/AppInstallation/3", Domain: "test-store.myshopify.com",
	}
	bound := storecenter.ShopifyBinding{ShopifyInstallation: installation, Generation: binding.ConnectionRevision}
	window := ShopifyChannelWindow{
		DeliveryVersion: 1, InventoryVersion: 1, Subject: subject, StoreID: binding.StoreID,
		ShopID: installation.ShopID, ApplicationID: installation.AppID, InstallationID: installation.InstallationID,
		Domain: installation.Domain, Generation: bound.Generation, OpensAt: now.Add(-time.Minute), ClosesAt: now.Add(time.Minute),
		AttestationID: "exclusive-fixture", WritersDigest: strings.Repeat("a", 64),
		DeliverySource: wire.DeliverySourceRegistration{
			CollectionID: "gid://shopify/Collection/7", SourceID: "gid://shopify/CollectionConditionsSource/8",
			CreatorAppID: "gid://shopify/App/9", StoreVersion: binding.StoreVersion, EvidenceDigest: strings.Repeat("b", 64),
			APIVersion: wire.DeliveryVersion, VerifiedAt: now.Add(-time.Minute),
		},
	}
	require.True(t, window.allows(subject, binding, bound, now))
	original := window.deliverySourceScope(binding)
	require.Len(t, original.BindingDigest, 64)
	for _, mutate := range []func(*ShopifyChannelWindow){
		func(w *ShopifyChannelWindow) { w.DeliverySource.CreatorAppID = "gid://shopify/App/10" },
		func(w *ShopifyChannelWindow) {
			w.DeliverySource.SourceID = "gid://shopify/CollectionConditionsSource/11"
		},
		func(w *ShopifyChannelWindow) { w.DeliverySource.EvidenceDigest = strings.Repeat("c", 64) },
		func(w *ShopifyChannelWindow) { w.InstallationID = "gid://shopify/AppInstallation/20" },
		func(w *ShopifyChannelWindow) { w.Subject.MemberID = "different-member" },
	} {
		changed := window
		mutate(&changed)
		require.NotEqual(t, original.BindingDigest, changed.deliverySourceScope(binding).BindingDigest)
	}
	renewed := window
	renewed.AttestationID = "renewed-fixture"
	renewed.ClosesAt = now.Add(2 * time.Minute)
	require.Equal(t, original, renewed.deliverySourceScope(binding))
	wrongVersion := binding
	wrongVersion.StoreVersion++
	require.False(t, window.allows(subject, wrongVersion, bound, now))
	future := window
	future.DeliverySource.VerifiedAt = now.Add(time.Second)
	require.False(t, future.allows(subject, binding, bound, now))
	expired := window
	expired.ClosesAt = now
	require.False(t, expired.allows(subject, binding, bound, now))
}
