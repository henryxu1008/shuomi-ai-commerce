package preparation

import (
	"context"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

// StageQuery fixes the original source selection before counting. The listing
// stage, source kind and keyword only restrict the matching total and page.
type StageQuery struct {
	PreparationID, StoreID, ShopifyShopKey, SupplierHash string
	SourceIDs                                            []string
	Stage, SourceKind, Batch                             string
	Page                                                 collection.Query
}

func (q StageQuery) Stages() []string {
	switch q.Stage {
	case "all":
		return []string{"waiting", "ready", "missing", "uploaded", "review"}
	case "waiting":
		return []string{"waiting", "ready"}
	default:
		return []string{q.Stage}
	}
}

func (q StageQuery) Validate() error {
	if !collection.ValidID(q.PreparationID) || !collection.ValidID(q.StoreID) ||
		q.ShopifyShopKey != "" && !collection.ValidID(q.ShopifyShopKey) || len(q.SupplierHash) != 64 ||
		q.SourceKind != "" && !collection.ValidSourceKind(q.SourceKind) || q.Page.Validate() != nil ||
		!slices.Contains([]string{"all", "waiting", "ready", "missing", "uploaded", "review"}, q.Stage) || len(q.SourceIDs) > 1000 {
		return ErrInvalid
	}
	for _, id := range q.SourceIDs {
		if !collection.ValidID(id) {
			return ErrInvalid
		}
	}
	return nil
}

// Counts and Total contain only facts resolved without Product Review.
// Reviews must be validated by their owner even outside the requested page.
type StageWindow struct {
	Counts           map[string]int64
	Total, Remaining int64
	Items            []SourceStageFacts
}

// Read projection of existing owners; none of these values is a new durable state.
type SourceStageFacts struct {
	SourceID                string
	ProductKey              string
	Stage                   string
	MatchesSource           bool
	RecordID                string
	RecordRevision          int64
	EffectiveVersion        uint64
	Ready                   bool
	PublishedRecordID       string
	OptimizationOperationID string
	Optimization            OperationItem
}

// The visitor receives one bounded batch of original items and their
// owner-validated proposals from the same read-only snapshot.
type StageReviewVisitor func([]SourceStageFacts, map[string]review.Record) error

type StageFactsReader interface {
	ReadStageWindow(context.Context, Scope, StageQuery, StageReviewVisitor) (StageWindow, error)
	LatestOptimization(context.Context, Scope, string, string) (OperationItem, error)
}
