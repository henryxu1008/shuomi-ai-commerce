package preparationpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

// ReadRepresentatives reads at most one retained source per visible row, even
// for large batches. An explicit plan member must belong to that same batch.
func (r *Repository) ReadRepresentatives(ctx context.Context, scope preparation.Scope, picks []preparation.ProductPick) (map[preparation.ProductPick]preparation.SourceItem, error) {
	if r == nil || r.db == nil || ctx == nil || scope.Validate() != nil || len(picks) == 0 || len(picks) > 100 {
		return nil, preparation.ErrInvalid
	}
	data, err := json.Marshal(picks)
	if err != nil {
		return nil, preparation.ErrInvalid
	}
	var rows []struct {
		RequestedID string
		Source      sourceRow `gorm:"embedded"`
	}
	err = r.db.WithContext(ctx).Raw(`
 SELECT COALESCE(p.source_id::text,'') AS requested_id, s.*
 FROM jsonb_to_recordset(?::jsonb) AS p(preparation_id uuid, source_id uuid)
 CROSS JOIN LATERAL (
   SELECT * FROM listing_preparation_sources
   WHERE organization_id=? AND actor_id=? AND member_id=?
     AND preparation_id=p.preparation_id AND (p.source_id IS NULL OR id=p.source_id)
   ORDER BY id LIMIT 1
 ) AS s`, string(data), scope.OrganizationID, scope.ActorID, scope.MemberID).Scan(&rows).Error
	if err != nil {
		return nil, preparation.ErrUnavailable
	}
	result := make(map[preparation.ProductPick]preparation.SourceItem, len(rows))
	for _, row := range rows {
		result[preparation.ProductPick{PreparationID: row.Source.PreparationID, SourceID: row.RequestedID}] = row.Source.value()
	}
	return result, nil
}

func (r *Repository) ReadRetainedSource(ctx context.Context, scope preparation.Scope, id string) (preparation.SourceItem, error) {
	if r == nil || r.db == nil || ctx == nil || scope.Validate() != nil || !collection.ValidID(id) {
		return preparation.SourceItem{}, preparation.ErrInvalid
	}
	var row sourceRow
	err := r.db.WithContext(ctx).Where("organization_id=? AND actor_id=? AND member_id=? AND id=?", scope.OrganizationID, scope.ActorID, scope.MemberID, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return preparation.SourceItem{}, preparation.ErrNotFound
	}
	if err != nil {
		return preparation.SourceItem{}, preparation.ErrUnavailable
	}
	return row.value(), nil
}

// ReadRetainedPage is restricted to one immutable preparation and its original member.
func (r *Repository) ReadRetainedPage(ctx context.Context, scope preparation.Scope, prepID string, ids []string) ([]preparation.SourceItem, error) {
	if r == nil || r.db == nil || ctx == nil || scope.Validate() != nil || !collection.ValidID(prepID) || len(ids) == 0 || len(ids) > 100 {
		return nil, preparation.ErrInvalid
	}
	var rows []sourceRow
	err := r.db.WithContext(ctx).Where("organization_id=? AND actor_id=? AND member_id=? AND preparation_id=? AND id IN ?", scope.OrganizationID, scope.ActorID, scope.MemberID, prepID, ids).Find(&rows).Error
	if err != nil {
		return nil, preparation.ErrUnavailable
	}
	result := make([]preparation.SourceItem, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.value())
	}
	return result, nil
}
