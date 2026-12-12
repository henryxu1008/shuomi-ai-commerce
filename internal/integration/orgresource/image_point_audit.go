package orgresourceadapter

import (
	"context"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

// ListImagePointDebits reads only committed image-generation resource events.
// All joins retain organization identity; current balance, current member
// configuration and current workflow state cannot rewrite this history.
func (r *GormRepository) ListImagePointDebits(ctx context.Context, organization, actor string, limit int, after *orgresource.ImagePointAuditPosition) (orgresource.ImagePointAuditPage, error) {
	if strings.TrimSpace(organization) == "" || len(organization) > 128 || len(actor) > 192 || limit < 1 || limit > 100 || after != nil && (after.CreatedAt.IsZero() || after.EventID == "" || len(after.EventID) > 128) {
		return orgresource.ImagePointAuditPage{}, orgresource.ErrInvalidInput
	}
	// Both SQLite fixtures and PostgreSQL support the same JSON scalar
	// projection after casting the recorded audit payload appropriately.
	extract := func(field string) string {
		if r.db.Dialector.Name() == "postgres" {
			return "(CAST(a.payload AS jsonb) ->> '" + field + "')"
		}
		return "json_extract(a.payload, '$." + field + "')"
	}
	direct := "a.action = '" + imageDirectFinalize + "'"
	selectField := func(field, old, name string) string {
		return "CASE WHEN " + direct + " THEN " + extract(field) + " ELSE r." + old + " END AS " + name
	}
	query := r.db.WithContext(ctx).Table("saas_organization_resource_events AS e").
		Select("e.quantity_unit AS unit_version, e.organization_id, e.event_id, a.actor_id, "+
			selectField("memberId", "member_id", "member_id")+", "+
			selectField("runId", "business_scope", "run_id")+", e.source_identity AS intent_id, "+
			selectField("priceVersion", "price_version", "price_version")+", e.consumed_delta AS points, e.created_at").
		Joins("LEFT JOIN saas_organization_resource_reservations AS r ON r.organization_id = e.organization_id AND r.reservation_id = e.reservation_id AND r.settlement_operation_id = e.operation_id AND r.owner_attempt_id = e.source_identity AND r.resource_type = e.resource_type AND r.quantity = e.quantity").
		Joins("JOIN saas_organization_resource_audit_logs AS a ON a.organization_id = e.organization_id AND a.operation_id = e.operation_id AND a.action IN (?, ?)", "image_generation_finalize:committed", imageDirectFinalize).
		Joins("LEFT JOIN saas_organization_resource_operations AS o ON o.organization_id = e.organization_id AND o.operation_id = e.operation_id").
		Where("e.organization_id = ? AND e.resource_type = 'ai_point' AND e.source_type = 'image_generation_v1' AND e.quantity_unit = 'ai-micropoint-v1' AND e.reason = 'commit'", organization).
		Where("(a.action = ? AND r.quantity_unit = e.quantity_unit AND r.owner_type = 'image_generation_v1' AND r.state = 'committed') OR "+
			"(a.action = ? AND e.reservation_id IS NULL AND e.reserved_delta = 0 AND e.consumed_delta > 0 AND e.quantity = e.consumed_delta AND e.operation_id = 'image-finalize:' || e.source_identity AND o.operation_type = a.action AND o.state = 'succeeded' AND o.request_fingerprint = a.approval_evidence_id)",
			"image_generation_finalize:committed", imageDirectFinalize)
	if actor != "" {
		query = query.Where("a.actor_id = ?", actor)
	}
	if after != nil {
		query = query.Where("e.created_at < ? OR (e.created_at = ? AND e.event_id < ?)", after.CreatedAt.UTC(), after.CreatedAt.UTC(), after.EventID)
	}
	var items []orgresource.ImagePointDebit
	if err := query.Order("e.created_at DESC, e.event_id DESC").Limit(limit + 1).Scan(&items).Error; err != nil {
		return orgresource.ImagePointAuditPage{}, err
	}
	page := orgresource.ImagePointAuditPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		page.Next = &orgresource.ImagePointAuditPosition{CreatedAt: last.CreatedAt, EventID: last.EventID}
	}
	return page, nil
}
