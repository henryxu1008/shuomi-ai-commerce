package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	officialhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge/httpapi/official"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge/official"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
)

func buildOfficialKnowledgeModule() (modulecontract.Module, error) {
	catalog, err := official.NewEmbeddedCatalog()
	if err != nil {
		return nil, err
	}
	handler, err := officialhttp.NewHandler(catalog)
	if err != nil {
		return nil, err
	}
	return officialKnowledgeModule{handler}, nil
}

// Only assembly depends on the existing kernel's configuration contract.
type officialKnowledgeModule struct{ handler *officialhttp.Handler }

func (officialKnowledgeModule) Name() string { return "official-knowledge" }
func (m officialKnowledgeModule) Enabled(cfg *config.Config) bool {
	return m.handler != nil && cfg != nil && cfg.Workbench.Enabled
}
func (m officialKnowledgeModule) Register(registry *modulecontract.Registry) error {
	for _, descriptor := range officialhttp.Routes(m.handler) {
		registry.AddRoutes(descriptor)
	}
	return nil
}
