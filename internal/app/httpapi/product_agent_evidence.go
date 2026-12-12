package httpapi

import (
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// Only canonical inspection discloses raw captured evidence fields for the
// current title policy. Asset/source identity/readiness are not raw evidence.
func agentCandidateEvidenceObserved(b agent.Binding, candidate reviewproposal.Candidate, history []agent.Observation) bool {
	return candidateEvidenceObserved(agent.Request{Binding: b}, candidate, history)
}

func contentCandidateEvidenceObserved(request agent.Request, candidate reviewproposal.Candidate, history []agent.Observation) bool {
	if !request.ContentSelection.Valid() {
		return false
	}
	return candidateEvidenceObserved(request, candidate, history)
}

func candidateEvidenceObserved(request agent.Request, candidate reviewproposal.Candidate, history []agent.Observation) bool {
	b := request.Binding
	observed := make(map[string]bool)
	for _, item := range history {
		if item.Tool != canonicalinspect.Definition().Ref || item.CallID == "" || item.AuditStatus != commercetool.AuditStatusRecorded || item.InvocationID != "" {
			continue
		}
		var raw json.RawMessage
		var err error
		if request.PromptVersion == agentconfig.ShortDescriptionPilotPromptVersion ||
			request.PromptVersion == agentconfig.NativeSellingPointsPromptVersion || agentconfig.IsBailianContentPrompt(request.PromptVersion) {
			raw, err = contentagent.CanonicalTextEvidence(item)
		} else if request.ContentSelection.Absent() {
			raw, err = texteino.EvidenceForPrompt(item.Output)
		} else {
			raw, err = texteino.ContentEvidenceForPrompt(item.Output, request.ContentSelection)
		}
		if err != nil {
			continue
		}
		var view struct {
			Projection string          `json:"projection"`
			Evidence   json.RawMessage `json:"evidence"`
		}
		if json.Unmarshal(raw, &view) != nil {
			continue
		}
		if view.Projection == "title-evidence-v1" || view.Projection == "content-evidence-v1" {
			raw = view.Evidence
		}
		var output canonicalinspect.Output
		if json.Unmarshal(raw, &output) != nil || output.ProductKey != b.ProductKey || output.CatalogVersion != b.CatalogVersion || output.CatalogPublicationID != b.PublicationID {
			continue
		}
		for _, source := range output.Snapshot.Sources {
			for _, id := range []string{source.Detail, source.SnapshotID, source.Checksum} {
				if id != "" {
					observed[id] = true
				}
			}
		}
	}
	if len(candidate.Changes) == 0 {
		return false
	}
	for _, change := range candidate.Changes {
		if len(change.EvidenceIDs) == 0 {
			return false
		}
		for _, id := range change.EvidenceIDs {
			if !observed[id] {
				return false
			}
		}
	}
	return true
}
