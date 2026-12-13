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
	sellingPoints := kind == "own_product" && selection.SellingPointsOnly() &&
		a.agent.platformTextSellingPointsSelected(owner.OrganizationID)
	if grant := a.agent.confirmedChatVerification(); sellingPoints && grant != nil &&
		ref.ConversationID == grant.ConversationID && ref.CommandKey == grant.MessageKey {
		sellingPoints = false
	}
	if !title && !description && !sellingPoints {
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
	if sellingPoints && direct.SellingPointsOnly() && command.WorkScope.RequestedSellingPointsCount == 0 {
		// Old planned requests could freeze a count the user did not supply.
		direct.SellingPointsCount = selection.SellingPointsCount
		eligible = direct.ReadyForDirectGeneration()
	}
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

func (a *productAgentApplication) isPlatformTextSellingPointsSelection(org string, scope *aiworkbench.FrozenScope, work aiworkbench.WorkScope) bool {
	direct, _ := work.DirectSelection()
	return a.platformTextSellingPointsSelected(org) && einoplanner.IsGeneralScopeWithoutStore(scope) && !scope.Scope.TrialQuoteOnly &&
		direct.SellingPointsOnly() && work.TaskSelection.Subject.Kind == "own_product"
}
