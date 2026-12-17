package recordpersistence

import (
	"context"
	"time"

	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

type WalmartRuleHistoryQuery struct {
	StoreID, Version, ProductType string
	NotBefore                     time.Time
}

// ReadWalmartRuleRecordIDs only discovers IDs. Callers still need current Store
// authority and the retained immutable record's canonical hash/typed checks.
// Superseded evidence is not selected by asking for a specific older record.
func ReadWalmartRuleRecordIDs(ctx context.Context, db *gorm.DB, scope collection.Scope, q WalmartRuleHistoryQuery) ([]string, error) {
	if ctx == nil || db == nil || scope.Validate() != nil || !collection.ValidID(q.StoreID) || q.Version == "" || len(q.Version) > 128 ||
		len(q.ProductType) > 200 || q.NotBefore.IsZero() {
		return nil, record.ErrInvalid
	}
	const kind = `(body_json#>>'{walmartRuleSnapshot,selection,productType}')`
	query := `SELECT DISTINCT ON (` + kind + `) id
		FROM public.listing_target_records WHERE organization_id=? AND actor_id=? AND member_id=?
		AND store_id=? AND purpose='standard' AND site='walmart-us' AND created_at>=?
		AND (body_json#>>'{walmartRuleSnapshot,selection,feedType}')='MP_ITEM'
		AND (body_json#>>'{walmartRuleSnapshot,selection,version}')=? AND ` + kind + `<>''`
	args := []any{scope.OrganizationID, scope.ActorID, scope.MemberID, q.StoreID, q.NotBefore, q.Version}
	if q.ProductType != "" {
		query += " AND " + kind + "=?"
		args = append(args, q.ProductType)
	}
	query += " ORDER BY " + kind + ",created_at DESC,id DESC LIMIT 24"
	var ids []string
	if e := db.WithContext(ctx).Raw(query, args...).Scan(&ids).Error; e != nil {
		return nil, record.ErrUnavailable
	}
	return ids, nil
}

func (r *Repository) ListWalmartRuleRecordIDs(ctx context.Context, scope collection.Scope, q WalmartRuleHistoryQuery) ([]string, error) {
	if r == nil {
		return nil, record.ErrUnavailable
	}
	return ReadWalmartRuleRecordIDs(ctx, r.db, scope, q)
}
