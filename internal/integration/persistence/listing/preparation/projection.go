package preparationpersistence

import (
	"context"
	"database/sql"
	"errors"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"strings"
	"unicode"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

type stageRow struct {
	SourceID, ProductKey, RecordID, PublishedRecordID, Stage                                 string
	OptimizationOperationID, OptimizationRecordID, OptimizationStatus, ResultReference, Note string
	RecordRevision, EffectiveVersion, OptimizationRecordRevision                             int64
	Ready, MatchesSource, NeedsReview                                                        bool

	AllCount, WaitingCount, MissingCount, ReadyCount, ReviewCount, UploadedCount, DeferredCount int64
	Total, Remaining                                                                            int64
	CursorFound, Invalid                                                                        bool
}

func (v stageRow) facts() preparation.SourceStageFacts {
	return preparation.SourceStageFacts{
		SourceID: v.SourceID, ProductKey: v.ProductKey, Stage: v.Stage, MatchesSource: v.MatchesSource,
		RecordID: v.RecordID, RecordRevision: v.RecordRevision, EffectiveVersion: uint64(v.EffectiveVersion),
		Ready: v.Ready, PublishedRecordID: v.PublishedRecordID, OptimizationOperationID: v.OptimizationOperationID,
		Optimization: preparation.OperationItem{SourceID: v.SourceID, RecordID: v.OptimizationRecordID,
			RecordRevision: v.OptimizationRecordRevision, Status: v.OptimizationStatus, ResultReference: v.ResultReference, Note: v.Note},
	}
}

// Only case mappings that can occur in the needle are needed. Use Go's own
// simple lower-case table so locale and database collation do not change
// matching (including dotted I and Kelvin sign). Wildcards stay literal.
func stageKeyword(keyword string) (from, to, needle string) {
	needle = strings.ToLower(keyword)
	var upper, lower strings.Builder
	for _, r := range unicode.CaseRanges {
		for c := rune(r.Lo); c <= rune(r.Hi); c++ {
			if l := unicode.ToLower(c); l != c && strings.ContainsRune(needle, l) {
				upper.WriteRune(c)
				lower.WriteRune(l)
			}
		}
	}
	return upper.String(), lower.String(), needle
}

// Build one scoped set before selecting the latest observation per product
// and the latest optimization per source. No JSON search on unfiltered reads.
func (r *Repository) stageFacts(ctx context.Context, scope preparation.Scope, q preparation.StageQuery) (*gorm.DB, error) {
	if scope.Validate() != nil || q.Validate() != nil {
		return nil, preparation.ErrInvalid
	}
	db := r.db.WithContext(ctx)
	receiptStoreID, recordGuard, receiptGuard := q.StoreID, "", ""
	if q.ShopifyShopKey != "" {
		receiptStoreID = q.ShopifyShopKey
		enabled, err := shopifyguard.ProjectionEnabled(db)
		if err != nil {
			return nil, preparation.ErrUnavailable
		}
		if enabled {
			recordGuard = " AND " + visibleShopifyProjection("t", "merchant")
			receiptGuard = " AND " + visibleShopifyProjection("p", "binding")
		}
	}
	sources := db.Table("listing_preparation_sources s").
		Where("s.organization_id=? AND s.actor_id=? AND s.member_id=? AND s.preparation_id=?", scope.OrganizationID, scope.ActorID, scope.MemberID, q.PreparationID).
		Joins("JOIN product_snapshot_versions v ON v.tenant_id=s.organization_id AND v.product_key=s.product_key AND v.version=s.original_version AND v.publication_id=s.publication_id")
	if len(q.SourceIDs) > 0 {
		sources = sources.Where("s.id IN ?", q.SourceIDs)
	}
	match := "(? = '' OR s.source_kind = ?)"
	args := []any{q.SourceKind, q.SourceKind}
	if q.Page.Keyword != "" {
		from, to, needle := stageKeyword(q.Page.Keyword)
		match += ` AND strpos(translate(COALESCE(v.snapshot_json->>'title','') || ' ' || s.product_key || ' ' ||
			COALESCE((SELECT string_agg(variant->>'sku',' ') FROM json_array_elements(CASE WHEN json_typeof(v.snapshot_json->'variants')='array'
				THEN v.snapshot_json->'variants' ELSE '[]'::json END) AS variant),'') || ' ' || ?, ?, ?), ?) > 0`
		args = append(args, q.Batch, from, to, needle)
	}
	sources = sources.Select("s.id,s.product_key,("+match+") AS matches_source", args...)
	return db.Raw(`WITH selected AS MATERIALIZED (?),
	published AS (
		SELECT DISTINCT ON (p.body_json->>'product_key') p.body_json->>'product_key' AS product_key,
			p.body_json->>'record_id' AS record_id
		FROM listing_submission_official_receipts p
		WHERE p.organization_id=? AND p.actor_id=? AND p.member_id=? AND p.store_id=?
			AND (COALESCE(p.body_json->'binding'->>'platform','')='shopify')=?
			AND p.kind='publish' AND COALESCE(p.body_json->'tiktok'->'publication'->>'state','')<>'publication_failed'
			AND p.body_json->'binding'->>'supplier_identity_hash'=?`+receiptGuard+`
			AND p.body_json->>'product_key' IN (SELECT product_key FROM selected)
		ORDER BY p.body_json->>'product_key',p.body_json->>'observed_at' DESC,p.attempt_id DESC
	), latest AS (
		SELECT DISTINCT ON (i.source_id) i.*
		FROM listing_preparation_operation_items i
		JOIN listing_preparation_operations op ON op.organization_id=i.organization_id AND op.actor_id=i.actor_id
			AND op.member_id=i.member_id AND op.id=i.operation_id
		WHERE i.organization_id=? AND i.actor_id=? AND i.member_id=? AND op.preparation_id=? AND op.store_id=?
			AND op.action='optimize' AND i.source_id IN (SELECT id FROM selected)
		ORDER BY i.source_id,op.created_at DESC,op.id DESC
	), facts AS (
		SELECT s.id AS source_id,s.product_key,s.matches_source,
			COALESCE(t.id::text,'') AS record_id,COALESCE(t.revision,0) AS record_revision,
			COALESCE((t.body_json->>'effectiveVersion')::bigint,0) AS effective_version,
			COALESCE((CASE t.body_json->'merchant'->>'platform'
				WHEN 'shopify' THEN (jsonb_typeof(t.body_json->'shopify')='object'
					AND t.body_json->'merchant'->'shopify'->>'shopKey'=? AND t.body_json->'merchant'->>'supplier_identity_hash'=?)::text
				WHEN 'walmart' THEN (t.body_json->'walmart'->>'wireHash' IS NOT NULL)::text
				WHEN 'temu' THEN t.body_json->'temu'->>'readyForUpload'
				WHEN 'tiktokshop' THEN t.body_json->'tiktok'->>'readyForUpload'
				ELSE t.body_json->'result'->>'ready_for_upload' END)::boolean,false) AS ready,
			COALESCE(p.record_id,'') AS published_record_id,
			o.operation_id AS optimization_operation_id,o.record_id AS optimization_record_id,
			o.record_revision AS optimization_record_revision,o.status AS optimization_status,o.result_reference,o.note,
			((o.record_id IS NOT DISTINCT FROM t.id AND o.record_revision IS NOT DISTINCT FROM t.revision)
				OR (o.record_id IS NULL AND o.status IN ('pending','running'))) AS current_optimization
		FROM selected s
		LEFT JOIN listing_preparation_targets h ON h.organization_id=? AND h.actor_id=? AND h.member_id=?
			AND h.source_id=s.id AND h.store_id=? AND h.purpose='standard'
			AND h.site IN ('shein-us','temu-supplier','temu-local','tiktokshop-us','walmart-us','shopify')
		LEFT JOIN listing_target_records t ON t.organization_id=h.organization_id AND t.actor_id=h.actor_id
			AND t.member_id=h.member_id AND t.id=h.current_record_id AND t.revision=h.revision`+recordGuard+`
		LEFT JOIN published p ON p.product_key=s.product_key
		LEFT JOIN latest o ON o.source_id=s.id
	)
	SELECT facts.*,COALESCE(current_optimization AND optimization_status='review',false) AS needs_review,
		CASE WHEN current_optimization AND optimization_status IN ('pending','running','unknown') THEN 'review'
			WHEN published_record_id<>'' AND (? OR published_record_id=record_id) THEN 'uploaded'
			WHEN record_id='' THEN 'waiting' WHEN ready THEN 'ready' ELSE 'missing' END AS stage
	FROM facts`, sources, scope.OrganizationID, scope.ActorID, scope.MemberID, receiptStoreID, q.ShopifyShopKey != "", q.SupplierHash,
		scope.OrganizationID, scope.ActorID, scope.MemberID, q.PreparationID, q.StoreID,
		q.ShopifyShopKey, q.SupplierHash, scope.OrganizationID, scope.ActorID, scope.MemberID, q.StoreID, q.ShopifyShopKey != ""), nil
}

// Counts, cursor membership and page candidates share a single statement.
// A rejected proposal falls back to the underlying stage, so defer those
// candidates to Product Review rather than trusting an operation's status.
func (r *Repository) ReadStageWindow(ctx context.Context, scope preparation.Scope, q preparation.StageQuery, visit preparation.StageReviewVisitor) (preparation.StageWindow, error) {
	var out preparation.StageWindow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		facts, err := (&Repository{db: tx}).stageFacts(ctx, scope, q)
		if err != nil {
			return err
		}
		// A single forward-only cursor avoids rescanning the remaining batch.
		// Each FETCH frees the same connection for the original Review owner.
		err = tx.Exec(`DECLARE listing_stage_rows NO SCROLL CURSOR FOR WITH classified AS MATERIALIZED (
		SELECT f.*, (NOT needs_review AND matches_source AND stage IN ?) AS matched,
			(source_id > COALESCE(NULLIF(?, '')::uuid,'00000000-0000-0000-0000-000000000000'::uuid)) AS past_cursor
		FROM (?) f
	), totals AS (
		SELECT count(*) AS all_count,count(*) FILTER (WHERE NOT needs_review AND stage='waiting') AS waiting_count,
			count(*) FILTER (WHERE NOT needs_review AND stage='ready') AS ready_count,
			count(*) FILTER (WHERE NOT needs_review AND stage='missing') AS missing_count,
			count(*) FILTER (WHERE NOT needs_review AND stage='uploaded') AS uploaded_count,
			count(*) FILTER (WHERE NOT needs_review AND stage='review') AS review_count,
			count(*) FILTER (WHERE needs_review) AS deferred_count,
			count(*) FILTER (WHERE matched) AS total,count(*) FILTER (WHERE matched AND past_cursor) AS remaining,
			(?='' OR bool_or(source_id=NULLIF(?, '')::uuid)) AS cursor_found,
			(count(*)<>count(DISTINCT source_id) OR bool_or(effective_version<0)) AS invalid
		FROM classified
	), candidates AS (
		(SELECT * FROM classified WHERE matched AND past_cursor ORDER BY source_id LIMIT ?)
		UNION ALL
		SELECT * FROM classified WHERE needs_review
	)
	SELECT totals.*, candidates.* FROM totals LEFT JOIN candidates ON true ORDER BY needs_review,source_id`,
			q.Stages(), q.Page.After, facts, q.Page.After, q.Page.After, q.Page.Limit).Error
		if err != nil {
			return preparation.ErrUnavailable
		}
		var deferred int64
		for first := true; first || deferred > 0; first = false {
			var rows []stageRow
			if err = tx.Raw("FETCH FORWARD 100 FROM listing_stage_rows").Scan(&rows).Error; err != nil || len(rows) == 0 || rows[0].Invalid {
				return preparation.ErrUnavailable
			}
			if first {
				head := rows[0]
				if !head.CursorFound {
					return preparation.ErrNotFound
				}
				out.Counts = map[string]int64{"all": head.AllCount, "waiting": head.WaitingCount, "missing": head.MissingCount,
					"ready": head.ReadyCount, "review": head.ReviewCount, "uploaded": head.UploadedCount}
				out.Total, out.Remaining, deferred = head.Total, head.Remaining, head.DeferredCount
			}
			var batch []preparation.SourceStageFacts
			var refs []string
			for _, row := range rows {
				if row.SourceID == "" {
					continue
				}
				if row.NeedsReview {
					batch = append(batch, row.facts())
					refs = append(refs, row.ResultReference)
				} else {
					out.Items = append(out.Items, row.facts())
				}
			}
			if len(batch) == 0 {
				continue
			}
			if visit == nil || int64(len(batch)) > deferred {
				return preparation.ErrUnavailable
			}
			records, err := reviewstore.ReadOwnedBatch(ctx, tx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, refs)
			if err != nil {
				return preparation.ErrUnavailable
			}
			if err = visit(batch, records); err != nil {
				return err
			}
			deferred -= int64(len(batch))
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return preparation.StageWindow{}, err
	}
	return out, nil
}

func (r *Repository) LatestOptimization(ctx context.Context, scope preparation.Scope, sourceID, storeID string) (preparation.OperationItem, error) {
	if scope.Validate() != nil || !collection.ValidID(sourceID) || !collection.ValidID(storeID) {
		return preparation.OperationItem{}, preparation.ErrInvalid
	}
	var item operationItemRow
	err := r.db.WithContext(ctx).Table("listing_preparation_operation_items i").Select("i.*").Joins("JOIN listing_preparation_operations op ON op.organization_id=i.organization_id AND op.actor_id=i.actor_id AND op.member_id=i.member_id AND op.id=i.operation_id").Where("i.organization_id=? AND i.actor_id=? AND i.member_id=? AND i.source_id=? AND op.store_id=? AND op.action='optimize'", scope.OrganizationID, scope.ActorID, scope.MemberID, sourceID, storeID).Order("op.created_at DESC,op.id DESC").Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return preparation.OperationItem{}, preparation.ErrNotFound
	}
	if err != nil {
		return preparation.OperationItem{}, preparation.ErrUnavailable
	}
	return item.value(), nil
}

// These aliases and bindings come from the fixed Product queries above.
func visibleShopifyProjection(alias, field string) string {
	binding := alias + ".body_json->'" + field + "'"
	return "NOT EXISTS (SELECT 1 FROM public.listing_shopify_frozen_generations g WHERE g.organization_id=" + alias +
		".organization_id AND g.shop_key::text=" + binding + "->'shopify'->>'shopKey' AND g.generation::text=" + binding + "->>'connection_revision')"
}
