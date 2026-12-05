package einomodel

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// ShortDescriptionEvidence keeps the canonical text, variants and sources intact
// for both the generation prompt and the observed-citation check.
func ShortDescriptionEvidence(raw json.RawMessage) (json.RawMessage, error) {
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

// ContentEvidenceForPrompt reuses the existing bounded, whole-field model view.
// Unlike title-only input, it refuses to silently omit any selected value.
func ContentEvidenceForPrompt(raw json.RawMessage, selection reviewproposal.ContentSelection) (json.RawMessage, error) {
	if !selection.Valid() {
		return nil, agent.ErrInvalid
	}
	projected, err := EvidenceForPrompt(raw)
	if err != nil || len(raw) == 0 || evidenceFits(raw) {
		return projected, err
	}
	var original map[string]json.RawMessage
	if json.Unmarshal(raw, &original) != nil {
		return nil, agent.ErrInvalid
	}
	var view titleEvidenceView
	if json.Unmarshal(projected, &view) != nil {
		return nil, agent.ErrInvalid
	}
	if original["snapshot"] != nil {
		var before, after map[string]json.RawMessage
		if json.Unmarshal(original["snapshot"], &before) != nil || json.Unmarshal(view.Evidence["snapshot"], &after) != nil {
			return nil, agent.ErrInvalid
		}
		for _, field := range append(selection.Fields(), "sources") {
			if before[field] != nil && !bytes.Equal(before[field], after[field]) {
				return nil, fmt.Errorf("%w: selected content evidence %s exceeds the prompt budget", agent.ErrInvalid, field)
			}
		}
	}
	view.Projection = "content-evidence-v1"
	encoded, err := json.Marshal(view)
	if err != nil || !evidenceFits(encoded) {
		return nil, agent.ErrInvalid
	}
	return encoded, nil
}
