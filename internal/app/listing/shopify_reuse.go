package listingapp

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/completiondraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

const historyPageSize = 5

// The index only identifies candidates. Neither History nor Preview calls a
// merchant API, saves a completion head, creates a target or transfers approval.
type ShopifyReuseService struct {
	Authorization preparation.Authorizer
	Items         interface {
		ReadItem(context.Context, string) (collection.ItemDetail, error)
	}
	Index    submission.ShopifyDraftIndex
	Upload   *UploadService
	Products EffectiveProductReader
}

type ShopifyDraftHistory struct {
	ItemID string                `json:"itemId"`
	Drafts []ShopifyDraftSummary `json:"drafts"`
	Next   string                `json:"next,omitempty"`
}

type ShopifyDraftSummary struct {
	ReceiptID     string    `json:"receiptId"`
	Status        string    `json:"status"`
	ObservedAt    time.Time `json:"observedAt"`
	Version       uint64    `json:"version,string"`
	State         string    `json:"state"`
	Title         string    `json:"title"`
	Language      string    `json:"language,omitempty"`
	Description   string    `json:"description,omitempty"`
	SellingPoints []string  `json:"sellingPoints,omitempty"`
	ImageCount    int       `json:"imageCount"`
}

type WalmartTextPreview struct {
	ItemID      string                       `json:"itemId"`
	Source      ShopifyDraftSummary          `json:"source"`
	Market      string                       `json:"market"`
	Language    string                       `json:"language"`
	State       string                       `json:"state"`
	Content     record.WalmartCompletionCopy `json:"content"`
	OriginProof string                       `json:"originProof"`
}

func (s *ShopifyReuseService) item(ctx context.Context, id string, manage bool) (collection.Scope, collection.Item, error) {
	if ctx == nil || s == nil || s.Index == nil || s.Upload == nil || s.Items == nil || s.Authorization == nil {
		return collection.Scope{}, collection.Item{}, preparation.ErrUnavailable
	}
	if !collection.ValidID(id) {
		return collection.Scope{}, collection.Item{}, preparation.ErrInvalid
	}
	scope, err := s.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil || scope.Validate() != nil {
		return collection.Scope{}, collection.Item{}, preparation.ErrForbidden
	}
	if manage {
		writer, err := s.Authorization.Authorize(ctx, preparation.PermissionManage)
		if err != nil || writer != scope {
			return collection.Scope{}, collection.Item{}, preparation.ErrForbidden
		}
	}
	// The collection service enforces current, private item ownership and access.
	detail, err := s.Items.ReadItem(ctx, id)
	if err != nil || detail.Item.ID != id || detail.Item.Source.Kind != "own" || detail.Item.ArchivedAt != nil {
		return collection.Scope{}, collection.Item{}, preparation.ErrForbidden
	}
	return scope, detail.Item, nil
}

func (s *ShopifyReuseService) History(ctx context.Context, itemID, after string) (ShopifyDraftHistory, error) {
	if ctx == nil {
		return ShopifyDraftHistory{}, preparation.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	if after != "" && !collection.ValidID(after) {
		return ShopifyDraftHistory{}, preparation.ErrInvalid
	}
	scope, item, err := s.item(ctx, itemID, false)
	if err != nil {
		return ShopifyDraftHistory{}, err
	}
	refs, err := s.Index.ListShopifyDrafts(ctx, scope, itemID, after, "", historyPageSize+1)
	if err != nil {
		return ShopifyDraftHistory{}, err
	}
	page := ShopifyDraftHistory{ItemID: itemID, Drafts: []ShopifyDraftSummary{}}
	stores := make(shopifyReuseStores)
	for i, ref := range refs {
		if i == historyPageSize {
			page.Next = page.Drafts[i-1].ReceiptID
			break
		}
		source, err := s.summary(ctx, scope, item, ref, stores)
		if err != nil {
			return ShopifyDraftHistory{}, err
		}
		page.Drafts = append(page.Drafts, source)
	}
	if err := s.recheck(ctx, scope, item, false); err != nil {
		return ShopifyDraftHistory{}, err
	}
	if err := s.recheckStores(ctx, scope, stores); err != nil {
		return ShopifyDraftHistory{}, err
	}
	return page, nil
}

func (s *ShopifyReuseService) recheck(ctx context.Context, scope collection.Scope, item collection.Item, manage bool) error {
	current, now, err := s.item(ctx, item.ID, manage)
	if err != nil || current != scope || ctx.Err() != nil {
		return preparation.ErrForbidden
	}
	if now.Source != item.Source || now.Revision != item.Revision {
		return preparation.ErrConflict
	}
	return nil
}

func (s *ShopifyReuseService) Preview(ctx context.Context, itemID, receiptID string) (WalmartTextPreview, error) {
	if ctx == nil {
		return WalmartTextPreview{}, preparation.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	if !collection.ValidID(receiptID) {
		return WalmartTextPreview{}, preparation.ErrInvalid
	}
	scope, item, err := s.item(ctx, itemID, true)
	if err != nil {
		return WalmartTextPreview{}, err
	}
	source, err := s.approvedCopy(ctx, scope, item, receiptID)
	if err != nil {
		return WalmartTextPreview{}, err
	}
	if source.summary.State != "available" || !source.origin.Valid() {
		return WalmartTextPreview{}, preparation.ErrConflict
	}
	result := WalmartTextPreview{ItemID: itemID, Source: source.summary, Market: copydraft.Market, Language: copydraft.Language, State: "pending_localization", OriginProof: source.origin.Proof(scope, item)}
	if source.summary.Language == result.Language {
		candidate := completiondraft.SaveInput{SourceID: source.origin.SourceID, Content: completiondraft.Content{Title: source.summary.Title, Description: source.summary.Description}}
		if err := candidate.Validate(); err != nil {
			return WalmartTextPreview{}, preparation.ErrConflict
		}
		result.Content = record.WalmartCopy(candidate.Content)
		result.State = "pending_completion"
	}
	if err := s.recheck(ctx, scope, item, true); err != nil {
		return WalmartTextPreview{}, err
	}
	if err := s.recheckStores(ctx, scope, shopifyReuseStores{source.store.StoreID: source.store}); err != nil {
		return WalmartTextPreview{}, err
	}
	return result, nil
}

type shopifyReuseStores map[string]storecenter.ProductMerchantBinding

func (s *ShopifyReuseService) recheckStores(ctx context.Context, scope collection.Scope, stores shopifyReuseStores) error {
	for id, retained := range stores {
		current, err := s.Upload.dependencies.ShopifyStores.Binding(ctx, scope, id, storecenter.ProductPurposeShopifyDraftRead)
		if err != nil || !sameShopifyReadBinding(scope, id, current, retained) {
			return preparation.ErrForbidden
		}
	}
	if ctx.Err() != nil {
		return preparation.ErrForbidden
	}
	return nil
}

type copyApproval struct {
	summary    ShopifyDraftSummary
	origin     copydraft.Origin
	store      storecenter.ProductMerchantBinding
	sourceSKUs []string
}

func (s *ShopifyReuseService) approvedCopy(ctx context.Context, scope collection.Scope, item collection.Item, receiptID string) (copyApproval, error) {
	refs, err := s.Index.ListShopifyDrafts(ctx, scope, item.ID, "", receiptID, 1)
	if err != nil {
		return copyApproval{}, err
	}
	if len(refs) != 1 || refs[0].ReceiptID != receiptID {
		return copyApproval{}, preparation.ErrNotFound
	}
	return s.inspectCopy(ctx, scope, item, refs[0])
}

func (s *ShopifyReuseService) summary(ctx context.Context, scope collection.Scope, item collection.Item, ref submission.ShopifyDraftReference, stores shopifyReuseStores) (ShopifyDraftSummary, error) {
	value, err := s.inspectCopy(ctx, scope, item, ref)
	if err != nil {
		return ShopifyDraftSummary{}, err
	}
	if previous, exists := stores[ref.StoreID]; exists && !sameShopifyReadBinding(scope, ref.StoreID, value.store, previous) {
		return ShopifyDraftSummary{}, preparation.ErrForbidden
	}
	stores[ref.StoreID] = value.store
	return value.summary, nil
}

func (s *ShopifyReuseService) inspectCopy(ctx context.Context, scope collection.Scope, item collection.Item, ref submission.ShopifyDraftReference) (copyApproval, error) {
	original, err := s.Upload.loadOriginalShopifyDraft(ctx, scope, ref.SourceID, ref.StoreID, ref.ReceiptID, storecenter.ProductPurposeShopifyDraftRead)
	if err != nil {
		return copyApproval{}, err
	}
	t, r := original.target, original.receipt
	if t.ID != ref.RecordID || t.Source.CollectionItemID != item.ID || t.Source.Source.Kind != "own" ||
		r.ProductKey != item.Source.ProductKey || r.ProductKey != t.Source.Source.ProductKey ||
		t.Input.SourceID != ref.SourceID || t.Input.ApplyReceiptID != t.ApplyReceiptID || t.Input.EffectiveVersion != t.EffectiveVersion ||
		t.TargetID != record.TargetIdentity(scope, ref.SourceID, ref.StoreID) || !record.PublicationReady(t) {
		return copyApproval{}, preparation.ErrConflict
	}
	result := copyApproval{summary: ShopifyDraftSummary{ReceiptID: r.ID, ObservedAt: r.ObservedAt, Version: t.EffectiveVersion, Status: r.Shopify.Status, ImageCount: len(t.Shopify.Images), Title: t.Shopify.Title, State: "unconfirmed"},
		store: r.Binding,
	}
	out := &result.summary
	if item.Source != t.Source.Source {
		out.State = "changed"
	}
	if !collection.ValidID(t.ApplyReceiptID) {
		return result, nil
	}
	reader, ok := s.Products.Snapshots.(catalog.CompleteSnapshotReader)
	lookup, canRead := s.Products.Reviews.(review.AppliedPublicationLookup)
	if !ok || !canRead {
		return copyApproval{}, preparation.ErrUnavailable
	}
	_, _, base, err := original.readSource.Read(ctx)
	if err != nil {
		return copyApproval{}, err
	}
	head, err := reader.GetSnapshot(ctx, base.Identity, t.EffectiveVersion)
	if err != nil {
		return copyApproval{}, preparation.ErrUnavailable
	}
	if head.Identity != base.Identity || head.Version != t.EffectiveVersion || collection.Digest(head.Snapshot) != t.ProductHash {
		out.State = "changed"
		return result, nil
	}
	// ResolveAppliedSnapshot validates and replays each typed patch back to
	// the exact retained base. A receipt for a different field is not approval.
	approvals := fieldApprovals{AppliedPublicationLookup: lookup, human: make(map[string]bool), appliedRevisions: make(map[string]uint64)}
	lineage, err := review.ResolveAppliedSnapshot(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, head, reader, approvals)
	if err != nil || len(lineage.Applied) == 0 || lineage.Applied[0].ProposalID != t.ApplyReceiptID || !reflect.DeepEqual(lineage.Original, base) {
		return result, nil
	}
	language, points := approvals.copyLanguage(lineage.Applied, len(head.Snapshot.SellingPoints))
	if language == "" || head.Snapshot.PlainDescription() == "" {
		return result, nil
	}
	// Reproject only the text using Shopify's actual HTML serializer. No
	// external description, asset URL or latest remote product is substituted.
	copy, err := shopify.PreviewOwnDraft(head.Snapshot, t.Shopify.Currency, t.Input.Shopify.Prices, nil, nil)
	if err != nil || copy.Title != t.Shopify.Title || copy.DescriptionHTML != t.Shopify.DescriptionHTML {
		return result, nil
	}
	// A new catalog publication can land while the approval chain is read.
	// Check freshness last and never substitute the new content.
	current, err := reader.GetCurrentSnapshot(ctx, base.Identity)
	if err != nil {
		return copyApproval{}, preparation.ErrUnavailable
	}
	result.origin = copydraft.Origin{ReceiptID: r.ID, SourceID: ref.SourceID, RecordID: t.ID, RecordRevision: t.Revision,
		ProductVersion: head.Version, PublicationID: head.PublicationID, ProductHash: t.ProductHash,
		ApplyReceiptID: t.ApplyReceiptID, ApplyRevision: approvals.appliedRevisions[t.ApplyReceiptID], Language: language,
		ApprovalHash: collection.Digest(struct {
			Applied   []review.AppliedPublicationReference
			Revisions map[string]uint64
		}{lineage.Applied, approvals.appliedRevisions}),
	}
	if out.State == "changed" || !reflect.DeepEqual(current, head) {
		out.State = "changed"
		return result, nil
	}
	result.sourceSKUs = record.WalmartSourceSKUKeys(head.Snapshot)
	out.Language = language
	out.Description = head.Snapshot.PlainDescription()
	if points {
		out.SellingPoints = slices.Clone(head.Snapshot.SellingPoints)
	}
	out.State = "available"
	return result, nil
}

type fieldApprovals struct {
	review.AppliedPublicationLookup
	human            map[string]bool
	appliedRevisions map[string]uint64
}

func (a fieldApprovals) ReadAppliedPublication(ctx context.Context, scope review.Scope, key string, version uint64, publication string) (review.Record, error) {
	r, err := a.AppliedPublicationLookup.ReadAppliedPublication(ctx, scope, key, version, publication)
	if err == nil && a.appliedRevisions != nil && r.Receipt != nil {
		a.appliedRevisions[r.ID] = r.Receipt.Revision
	}
	if err == nil && r.PolicyAdoption == nil && r.Content != nil && len(r.Content.Decisions) > 0 {
		a.human[r.ID] = r.Content.Decisions[len(r.Content.Decisions)-1].Action == "accept"
	}
	return r, err
}

// The lineage is newest first. A more recent edit of a field supersedes
// the earlier decision, even when the new edit lacks a language or approval.
func (a fieldApprovals) copyLanguage(chain []review.AppliedPublicationReference, n int) (string, bool) {
	var title, desc, points string
	var seenPoints bool
	for _, r := range chain {
		c := r.ContentSelection
		valid := r.Policy == reviewproposal.ContentPolicyVersion && c.Valid() && a.human[r.ProposalID]
		if title == "" && (c.Title || r.Policy == "title-review-v1") {
			if !valid {
				return "", false
			}
			title = c.TargetLanguage
		}
		if desc == "" && c.Description {
			if !valid {
				return "", false
			}
			desc = c.TargetLanguage
		}
		if !seenPoints && c.SellingPoints {
			seenPoints = true
			if valid && c.SellingPointPosition == 0 && n > 0 && c.SellingPointsCount == n {
				points = c.TargetLanguage
			}
		}
	}
	if title == "" || title != desc {
		return "", false
	}
	return title, points == title
}
