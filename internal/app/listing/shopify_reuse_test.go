package listingapp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

type reuseFixture struct {
	scope    collection.Scope
	item     collection.Item
	ref      submission.ShopifyDraftReference
	store    *shopifyDraftFixture
	records  *uploadRecords
	auth     *uploadAuth
	reviews  *effectiveReviewFixture
	versions effectiveVersions
	receipts *uploadOfficial
	service  *ShopifyReuseService
}

func (f *reuseFixture) ReadItem(_ context.Context, id string) (collection.ItemDetail, error) {
	if id != f.item.ID {
		return collection.ItemDetail{}, collection.ErrNotFound
	}
	return collection.ItemDetail{Item: f.item}, nil
}

func (f *reuseFixture) ListShopifyDrafts(_ context.Context, scope collection.Scope, itemID, after, receiptID string, limit int) ([]submission.ShopifyDraftReference, error) {
	if f.scope != scope || f.item.ID != itemID || receiptID != "" && receiptID != f.ref.ReceiptID || after != "" || limit < 1 {
		return nil, nil
	}
	return []submission.ShopifyDraftReference{f.ref}, nil
}

func newReuseFixture(t *testing.T, locale string, points ...string) *reuseFixture {
	t.Helper()
	return newReuseFixtureWithSKU(t, locale, "", points...)
}

func newReuseFixtureWithSKU(t *testing.T, locale, sku string, points ...string) *reuseFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var variants []catalog.Variant
	if sku != "" {
		variants = []catalog.Variant{{SourceID: sku, SKU: sku}}
	}
	uploader, scope, records, _, ledger, receipts, auth := uploadFixture(t, variants...)
	repository := &shopifyUploadFixtureRepository{tiktokUploadKernelRepository: tiktokUploadKernelRepository{kernel: ledger}}
	kernel, err := submission.NewExecutionKernel(repository)
	require.NoError(t, err)
	uploader.dependencies.Kernel = shopifyFixtureKernel{ledger, kernel}
	saved := &records.saved
	selected, err := uploader.dependencies.Sources.SelectForExecution(ctx, scope, saved.Source.ID)
	require.NoError(t, err)
	_, _, original, err := selected.Read(ctx)
	require.NoError(t, err)
	adopted := original
	adopted.Version = 2
	adopted.PublicationID = "review:approved"
	adopted.Snapshot.Title = "Oak & linen case"
	adopted.Snapshot.Description = "Solid oak & linen. Two compartments."
	if locale == "fr-FR" {
		adopted.Snapshot.Title = "Boîte en chêne et lin"
		adopted.Snapshot.Description = "Chêne massif et lin. Deux compartiments."
	}
	selection, err := reviewproposal.NewContentSelection(locale, []string{"title", "description"})
	require.NoError(t, err)
	if len(points) > 0 {
		selection.SellingPoints, selection.SellingPointsCount = true, len(points)
		adopted.Snapshot.SellingPoints = append([]string{}, points...)
	}
	id := uuid.NewString()
	r := review.Record{ID: id, Org: scope.OrganizationID, Owner: scope.ActorID, Input: review.CreateInput{ProductKey: original.Identity.ProductKey, BaseVersion: 1},
		Execution: &review.ExecutionProvenance{ContentSelection: selection, Scope: agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID},
			RunID: uuid.NewString(), RequestKey: uuid.NewString(),
			Binding:       agent.Binding{ContextKind: "acquisition", ContextID: "context", ProductKey: original.Identity.ProductKey, CatalogVersion: "1", PublicationID: original.PublicationID, TargetPlatform: "product"},
			Configuration: agent.ConfigurationSnapshotRef{Kind: "agent-configuration-v1", ID: uuid.NewString(), Digest: strings.Repeat("a", 64)},
			Mode:          agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: uuid.NewString(), Digest: strings.Repeat("b", 64)}},
		Policy: reviewproposal.ContentPolicyVersion, BasePublicationID: original.PublicationID, State: "pending", Revision: 1,
		Content: &review.ContentPayload{Selection: selection, Before: []review.ContentValue{{Field: "title", Value: original.Snapshot.Title}, {Field: "description", Value: original.Snapshot.Description}},
			After: []review.ContentValue{{Field: "title", Value: adopted.Snapshot.Title}, {Field: "description", Value: adopted.Snapshot.Description}}},
		Original: reviewproposal.Proposal{Validation: reviewproposal.ValidationResult{Valid: true, EvaluatedChanges: 2}, Changes: []reviewproposal.FieldChange{{Field: "title", Value: adopted.Snapshot.Title, EvidenceIDs: []string{"source"}}, {Field: "description", Value: adopted.Snapshot.Description, EvidenceIDs: []string{"source"}}}}}
	if len(points) > 0 {
		before, err := json.Marshal(original.Snapshot.SellingPoints)
		require.NoError(t, err)
		after, err := json.Marshal(points)
		require.NoError(t, err)
		r.Content.Before = append(r.Content.Before, review.ContentValue{Field: "selling_points", Value: string(before)})
		r.Content.After = append(r.Content.After, review.ContentValue{Field: "selling_points", Value: string(after)})
		r.Original.Changes = append(r.Original.Changes, reviewproposal.FieldChange{Field: "selling_points", Value: string(after), EvidenceIDs: []string{"source"}})
		r.Original.Validation.EvaluatedChanges++
	}
	require.NoError(t, r.Decide(scope.ActorID, review.DecisionInput{Action: "accept", ExpectedRevision: 1}))
	r.State = "applied"
	r.Receipt = &review.Receipt{ProposalID: id, Actor: scope.ActorID, Revision: r.Revision, ProductVersion: adopted.Version, PublicationID: adopted.PublicationID, At: time.Now()}
	require.NoError(t, review.ValidateStoredRecord(r))
	reviews := &effectiveReviewFixture{record: r}
	versions := effectiveVersions{1: original, 2: adopted}
	reader := EffectiveProductReader{Reviews: reviews, Snapshots: versions}
	uploader.dependencies.Products = reader
	uploader.dependencies.ShopifyCurrentContent = reader.RequireCurrentShopifyContent
	saved.Merchant.Platform, saved.Merchant.Site, saved.Merchant.ApplicationType = storecenter.PlatformShopify, "shopify", ""
	saved.Merchant.ApplicationID, saved.Merchant.ApplicationRevision = "gid://shopify/App/32", "shopify-admin-2026-10"
	saved.Merchant.Shopify = storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}
	saved.Input.Draft, saved.Result, saved.ImageObservations = goods.OfficialDraftInput{}, goods.OfficialDraft{}, nil
	saved.EffectiveVersion, saved.Input.EffectiveVersion = 2, 2
	saved.ApplyReceiptID, saved.Input.ApplyReceiptID = id, id
	saved.ProductHash = collection.Digest(adopted.Snapshot)
	saved.Input.Shopify = &shopify.Input{Currency: "USD", Prices: []string{"12.50"}}
	inventory := uploader.dependencies.Assets.(uploadAssets).inventory
	inventory.Scope.TargetPlatform = "product"
	inventory.Scope.SourceSnapshotVersion = 2
	inventory.Assets = []asset.ApprovedAsset{}
	uploader.dependencies.Assets = uploadAssets{inventory}
	draft, err := shopify.BuildDraft(*saved.Input.Shopify, adopted.Snapshot, inventory, "USD")
	require.NoError(t, err)
	saved.Shopify, saved.InventoryHash, saved.RulesHash = &draft, collection.Digest(inventory), collection.Digest(saved.Merchant.Shopify)
	require.True(t, record.PublicationReady(*saved))
	store := &shopifyDraftFixture{binding: saved.Merchant}
	uploader.dependencies.ShopifyStores = store
	result, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionSucceeded, result.Status)
	f := &reuseFixture{scope: scope, item: collection.Item{ID: saved.Source.CollectionItemID, Source: saved.Source.Source, Revision: 1},
		ref:   submission.ShopifyDraftReference{SourceID: saved.Source.ID, StoreID: saved.Merchant.StoreID, RecordID: saved.ID, ReceiptID: result.AttemptID},
		store: store, records: records, auth: auth, reviews: reviews, versions: versions, receipts: receipts}
	f.service = &ShopifyReuseService{Authorization: auth, Items: f, Index: f, Upload: uploader, Products: reader}
	return f
}

func TestShopifyReuseReferencesOnlyExplicitSellingPoints(t *testing.T) {
	points := []string{"Linen lining", "Two compartments"}
	f := newReuseFixture(t, "en-US", points...)
	got, err := f.service.Preview(context.Background(), f.item.ID, f.ref.ReceiptID)
	require.NoError(t, err)
	require.Equal(t, points, got.Source.SellingPoints)
	require.Equal(t, f.versions[2].Snapshot.Description, got.Content.ShortDescription)
	got.Source.SellingPoints[0] = "Edited"
	require.Equal(t, points, f.versions[2].Snapshot.SellingPoints)
}

func TestShopifyReuseNoPublicationOrSourceMutation(t *testing.T) {
	for _, locale := range []string{"en-US", "fr-FR"} {
		t.Run(locale, func(t *testing.T) {
			f := newReuseFixture(t, locale)
			ctx := context.Background()
			original := collection.Digest(f.records.saved)
			receipts := collection.Digest(f.receipts.receipts)
			catalog := collection.Digest(f.versions)
			history, err := f.service.History(ctx, f.item.ID, "")
			require.NoError(t, err)
			require.Len(t, history.Drafts, 1)
			source := history.Drafts[0]
			require.Equal(t, f.ref.ReceiptID, source.ReceiptID)
			require.Equal(t, "DRAFT", source.Status)
			require.Equal(t, locale, source.Language)
			require.Equal(t, "available", source.State)
			preview, err := f.service.Preview(ctx, f.item.ID, source.ReceiptID)
			require.NoError(t, err)
			require.Equal(t, source, preview.Source)
			require.Equal(t, "walmart-us", preview.Market)
			require.Equal(t, "en-US", preview.Language)
			if locale == "en-US" {
				require.Equal(t, "pending_completion", preview.State)
				require.Equal(t, f.versions[2].Snapshot.Title, preview.Content.ProductName)
				require.Equal(t, f.versions[2].Snapshot.Description, preview.Content.ShortDescription)
			} else {
				require.Equal(t, "pending_localization", preview.State)
				require.Empty(t, preview.Content.ProductName)
				require.Empty(t, preview.Content.ShortDescription)
			}
			require.Empty(t, preview.Source.SellingPoints)
			wire, err := json.Marshal(preview)
			require.NoError(t, err)
			for _, private := range []string{"12.50", f.ref.StoreID, f.store.binding.Shopify.ShopKey, "gid://", "inventory", "<p>", "approvedAt", "applyReceiptId"} {
				require.NotContains(t, string(wire), private)
			}
			again, err := f.service.Preview(ctx, f.item.ID, source.ReceiptID)
			require.NoError(t, err)
			require.Equal(t, preview, again)
			require.Equal(t, 1, f.store.writes)
			require.Equal(t, original, collection.Digest(f.records.saved))
			require.Equal(t, receipts, collection.Digest(f.receipts.receipts))
			require.Equal(t, catalog, collection.Digest(f.versions))
		})
	}
}

func TestShopifyReuseFailsClosedOnStaleOrForeignSource(t *testing.T) {
	ctx := context.Background()
	for name, modify := range map[string]func(*reuseFixture){
		"scope revoked":                  func(f *reuseFixture) { f.auth.denied = true },
		"different member":               func(f *reuseFixture) { f.auth.scope.MemberID = "other" },
		"different actor":                func(f *reuseFixture) { f.auth.scope.ActorID = "other" },
		"different organization":         func(f *reuseFixture) { f.auth.scope.OrganizationID = "other" },
		"different product":              func(f *reuseFixture) { f.item.Source.ProductKey = "other" },
		"different item same product":    func(f *reuseFixture) { f.item.ID = uuid.NewString() },
		"different original publication": func(f *reuseFixture) { f.item.Source.PublicationID = uuid.NewString() },
		"archived item":                  func(f *reuseFixture) { now := time.Now(); f.item.ArchivedAt = &now },
		"not owned":                      func(f *reuseFixture) { f.item.Source.Kind = "acquisition" },
		"different shop":                 func(f *reuseFixture) { f.store.binding.Shopify.ShopKey = uuid.NewString() },
		"forged record":                  func(f *reuseFixture) { f.ref.RecordID = uuid.NewString() },
		"missing receipt":                func(f *reuseFixture) { delete(f.receipts.receipts, f.ref.ReceiptID) },
		"wrong status":                   func(f *reuseFixture) { f.receipts.receipts[f.ref.ReceiptID].Shopify.Status = "ACTIVE" },
		"unreviewed description":         func(f *reuseFixture) { f.reviews.record.Content.After[1].Value = "Unreviewed" },
		"missing review":                 func(f *reuseFixture) { f.reviews.record = review.Record{} },
		"foreign review":                 func(f *reuseFixture) { f.reviews.record.Owner = "other" },
		"edited original target":         func(f *reuseFixture) { f.records.saved.Shopify.Title = "not original" },
		"different head":                 func(f *reuseFixture) { p := f.versions[2]; p.Version++; p.Snapshot.Title = "Latest"; f.versions[3] = p },
	} {
		t.Run(name, func(t *testing.T) {
			f := newReuseFixture(t, "en-US")
			modify(f)
			preview, err := f.service.Preview(ctx, f.item.ID, f.ref.ReceiptID)
			require.Error(t, err)
			require.Empty(t, preview)
			require.Equal(t, 1, f.store.writes)
		})
	}
}

func TestShopifyReuseHistoryNamesOldVersionRatherThanSubstitutingCurrent(t *testing.T) {
	f := newReuseFixture(t, "en-US")
	ctx := context.Background()
	original := f.versions[2]
	head := original
	head.Version = 3
	head.Snapshot.Title = "Latest title"
	f.versions[3] = head
	history, err := f.service.History(ctx, f.item.ID, "")
	require.NoError(t, err)
	require.Len(t, history.Drafts, 1)
	require.Equal(t, "changed", history.Drafts[0].State)
	require.Equal(t, uint64(2), history.Drafts[0].Version)
	require.Equal(t, original.Snapshot.Title, history.Drafts[0].Title)
	require.Empty(t, history.Drafts[0].Description)
	_, err = f.service.Preview(ctx, f.item.ID, f.ref.ReceiptID)
	require.ErrorIs(t, err, preparation.ErrConflict)
	_, err = f.service.Preview(ctx, f.item.ID, uuid.NewString())
	require.ErrorIs(t, err, preparation.ErrNotFound)
	delete(f.versions, 3)
	f.reviews.record = review.Record{}
	history, err = f.service.History(ctx, f.item.ID, "")
	require.NoError(t, err)
	require.Equal(t, "unconfirmed", history.Drafts[0].State)
	require.Empty(t, history.Drafts[0].Language)
}

func TestShopifyReuseRequiresCurrentApprovalForEachField(t *testing.T) {
	a := fieldApprovals{human: map[string]bool{"text": true, "points": true, "edit": true}}
	text := review.AppliedPublicationReference{Policy: reviewproposal.ContentPolicyVersion, ProposalID: "text", ContentSelection: reviewproposal.ContentSelection{Title: true, Description: true, TargetLanguage: "en-US"}}
	point := review.AppliedPublicationReference{Policy: reviewproposal.ContentPolicyVersion, ProposalID: "points", ContentSelection: reviewproposal.ContentSelection{SellingPoints: true, SellingPointsCount: 2, TargetLanguage: "en-US"}}
	check := func(lang string, points bool, refs ...review.AppliedPublicationReference) {
		t.Helper()
		got, ok := a.copyLanguage(refs, 2)
		require.Equal(t, lang, got)
		require.Equal(t, points, ok)
	}
	check("en-US", true, point, text)
	check("en-US", false, text)
	check("", false, point)
	check("", false, review.AppliedPublicationReference{Policy: "title-review-v1"}, text)
	edit := review.AppliedPublicationReference{Policy: reviewproposal.ContentPolicyVersion, ProposalID: "edit", ContentSelection: reviewproposal.ContentSelection{Description: true, TargetLanguage: "fr-FR"}}
	check("", false, edit, text)
	edit.ContentSelection.TargetLanguage = "en-US"
	check("en-US", false, edit, text)
	a.human["edit"] = false
	check("", false, edit, text)
	point.ContentSelection.SellingPointPosition = 1
	check("en-US", false, point, text)
}

func TestShopifyReuseChecksTheActualStoredCopyAndVersion(t *testing.T) {
	for name, alter := range map[string]func(*record.TargetRecord){
		"changed title":       func(v *record.TargetRecord) { v.Shopify.Title = "Rewritten in Shopify" },
		"changed description": func(v *record.TargetRecord) { v.Shopify.DescriptionHTML = "<p>Different copy</p>" },
		"other confirmation":  func(v *record.TargetRecord) { v.Input.ApplyReceiptID = uuid.NewString() },
		"other version":       func(v *record.TargetRecord) { v.Input.EffectiveVersion++ },
		"other source":        func(v *record.TargetRecord) { v.Input.SourceID = uuid.NewString() },
	} {
		t.Run(name, func(t *testing.T) {
			f := newReuseFixture(t, "en-US")
			// Model a valid retained intent, not a record corrupted after its retention.
			alter(&f.records.saved)
			key := f.receipts.receipts[f.ref.ReceiptID].IntentKey
			intent := f.receipts.intents[key]
			intent.RecordHash = collection.Digest(f.records.saved)
			intent.InputHash = submission.OfficialIntentInputHash(intent)
			require.NoError(t, submission.ValidateOfficialIntent(intent))
			f.receipts.intents[key] = intent
			preview, err := f.service.Preview(context.Background(), f.item.ID, f.ref.ReceiptID)
			require.Error(t, err)
			require.Empty(t, preview)
		})
	}
}

type reuseAccess struct {
	scope   collection.Scope
	manages int
	allow   int
}

func (a *reuseAccess) Authorize(_ context.Context, p string) (collection.Scope, error) {
	switch p {
	case preparation.PermissionRead:
		return a.scope, nil
	case preparation.PermissionManage:
		a.manages++
		if a.manages <= a.allow {
			return a.scope, nil
		}
	}
	return collection.Scope{}, preparation.ErrForbidden
}

type reuseReadOnlyStore struct {
	*shopifyDraftFixture
	allowed bool
}

func (s *reuseReadOnlyStore) Binding(_ context.Context, _ collection.Scope, storeID, purpose string) (storecenter.ProductMerchantBinding, error) {
	if !s.allowed || purpose != storecenter.ProductPurposeShopifyDraftRead || storeID != s.binding.StoreID {
		return storecenter.ProductMerchantBinding{}, preparation.ErrForbidden
	}
	return s.binding, nil
}

type advancingReview struct {
	*effectiveReviewFixture
	advance func()
}

func (a advancingReview) ReadAppliedPublication(ctx context.Context, scope review.Scope, product string, version uint64, publication string) (review.Record, error) {
	r, err := a.effectiveReviewFixture.ReadAppliedPublication(ctx, scope, product, version, publication)
	a.advance()
	return r, err
}

func TestShopifyReuseRechecksBeforeReturningATemporaryCopy(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixture(t, "en-US")
	gate := &reuseAccess{scope: f.scope}
	f.service.Authorization = gate
	store := &reuseReadOnlyStore{shopifyDraftFixture: f.store, allowed: true}
	f.service.Upload.dependencies.ShopifyStores = store
	history, err := f.service.History(ctx, f.item.ID, "")
	require.NoError(t, err)
	require.Len(t, history.Drafts, 1)
	require.Zero(t, gate.manages)
	preview := func() (WalmartTextPreview, error) { return f.service.Preview(ctx, f.item.ID, f.ref.ReceiptID) }
	_, err = preview()
	require.ErrorIs(t, err, preparation.ErrForbidden)
	gate.manages, gate.allow = 0, 1
	_, err = preview()
	require.ErrorIs(t, err, preparation.ErrForbidden, "manage access revoked while reading")
	gate.manages, gate.allow = 0, 50
	store.allowed = false
	_, err = preview()
	require.ErrorIs(t, err, preparation.ErrForbidden, "store access revoked after history")
	store.allowed = true
	_, err = preview()
	require.NoError(t, err)
	f.service.Products.Reviews = advancingReview{f.reviews, func() { p := f.versions[2]; p.Version++; p.Snapshot.Title = "New title"; f.versions[3] = p }}
	result, err := preview()
	require.ErrorIs(t, err, preparation.ErrConflict, "source advanced while checking the old receipt")
	require.Empty(t, result)
	require.Equal(t, 1, f.store.writes)
}

func TestShopifyReuseCopyDoesNotSatisfyWalmartRequirements(t *testing.T) {
	f := newReuseFixture(t, "en-US")
	preview, err := f.service.Preview(context.Background(), f.item.ID, f.ref.ReceiptID)
	require.NoError(t, err)
	// A synthetic target schema exercises the real full-feed validator. None of
	// these category, attribute, identifier, price or SKU choices comes from Shopify.
	selection := walmart.RuleSelection{FeedType: walmart.FullFeed, Version: "5-test", ProductType: "Storage"}
	rules := walmart.RuleSnapshot{Selection: selection, Header: walmart.FeedHeader{BusinessUnit: "WALMART_US", Locale: "en", Version: selection.Version},
		Schema: []byte(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","required":["MPItem"],"properties":{"MPItem":{"type":"array","items":{"required":["Visible"],"properties":{"Visible":{"required":["Storage"],"properties":{"Storage":{"required":["productName","shortDescription","material"],"properties":{"material":{"enum":["Oak"]}}}}}}}}}}`)}
	sku := walmart.SKUInput{SourceSKUKey: "source-1", Identifier: walmart.Identifier{Type: "GTIN", ID: "00012345678905"}, Condition: "New", Price: json.Number("29.95"), ShippingWeight: json.Number("1"),
		Visible: map[string]any{"productName": preview.Content.ProductName, "shortDescription": preview.Content.ShortDescription}}
	build := func(sel walmart.RuleSelection, s walmart.SKUInput) error {
		_, err := walmart.BuildDraft(walmart.DraftInput{Selection: sel, SKUs: []walmart.SKUInput{s}}, rules, "walmart-store", f.item.Source.ProductKey, []string{"source-1"})
		return err
	}
	require.Error(t, build(selection, sku), "required target material missing")
	sku.Visible["material"] = "Oak"
	require.NoError(t, build(selection, sku))
	category := selection
	category.ProductType = "Shirts"
	require.Error(t, build(category, sku))
	wrong := sku
	wrong.SourceSKUKey = "shopify-sku"
	require.Error(t, build(selection, wrong))
	sku.Price = ""
	require.Error(t, build(selection, sku))
}

type reuseBindingPolicyFixture struct {
	ShopifyExecutionStore
	scope    collection.Scope
	bindings shopifyReuseStores
	calls    map[string]int
}

func (f *reuseBindingPolicyFixture) Binding(_ context.Context, scope collection.Scope, id, purpose string) (storecenter.ProductMerchantBinding, error) {
	f.calls[id]++
	b, allowed := f.bindings[id]
	if !allowed || scope != f.scope || purpose != storecenter.ProductPurposeShopifyDraftRead {
		return storecenter.ProductMerchantBinding{}, preparation.ErrUnavailable
	}
	return b, nil
}

func TestShopifyReuseResponseStorePolicy(t *testing.T) {
	f := newReuseFixture(t, "en-US")
	a := f.store.binding
	b := a
	b.StoreID = uuid.NewString()
	stores := shopifyReuseStores{a.StoreID: a, b.StoreID: b}
	store := &reuseBindingPolicyFixture{scope: f.scope, bindings: shopifyReuseStores{a.StoreID: a, b.StoreID: b}, calls: map[string]int{}}
	f.service.Upload.dependencies.ShopifyStores = store
	require.NoError(t, f.service.recheckStores(context.Background(), f.scope, stores))
	require.Equal(t, map[string]int{a.StoreID: 1, b.StoreID: 1}, store.calls)
	t.Run("missing permission denies", func(t *testing.T) {
		delete(store.bindings, b.StoreID)
		require.ErrorIs(t, f.service.recheckStores(context.Background(), f.scope, stores), preparation.ErrForbidden)
	})
	t.Run("different application denies", func(t *testing.T) {
		b.ApplicationID = uuid.NewString()
		store.bindings[b.StoreID] = b
		require.ErrorIs(t, f.service.recheckStores(context.Background(), f.scope, stores), preparation.ErrForbidden)
	})
}
