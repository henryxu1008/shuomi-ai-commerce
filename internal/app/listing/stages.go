package listingapp

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"strings"
	"time"
)

type StageReviewReader interface {
	Read(context.Context, review.Scope, string) (review.Record, error)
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
	include := func(string) bool { return true }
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
		include, e = uploadPlanStageSelection(plan, id, storeID)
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
	limit := q.Limit
	if limit == 0 {
		limit = 20
	}
	shopifyShopKey := binding.Shopify.ShopKey
	after := ""
	cursorFound := q.After == ""
	last := ""
	for {
		facts, e := a.StageProjection.Facts.ListStageFacts(ctx, scope, id, storeID, shopifyShopKey, binding.SupplierIdentityHash, after)
		if e != nil {
			return out, e
		}
		for _, f := range facts {
			if f.SourceID <= last {
				return out, record.ErrUnavailable
			}
			last = f.SourceID
			if !include(f.SourceID) {
				continue
			}
			current := StageItem{SourceID: f.SourceID, Stage: "waiting"}
			if f.RecordID != "" {
				current.Stage = "missing"
				if f.Ready {
					current.Stage = "ready"
				}
			}
			// Shopify confirms one draft per source and stable shop. Its receipt is
			// still current when the same shop is attached to a replacement Store.
			if f.PublishedRecordID != "" && (shopifyShopKey != "" || f.PublishedRecordID == f.RecordID) {
				current.Stage = "uploaded"
			}
			if f.Optimization.Status != "" && (f.Optimization.RecordID == f.RecordID && f.Optimization.RecordRevision == f.RecordRevision || f.Optimization.RecordID == "" && (f.Optimization.Status == preparation.ItemPending || f.Optimization.Status == preparation.ItemRunning)) {
				pending, e := a.StageProjection.pending(ctx, scope, f.Optimization, f.ProductKey, f.EffectiveVersion)
				if e != nil {
					return out, e
				}
				if pending {
					current.Stage = "review"
					current.OperationID = f.OptimizationOperationID
					if f.Optimization.Status == preparation.ItemReview {
						v := f.Optimization
						current.Review = &v
					}
				}
			}
			out.Counts["all"]++
			out.Counts[current.Stage]++
			if q.After == f.SourceID {
				cursorFound = true
			}
			if !matchesStageFilter(f, current.Stage, stage, q, sourceKind, prep.Name) {
				continue
			}
			out.Total++
			if q.After != "" && f.SourceID <= q.After {
				continue
			}
			if len(out.Items) < limit {
				out.Items = append(out.Items, current)
			} else if out.NextCursor == "" {
				out.NextCursor = out.Items[len(out.Items)-1].SourceID
			}
		}
		if len(facts) < 100 {
			break
		}
		after = facts[len(facts)-1].SourceID
	}
	if !cursorFound {
		return out, preparation.ErrNotFound
	}
	if out.Counts["all"] != out.BatchTotal {
		return out, record.ErrConflict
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
	if shopifyShopKey != "" {
		current, e := a.TargetMerchants.ReadTargetMerchant(ctx, scope, storeID)
		if e != nil || current != binding {
			return StagePage{}, record.ErrForbidden
		}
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

func matchesStageFilter(f preparation.SourceStageFacts, currentStage, stage string, q collection.Query, sourceKind, batch string) bool {
	return (stage == "all" || stage == currentStage || stage == "waiting" && currentStage == "ready") && (sourceKind == "" || f.SourceKind == sourceKind) && (q.Keyword == "" || strings.Contains(strings.ToLower(f.Title+" "+f.ProductKey+" "+f.SKUs+" "+batch), strings.ToLower(q.Keyword)))
}

func uploadPlanStageSelection(plan preparation.UploadPlan, prep, store string) (func(string) bool, error) {
	if plan.Input.PreparationID != prep || plan.Input.StoreID != store {
		return nil, record.ErrConflict
	}
	ids := map[string]bool{}
	for _, id := range plan.Input.SourceIDs {
		ids[id] = true
	}
	return func(id string) bool { return len(ids) == 0 || ids[id] }, nil
}
