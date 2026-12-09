package aiworkbenchpersistence

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

func authoringLayout(db *gorm.DB) (int, error) {
	var count int
	err := db.Raw(`SELECT count(*) FROM pg_attribute
		WHERE attrelid=to_regclass('ai_workbench.skill_authoring_drafts') AND attnum>0 AND NOT attisdropped
		AND attname IN ('format_version','input_snapshot','root_key','base_revision','current_revision','save_format')`).Scan(&count).Error
	if err != nil {
		return 0, err
	}
	switch count {
	case 0:
		return 1, nil
	case 6:
		return 2, nil
	default:
		return 0, aiworkbench.ErrInvalid
	}
}
