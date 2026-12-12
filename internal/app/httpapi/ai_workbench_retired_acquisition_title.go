package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	einoplanner "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

func (a *aiWorkbenchApplication) retiredAcquisitionTitle(ctx context.Context, owner aiworkbench.Scope,
	ref agent.WorkbenchContextRef, kind string, selection reviewproposal.ContentSelection,
) (bool, error) {
	if a == nil || a.agent == nil || !a.agent.formalTitleSelected(owner.OrganizationID) ||
		!ref.Valid() || kind != "acquisition" || !selection.TitleOnly() || selection.TargetLanguage != "en-US" {
		return false, nil
	}
	scope, err := a.authorizedFrozenScope(ctx, owner, ref, false)
	if err != nil {
		return false, err
	}
	if !einoplanner.IsGeneralScopeWithoutStore(&scope) || scope.Scope.TrialQuoteOnly {
		return false, nil
	}
	command, err := a.store.GetCommand(ctx, owner, ref.CommandKey)
	if err != nil {
		return false, err
	}
	direct, eligible := command.WorkScope.DirectSelection()
	return eligible && direct == selection && command.WorkScope.TaskSelection.Subject.Kind == kind, nil
}
