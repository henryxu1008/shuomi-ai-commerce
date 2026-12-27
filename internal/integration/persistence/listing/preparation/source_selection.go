package preparationpersistence

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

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
