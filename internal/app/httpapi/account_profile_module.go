package httpapi

import (
	profileStore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/accountprofile"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"gorm.io/gorm"
)

func buildAccountProfileModule(db *gorm.DB) (modulecontract.Module, error) {
	repository, err := profileStore.New(db)
	if err != nil {
		return nil, err
	}
	return accountProfileModule{repository: repository}, nil
}
