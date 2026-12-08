package httpapi

import (
	"context"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// authorizeTextBudget binds the server-calculated estimate to a current business start.
// The original dispatch guard still verifies permission, reservation and the quoted input.
func authorizeTextBudget(version string, quote aicapability.TextQuote) (string, error) {
	if quote.Estimate == (aicapability.TextEstimate{}) {
		return "", nil
	}
	if version != aicapability.AuthorizedTextBudgetVersion {
		return "", aiworkbench.ErrProposalStale
	}
	if len(quote.ApprovalDigest) != 64 {
		return "", aiworkbench.ErrUnavailable
	}
	return quote.ApprovalDigest, nil
}

func (a *productAgentApplication) estimateContentDecision(ctx context.Context, identity agent.ExecutionIdentity, binding agent.Binding,
	selection reviewproposal.ContentSelection, goal string, workContext any, model aicapability.TextProfileSnapshot) (aicapability.TextQuote, json.RawMessage, error) {
	evidence, err := a.workbenchCanonicalText(ctx, identity, binding)
	if err != nil {
		return aicapability.TextQuote{}, nil, err
	}
	limits := a.config.Limits
	limits.ModelCalls = 1
	if limits.Currency != model.Profile.Currency {
		return aicapability.TextQuote{}, nil, aiworkbench.ErrUnavailable
	}
	budget, err := a.previewDynamicContentBudget(ctx, identity, model.Capacity, limits, selection)
	if err != nil {
		return aicapability.TextQuote{}, nil, err
	}
	quote, err := texteino.QuoteEstimatedInitialContent(identity, binding, model.Profile, selection, goal, workContext, evidence, budget)
	return quote, evidence, err
}
