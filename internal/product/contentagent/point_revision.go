package contentagent

import (
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

func PointRevisionBase(raw json.RawMessage, binding agent.Binding, s reviewproposal.ContentSelection) ([]string, error) {
	if binding.ContextKind != "own_product" || !s.Valid() || s.SellingPointPosition <= 0 {
		return nil, agent.ErrInvalid
	}
	observation, err := boundCanonicalEvidence(raw, binding)
	if err != nil || !review.ValidRevisionPoints(observation.Snapshot.SellingPoints, s.SellingPointsCount) {
		return nil, agent.ErrInvalid
	}
	return observation.Snapshot.SellingPoints, nil
}

// Both adapters use the same projection before the runtime hashes the action.
func LimitPointRevision(input agent.ModelInput, action *agent.Action) error {
	if input.ContentSelection.SellingPointPosition == 0 || action.Kind == "interrupt" {
		return nil
	}
	// Native decoding also sees its recorded invocation after the inspection.
	if len(input.History) == 0 || action.Kind != "propose" || len(action.Candidate.Changes) != 1 || action.Candidate.Changes[0].Field != "selling_points" {
		return agent.ErrInvalid
	}
	for _, extra := range input.History[1:] {
		if extra.InvocationID == "" || extra.Tool == CanonicalEvidenceTool() {
			return agent.ErrInvalid
		}
	}
	raw, err := CanonicalTextEvidence(input.History[0])
	if err != nil {
		return err
	}
	base, err := PointRevisionBase(raw, input.Binding, input.ContentSelection)
	if err != nil {
		return err
	}
	change := &action.Candidate.Changes[0]
	value, err := review.ScopedSellingPoints(input.ContentSelection, base, change.Value)
	if err != nil {
		return agent.ErrInvalid
	}
	change.Value = value
	return nil
}
