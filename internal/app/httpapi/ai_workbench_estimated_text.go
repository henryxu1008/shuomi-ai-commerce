package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

type planningEstimateCommandKey struct{}
type confirmedGenerationEstimateKey struct{}

const planningEstimateLifetime = 5 * time.Minute

func (p *workbenchPlanner) approvePlanningEstimate(ctx context.Context, scope aiworkbench.Scope, id string, input aiworkbench.MessageInput,
	frozen *aiworkbench.FrozenScope, sequence uint64, quote aicapability.TextQuote) (string, error) {
	confirmation := input.EstimateConfirmation
	if quote.Estimate == (aicapability.TextEstimate{}) {
		if confirmation != nil {
			return "", aiworkbench.ErrProposalStale
		}
		return "", nil
	}
	key, ok := ctx.Value(planningEstimateCommandKey{}).(string)
	if !ok || key == "" || frozen == nil || p.estimateQuoteKey == ([32]byte{}) {
		return "", aiworkbench.ErrUnavailable
	}
	input.EstimateConfirmation = nil
	return p.approveTextEstimate(confirmation, quote, "planning", scope, id, key, sequence, frozen.Digest(), input)
}

func (p *workbenchPlanner) approveTextEstimate(confirmation *aiworkbench.EstimateConfirmation, quote aicapability.TextQuote, identity ...any) (string, error) {
	if p == nil || p.estimateQuoteKey == ([32]byte{}) || quote.ApprovalDigest == "" {
		return "", aiworkbench.ErrUnavailable
	}
	sign := func(expiresAt int64) string {
		canonical, _ := json.Marshal([]any{"workbench-product-text-estimate-v1", identity, quote.ApprovalDigest, expiresAt})
		mac := hmac.New(sha256.New, p.estimateQuoteKey[:])
		_, _ = mac.Write(canonical)
		return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}
	now := time.Now().UTC()
	maximumExpiry := min(now.Add(planningEstimateLifetime).Unix(), quote.Estimate.Capacity.ValidUntil)
	if confirmation != nil && confirmation.ExpiresAt > now.Unix() && confirmation.ExpiresAt <= maximumExpiry &&
		hmac.Equal([]byte(confirmation.Signature), []byte(sign(confirmation.ExpiresAt))) {
		return quote.ApprovalDigest, nil
	}
	return "", &aiworkbench.TextEstimateOffer{
		EstimateConfirmation: aiworkbench.EstimateConfirmation{Signature: sign(maximumExpiry), ExpiresAt: maximumExpiry},
		EstimatedMicropoints: strconv.FormatInt(quote.Estimate.EstimatedMicropoints, 10),
		MaximumMicropoints:   strconv.FormatInt(quote.Estimate.CustomerMicropoints, 10),
	}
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
