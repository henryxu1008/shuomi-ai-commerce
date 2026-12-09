package einomodel

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
)

// ContentEvidenceForPrompt reuses the existing bounded, whole-field model view.
// Unlike title-only input, it refuses to silently omit any selected value.
func ContentEvidenceForPrompt(raw json.RawMessage, selection reviewproposal.ContentSelection) (json.RawMessage, error) {
	return contentEvidenceForPrompt(raw, selection, nil)
}

// ProductTaskEvidenceForPrompt also requires all selected SKU combinations
// and specifications. Acceptable inputs use the same runtime projection.
func ProductTaskEvidenceForPrompt(raw json.RawMessage, selection reviewproposal.ContentSelection) (json.RawMessage, error) {
	return contentEvidenceForPrompt(raw, selection, []string{"variants", "attributes", "specifications"})
}

func contentEvidenceForPrompt(raw json.RawMessage, selection reviewproposal.ContentSelection, requiredFields []string) (json.RawMessage, error) {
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
		fields := append(selection.Fields(), "sources")
		for _, field := range append(fields, requiredFields...) {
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

// projectDirectTitleSourceDiagnostics updates only the model's copy of the
// two audited observations. The canonical evidence and citation IDs stay intact.
func projectDirectTitleSourceDiagnostics(binding agent.Binding, history []agent.Observation) error {
	if len(history) != 2 || history[0].Tool != contentagent.CanonicalEvidenceTool() ||
		history[1].Tool != sourceevidenceinspect.Definition().Ref {
		return agent.ErrInvalid
	}
	for _, observation := range history {
		if observation.AuditStatus != commercetool.AuditStatusRecorded ||
			!agent.ValidID(observation.CallID) || observation.InvocationID != "" {
			return agent.ErrInvalid
		}
	}

	var canonical canonicalinspect.Output
	if json.Unmarshal(history[0].Output, &canonical) != nil || canonical.ProductKey != binding.ProductKey ||
		canonical.CatalogVersion != binding.CatalogVersion || canonical.CatalogPublicationID != binding.PublicationID {
		return agent.ErrInvalid
	}

	var source struct {
		Requested    sourceevidenceinspect.CatalogReference `json:"requested_reference"`
		Warnings     []sourceevidenceinspect.Warning        `json:"warnings"`
		MissingFacts []sourceevidenceinspect.MissingFact    `json:"missing_facts"`
		Disclosure   struct {
			DiagnosticsPartial *bool `json:"diagnostics_partial"`
		} `json:"disclosure"`
	}
	// After a title has been adopted, the source publication itself may refer
	// to an ancestor. Requested identifies the product version being optimized.
	requested := sourceevidenceinspect.CatalogReference{
		ProductKey: binding.ProductKey, Version: binding.CatalogVersion, PublicationID: binding.PublicationID,
	}
	if json.Unmarshal(history[1].Output, &source) != nil || source.Requested != requested ||
		source.Warnings == nil || source.MissingFacts == nil || source.Disclosure.DiagnosticsPartial == nil {
		return agent.ErrInvalid
	}
	projected, err := json.Marshal(struct {
		Warnings           []sourceevidenceinspect.Warning     `json:"warnings"`
		MissingFacts       []sourceevidenceinspect.MissingFact `json:"missing_facts"`
		DiagnosticsPartial bool                                `json:"diagnostics_partial"`
	}{Warnings: source.Warnings, MissingFacts: source.MissingFacts, DiagnosticsPartial: *source.Disclosure.DiagnosticsPartial})
	if err != nil {
		return agent.ErrInvalid
	}
	if !evidenceFits(projected) {
		return agent.ErrContentInputLimit
	}
	history[1].Output = projected
	return nil
}
