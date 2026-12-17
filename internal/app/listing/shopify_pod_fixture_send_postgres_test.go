package listingapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	admin "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	market "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// This test-only command composes the same PG history check and dispatch
// primitive as the Fresh POD witness test. It issues no production capability.
type podFixtureGate struct {
	Consume func(context.Context, *gorm.DB, collection.Scope, record.TargetRecord, string) error
	Fresh   func(context.Context, *gorm.DB) bool
}

func newPODFixtureGate(t *testing.T, ctx context.Context, db *gorm.DB) podFixtureGate {
	t.Helper()
	require.NoError(t, effectsstore.InstallSchema(db))
	require.NoError(t, officialstore.InstallOfficialSchema(db))
	require.NoError(t, db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := shopifyguard.CheckRetainedChannelHistory(tx); err != nil {
			return err
		}
		return shopifyguard.InstallChannelSchema(tx)
	}))
	pool, err := db.DB()
	require.NoError(t, err)
	fresh := func(c context.Context, current *gorm.DB) bool {
		currentPool, err := current.DB()
		if err != nil || currentPool != pool {
			return false
		}
		var count int64
		return current.WithContext(c).Table("listing_shopify_dispatches").Count(&count).Error == nil && count == 0
	}
	return podFixtureGate{Fresh: fresh, Consume: func(c context.Context, current *gorm.DB, owner collection.Scope, original record.TargetRecord, expectedHash string) error {
		currentPool, e := current.DB()
		if e != nil || currentPool != pool {
			return shopifyguard.ErrUnavailable
		}
		b := original.Merchant
		effect, e := submission.ShopifyDraftTarget(b, original.Source.Source.ProductKey)
		if e != nil || effect.StoreID != b.Shopify.ShopKey || b.OrganizationID != owner.OrganizationID ||
			original.PODPrivateMainImage == nil || collection.Digest(original) != expectedHash || !collection.IsPODShopifyDraftProductKey(original.Source.Source.ProductKey) {
			return shopifyguard.ErrConflict
		}
		attempt := uuid.NewSHA1(uuid.NameSpaceURL, []byte(collection.Digest(effect))).String()
		return shopifyguard.RequireIsolated(current).WithContext(c).Transaction(func(tx *gorm.DB) error {
			if e = shopifyguard.Check(tx, owner.OrganizationID, b.Shopify.ShopKey, b.ConnectionRevision, original.Source.Source.ProductKey); e != nil {
				return e
			}
			store, e := recordstore.NewRepository(c, tx)
			if e != nil {
				return e
			}
			saved, e := store.ReadTargetHead(c, owner, original.TargetID)
			if e != nil || collection.Digest(saved) != expectedHash {
				return shopifyguard.ErrConflict
			}
			return shopifyguard.AdmitDispatch(tx, shopifyguard.Dispatch{Organization: owner.OrganizationID, ShopKey: b.Shopify.ShopKey, Generation: b.ConnectionRevision, AttemptID: attempt, Epoch: 1})
		})
	}}
}

type podFixtureTransport func(*http.Request) (*http.Response, error)

func (f podFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func verifyPODFixtureDraft(t *testing.T, ctx context.Context, original record.TargetRecord, candidate market.Draft, beforeCreate func() error) {
	t.Helper()
	const gid = "gid://shopify/Product/55"
	const token = "isolated-fake-token"
	key, e := submission.ShopifyDraftSourceKey(original.Merchant, original.Source.Source.ProductKey)
	require.NoError(t, e)
	inst := admin.Installation{ShopID: "gid://shopify/Shop/10", Domain: "demo-shop.myshopify.com", Currency: "USD", ID: "gid://shopify/AppInstallation/21", AppID: original.Merchant.ApplicationID}
	wire := admin.Draft{SourceKey: key, Title: candidate.Title, DescriptionHTML: candidate.DescriptionHTML, Currency: candidate.Currency}
	for _, v := range candidate.Options {
		wire.Options = append(wire.Options, admin.DraftOption{Name: v.Name, Values: v.Values})
	}
	for _, v := range candidate.Variants {
		wire.Variants = append(wire.Variants, admin.DraftVariant{SKU: v.SKU, Price: v.Price, Values: v.Values, ImageIndex: v.ImageIndex})
	}
	for _, v := range candidate.Images {
		wire.Images = append(wire.Images, admin.DraftImage{URL: v.URL, Alt: v.Alt})
	}
	require.Len(t, wire.Images, 1)
	var mutations, reads int
	client := admin.NewDevelopmentAdminClient(&http.Client{Transport: podFixtureTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, inst.Domain, req.URL.Hostname())
		require.Equal(t, token, req.Header.Get("X-Shopify-Access-Token"))
		var msg struct {
			Query     string
			Variables map[string]json.RawMessage
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&msg))
		var reply string
		row := fmt.Sprintf(`{"id":%q,"status":"DRAFT","metafield":{"value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[{"status":"READY"}]}}`, gid, key)
		switch {
		case strings.Contains(msg.Query, "ConfirmInstallation"):
			reply = fmt.Sprintf(`{"data":{"shop":{"id":%q,"myshopifyDomain":%q,"currencyCode":"USD","plan":{"partnerDevelopment":true}},"currentAppInstallation":{"id":%q,"app":{"id":%q},"accessScopes":[{"handle":"read_products"},{"handle":"write_products"}]}}}`, inst.ShopID, inst.Domain, inst.ID, inst.AppID)
		case strings.Contains(msg.Query, "metafieldDefinition"):
			reply = `{"data":{"metafieldDefinition":{"type":{"name":"single_line_text_field"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"storefront":"NONE"}}}}`
		case strings.Contains(msg.Query, "mutation CreateShopifyDraft"):
			require.Zero(t, mutations)
			mutations++
			in := string(msg.Variables["input"])
			for _, want := range []string{`"status":"DRAFT"`, `"price":"19.95"`, `"sku":"TEE-M"`, `"optionName":"Color","name":"Black"`, `"optionName":"Size","name":"M"`, wire.Images[0].URL} {
				require.Contains(t, in, want)
			}
			for _, forbidden := range []string{"inventoryQuantities", "sdspod.com", "pattern.png"} {
				require.NotContains(t, in, forbidden)
			}
			reply = `{"data":{"productSet":{"product":` + row + `,"userErrors":[]}}}`
		case strings.Contains(msg.Query, "ReadKnownShopifyProduct"):
			reads++
			require.Equal(t, fmt.Sprintf("%q", gid), string(msg.Variables["id"]))
			reply = `{"data":{"product":` + row + `}}`
		default:
			t.Fatalf("unexpected offline Shopify call")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply)), Header: http.Header{"X-Shopify-API-Version": {"2026-10"}}}, nil
	})})
	writer, e := client.VerifyDraftWrite(ctx, inst, token)
	require.NoError(t, e)
	require.NoError(t, beforeCreate())
	saved, e := writer.Create(ctx, wire)
	require.NoError(t, e)
	require.Equal(t, gid, saved.ID)
	require.Equal(t, "DRAFT", saved.Status)
	require.ErrorIs(t, beforeCreate(), shopifyguard.ErrConflict)
	confirmed, e := client.FindProductByID(ctx, inst, token, saved.ID)
	require.NoError(t, e)
	require.Equal(t, saved.ID, confirmed.ID)
	require.Equal(t, "DRAFT", confirmed.Status)
	require.Equal(t, []string{"READY"}, confirmed.Media)
	require.Equal(t, 1, reads)
	require.Equal(t, 1, mutations)
}
