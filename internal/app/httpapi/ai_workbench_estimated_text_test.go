package httpapi

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	wbstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
)

func TestRetiredTextFeeRequestCannotStartPlanning(t *testing.T) {
	quote := aicapability.TextQuote{
		Estimate:       aicapability.TextEstimate{EstimatedMicropoints: 1000000, CustomerMicropoints: 2000000},
		ApprovalDigest: strings.Repeat("a", 64),
	}
	for _, oldVersion := range []string{"", "responses-estimated-text-v1"} {
		if _, err := authorizeTextBudget(oldVersion, quote); !errors.Is(err, aiworkbench.ErrProposalStale) {
			t.Fatalf("retired request %q must require a new business action, got %v", oldVersion, err)
		}
	}
	if got, err := authorizeTextBudget(aicapability.AuthorizedTextBudgetVersion, quote); err != nil || got != quote.ApprovalDigest {
		t.Fatalf("direct action lost its server budget binding: %q %v", got, err)
	}
	quote.ApprovalDigest = ""
	if _, err := authorizeTextBudget(aicapability.AuthorizedTextBudgetVersion, quote); !errors.Is(err, aiworkbench.ErrUnavailable) {
		t.Fatalf("missing budget binding must reject the new request, got %v", err)
	}
}

func TestRetiredSkillQuoteCannotGenerate(t *testing.T) {
	app := &aiWorkbenchApplication{agent: &productAgentApplication{}}
	row := wbstore.AuthoringDraft{State: "QUOTED"}
	_, err := app.generateSkillAuthoring(context.Background(), aiworkbench.Scope{}, row, nil, nil)
	if !errors.Is(err, aiworkbench.ErrProposalStale) {
		t.Fatalf("unconfirmed legacy skill quote must not enter the generator, got %v", err)
	}
}

func TestEstimatedGenerationUsesOnlyTheRemainingPlanningBudget(t *testing.T) {
	limits := agent.Limits{Steps: 8, ModelCalls: 5, Tokens: 1000, CostMicros: 100, Currency: "CNY", Runtime: time.Minute}
	budget := aicapability.TextBudgetRequest{ModelCallsRemaining: 2, TokensRemaining: 900, CostMicrosRemaining: 95}
	planning := aicapability.InvocationRecord{TotalTokens: 400, EstimatedCostMicros: 60}
	remaining, err := remainingEstimatedGenerationLimits(limits, budget, planning)
	if err != nil || remaining.Tokens != 500 || remaining.CostMicros != 35 || remaining.ModelCalls != 1 {
		t.Fatalf("generation received the wrong remainder: %+v, %v", remaining, err)
	}
	for _, quote := range []agent.Quote{
		{Known: true, Currency: "CNY", Tokens: 600, CostMicros: 30},
		{Known: true, Currency: "CNY", Tokens: 500, CostMicros: 36},
	} {
		var generation agent.Usage
		if stop := generation.Reserve(limits, quote); stop != "" {
			t.Fatalf("fixture must fit an independent allowance: %v", stop)
		}
		generation = agent.Usage{}
		if stop := generation.Reserve(remaining, quote); stop == "" {
			t.Fatalf("generation exceeded the two-stage allowance: %+v", quote)
		}
	}
	budget.ModelCallsRemaining = 1
	if _, err := remainingEstimatedGenerationLimits(limits, budget, planning); !errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
		t.Fatalf("one frozen call was already spent on planning: %v", err)
	}
}

func TestUsageOnlyGenerationUsesTokensAndCallsWithoutReferenceCost(t *testing.T) {
	limits := agent.Limits{Steps: 6, ModelCalls: 4, Tokens: 1000, CostMicros: 100, Currency: "CNY", Runtime: time.Minute}
	budget := aicapability.TextTaskBudget{Tokens: 600, ModelCalls: 3}
	planning := aicapability.InvocationRecord{TotalTokens: 200, BillingMode: aicapability.ModelUsageOnly}
	got, err := remainingWorkbenchGenerationLimits(limits, budget, planning)
	if err != nil || got.Tokens != 400 || got.ModelCalls != 2 || got.CostMicros != limits.CostMicros {
		t.Fatalf("unexpected UsageOnly task remainder: %+v, %v", got, err)
	}
	planning.TotalTokens = 600
	if _, err = remainingWorkbenchGenerationLimits(limits, budget, planning); !errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
		t.Fatalf("exhausted UsageOnly task must not run: %v", err)
	}
}

func TestDirectContentGenerationLimitsUseFrozenAndCurrentAuthority(t *testing.T) {
	frozen := agent.Limits{Steps: 6, ModelCalls: 1, Tokens: 4000, CostMicros: 100, Currency: "CNY", Runtime: time.Minute}
	current := agent.Limits{Steps: 8, ModelCalls: 3, Tokens: 3000, CostMicros: 200, Currency: "CNY", Runtime: 45 * time.Second}
	limits, err := directContentGenerationLimits(frozen, current)
	want := agent.Limits{Steps: 6, ModelCalls: 1, Tokens: 3000, CostMicros: 100, Currency: "CNY", Runtime: 45 * time.Second}
	if err != nil || limits != want {
		t.Fatalf("expected the original single call and the smallest current limits, got %+v, %v", limits, err)
	}
	current.Currency = "USD"
	if _, err := directContentGenerationLimits(frozen, current); !errors.Is(err, aiworkbench.ErrRevisionMismatch) {
		t.Fatalf("currency change must prevent execution, got %v", err)
	}
}
