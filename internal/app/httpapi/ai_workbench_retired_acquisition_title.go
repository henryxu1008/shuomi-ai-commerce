package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	einoplanner "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

func (a *aiWorkbenchApplication) retiredLegacyContent(ctx context.Context, owner aiworkbench.Scope,
	ref agent.WorkbenchContextRef, kind string, selection reviewproposal.ContentSelection,
) (bool, error) {
	if a == nil || a.agent == nil || !ref.Valid() {
		return false, nil
	}
	title := kind == "acquisition" && selection.TitleOnly() && selection.TargetLanguage == "en-US" &&
		a.agent.formalTitleSelected(owner.OrganizationID)
	description := kind == "own_product" && selection.DescriptionOnly() &&
		a.agent.platformTextDescriptionSelected(owner.OrganizationID)
	if !title && !description {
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

func (a *productAgentApplication) isFormalTitleSelection(org string, scope *aiworkbench.FrozenScope, work aiworkbench.WorkScope) bool {
	direct, eligible := work.DirectSelection()
	return a.formalTitleSelected(org) && einoplanner.IsGeneralScopeWithoutStore(scope) && !scope.Scope.TrialQuoteOnly &&
		eligible && direct.TitleOnly() && direct.TargetLanguage == "en-US" && work.TaskSelection.Subject.Kind == "acquisition"
}

func (a *productAgentApplication) isPlatformTextDescriptionSelection(org string, scope *aiworkbench.FrozenScope, work aiworkbench.WorkScope) bool {
	direct, eligible := work.DirectSelection()
	return a.platformTextDescriptionSelected(org) && einoplanner.IsGeneralScopeWithoutStore(scope) && !scope.Scope.TrialQuoteOnly &&
		eligible && direct.DescriptionOnly() && work.TaskSelection.Subject.Kind == "own_product"
}
