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
	return legacyAcquisitionTitleWork(command.WorkScope, selection), nil
}

func (a *productAgentApplication) isFormalTitleSelection(org string, scope *aiworkbench.FrozenScope, work aiworkbench.WorkScope) bool {
	return a.formalTitleSelected(org) && einoplanner.IsGeneralScopeWithoutStore(scope) && !scope.Scope.TrialQuoteOnly &&
		legacyAcquisitionTitleWork(work, reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true})
}

func legacyAcquisitionTitleWork(work aiworkbench.WorkScope, selection reviewproposal.ContentSelection) bool {
	direct, eligible := work.DirectSelection()
	return eligible && direct == selection && work.TaskSelection.Subject.Kind == "acquisition"
}
