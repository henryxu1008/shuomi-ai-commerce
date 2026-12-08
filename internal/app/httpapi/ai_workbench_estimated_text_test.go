package httpapi

import (
	"context"
	"errors"
	"strings"
	"testing"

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
	_, err := app.generateSkillAuthoring(context.Background(), aiworkbench.Scope{}, row)
	if !errors.Is(err, aiworkbench.ErrProposalStale) {
		t.Fatalf("unconfirmed legacy skill quote must not enter the generator, got %v", err)
	}
}
