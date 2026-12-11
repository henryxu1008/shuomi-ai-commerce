package contentagent

import (
	"encoding/json"
	"strings"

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

// ConfirmedTrialAttribute identifies one exact saved attribute and its approved label suffix.
type ConfirmedTrialAttribute struct {
	Name       string `json:"name"`
	SavedValue string `json:"savedValue"`
	Annotation string `json:"annotation"`
}

// ValidConfirmedTrialAttributes validates the server's bounded, exact projections.
func ValidConfirmedTrialAttributes(values []ConfirmedTrialAttribute) bool {
	if len(values) > 8 {
		return false
	}
	names := make(map[string]bool, len(values))
	for _, attr := range values {
		if attr.Name == "" || len(attr.Name) > 128 || len(attr.SavedValue) > 1024 ||
			attr.Annotation == "" || len(attr.Annotation) > 128 || names[attr.Name] || attr.buyerValue() == "" {
			return false
		}
		names[attr.Name] = true
	}
	return true
}

func (a ConfirmedTrialAttribute) buyerValue() string {
	before, after, found := strings.Cut(a.SavedValue, a.Annotation)
	// A label may end immediately before the closing punctuation of a
	// qualifier, as in a body measurement that excludes the lid.
	if !found || strings.TrimSpace(before) == "" || (after != "" && after != "）" && after != ")") {
		return ""
	}
	return before + after
}

// BuyerCopyEvidence keeps source text and product traits while withholding
// typed operational data that is irrelevant to a buyer-facing proposal.
// The canonical inspection in the original tool receipt remains intact.
func BuyerCopyEvidence(raw json.RawMessage, binding agent.Binding, confirmed []ConfirmedTrialAttribute) (json.RawMessage, error) {
	observation, err := boundCanonicalEvidence(raw, binding)
	if err != nil {
		return nil, err
	}
	base := observation.Snapshot
	attributes := func(values []catalog.Attribute) []catalog.Attribute {
		var cleaned []catalog.Attribute
		for _, value := range values {
			cleaned = append(cleaned, catalog.Attribute{Name: value.Name, Value: value.Value})
		}
		return cleaned
	}
	snapshot := catalog.ProductSnapshot{Title: base.Title, Brand: base.Brand, CategoryPath: base.CategoryPath,
		Description: base.PlainDescription(), SellingPoints: base.SellingPoints, Attributes: attributes(base.Attributes),
		Specifications: base.Specifications}
	if len(confirmed) != 0 {
		if !ValidConfirmedTrialAttributes(confirmed) {
			return nil, agent.ErrInvalid
		}
		pending := make(map[string]ConfirmedTrialAttribute, len(confirmed))
		for _, attr := range confirmed {
			pending[attr.Name] = attr
		}
		projected := make(map[string]bool, len(confirmed))
		for index, attr := range snapshot.Attributes {
			expected, ok := pending[attr.Name]
			if !ok {
				continue
			}
			if attr.Value != expected.SavedValue || projected[attr.Name] {
				return nil, agent.ErrUnavailable
			}
			snapshot.Attributes[index].Value = expected.buyerValue()
			projected[attr.Name] = true
		}
		if len(projected) != len(confirmed) {
			return nil, agent.ErrUnavailable
		}
	}
	for _, variant := range base.Variants {
		snapshot.Variants = append(snapshot.Variants, catalog.Variant{Title: variant.Title, Attributes: attributes(variant.Attributes)})
	}
	for _, source := range base.Sources {
		if source.Detail != "" {
			snapshot.Sources = append(snapshot.Sources, catalog.SourceRecord{Detail: source.Detail})
		}
	}
	if len(snapshot.Sources) == 0 {
		return nil, agent.ErrUnavailable
	}
	return json.Marshal(struct {
		ProductKey           string                  `json:"product_key"`
		CatalogVersion       string                  `json:"catalog_version"`
		CatalogPublicationID string                  `json:"catalog_publication_id"`
		Snapshot             catalog.ProductSnapshot `json:"snapshot"`
	}{binding.ProductKey, binding.CatalogVersion, binding.PublicationID, snapshot})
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
