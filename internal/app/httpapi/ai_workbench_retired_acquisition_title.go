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
	method := a.agent.nativeContentMethod(owner.OrganizationID, selection)
	if !method.formal || method.subjectKind != kind || kind == "acquisition" && selection.TargetLanguage != "en-US" {
		return false, nil
	}
	sellingPoints := selection.SellingPointsOnly()
	if grant := a.agent.confirmedChatVerification(); sellingPoints && grant != nil &&
		ref.ConversationID == grant.ConversationID && ref.CommandKey == grant.MessageKey {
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
