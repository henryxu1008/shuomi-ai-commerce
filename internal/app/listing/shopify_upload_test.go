package listingapp

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

type shopifyFixtureKernel struct {
	*uploadKernel
	*submission.ExecutionKernel
}

func (k shopifyFixtureKernel) Acquire(ctx context.Context, c submission.AcquireExecutionCommand) (submission.ExecutionAcquisition, error) {
	return k.uploadKernel.Acquire(ctx, c)
}
func (k shopifyFixtureKernel) ReadIntent(ctx context.Context, scope submission.ExecutionScope, key string) (submission.ExecutionAttempt, error) {
	return k.uploadKernel.ReadIntent(ctx, scope, key)
}
func (k shopifyFixtureKernel) Complete(ctx context.Context, claim submission.ExecutionClaim, evidence submission.ExecutionEvidence) (submission.ExecutionAttempt, error) {
	return k.uploadKernel.Complete(ctx, claim, evidence)
}
func (k shopifyFixtureKernel) MarkUnknown(ctx context.Context, claim submission.ExecutionClaim, reason submission.UnknownReason) (submission.ExecutionAttempt, error) {
	return k.uploadKernel.MarkUnknown(ctx, claim, reason)
}
func (k shopifyFixtureKernel) Expire(ctx context.Context, scope submission.ExecutionScope, id string) (submission.ExecutionAttempt, error) {
	return k.uploadKernel.Expire(ctx, scope, id)
}

type shopifyUploadFixtureRepository struct {
	tiktokUploadKernelRepository
	rejectSend bool
}

func (r *shopifyUploadFixtureRepository) VerifyShopifySend(ctx context.Context, claim submission.ExecutionClaim) error {
	value, err := r.Get(ctx, claim.Scope, claim.AttemptID)
	if err != nil {
		return err
	}
	if r.rejectSend || value.Status != submission.ExecutionClaimed || value.FenceEpoch != claim.FenceEpoch || value.ClaimOwnerID != claim.OwnerID {
		return submission.ErrExecutionClaimRejected
	}
	return nil
}

type shopifyDraftFixture struct {
	binding         storecenter.ProductMerchantBinding
	writes          int
	preflight, send error
	changeCatalog   func()
}

func (f *shopifyDraftFixture) StartDeadline() time.Time { return time.Now().Add(5 * time.Second) }

func (f *shopifyDraftFixture) Binding(context.Context, collection.Scope, string, string) (storecenter.ProductMerchantBinding, error) {
	return f.binding, nil
}
func (f *shopifyDraftFixture) VerifyDraftWrite(_ context.Context, _ collection.Scope, expected storecenter.ProductMerchantBinding) (ShopifyDraftWriter, error) {
	if expected != f.binding {
		return nil, record.ErrConflict
	}
	if f.changeCatalog != nil {
		f.changeCatalog()
	}
	return f, f.preflight
}
func (f *shopifyDraftFixture) Create(_ context.Context, draft shopify.Draft) (shopify.ProductObservation, error) {
	if draft.SourceKey == "" || draft.Currency != "USD" || draft.Variants[0].Price != "12.50" {
		return shopify.ProductObservation{}, errors.New("incorrect Shopify draft")
	}
	f.writes++
	return shopify.ProductObservation{ID: "gid://shopify/Product/57", Status: "DRAFT", Media: []string{"PROCESSING"}}, f.send
}

func TestShopifyUploadRetainsDraftAndDoesNotResendUnknown(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "platform draft", true: "response lost"}[lost], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			uploader, scope, records, legacy, ledger, receipts, _ := uploadFixture(t)
			repository := &shopifyUploadFixtureRepository{tiktokUploadKernelRepository: tiktokUploadKernelRepository{kernel: ledger}}
			kernel, err := submission.NewExecutionKernel(repository)
			require.NoError(t, err)
			uploader.dependencies.Kernel = shopifyFixtureKernel{ledger, kernel}
			saved := &records.saved
			saved.Merchant.Platform, saved.Merchant.Site, saved.Merchant.ApplicationType = storecenter.PlatformShopify, "shopify", ""
			saved.Merchant.ApplicationID, saved.Merchant.ApplicationRevision = "gid://shopify/App/32", "shopify-admin-2026-10"
			saved.Merchant.Shopify = storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}
			saved.Input.Draft, saved.Result, saved.ImageObservations = goods.OfficialDraftInput{}, goods.OfficialDraft{}, nil
			saved.Input.Shopify = &shopify.Input{Currency: "USD", Prices: []string{"12.50"}}
			inventory := uploader.dependencies.Assets.(uploadAssets).inventory
			inventory.Scope.TargetPlatform = "product"
			inventory.Assets = []asset.ApprovedAsset{}
			uploader.dependencies.Assets = uploadAssets{inventory}
			draft, err := shopify.BuildDraft(*saved.Input.Shopify, catalog.ProductSnapshot{Title: "Original"}, inventory, "USD")
			require.NoError(t, err)
			saved.Shopify, saved.InventoryHash, saved.RulesHash = &draft, collection.Digest(inventory), collection.Digest(saved.Merchant.Shopify)
			require.True(t, record.PublicationReady(*saved))

			store := &shopifyDraftFixture{binding: saved.Merchant, preflight: errors.New("authorization changed")}
			uploader.dependencies.ShopifyStores = store
			failed, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
			require.NoError(t, err)
			require.Equal(t, submission.ExecutionNotSent, failed.Status)
			require.Zero(t, store.writes)
			store.preflight = nil
			repository.rejectSend = true
			refused, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
			require.NoError(t, err)
			require.Equal(t, submission.ExecutionNotSent, refused.Status)
			require.Zero(t, store.writes, "a legacy in-memory permit cannot override the Product send check")
			repository.rejectSend = false

			selected, err := uploader.dependencies.Sources.SelectForExecution(ctx, scope, saved.Source.ID)
			require.NoError(t, err)
			_, _, original, err := selected.Read(ctx)
			require.NoError(t, err)
			adopted := original
			adopted.Version++
			adopted.PublicationID, adopted.Snapshot.Title = "review:english", "Reviewed English title"
			id := uuid.NewString()
			reviews := &effectiveReviewFixture{record: review.Record{
				ID: id, Org: scope.OrganizationID, Owner: scope.ActorID, State: "applied", Revision: 2,
				Policy: "title-review-v1", Before: original.Snapshot.Title, Title: adopted.Snapshot.Title, BasePublicationID: original.PublicationID,
				Input:    review.CreateInput{ProductKey: original.Identity.ProductKey, BaseVersion: original.Version},
				Original: reviewproposal.Proposal{Changes: []reviewproposal.FieldChange{{Field: "title", Value: adopted.Snapshot.Title}}},
				Receipt:  &review.Receipt{ProposalID: id, Actor: scope.ActorID, Revision: 2, ProductVersion: adopted.Version, PublicationID: adopted.PublicationID, At: time.Now()},
			}}
			catalogHead := effectiveVersions{original.Version: original, adopted.Version: adopted}
			product := EffectiveProductReader{Reviews: reviews, Snapshots: catalogHead}
			uploader.dependencies.ShopifyCurrentContent = product.RequireCurrentShopifyContent
			_, err = uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
			require.ErrorIs(t, err, record.ErrNotReady, "the retained target revision does not protect an outdated Catalog head")
			require.Zero(t, store.writes)
			delete(catalogHead, adopted.Version)
			store.changeCatalog = func() { catalogHead[adopted.Version] = adopted }
			refused, err = uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
			require.NoError(t, err)
			require.Equal(t, submission.ExecutionNotSent, refused.Status, "recheck the current approved content after Shopify verification")
			require.Zero(t, store.writes)
			delete(catalogHead, adopted.Version)
			store.changeCatalog = nil
			if lost {
				store.send = errors.New("response lost")
			}
			intentKey := uuid.NewString()
			result, err := uploader.Upload(ctx, scope, intentKey, saved.ID)
			require.NoError(t, err)
			if lost {
				require.Equal(t, submission.ExecutionOutcomeUnknown, result.Status)
				require.Empty(t, receipts.receipts)
				_, err = uploader.readOriginalShopifyDraft(ctx, scope, saved.Source.ID, saved.Merchant.StoreID, result.AttemptID)
				require.ErrorIs(t, err, record.ErrForbidden, "an unconfirmed creation cannot authorize a channel publication")
			} else {
				require.Equal(t, submission.ExecutionSucceeded, result.Status)
				require.Equal(t, "gid://shopify/Product/57", result.Shopify.ID)
				require.Equal(t, "DRAFT", result.Shopify.Status)
				_, e := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
				require.ErrorIs(t, e, record.ErrConflict, "a second command cannot claim this receipt")
				require.Equal(t, 1, store.writes)

				original, err := uploader.readOriginalShopifyDraft(ctx, scope, saved.Source.ID, saved.Merchant.StoreID, result.AttemptID)
				require.NoError(t, err)
				require.Equal(t, result.Shopify.ID, original.receipt.Shopify.ID)
				require.Equal(t, saved.ID, original.target.ID)
				require.Equal(t, 1, store.writes, "an existing draft is read without creating another one")

				_, err = uploader.readOriginalShopifyDraft(ctx, scope, uuid.NewString(), saved.Merchant.StoreID, result.AttemptID)
				require.ErrorIs(t, err, record.ErrConflict, "an existing product cannot authorize a different listing source")

				binding := store.binding
				store.binding.ConnectionRevision++
				_, err = uploader.readOriginalShopifyDraft(ctx, scope, saved.Source.ID, saved.Merchant.StoreID, result.AttemptID)
				require.ErrorIs(t, err, record.ErrConflict, "a changed installation must not inherit the original confirmation")
				store.binding = binding

				target := *saved
				saved.EffectiveVersion++
				_, err = uploader.readOriginalShopifyDraft(ctx, scope, saved.Source.ID, saved.Merchant.StoreID, result.AttemptID)
				require.ErrorIs(t, err, record.ErrConflict, "an edited target must be reconciled with the originally confirmed draft")
				*saved = target

				other := scope
				other.ActorID, other.MemberID = "actor-b", "member-b"
				uploader.dependencies.Authorization.(*uploadAuth).scope = other
				_, err = uploader.readOriginalShopifyDraft(ctx, other, saved.Source.ID, saved.Merchant.StoreID, result.AttemptID)
				require.ErrorIs(t, err, record.ErrForbidden, "a same-organization member cannot publish using another member's receipt")
				uploader.dependencies.Authorization.(*uploadAuth).scope = scope
				require.Equal(t, 1, store.writes)
			}
			again, err := uploader.Upload(ctx, scope, intentKey, saved.ID)
			require.NoError(t, err)
			require.Equal(t, result.Status, again.Status)
			if lost {
				operation := preparation.Operation{Owner: scope, Input: preparation.OperationInput{
					Action: preparation.OperationUpload, StoreID: saved.Merchant.StoreID,
				}}
				item := preparation.OperationItem{SourceID: saved.Source.ID, RecordID: saved.ID,
					RecordRevision: saved.Revision, Status: preparation.ItemUnknown, ResultReference: result.AttemptID}
				merchants := &rulesFixture{binding: saved.Merchant}
				app := Application{Records: records, PublicationReceipts: receipts, TargetMerchants: merchants}
				before, err := app.operationItemView(ctx, operation, item)
				require.NoError(t, err)
				require.Equal(t, item, before.OperationItem)
				observation := shopify.ProductObservation{ID: "gid://shopify/Product/57", Status: "DRAFT", Media: []string{"PROCESSING"}}
				proof, err := submission.NewShopifyDraftResolution(receipts.intents[intentKey], *saved, ledger.attempts[intentKey], observation)
				require.NoError(t, err)
				_, err = receipts.ResolveOfficial(ctx, proof)
				require.NoError(t, err)
				for range 2 {
					view, err := app.operationItemView(ctx, operation, item)
					require.NoError(t, err)
					require.Equal(t, item, view.OperationItem)
					require.Nil(t, view.ConfirmedProduct)
					require.Equal(t, &observation, view.ConfirmedShopify)
				}
				merchants.binding.Shopify.ShopKey = uuid.NewString()
				view, err := app.operationItemView(ctx, operation, item)
				require.ErrorIs(t, err, record.ErrForbidden)
				require.Nil(t, view.ConfirmedShopify)
			}
			require.Equal(t, 1, store.writes)
			require.Zero(t, legacy.publishes)
		})
	}
}

type stagingDraftFixture struct {
	shopifyDraftFixture
	expiredBeforeSend bool
	stageError        error
	stageDelay        time.Duration
	accessRevoked     bool
	calls             []string
	sent              shopify.Draft
}

func (f *stagingDraftFixture) VerifyDraftWrite(ctx context.Context, scope collection.Scope, expected storecenter.ProductMerchantBinding) (ShopifyDraftWriter, error) {
	f.calls = append(f.calls, "verify")
	_, err := f.shopifyDraftFixture.VerifyDraftWrite(ctx, scope, expected)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (f *stagingDraftFixture) StageImages(_ context.Context, images [][]byte) ([]string, error) {
	time.Sleep(f.stageDelay)
	f.calls = append(f.calls, "stage")
	if len(images) != 1 || string(images[0]) != "approved bytes" {
		return nil, errors.New("wrong staged content")
	}
	if f.accessRevoked {
		f.preflight = errors.New("store authorization changed while staging")
	}
	return []string{"https://shopify-staged-uploads.storage.googleapis.com/tmp/123/products/abc/image.png"}, f.stageError
}

func (f *stagingDraftFixture) StartDeadline() time.Time {
	if f.expiredBeforeSend {
		return time.Now().Add(-time.Second)
	}
	return f.shopifyDraftFixture.StartDeadline()
}

func (f *stagingDraftFixture) Create(ctx context.Context, draft shopify.Draft) (shopify.ProductObservation, error) {
	f.calls = append(f.calls, "create")
	if f.expiredBeforeSend {
		return shopify.ProductObservation{}, errors.New("draft write authorization expired")
	}
	f.sent = draft
	return f.shopifyDraftFixture.Create(ctx, draft)
}

type expandedShopifyDraftFixture struct {
	shopifyDraftFixture
	expired          bool
	staged           int
	preparationUntil time.Time
	sendUntil        time.Time
}

func (f *expandedShopifyDraftFixture) VerifyDraftWrite(_ context.Context, _ collection.Scope, _ storecenter.ProductMerchantBinding) (ShopifyDraftWriter, error) {
	return f, nil
}

func (f *expandedShopifyDraftFixture) StartDeadline() time.Time {
	if f.expired {
		return time.Now().Add(-time.Second)
	}
	return time.Now().Add(5 * time.Second)
}

func (f *expandedShopifyDraftFixture) StageImages(ctx context.Context, images [][]byte) ([]string, error) {
	f.preparationUntil, _ = ctx.Deadline()
	f.staged = len(images)
	var urls []string
	for i := range images {
		urls = append(urls, fmt.Sprintf("https://shopify-staged-uploads.storage.googleapis.com/tmp/123/products/abc/image-%d.png", i+1))
	}
	return urls, nil
}

func (f *expandedShopifyDraftFixture) Create(ctx context.Context, draft shopify.Draft) (shopify.ProductObservation, error) {
	f.sendUntil, _ = ctx.Deadline()
	if len(draft.Images) != 12 || draft.Variants[0].ImageIndex != 12 {
		return shopify.ProductObservation{}, errors.New("incorrect expanded draft")
	}
	return f.shopifyDraftFixture.Create(ctx, draft)
}

func TestExpandedShopifyDraftSharesCappedPreparationAndRetainsOriginalSend(t *testing.T) {
	ctx, finish := context.WithTimeout(context.Background(), 45*time.Second)
	defer finish()
	uploader, scope, records, _, ledger, receipts, _ := uploadFixture(t)
	kernel, err := submission.NewExecutionKernel(&shopifyUploadFixtureRepository{tiktokUploadKernelRepository: tiktokUploadKernelRepository{kernel: ledger}})
	require.NoError(t, err)
	uploader.dependencies.Kernel = shopifyFixtureKernel{ledger, kernel}
	saved := &records.saved
	saved.Merchant.Platform, saved.Merchant.Site, saved.Merchant.ApplicationType = storecenter.PlatformShopify, "shopify", ""
	saved.Merchant.ApplicationID, saved.Merchant.ApplicationRevision = "gid://shopify/App/32", "shopify-admin-2026-10"
	saved.Merchant.Shopify = storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}
	saved.Input.Draft, saved.Result, saved.ImageObservations = goods.OfficialDraftInput{}, goods.OfficialDraft{}, nil
	inventory := uploader.dependencies.Assets.(uploadAssets).inventory
	inventory.Scope.TargetPlatform, inventory.Assets = "product", nil
	saved.Input.Shopify = &shopify.Input{Currency: "USD", Prices: []string{"12.50"}}
	for i := range 12 {
		id := fmt.Sprintf("fixture-image-%d", i+1)
		inventory.Assets = append(inventory.Assets, asset.ApprovedAsset{ID: id,
			URL: fmt.Sprintf("https://localhost:36522/%s.png", id), Role: asset.RoleGallery, GenerationEvidence: &asset.GenerationEvidence{}})
		saved.Input.Shopify.ImageIDs = append(saved.Input.Shopify.ImageIDs, id)
	}
	saved.Input.Shopify.VariantImageIDs = saved.Input.Shopify.ImageIDs[11:]
	uploader.dependencies.Assets = uploadAssets{inventory}
	uploader.dependencies.ShopifyGeneratedImages = func(context.Context, asset.SourceSelection, asset.ApprovedAsset, int64) ([]byte, error) {
		return []byte("approved bytes"), nil
	}
	draft, err := shopify.BuildDraft(*saved.Input.Shopify, catalog.ProductSnapshot{Title: "Original"}, inventory, "USD")
	require.NoError(t, err)
	saved.Shopify, saved.InventoryHash, saved.RulesHash = &draft, collection.Digest(inventory), collection.Digest(saved.Merchant.Shopify)
	store := &expandedShopifyDraftFixture{shopifyDraftFixture: shopifyDraftFixture{binding: saved.Merchant}, expired: true}
	uploader.dependencies.ShopifyStores = store

	stopped, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionNotSent, stopped.Status)
	require.Equal(t, 12, store.staged)
	require.Zero(t, store.writes)

	store.expired = false
	store.send = errors.New("response lost")
	originalKey := uuid.NewString()
	result, err := uploader.Upload(ctx, scope, originalKey, saved.ID)
	require.NoError(t, err)
	require.Equal(t, 5*time.Second, store.sendUntil.Sub(store.preparationUntil))
	require.Equal(t, submission.ExecutionOutcomeUnknown, result.Status)
	replayed, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionOutcomeUnknown, replayed.Status)
	require.Equal(t, 1, store.writes)

	observation := shopify.ProductObservation{ID: "gid://shopify/Product/57", Status: "DRAFT", Media: make([]string, 12)}
	for i := range observation.Media {
		observation.Media[i] = "READY"
	}
	proof, err := submission.NewShopifyDraftResolution(receipts.intents[originalKey], *saved, ledger.attempts[originalKey], observation)
	require.NoError(t, err)
	_, err = receipts.ResolveOfficial(ctx, proof)
	require.NoError(t, err)
	_, err = uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.ErrorIs(t, err, record.ErrConflict)
	recovered, err := uploader.Upload(ctx, scope, originalKey, saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionSucceeded, recovered.Status)
	require.Equal(t, observation, *recovered.Shopify)
	require.Equal(t, 1, store.writes)
}

func TestShopifyUploadRechecksAccessAndPreservesFrozenGalleryAfterStaging(t *testing.T) {
	ctx := context.Background()
	uploader, scope, records, _, ledger, receipts, _ := uploadFixture(t)
	kernel, err := submission.NewExecutionKernel(&shopifyUploadFixtureRepository{tiktokUploadKernelRepository: tiktokUploadKernelRepository{kernel: ledger}})
	require.NoError(t, err)
	uploader.dependencies.Kernel = shopifyFixtureKernel{ledger, kernel}
	saved := &records.saved
	saved.Merchant.Platform, saved.Merchant.Site, saved.Merchant.ApplicationType = storecenter.PlatformShopify, "shopify", ""
	saved.Merchant.ApplicationID, saved.Merchant.ApplicationRevision = "gid://shopify/App/32", "shopify-admin-2026-10"
	saved.Merchant.Shopify = storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}
	saved.Input.Draft, saved.Result, saved.ImageObservations = goods.OfficialDraftInput{}, goods.OfficialDraft{}, nil
	const generated = "https://localhost:36522/approved.png"
	const public = "https://example.com/gallery.jpg"
	saved.Input.Shopify = &shopify.Input{Currency: "USD", Prices: []string{"12.50"}, ImageIDs: []string{"public", "generated"}, VariantImageIDs: []string{"generated"}}
	inventory := uploader.dependencies.Assets.(uploadAssets).inventory
	inventory.Scope.TargetPlatform = "product"
	inventory.Assets = []asset.ApprovedAsset{
		{ID: "generated", URL: generated, Role: asset.RoleMain, GenerationEvidence: &asset.GenerationEvidence{}},
		{ID: "public", URL: public, Role: asset.RoleGallery},
	}
	uploader.dependencies.Assets = uploadAssets{inventory}
	store := &stagingDraftFixture{shopifyDraftFixture: shopifyDraftFixture{binding: saved.Merchant}, stageError: errors.New("temporary stage failed")}
	var revokeWhileReading, replaceWhileReading bool
	uploader.dependencies.ShopifyGeneratedImages = func(_ context.Context, selection asset.SourceSelection, selected asset.ApprovedAsset, limit int64) ([]byte, error) {
		store.calls = append(store.calls, "read")
		require.Equal(t, scope.OrganizationID, selection.TenantID)
		require.Equal(t, inventory.Scope.ProductKey, selection.ProductKey)
		require.Equal(t, inventory.Scope.SourceSnapshotVersion, selection.EffectiveCatalogVersion)
		require.Equal(t, inventory.Assets[0], selected)
		require.Positive(t, limit)
		if revokeWhileReading {
			store.preflight = errors.New("store authorization changed while reading approved images")
		}
		if replaceWhileReading {
			replacement := inventory
			replacement.Assets = append([]asset.ApprovedAsset(nil), inventory.Assets...)
			replacement.Assets[0].Width = 1024
			uploader.dependencies.Assets = uploadAssets{replacement}
		}
		return []byte("approved bytes"), nil
	}
	draft, err := shopify.BuildDraft(*saved.Input.Shopify, catalog.ProductSnapshot{Title: "Original"}, inventory, "USD")
	require.NoError(t, err)
	saved.Shopify, saved.InventoryHash, saved.RulesHash = &draft, collection.Digest(inventory), collection.Digest(saved.Merchant.Shopify)
	uploader.dependencies.ShopifyStores = store

	failed, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionNotSent, failed.Status)
	require.Equal(t, []string{"read", "verify", "stage"}, store.calls)
	require.Zero(t, store.writes)

	store.calls, store.stageError, store.accessRevoked = nil, nil, true
	revoked, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionNotSent, revoked.Status)
	require.Equal(t, []string{"read", "verify", "stage", "verify"}, store.calls)
	require.Zero(t, store.writes)

	store.calls, store.preflight, store.accessRevoked, revokeWhileReading = nil, nil, false, true
	revoked, err = uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionNotSent, revoked.Status)
	require.Equal(t, []string{"read", "verify"}, store.calls)
	require.Zero(t, store.writes)

	store.calls, store.preflight, revokeWhileReading, replaceWhileReading = nil, nil, false, true
	replaced, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionNotSent, replaced.Status)
	require.Equal(t, []string{"read"}, store.calls)
	require.Zero(t, store.writes)

	store.calls, replaceWhileReading = nil, false
	uploader.dependencies.Assets = uploadAssets{inventory}
	originalKey := uuid.NewString()
	result, err := uploader.Upload(ctx, scope, originalKey, saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionSucceeded, result.Status)
	require.Equal(t, []string{"read", "verify", "stage", "verify", "create"}, store.calls)
	require.Len(t, receipts.receipts, 1)
	require.Equal(t, public, store.sent.Images[0].URL)
	require.Contains(t, store.sent.Images[1].URL, "shopify-staged-uploads.storage.googleapis.com")
	require.Equal(t, 2, store.sent.Variants[0].ImageIndex)
	require.Equal(t, generated, saved.Shopify.Images[1].URL)

	replay, err := uploader.Upload(ctx, scope, originalKey, saved.ID)
	require.NoError(t, err)
	require.Equal(t, result, replay)
	require.Equal(t, 1, store.writes)
}

func TestShopifyUploadStagesManualSourceForDurableExecution(t *testing.T) {
	ctx := context.Background()
	uploader, scope, records, _, ledger, receipts, _ := uploadFixture(t)
	kernel, err := submission.NewExecutionKernel(&shopifyUploadFixtureRepository{tiktokUploadKernelRepository: tiktokUploadKernelRepository{kernel: ledger}})
	require.NoError(t, err)
	uploader.dependencies.Kernel = shopifyFixtureKernel{ledger, kernel}
	saved := &records.saved
	saved.Merchant.Platform, saved.Merchant.Site, saved.Merchant.ApplicationType = storecenter.PlatformShopify, "shopify", ""
	saved.Merchant.ApplicationID, saved.Merchant.ApplicationRevision = "gid://shopify/App/32", "shopify-admin-2026-10"
	saved.Merchant.Shopify = storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}
	saved.Input.Draft, saved.Result, saved.ImageObservations = goods.OfficialDraftInput{}, goods.OfficialDraft{}, nil
	saved.Input.Shopify = &shopify.Input{Currency: "USD", Prices: []string{"12.50"}, ImageIDs: []string{"manual"}, VariantImageIDs: []string{"manual"}}
	const original = "https://localhost:36520/source-media-assets/product-source/upload.jpg"
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	inventory := uploader.dependencies.Assets.(uploadAssets).inventory
	inventory.Scope.TargetPlatform = "product"
	manual := asset.ApprovedAsset{ID: "manual", URL: original, Role: asset.RoleMain, SourceApproval: &asset.SourceApprovalProvenance{
		ManualMedia: &asset.ManualImageReference{Hash: digest, Bytes: int64(len("approved bytes"))},
	}}
	inventory.Assets = []asset.ApprovedAsset{manual}
	uploader.dependencies.Assets = uploadAssets{inventory}
	store := &stagingDraftFixture{shopifyDraftFixture: shopifyDraftFixture{binding: saved.Merchant}, stageError: errors.New("fixture staging failure")}
	uploader.dependencies.ShopifyManualImages = func(_ context.Context, actual collection.Scope, approved asset.ApprovedAsset, maximum int64) ([]byte, error) {
		require.Equal(t, scope, actual)
		require.Equal(t, manual, approved)
		require.Positive(t, maximum)
		store.calls = append(store.calls, "read")
		return []byte("approved bytes"), nil
	}
	draft, err := shopify.BuildDraft(*saved.Input.Shopify, catalog.ProductSnapshot{Title: "Original"}, inventory, "USD")
	require.NoError(t, err)
	saved.Shopify, saved.InventoryHash, saved.RulesHash = &draft, collection.Digest(inventory), collection.Digest(saved.Merchant.Shopify)
	uploader.dependencies.ShopifyStores = store

	selectionCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	selected, err := uploader.dependencies.Sources.SelectForExecution(selectionCtx, scope, saved.Source.ID)
	require.NoError(t, err)
	_, _, originalSnapshot, err := selected.Read(selectionCtx)
	require.NoError(t, err)
	reader := EffectiveProductReader{
		Reviews:   &effectiveReviewFixture{},
		Snapshots: effectiveVersions{originalSnapshot.Version: originalSnapshot},
	}
	uploader.dependencies.ShopifyCurrentContent = reader.RequireCurrentShopifyContent

	repo := &activityAuthorizationRepo{
		op: preparation.Operation{ID: uuid.NewString(), Owner: scope, Input: preparation.OperationInput{
			Action: preparation.OperationUpload, StoreID: saved.Merchant.StoreID, PreparationID: saved.Source.PreparationID, ExpectedRevision: 1,
		}},
		item: preparation.OperationItem{SourceID: saved.Source.ID, RecordID: saved.ID, RecordRevision: saved.Revision, Status: preparation.ItemPending},
	}
	owner, err := preparation.NewOperationService(&preparation.Service{}, unusedOperationOwner{}, repo)
	require.NoError(t, err)
	_, err = owner.WithExecution(noSendOperationAuthorization{uploader.dependencies.Authorization.(*uploadAuth)})
	require.NoError(t, err)
	activities := OperationActivities{Operations: owner, Repository: repo, Uploader: uploader}
	process := func() (preparation.OperationItem, error) {
		return activities.Process(ctx, OperationExecution{OrganizationID: scope.OrganizationID, OperationID: repo.op.ID}, saved.Source.ID)
	}
	blocked, err := process()
	require.NoError(t, err)
	require.Equal(t, preparation.ItemFailed, blocked.Status)
	require.Contains(t, blocked.Note, "未发送")
	require.Equal(t, []string{"read", "verify", "stage"}, store.calls)
	require.Zero(t, store.writes)
	require.Empty(t, receipts.receipts)

	store.stageError, store.calls, store.expiredBeforeSend = nil, nil, true
	repo.op.ID = uuid.NewString()
	repo.item.Status, repo.item.ResultReference, repo.item.Note = preparation.ItemPending, "", ""
	expired, err := process()
	require.NoError(t, err)
	require.Equal(t, preparation.ItemFailed, expired.Status)
	require.Contains(t, expired.Note, "未发送")
	require.Equal(t, []string{"read", "verify", "stage", "verify"}, store.calls)
	require.Zero(t, store.writes)
	require.Empty(t, receipts.receipts)
	store.expiredBeforeSend = false

	// The collection owner's proof expires after five seconds. Slow staging
	// must not prevent this unchanged, still-authorized draft from being sent.
	store.stageError, store.calls, store.stageDelay = nil, nil, 5150*time.Millisecond
	repo.op.ID = uuid.NewString()
	repo.item.Status, repo.item.ResultReference, repo.item.Note = preparation.ItemPending, "", ""
	result, err := process()
	require.NoError(t, err)
	require.Equal(t, preparation.ItemSucceeded, result.Status)
	require.Equal(t, []string{"read", "verify", "stage", "verify", "create"}, store.calls)
	require.Len(t, receipts.receipts, 1)
	require.Contains(t, store.sent.Images[0].URL, "shopify-staged-uploads.storage.googleapis.com")
	require.Equal(t, 1, store.sent.Variants[0].ImageIndex)
	require.Equal(t, original, saved.Shopify.Images[0].URL)
	confirmedDraft, err := uploader.readOriginalShopifyDraft(ctx, scope, saved.Source.ID, saved.Merchant.StoreID, result.ResultReference)
	require.NoError(t, err)
	require.Equal(t, []string{digest}, confirmedDraft.imageHashes)
	require.Equal(t, 1, store.writes)
}
