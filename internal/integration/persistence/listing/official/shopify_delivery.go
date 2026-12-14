package officialpersistence

import (
	"context"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

// Serialize only the initial claim. After commit, the immutable intent itself
// keeps the product occupied even while there is no process holding a lock.
func guardDeliveryEffect(tx *gorm.DB, v submission.OfficialIntent) error {
	if v.Kind != submission.ShopifyReleaseKind && v.Kind != submission.ShopifyRepairKind {
		return nil
	}
	org, shop, p := v.Owner.OrganizationID, v.Binding.Shopify.ShopKey, v.ShopifyChannel
	if advisoryLock(tx, "shopify-product", org, shop, p.ProductID) != nil {
		return submission.ErrExecutionUnavailable
	}
	return checkDeliveryEffect(tx, org, shop, p.ProductID, v.Kind, p.Delivery.Valid())
}
func (r *OfficialRepository) DeliveryAllowsRelease(ctx context.Context, org, shop, product string) bool {
	return checkDeliveryEffect(r.db.WithContext(ctx), org, shop, product, submission.ShopifyReleaseKind, true) == nil
}
func checkDeliveryEffect(tx *gorm.DB, org, shop, product, kind string, proof bool) error {
	var blocked bool
	opposite := submission.ShopifyRepairKind
	if kind == submission.ShopifyRepairKind {
		opposite = submission.ShopifyReleaseKind
	}
	sql := `SELECT EXISTS (SELECT 1 FROM public.listing_submission_official_intents i
 WHERE i.organization_id=? AND i.kind=? AND i.body_json->'binding'->'shopify'->>'shopKey'=? AND i.body_json->'shopifyChannel'->>'productId'=?
 AND (i.kind='shopify_release' OR NOT ? OR NOT EXISTS(SELECT 1 FROM public.listing_submission_official_receipts r
 WHERE r.organization_id=i.organization_id AND r.intent_key=i.intent_key AND r.kind=i.kind)))`
	if tx.Raw(sql, org, opposite, shop, product, proof).Row().Scan(&blocked) != nil {
		return submission.ErrExecutionUnavailable
	}
	if blocked {
		return submission.ErrExecutionIntentConflict
	}
	return nil
}

func (r *OfficialRepository) RecordShopifyRepairResponse(ctx context.Context, v submission.OfficialIntent, c submission.ExecutionClaim, fact submission.ShopifyRepairResponse) error {
	if !fact.Valid() || c.Scope.OrganizationID != v.Owner.OrganizationID || c.OwnerID == "" || c.Token == "" {
		return submission.ErrExecutionInvalid
	}
	_, err := r.withRepairResponse(ctx, v, c.AttemptID, c.FenceEpoch, &c, &fact)
	return err
}
func (r *OfficialRepository) ReadShopifyRepairResponse(ctx context.Context, v submission.OfficialIntent, id string, epoch int64) (submission.ShopifyRepairResponse, error) {
	return r.withRepairResponse(ctx, v, id, epoch, nil, nil)
}
func (r *OfficialRepository) withRepairResponse(ctx context.Context, v submission.OfficialIntent, id string, epoch int64, c *submission.ExecutionClaim, fact *submission.ShopifyRepairResponse) (submission.ShopifyRepairResponse, error) {
	var out submission.ShopifyRepairResponse
	if v.Kind != submission.ShopifyRepairKind || submission.ValidateOfficialIntent(v) != nil || !collection.ValidID(id) || epoch <= 0 {
		return out, submission.ErrExecutionInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, submission.ExecutionTimeout)
	defer cancel()
	tx := r.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return out, submission.ErrExecutionUnavailable
	}
	defer tx.Rollback()
	if err := guardShopifyGeneration(tx, v.Target.Platform, v.Owner.OrganizationID, v.Binding.Shopify.ShopKey, v.Binding.ConnectionRevision, true); err != nil {
		return out, err
	}
	if err := shopifyguard.Check(tx, v.Owner.OrganizationID, v.Binding.Shopify.ShopKey, v.Binding.ConnectionRevision, v.Source.Source.ProductKey); err != nil {
		return out, submission.ErrExecutionEvidenceRequired
	}
	actual, err := readOfficialIntent(tx, v.Owner.OrganizationID, v.Key, true)
	if err != nil || collection.Digest(actual) != collection.Digest(v) {
		return out, submission.ErrExecutionIntentConflict
	}
	if c != nil && tx.Exec("SET LOCAL synchronous_commit=on").Error != nil {
		return out, submission.ErrExecutionUnavailable
	}
	out, err = repairResponse(tx, v, id, epoch, c, fact)
	if err == nil && c != nil && tx.Commit().Error != nil {
		return out, submission.ErrExecutionOutcomeUnknown
	}
	return out, err
}

func repairResponse(tx *gorm.DB, v submission.OfficialIntent, id string, epoch int64, c *submission.ExecutionClaim, fact *submission.ShopifyRepairResponse) (submission.ShopifyRepairResponse, error) {
	var raw []byte
	var out submission.ShopifyRepairResponse
	query := `SELECT d.delivery_response_v1 FROM public.listing_shopify_dispatches d
 JOIN public.listing_submission_execution_attempts a ON a.organization_id=d.organization_id AND a.attempt_id=d.attempt_id AND a.store_id=d.shop_key::text AND a.fence_epoch=d.epoch
 JOIN public.listing_submission_target_fences f ON f.organization_id=a.organization_id AND f.platform=a.platform AND f.store_id=a.store_id AND f.subject_id=a.subject_id AND f.current_attempt_id=a.attempt_id AND f.epoch=a.fence_epoch AND f.current_status=a.status
 WHERE d.organization_id=$1 AND d.shop_key=$2 AND d.generation=$3 AND d.attempt_id=$4 AND d.epoch=$5 AND NOT d.response_observed
 AND a.platform='shopify' AND a.action=$6 AND a.intent_key=$7 AND a.payload_fingerprint=$8 AND a.subject_id=$9 AND a.status IN ('claimed','outcome_unknown')`
	args := []any{v.Owner.OrganizationID, v.Binding.Shopify.ShopKey, v.Binding.ConnectionRevision, id, epoch, submission.ShopifyRepairAction, v.Key, v.PayloadFingerprint, v.Target.SubjectID}
	if c != nil {
		query += " AND a.claim_owner_id=$10 AND a.claim_token_hash=$11"
		args = append(args, c.OwnerID, submission.ExecutionClaimTokenHash(c.Token))
	}
	// Use this transaction's connection directly so claim and provider
	// evidence parameters do not reach the ORM query logger.
	conn := tx.Statement.ConnPool
	ctx := tx.Statement.Context
	if err := conn.QueryRowContext(ctx, query+" FOR UPDATE OF d", args...).Scan(&raw); err != nil {
		return out, submission.ErrExecutionEvidenceRequired
	}
	if len(raw) > 0 {
		if json.Unmarshal(raw, &out) != nil || !out.Valid() || fact != nil && out != *fact {
			return out, submission.ErrExecutionIntentConflict
		}
		return out, nil
	}
	if fact == nil {
		return out, submission.ErrExecutionNotFound
	}
	encoded, _ := json.Marshal(fact)
	result, err := conn.ExecContext(ctx, `UPDATE public.listing_shopify_dispatches SET delivery_response_v1=$1::jsonb WHERE organization_id=$2 AND attempt_id=$3 AND epoch=$4 AND delivery_response_v1 IS NULL AND NOT response_observed`, string(encoded), v.Owner.OrganizationID, id, epoch)
	if err != nil {
		return out, submission.ErrExecutionUnavailable
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return out, submission.ErrExecutionUnavailable
	}
	return *fact, nil
}

func (r *OfficialRepository) CanPrepareDelivery(ctx context.Context, org, shop, product string) bool {
	db := r.db.WithContext(ctx)
	installed, err := shopifyguard.DeliveryInstalled(db)
	if err != nil || !installed {
		return false
	}
	var available bool
	return db.Raw(`SELECT NOT EXISTS (SELECT FROM public.listing_submission_official_intents WHERE organization_id=? AND kind IN ('shopify_release','shopify_repair') AND body_json->'binding'->'shopify'->>'shopKey'=? AND body_json->'shopifyChannel'->>'productId'=?)`, org, shop, product).Row().Scan(&available) == nil && available
}
