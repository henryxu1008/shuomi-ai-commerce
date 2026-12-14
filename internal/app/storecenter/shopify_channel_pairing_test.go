package storecenterapp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

func TestShopifyChannelPairingBindsOriginalConsentAndRejectsDowngrade(t *testing.T) {
	ctx := context.Background()
	state := strings.Repeat("a", 43)
	now := time.Now().UTC()
	window := ShopifyChannelWindow{
		Subject: storecenter.ProductExecutionSubject{
			OrganizationID: "org", ActorID: "actor", MemberID: "member", Purpose: storecenter.ProductPurposeShopifyChannel,
		},
		StoreID: "store", ShopID: "gid://shopify/Shop/12", ApplicationID: "gid://shopify/App/34", Domain: "shop-one.myshopify.com",
		AttestationID: "owner-approval", WritersDigest: strings.Repeat("0", 64),
		OpensAt: now.Add(-time.Minute), ClosesAt: now.Add(time.Minute),
	}
	row := storecenter.ShopifyPairing{
		OrganizationID: "org", ActorID: "actor", MemberID: "member", StoreID: "store", AttemptID: "attempt",
		ShopifyInstallation: storecenter.ShopifyInstallation{AppID: window.ApplicationID},
	}
	current := window
	available := true
	connections := ShopifyConnections{app: ShopifyApplication{ChannelWindow: func(context.Context) (ShopifyChannelWindow, error) {
		if !available {
			return ShopifyChannelWindow{}, ErrProductAccessChanged
		}
		return current, nil
	}}}
	t.Run("delivery requires separate purpose and exclusive window", func(t *testing.T) {
		current.InventoryVersion = 1
		current.DeliveryVersion = 1
		defer func() { current = window }()
		row.StateDigest = inventoryPairingDigest(row, state, &current)
		require.False(t, row.DeliveryConsent())
		row.StateDigest = deliveryPairingDigest(row, state, current)
		require.True(t, row.InventoryConsent() && row.ChannelConsent() && row.DeliveryConsent())
		_, err := connections.checkChannelPairing(ctx, row, state, current.Domain)
		require.NoError(t, err)
		current.DeliveryVersion = 0
		_, err = connections.checkChannelPairing(ctx, row, state, current.Domain)
		require.Error(t, err)
	})
	for _, combined := range []bool{false, true} {
		var selected *ShopifyChannelWindow
		if combined {
			selected = &window
		}
		row.StateDigest = inventoryPairingDigest(row, state, selected)
		require.Len(t, row.StateDigest, 64)
		require.True(t, row.InventoryConsent())
		require.Equal(t, combined, row.ChannelConsent())
		actual, err := connections.checkChannelPairing(ctx, row, state, window.Domain)
		require.NoError(t, err)
		require.Equal(t, selected, actual)
		_, err = connections.checkChannelPairing(ctx, row, strings.Repeat("b", 43), window.Domain)
		require.Error(t, err)
		changed := row
		changed.MemberID = "other"
		_, err = connections.checkChannelPairing(ctx, changed, state, window.Domain)
		require.Error(t, err)
		available = false
		_, err = connections.checkChannelPairing(ctx, row, state, window.Domain)
		require.Equal(t, combined, err != nil)
		available = true
	}
	row.StateDigest = channelPairingDigest(row, state, window)
	allowed, err := connections.checkChannelPairing(ctx, row, state, window.Domain)
	require.NoError(t, err)
	require.Equal(t, window, *allowed)

	for _, tc := range []struct {
		name, domain string
		configure    func()
	}{
		{name: "different shop domain", domain: "unapproved.myshopify.com"},
		{name: "replaced attestation", domain: window.Domain, configure: func() { current.AttestationID = "replacement" }},
		{name: "withdrawn window", domain: window.Domain, configure: func() { available = false }},
		{name: "expired window", domain: window.Domain, configure: func() { current.ClosesAt = now.Add(-time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current, available = window, true
			if tc.configure != nil {
				tc.configure()
			}
			allowed, err := connections.checkChannelPairing(ctx, row, state, tc.domain)
			require.ErrorIs(t, err, storecenter.ErrVersionConflict)
			require.Nil(t, allowed)
		})
	}
	current, available = window, true
	_, err = connections.checkChannelPairing(ctx, row, strings.Repeat("b", 43), window.Domain)
	require.ErrorIs(t, err, storecenter.ErrVersionConflict)
	withoutWindow := ShopifyConnections{}
	require.True(t, row.ChannelConsent())
	_, err = withoutWindow.checkChannelPairing(ctx, row, "", window.Domain)
	require.ErrorIs(t, err, storecenter.ErrNotFound)
	_, err = withoutWindow.checkChannelPairing(ctx, row, state, window.Domain)
	require.ErrorIs(t, err, storecenter.ErrVersionConflict)
	other := row
	other.MemberID = "different-member"
	_, err = connections.checkChannelPairing(ctx, other, state, window.Domain)
	require.ErrorIs(t, err, storecenter.ErrVersionConflict)
	ordinary := row
	ordinary.StateDigest = shopifyDigestOf(state)
	require.False(t, ordinary.ChannelConsent())
	allowed, err = connections.checkChannelPairing(ctx, ordinary, state, window.Domain)
	require.NoError(t, err)
	require.Nil(t, allowed, "a prior draft pairing cannot acquire channel rights when a window opens")
}
