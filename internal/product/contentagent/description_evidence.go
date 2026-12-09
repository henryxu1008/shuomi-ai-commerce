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

// CanonicalSellingPointSources returns the Detail IDs in an audited text
// projection for the exact frozen product, version and publication.
func CanonicalSellingPointSources(raw json.RawMessage, binding agent.Binding) (map[string]bool, error) {
	observation, err := boundCanonicalEvidence(raw, binding)
	if err != nil {
		return nil, err
	}
	sources := make(map[string]bool, len(observation.Snapshot.Sources))
	for _, source := range observation.Snapshot.Sources {
		if source.Detail != "" {
			sources[source.Detail] = true
		}
	}
	return sources, nil
}

// SingleCanonicalSellingPointSource preserves the distinction between one
// source record and multiple records that happen to share a Detail ID.
func SingleCanonicalSellingPointSource(raw json.RawMessage, binding agent.Binding) (string, error) {
	source, _, err := CanonicalSellingPointSourceShape(raw, binding)
	return source, err
}

// CanonicalSellingPointSourceShape reports source records for the exact frozen
// product, and returns its usable source ID only when there is one record.
func CanonicalSellingPointSourceShape(raw json.RawMessage, binding agent.Binding) (string, int, error) {
	observation, err := boundCanonicalEvidence(raw, binding)
	if err != nil {
		return "", 0, err
	}
	count := len(observation.Snapshot.Sources)
	if count != 1 {
		return "", count, nil
	}
	return observation.Snapshot.Sources[0].Detail, count, nil
}

// ValidateCanonicalEvidenceBinding checks the canonical read's exact product,
// version and publication using the same boundary as the citation readers.
func ValidateCanonicalEvidenceBinding(raw json.RawMessage, binding agent.Binding) error {
	_, err := boundCanonicalEvidence(raw, binding)
	return err
}

func boundCanonicalEvidence(raw json.RawMessage, binding agent.Binding) (canonicalinspect.Output, error) {
	var observation canonicalinspect.Output
	if json.Unmarshal(raw, &observation) != nil || observation.ProductKey != binding.ProductKey ||
		observation.CatalogVersion != binding.CatalogVersion || observation.CatalogPublicationID != binding.PublicationID {
		return canonicalinspect.Output{}, agent.ErrUnavailable
	}
	return observation, nil
}
