package listingapp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	tiktok "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/tiktokshop"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

type ruleReadEnd struct {
	record.TargetRuleReader
	record.TargetRepository
	after     func()
	ruleError error
}

func (r ruleReadEnd) ReadTargetRules(ctx context.Context, s collection.Scope, store string, d goods.OfficialDraftInput) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error) {
	b, snapshot, err := r.TargetRuleReader.ReadTargetRules(ctx, s, store, d)
	r.after()
	if r.ruleError != nil {
		return b, snapshot, r.ruleError
	}
	return b, snapshot, err
}

func (r ruleReadEnd) ReadFrozenShopifyRevision(context.Context, collection.Scope, string) (int64, error) {
	r.after()
	return 4, nil
}

type walmartRuleList struct{ *walmartFlowMerchant }

func (s walmartRuleList) WalmartMerchant(ctx context.Context, scope collection.Scope, id string, expected *storecenter.ProductMerchantBinding) (WalmartRulesMerchant, error) {
	_, err := (walmartFlowStores{s.walmartFlowMerchant}).WalmartMerchant(ctx, scope, id, expected)
	return s, err
}

func (s walmartRuleList) Catalog(_ context.Context, feed string) (walmart.RuleCatalog, error) {
	s.onRules()
	return walmart.RuleCatalog{FeedType: feed, Version: s.rules.Selection.Version}, nil
}

type tiktokRuleEnd struct {
	TikTokRulesMerchant
	tiktokUploadRules
	after func()
}

func (s tiktokRuleEnd) Binding() storecenter.ProductMerchantBinding { return s.binding }

func (s tiktokRuleEnd) TikTokMerchant(context.Context, collection.Scope, string, *storecenter.ProductMerchantBinding) (TikTokRulesMerchant, error) {
	return s, nil
}

func (s tiktokRuleEnd) ListingRules(context.Context) (tiktok.ListingRules, error) {
	s.after()
	return s.rules.Listing, nil
}

func (s tiktokRuleEnd) ReadTikTokTargetRules(ctx context.Context, scope collection.Scope, id string, sel tiktok.RuleSelection) (storecenter.ProductMerchantBinding, tiktok.RuleSnapshot, error) {
	binding, rules, err := s.tiktokUploadRules.ReadTikTokTargetRules(ctx, scope, id, sel)
	s.after()
	return binding, rules, err
}

func TestQueryRulesFinalAccess(t *testing.T) {
	for _, branch := range []string{
		"SHEIN", "SHEIN-categories", "SHEIN-prefill", "Shopify", "Shopify-check",
		"Walmart-catalog", "Walmart-rules", "Walmart-draft", "TikTok-catalog", "TikTok-rules",
	} {
		t.Run(branch, func(t *testing.T) {
			a, records, auth := materialsApplication(t)
			in := records.saved.Input
			authority := &temuQueryRevocableAuth{scope: auth.scope}
			a.Authorization = authority
			var calls int
			var revoke bool
			after := func() {
				calls++
				authority.revoked = revoke
			}
			query := a.QueryRules
			switch branch {
			case "SHEIN", "SHEIN-categories":
				if branch == "SHEIN-categories" {
					in.Draft = goods.OfficialDraftInput{}
				}
				reader := RuleReader{Stores: &rulesFixture{binding: records.saved.Merchant}}
				a.Rules = ruleReadEnd{TargetRuleReader: reader, after: after}
			case "SHEIN-prefill":
				a.LocalDraftBootstrap = func(context.Context, string, string) (record.TargetInput, error) {
					after()
					return in, nil
				}
			case "Shopify", "Shopify-check":
				b := records.saved.Merchant
				b.Platform, b.Site, b.ApplicationType = storecenter.PlatformShopify, "shopify", ""
				b.ApplicationID, b.ApplicationRevision = "gid://shopify/App/32", "shopify-admin-2026-10"
				b.Shopify = storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}
				a.TargetMerchants = &rulesFixture{binding: b}
				a.Records = ruleReadEnd{after: after}
				in.Draft, in.Shopify = goods.OfficialDraftInput{}, &shopify.Input{}
				if branch == "Shopify-check" {
					query = a.CheckShopifyTarget
				}
			case "Walmart-catalog", "Walmart-rules", "Walmart-draft":
				_, _, _, m, _ := walmartFlowFixture(t)
				m.onRules = after
				a.WalmartCatalog = WalmartRuleReader{Stores: walmartRuleList{m}}
				a.WalmartRules = a.WalmartCatalog
				in.Draft, in.StoreID = goods.OfficialDraftInput{}, m.binding.StoreID
				switch branch {
				case "Walmart-catalog":
					in.WalmartRules = &walmart.RuleSelection{FeedType: walmart.MatchFeed}
				case "Walmart-rules":
					in.WalmartRules = &m.rules.Selection
				case "Walmart-draft":
					in.Walmart = &walmart.DraftInput{Selection: m.rules.Selection}
				}
			case "TikTok-catalog", "TikTok-rules":
				_, _, rec, _, _, _ := tiktokUploadFixture(t, tiktok.LocalReplication)
				m := tiktokRuleEnd{tiktokUploadRules: tiktokUploadRules{rec.saved.Merchant, *rec.saved.TikTokRuleSnapshot}, after: after}
				a.TikTokCatalog, a.TikTokRules = TikTokRuleReader{Stores: m}, m
				in.Draft, in.StoreID = goods.OfficialDraftInput{}, m.binding.StoreID
				in.TikTokRules = &tiktok.RuleSelection{}
				if branch == "TikTok-rules" {
					in.TikTokRules = &m.rules.Selection
				}
			}
			ctx := materialsReadContext()
			result, err := query(ctx, in)
			require.NoError(t, err)
			require.Equal(t, in.StoreID, result.Merchant.StoreID)
			require.Equal(t, 1, calls)
			switch branch {
			case "SHEIN":
				require.NotEmpty(t, result.Rules.Linked)
			case "SHEIN-categories":
				require.NotEmpty(t, result.Rules.Categories)
				require.Empty(t, result.Rules.Linked)
			case "SHEIN-prefill":
				require.Equal(t, &in, result.InitialInput)
			case "Shopify", "Shopify-check":
				require.EqualValues(t, 4, result.Shopify.PriorRevision)
			case "Walmart-catalog":
				require.NotNil(t, result.WalmartCatalog)
			case "Walmart-rules", "Walmart-draft":
				require.NotNil(t, result.Walmart)
			case "TikTok-catalog":
				require.NotNil(t, result.TikTokCatalog)
			case "TikTok-rules":
				require.NotNil(t, result.TikTok)
			}
			revoke = true
			result, err = query(ctx, in)
			require.Equal(t, 2, calls, "the final read must run once per query")
			require.ErrorIs(t, err, preparation.ErrForbidden)
			require.Zero(t, result)
			result, err = query(ctx, in)
			require.ErrorIs(t, err, preparation.ErrForbidden)
			require.Zero(t, result)
			require.Equal(t, 2, calls, "no access at entry")
		})
	}
}

func TestQueryRulesFinalSource(t *testing.T) {
	for _, what := range []string{
		"source-replaced", "source-unavailable", "collection-revoked", "TikTok-source-replaced",
		"organization", "actor", "member", "cancel", "partial-error", "prefill-error", "revision-set",
	} {
		t.Run(what, func(t *testing.T) {
			a, records, auth := materialsApplication(t)
			s := records.saved.Source
			ctx, cancel := context.WithCancel(materialsReadContext())
			defer cancel()
			appAuth := &temuQueryRevocableAuth{scope: auth.scope}
			collectionAuth := &temuQueryRevocableAuth{scope: auth.scope}
			a.Authorization = appAuth
			items, err := collection.NewService(uploadCollections{}, collectionAuth, uploadUnusedSources{})
			require.NoError(t, err)
			repo := &uploadSources{source: s}
			prep, err := preparation.NewService(repo, items, auth)
			require.NoError(t, err)
			original := catalog.PublishedSnapshot{
				Identity:      catalog.SnapshotIdentity{TenantID: auth.scope.OrganizationID, ProductKey: s.Source.ProductKey},
				PublicationID: s.Source.PublicationID, Version: s.Source.Version,
				Snapshot: catalog.ProductSnapshot{Title: "Original"},
			}
			a.Sources, err = preparation.NewSourceSelector(prep, items, repo, uploadCatalog{original})
			require.NoError(t, err)
			called := 0
			r := ruleReadEnd{TargetRuleReader: a.Rules, after: func() {
				called++
				switch what {
				case "source-replaced", "TikTok-source-replaced":
					repo.source.CollectionRevision++
				case "source-unavailable":
					repo.source.ID = uuid.NewString()
				case "collection-revoked":
					collectionAuth.revoked = true
				case "organization":
					appAuth.scope.OrganizationID = "org-b"
				case "actor":
					appAuth.scope.ActorID = "actor-b"
				case "member":
					appAuth.scope.MemberID = "member-b"
				case "cancel":
					cancel()
				}
			}}
			if what == "partial-error" {
				r.ruleError = record.ErrUnavailable
			}
			a.Rules = r
			in := records.saved.Input
			if what == "TikTok-source-replaced" {
				_, _, rec, _, _, _ := tiktokUploadFixture(t, tiktok.LocalReplication)
				m := tiktokRuleEnd{tiktokUploadRules: tiktokUploadRules{rec.saved.Merchant, *rec.saved.TikTokRuleSnapshot}, after: r.after}
				a.TikTokRules = m
				in.Draft, in.StoreID, in.TikTokRules = goods.OfficialDraftInput{}, m.binding.StoreID, &m.rules.Selection
			}
			if what == "prefill-error" || what == "revision-set" {
				a.LocalDraftBootstrap = func(context.Context, string, string) (record.TargetInput, error) { return in, record.ErrConflict }
				if what == "revision-set" {
					in.ExpectedRevision = 1
				}
			}
			result, err := a.QueryRules(ctx, in)
			require.Equal(t, 1, called)
			if what == "revision-set" {
				require.NoError(t, err)
				require.Nil(t, result.InitialInput)
				return
			}
			switch what {
			case "partial-error":
				require.ErrorIs(t, err, record.ErrUnavailable)
			case "prefill-error":
				require.ErrorIs(t, err, record.ErrConflict)
			case "source-unavailable":
				require.ErrorIs(t, err, preparation.ErrNotFound)
			default:
				require.ErrorIs(t, err, preparation.ErrForbidden)
			}
			require.Zero(t, result)
		})
	}
}
