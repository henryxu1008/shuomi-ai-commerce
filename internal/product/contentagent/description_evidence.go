package contentagent

import (
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
)

func CanonicalEvidenceTool() commercetool.ToolRef { return canonicalinspect.Definition().Ref }

// CanonicalTextEvidence keeps the canonical text, variants and sources intact
// for both the generation prompt and the observed-citation check.
func CanonicalTextEvidence(observation agent.Observation) (json.RawMessage, error) {
	if observation.Tool != CanonicalEvidenceTool() || observation.AuditStatus != commercetool.AuditStatusRecorded ||
		observation.InvocationID != "" || !agent.ValidID(observation.CallID) {
		return nil, agent.ErrInvalid
	}
	return CanonicalTextFromInspection(observation.Output)
}

// CanonicalTextFromInspection projects the same canonical inspection for an
// authorized estimate without creating a runtime tool observation.
func CanonicalTextFromInspection(raw json.RawMessage) (json.RawMessage, error) {
	var output canonicalinspect.Output
	if json.Unmarshal(raw, &output) != nil || output.ProductKey == "" ||
		output.CatalogVersion == "" || output.CatalogPublicationID == "" {
		return nil, agent.ErrInvalid
	}
	output.Snapshot.Images = nil
	for i := range output.Snapshot.Variants {
		output.Snapshot.Variants[i].Images = nil
	}
	return json.Marshal(struct {
		ProductKey           string                  `json:"product_key"`
		CatalogVersion       string                  `json:"catalog_version"`
		CatalogPublicationID string                  `json:"catalog_publication_id"`
		Snapshot             catalog.ProductSnapshot `json:"snapshot"`
	}{output.ProductKey, output.CatalogVersion, output.CatalogPublicationID, output.Snapshot})
}
