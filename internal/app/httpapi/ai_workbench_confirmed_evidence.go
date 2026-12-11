package httpapi

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// New messages establish the version. Confirmation and send can only reuse it.
func (a *productAgentApplication) checkConfirmedSellingPointEvidence(ctx context.Context, identity agent.ExecutionIdentity,
	binding agent.Binding, selection reviewproposal.ContentSelection, version string, newMessage bool) (string, error) {
	expected := aicapability.WorkbenchDirectEvidenceDigest(version)
	scope := a.config.ConfirmedSellingPointScope
	if !selection.SellingPoints || selection.SellingPointsCount <= 0 || !scope.Applies(identity, binding) {
		if expected != "" {
			return "", aiworkbench.ErrProposalStale
		}
		return "", nil
	}
	if !scope.Valid() || scope.Binding != binding || !time.Now().Before(scope.ExpiresAt) {
		return "", aiworkbench.ErrProposalStale
	}
	digest := scope.Digest()
	if digest == "" || !newMessage && expected != digest {
		return "", aiworkbench.ErrProposalStale
	}
	raw, err := a.workbenchCanonicalText(ctx, identity, binding)
	if err != nil {
		return "", err
	}
	if _, err := scope.Evidence.Project(raw, binding, scope.Attributes, selection.SellingPointsCount); err != nil {
		return "", err
	}
	return aicapability.WorkbenchDirectEvidenceBudget(digest), nil
}
