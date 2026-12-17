package officialpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// ListShopifyDrafts discovers identifiers only. The immutable target, not the
// current target head or the Shopify shop key, identifies the original store.
// A cursor must itself be a receipt on this member's item.
func (r *OfficialRepository) ListShopifyDrafts(ctx context.Context, scope collection.Scope, itemID, after, receiptID string, limit int) ([]submission.ShopifyDraftReference, error) {
	if r == nil || r.db == nil || ctx == nil || scope.Validate() != nil || !collection.ValidID(itemID) || limit < 1 || limit > 6 ||
		after != "" && !collection.ValidID(after) || receiptID != "" && (!collection.ValidID(receiptID) || after != "" || limit != 1) {
		return nil, submission.ErrExecutionInvalid
	}
	const base = `WITH candidates AS (
 SELECT s.id AS source_id, t.store_id, t.id AS record_id, r.attempt_id AS receipt_id,t.created_at
 FROM listing_preparation_sources s
 JOIN listing_target_records t ON (t.organization_id,t.actor_id,t.member_id,t.source_id)=(s.organization_id,s.actor_id,s.member_id,s.id)
 JOIN listing_submission_official_intents i ON (i.organization_id,i.actor_id,i.member_id,i.record_id)=(t.organization_id,t.actor_id,t.member_id,t.id)
 JOIN listing_submission_official_receipts r ON (r.organization_id,r.actor_id,r.member_id,r.intent_key)=(i.organization_id,i.actor_id,i.member_id,i.intent_key)
 WHERE s.organization_id=? AND s.actor_id=? AND s.member_id=? AND s.collection_item_id=? AND s.source_kind='own'
 AND t.site='shopify' AND t.purpose='standard' AND i.kind='publish' AND r.kind='publish'
 ) SELECT source_id,store_id,record_id,receipt_id FROM candidates`
	query, args := base, []any{scope.OrganizationID, scope.ActorID, scope.MemberID, itemID}
	switch {
	case receiptID != "":
		query += " WHERE receipt_id=?"
		args = append(args, receiptID)
	case after != "":
		query += " WHERE (created_at,receipt_id)<(SELECT created_at,receipt_id FROM candidates WHERE receipt_id=?)"
		args = append(args, after)
	}
	var rows []submission.ShopifyDraftReference
	if err := r.db.WithContext(ctx).Raw(query+" ORDER BY created_at DESC,receipt_id DESC LIMIT ?", append(args, limit)...).Scan(&rows).Error; err != nil {
		return nil, submission.ErrExecutionUnavailable
	}
	return rows, nil
}
