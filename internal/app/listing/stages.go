package listingapp

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"slices"
	"strings"
	"time"
)

type StageReviewReader interface {
	Read(context.Context, review.Scope, string) (review.Record, error)
	ReadMany(context.Context, review.Scope, []string) (map[string]review.Record, error)
}
type ReviewProjection struct {
	Facts   preparation.StageFactsReader
	Reviews StageReviewReader
}

func (p ReviewProjection) pending(ctx context.Context, scope collection.Scope, item preparation.OperationItem, productKey string, version uint64) (bool, error) {
	if item.Status == preparation.ItemPending || item.Status == preparation.ItemRunning || item.Status == preparation.ItemUnknown {
		return true, nil
	}
	if item.Status != preparation.ItemReview {
		return false, nil
	}
	state, err := p.reviewState(ctx, scope, item, productKey, version)
	return err == nil && state != "rejected", err
}

func (p ReviewProjection) reviewState(ctx context.Context, scope collection.Scope, item preparation.OperationItem, productKey string, version uint64) (string, error) {
	if p.Reviews == nil {
		return "", record.ErrUnavailable
	}
	v, err := p.Reviews.Read(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, item.ResultReference)
	if err != nil {
		return "", record.ErrUnavailable
	}
	return boundReviewState(v, scope, item, productKey, version)
}

func boundReviewState(v review.Record, scope collection.Scope, item preparation.OperationItem, productKey string, version uint64) (string, error) {
	if v.ID != item.ResultReference || v.Org != scope.OrganizationID || v.Owner != scope.ActorID || v.Input.ProductKey != productKey || v.Input.BaseVersion != version {
		return "", record.ErrConflict
	}
	return v.State, nil
}
func (p ReviewProjection) RequireUploadReady(ctx context.Context, scope collection.Scope, saved record.TargetRecord) error {
	if p.Facts == nil {
		return record.ErrUnavailable
	}
	item, err := p.Facts.LatestOptimization(ctx, scope, saved.Source.ID, saved.Input.StoreID)
	if errors.Is(err, preparation.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.RecordID != "" && (item.RecordID != saved.ID || item.RecordRevision != saved.Revision) {
		return nil
	}
	pending, err := p.pending(ctx, scope, item, saved.Source.Source.ProductKey, saved.EffectiveVersion)
	if err != nil {
		return err
	}
	if pending {
		return record.ErrNotReady
	}
	return nil
}

type SourceSummary struct {
	Source    preparation.SourceItem `json:"source"`
	Title     string                 `json:"title"`
	SKU       string                 `json:"sku,omitempty"`
	Thumbnail string                 `json:"thumbnail,omitempty"`
}
type StageItem struct {
	Summary     *SourceSummary             `json:"summary"`
	SourceID    string                     `json:"sourceId"`
	Stage       string                     `json:"stage"`
	OperationID string                     `json:"operationId,omitempty"`
	Review      *preparation.OperationItem `json:"review,omitempty"`
}
type StagePage struct {
	Items      []StageItem      `json:"items"`
	Total      int64            `json:"total"`
	BatchTotal int64            `json:"batchTotal"`
	Counts     map[string]int64 `json:"counts"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

func validStage(v string) bool {
	return v == "all" || v == "waiting" || v == "missing" || v == "ready" || v == "review" || v == "uploaded"
}
func (a *Application) Stages(ctx context.Context, id, storeID, stage string, q collection.Query, sourceKind string, planIDs ...string) (StagePage, error) {
	out := StagePage{Items: []StageItem{}, Counts: map[string]int64{"all": 0, "waiting": 0, "missing": 0, "ready": 0, "review": 0, "uploaded": 0}}
	if sourceKind != "" && !collection.ValidSourceKind(sourceKind) || a.StageProjection.Facts == nil || !collection.ValidID(id) || !collection.ValidID(storeID) || !validStage(stage) || q.Validate() != nil {
		return out, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return out, err
	}
	prep, err := a.Preparations.Read(ctx, id)
	if err != nil {
		return out, err
	}
	out.BatchTotal = prep.Count
	var sourceIDs []string
	if len(planIDs) > 1 {
		return out, preparation.ErrInvalid
	}
	if len(planIDs) == 1 && planIDs[0] != "" {
		if a.UploadPlans == nil {
			return out, record.ErrUnavailable
		}
		plan, e := a.UploadPlans.Read(ctx, planIDs[0])
		if e != nil {
			return out, e
		}
		sourceIDs, e = uploadPlanStageSelection(plan, id, storeID)
		if e != nil {
			return out, e
		}
		out.BatchTotal = plan.Count
	}

	if a.TargetMerchants == nil {
		return out, record.ErrUnavailable
	}
	binding, err := a.TargetMerchants.ReadTargetMerchant(ctx, scope, storeID)
	if err != nil {
		return out, err
	}
	if !validTargetMerchant(scope, storeID, binding) {
		return out, record.ErrForbidden
	}
	query := preparation.StageQuery{
		PreparationID: id, StoreID: storeID, ShopifyShopKey: binding.Shopify.ShopKey, SupplierHash: binding.SupplierIdentityHash,
		SourceIDs: sourceIDs, Stage: stage, SourceKind: sourceKind, Batch: prep.Name, Page: q,
	}
	window, err := a.StageProjection.Facts.ReadStageWindow(ctx, scope, query)
	if err != nil {
		return StagePage{}, err
	}
	if window.Counts["all"] != out.BatchTotal {
		return StagePage{}, record.ErrConflict
	}
	out.Counts, out.Total = window.Counts, window.Total
	for _, f := range window.Items {
		entry := StageItem{SourceID: f.SourceID, Stage: f.Stage}
		if f.Stage == "review" {
			entry.OperationID = f.OptimizationOperationID
		}
		out.Items = append(out.Items, entry)
	}
	if err := a.StageProjection.addStageReviews(ctx, scope, query, window, &out); err != nil {
		return StagePage{}, err
	}
	ids := make([]string, 0, len(out.Items))
	page := make(map[string]*StageItem, len(out.Items))
	for i := range out.Items {
		item := &out.Items[i]
		page[item.SourceID] = item
		ids = append(ids, item.SourceID)
	}
	err = a.Sources.VisitPage(ctx, scope, id, ids, func(source preparation.SourceItem, snapshot catalog.PublishedSnapshot) {
		summary := &SourceSummary{Source: source, Title: snapshot.Snapshot.Title}
		if variants := snapshot.Snapshot.Variants; len(variants) > 0 {
			summary.SKU = variants[0].SKU
		}
		if images := SourceImages(snapshot); len(images) > 0 {
			summary.Thumbnail = images[0].URL
		}
		page[source.ID].Summary = summary
	})
	if err != nil {
		return StagePage{}, err
	}
	current, e := a.TargetMerchants.ReadTargetMerchant(ctx, scope, storeID)
	if e != nil || current != binding {
		return StagePage{}, record.ErrForbidden
	}
	fresh, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err == nil && fresh != scope {
		err = record.ErrForbidden
	}
	if err != nil {
		return StagePage{}, err
	}
	return out, nil
}

// Only proposals on the exact current revision can still change the count.
// Merge their owner-validated results with the ordered page, retaining at
// most one page plus a single batch of candidates.
func (p ReviewProjection) addStageReviews(ctx context.Context, scope collection.Scope, q preparation.StageQuery, window preparation.StageWindow, out *StagePage) error {
	pending := window.Reviews
	after := ""
	stages := q.Stages()
	remaining := window.Remaining
	for n := window.ReviewCount; n > 0; {
		if p.Reviews == nil || len(pending) == 0 || int64(len(pending)) > n {
			return record.ErrUnavailable
		}
		refs := make([]string, len(pending))
		for i, f := range pending {
			if f.SourceID <= after || f.Optimization.Status != preparation.ItemReview {
				return record.ErrConflict
			}
			after = f.SourceID
			refs[i] = f.Optimization.ResultReference
		}
		records, err := p.Reviews.ReadMany(ctx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, refs)
		if err != nil {
			return record.ErrUnavailable
		}
		for _, f := range pending {
			item := f.Optimization
			state, err := boundReviewState(records[item.ResultReference], scope, item, f.ProductKey, f.EffectiveVersion)
			if err != nil {
				return err
			}
			row := StageItem{SourceID: f.SourceID, Stage: f.Stage}
			if state != "rejected" {
				row.Stage, row.OperationID, row.Review = "review", f.OptimizationOperationID, &item
			}
			out.Counts[row.Stage]++
			if !f.MatchesSource || !slices.Contains(stages, row.Stage) {
				continue
			}
			out.Total++
			if row.SourceID <= q.Page.After {
				continue
			}
			remaining++
			out.Items = append(out.Items, row)
		}
		slices.SortFunc(out.Items, func(a, b StageItem) int { return strings.Compare(a.SourceID, b.SourceID) })
		out.Items = out.Items[:min(len(out.Items), q.Page.Limit)]
		n -= int64(len(pending))
		if n > 0 {
			pending, err = p.Facts.ListStageReviews(ctx, scope, q, after)
			if err != nil {
				return err
			}
		}
	}
	if remaining > int64(q.Page.Limit) {
		if len(out.Items) != q.Page.Limit {
			return record.ErrConflict
		}
		out.NextCursor = out.Items[len(out.Items)-1].SourceID
	}
	return nil
}

func uploadPlanStageSelection(plan preparation.UploadPlan, prep, store string) ([]string, error) {
	if plan.Input.PreparationID != prep || plan.Input.StoreID != store {
		return nil, record.ErrConflict
	}
	return plan.Input.SourceIDs, nil
}
