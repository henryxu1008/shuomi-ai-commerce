package httpapi

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
)

// Re-read through the same owner as the inline "continue" action. A current
// product version alone does not prove this conversation authored the copy.
func (a *aiWorkbenchApplication) validRevisionSource(ctx context.Context, scope *aiworkbench.FrozenScope, input aiworkbench.MessageInput) bool {
	task, err := a.store.ReadTask(ctx, scope.Owner, input.RevisionTaskID)
	if err != nil || task.ConversationID != scope.ConversationID {
		return false
	}
	view, err := a.taskView(ctx, scope.Owner, task, true)
	if err != nil || view.ScopeUnavailable || view.HistoryUnavailable || view.ChatOrigin == nil || view.ChatOrigin.AppliedContent == nil || view.TaskSelection == nil {
		return false
	}
	current := view.ChatOrigin.AppliedContent
	chosen, ok := input.WorkScope().DirectSelection()
	original := view.TaskSelection.Parameters
	return ok && current.Subject == input.TaskSelection.Subject && original.TargetLanguage == chosen.TargetLanguage &&
		!chosen.SEOKeywords && (!chosen.Title || original.Title) && (!chosen.Description || original.Description) &&
		(!chosen.SellingPoints || original.SellingPoints && current.SellingPointsCount == chosen.SellingPointsCount)
}

const directContentGoal = "按已选字段和语言为商品生成待审核的内容。"

func (p *workbenchPlanner) acceptDirectContent(ctx context.Context, identity authidentity.AuthenticatedIdentity, input aiworkbench.MessageInput, scope *aiworkbench.FrozenScope, projectStep bool, binding agent.Binding) (aiworkbench.PlanPreparer, error) {
	selection, valid := input.WorkScope().DirectSelection()
	if !valid || scope == nil || scope.Scope.Kind != "general" && !projectStep || !input.ValidSelection() ||
		input.BudgetVersion != "" && input.BudgetVersion != aicapability.AuthorizedTextBudgetVersion {
		return nil, aiworkbench.ErrInvalid
	}
	canPrepare := p.workbench.store.CanPrepareDirectContent
	if binding.ContextKind == "acquisition" {
		canPrepare = p.workbench.store.CanPrepareTitleHistory
	}
	if !canPrepare(ctx) {
		return nil, aiworkbench.ErrUnavailable
	}
	a := p.agent
	if a.selectTitleProfile == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	owner := agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	configuration, err := a.configuration.ReadAgent(ctx, owner, a.definition.ID)
	if err != nil {
		return nil, err
	}
	if configuration.Activation != "ENABLED" {
		return nil, agentconfig.ErrNotEnabled
	}
	actor := agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
	mode, err := a.configuration.ReadExecutionMode(ctx, actor, a.modeSubject())
	if err != nil {
		return nil, err
	}
	if mode.Mode != agent.ModeDefault {
		return nil, aiworkbench.ErrProposalStale
	}
	if binding.ContextKind == "acquisition" {
		if projectStep || !input.NativeTitleRequest() || scope.Scope.TrialQuoteOnly {
			return nil, aiworkbench.ErrProposalStale
		}
		return p.acceptNativeContent(ctx, scope, binding, selection, configuration, mode)
	}
	grant, verifying := confirmedChatVerificationFrom(ctx)
	if input.RevisionTaskID != "" {
		if verifying || projectStep || scope.Scope.Kind != "general" || scope.Scope.TrialQuoteOnly || scope.StoreChoice != nil && scope.StoreChoice.Kind != "none" {
			return nil, aiworkbench.ErrInvalid
		}
		if _, ok := ctx.Value(contentVerificationMessageKey{}).(string); ok {
			return nil, aiworkbench.ErrInvalid
		}
		if !p.workbench.validRevisionSource(ctx, scope, input) {
			return nil, &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProposalStale}
		}
	}
	if selection.SellingPointPosition != 0 {
		if !input.WorkScope().DirectCopySelection(scope.Scope) {
			return nil, aiworkbench.ErrInvalid
		}
		raw, e := a.workbenchCanonicalText(ctx, actor, binding)
		if e != nil {
			return nil, e
		}
		if _, e = contentagent.PointRevisionBase(raw, binding, selection); e != nil {
			return nil, aiworkbench.ErrProposalStale
		}
	}
	if !verifying && (a.nativeSellingPointsSelected(identity.TenantID) && selection.SellingPointsOnly() ||
		a.nativeDescriptionSelected(identity.TenantID) && input.NativeDescriptionRequest()) && !projectStep &&
		!scope.Scope.TrialQuoteOnly && (scope.StoreChoice == nil || scope.StoreChoice.Kind == "none") {
		return p.acceptNativeContent(ctx, scope, binding, selection, configuration, mode)
	}
	var evidenceVersion string
	if !projectStep {
		evidenceVersion, err = a.checkConfirmedSellingPointEvidence(ctx, actor, binding, selection, "", true)
		if err != nil {
			return nil, &aiworkbench.MessageNotAcceptedError{Cause: err}
		}
	}
	if input.RevisionTaskID != "" && evidenceVersion != "" {
		return nil, aiworkbench.ErrProposalStale
	}
	confirmedChat := evidenceVersion != "" && selection.SellingPointsOnly()
	if verifying && (!confirmedChat || projectStep || scope.Scope.Kind != "general" ||
		scope.ConversationID != grant.ConversationID || actor != grant.Identity ||
		aicapability.WorkbenchDirectEvidenceDigest(evidenceVersion) != grant.EvidenceDigest) {
		return nil, aiworkbench.ErrProposalStale
	}
	if confirmedChat {
		ctx = withConfirmedChatSellingPoints(ctx, actor, binding, evidenceVersion)
	}
	profile, capacity, err := a.directContentRoute(ctx, actor.OrganizationID, agentconfig.ContentPurpose(selection))
	if err != nil {
		if confirmedChat {
			return nil, &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProposalStale}
		}
		return nil, err
	}
	limits, err := directContentGenerationLimits(a.config.Limits, a.config.Limits)
	if err != nil || limits.Currency != profile.Currency {
		return nil, aiworkbench.ErrUnavailable
	}
	workContext := scope.ProductTaskInput([]aiworkbench.Message{{Author: aiworkbench.AuthorUser, Content: input.Content}})
	workContext.DirectContentSelection = &selection
	if confirmedChat {
		workContext.ConfirmedSellingPointEvidence = &a.config.ConfirmedSellingPointScope.Evidence
		workContext.ConfirmedTrialAttributes = a.config.ConfirmedSellingPointScope.Attributes
	}
	model := aicapability.TextProfileSnapshot{Profile: profile, Capacity: capacity, AllocationVersion: aicapability.QualifiedTextAllocationV1}
	var confirmation *qualified.BailianContentVerificationConfirmation
	if key, ok := ctx.Value(contentVerificationMessageKey{}).(string); ok {
		trial, original, err := p.workbench.contentVerificationSuccessor(ctx, scope.Owner, scope.ConversationID, key)
		if err != nil || binding != original.request.Binding || selection != original.request.ContentSelection ||
			original.model.Profile != profile || original.model.FrozenExecutionBudget.Capacity != capacity {
			return nil, aiworkbench.ErrProposalStale
		}
		model, err = a.config.PlatformChannels.PreviewBailianContentVerification(ctx, trial.source, trial.original)
		if err != nil {
			return nil, err
		}
		model.AllocationVersion = aicapability.QualifiedTextAllocationV1
		limits, err = directContentGenerationLimits(original.request.Limits, a.config.Limits)
		if err != nil || limits != original.request.Limits {
			return nil, aiworkbench.ErrProposalStale
		}
		model.FrozenExecutionBudget, err = a.previewDynamicContentBudget(ctx, actor, model.Capacity, limits, selection)
		if err != nil {
			return nil, err
		}
		confirmation = &trial.confirmation
		model.FrozenExecutionBudget.PointsRemaining = min(model.FrozenExecutionBudget.PointsRemaining, confirmation.MaximumMicropoints)
	}
	var quoteDirectCopy func([]aiworkbench.Message) ([]byte, error)
	if !projectStep && !verifying && confirmation == nil && evidenceVersion == "" && !model.Profile.IsConfirmedChatVerification() &&
		model.Profile.OutputSchemaVersion != agentconfig.ContentConfirmedSellingPointsActionVersion && input.WorkScope().DirectCopySelection(scope.Scope) {
		// Fetch other owners before acquiring the conversation lock. Only the
		// transaction selecting the exact turns can compute the final quote.
		evidence, err := a.workbenchCanonicalText(ctx, actor, binding)
		if err != nil {
			return nil, err
		}
		budget, err := a.previewDynamicContentBudget(ctx, actor, capacity, limits, selection)
		if err != nil {
			return nil, err
		}
		quoteDirectCopy = func(history []aiworkbench.Message) ([]byte, error) {
			work := scope.ProductTaskInput(history)
			work.DirectContentSelection = &selection
			snapshot := model
			if capacity.UsesEstimate() {
				quote, err := texteino.QuoteEstimatedInitialContent(actor, binding, profile, selection, directContentGoal, work, evidence, budget)
				if err != nil {
					return nil, err
				}
				snapshot.Version = aicapability.AuthorizedTextBudgetVersion
				snapshot.FrozenExecutionBudget, snapshot.EstimateApproval = budget, quote.ApprovalDigest
				snapshot.EstimatedMicropoints, snapshot.MaximumMicropoints = quote.Estimate.EstimatedMicropoints, quote.Estimate.CustomerMicropoints
			} else if err := texteino.CheckProductTaskInputLowerBound(actor, profile, work, evidence, false); err != nil {
				return nil, err
			}
			return snapshot.Encode()
		}
	} else if capacity.UsesEstimate() {
		quote, budget, _, err := a.estimateContentDecision(ctx, actor, binding, selection, directContentGoal, workContext, model, limits)
		if err != nil {
			return nil, err
		}
		if confirmation != nil && (quote.ApprovalDigest != confirmation.ApprovalDigest ||
			quote.Estimate.CustomerMicropoints != confirmation.MaximumMicropoints || a.previewContentVerificationRisk(ctx, quote.Estimate) != nil) {
			return nil, aiworkbench.ErrProposalStale
		}
		model.Version = aicapability.AuthorizedTextBudgetVersion
		model.FrozenExecutionBudget, model.EstimateApproval = budget, quote.ApprovalDigest
		model.EstimatedMicropoints, model.MaximumMicropoints = quote.Estimate.EstimatedMicropoints, quote.Estimate.CustomerMicropoints
	} else {
		evidence, err := a.workbenchCanonicalText(ctx, actor, binding)
		if err != nil {
			return nil, err
		}
		if _, err := a.previewDynamicContentBudget(ctx, actor, capacity, limits, selection); err != nil {
			return nil, err
		}
		if err := texteino.CheckProductTaskInputLowerBound(actor, profile, workContext, evidence, false); err != nil {
			return nil, err
		}
	}
	if evidenceVersion != "" {
		model.Version = evidenceVersion
	}
	if selection.SellingPointPosition != 0 && (quoteDirectCopy == nil || profile.OutputSchemaVersion == agentconfig.ContentSellingPointFactsActionVersion) {
		return nil, aiworkbench.ErrProposalStale
	}
	var raw []byte
	if quoteDirectCopy == nil {
		raw, err = model.Encode()
		if err != nil {
			return nil, err
		}
	}
	terminal := aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, GoalSummary: directContentGoal, AssistantText: "已准备好商品内容方案。确认后开始生成，生成结果会先交给你审核。",
		Proposal: &aiworkbench.ExecutionProposal{
			Scope: scope.Owner, Kind: aiworkbench.ContentTaskKind, GoalSummary: directContentGoal,
			OperationID: binding.ContextID, ProductKey: binding.ProductKey, ContextKind: binding.ContextKind,
			CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID, TargetPlatform: binding.TargetPlatform,
			ContentSelection: selection, ExecutionLimits: limits, ExecutionModelProfile: raw,
			AgentID: a.definition.ID, AgentVersion: a.definition.Version,
			ObservedAgentRevision: configuration.Revision, ObservedActivationEpoch: configuration.ActivationEpoch,
			ObservedModeRevision: mode.Revision,
		}}
	return func(history []aiworkbench.Message, _ string) (aiworkbench.PreparedPlan, error) {
		if verifying && (len(history) != 1 || history[0].Sequence != 1) {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrProposalStale
		}
		return aiworkbench.PreparedPlan{DirectContent: &terminal, QuoteDirectCopy: quoteDirectCopy, ProductTaskContext: true, FrozenScope: scope, MemberID: actor.MemberID}, nil
	}, nil
}

func (a *productAgentApplication) directContentRoute(ctx context.Context, organization, purpose string) (aicapability.ModelProfile, aicapability.TextCapacityEvidence, error) {
	if a == nil || a.selectTitleProfile == nil || a.bailianContentPreRead == nil {
		return aicapability.ModelProfile{}, aicapability.TextCapacityEvidence{}, aiworkbench.ErrUnavailable
	}
	base, err := a.selectedProfile(ctx, organization, purpose)
	if err != nil {
		return aicapability.ModelProfile{}, aicapability.TextCapacityEvidence{}, err
	}
	profile := agentconfig.ScopedContentProfile(base)
	capacity, err := a.dynamicContentCapacity(ctx, organization, profile, purpose)
	return profile, capacity, err
}

type directContentAvailability struct {
	purposes                                     []string
	sellingPoints, description, acquisitionTitle bool
}

func (a *aiWorkbenchApplication) directProductContentAvailability(ctx context.Context, chat aiworkbench.Conversation) (ready directContentAvailability) {
	if chat.Archived || chat.BusinessScope == nil || a.plan == nil || a.agent == nil ||
		!a.agent.workbenchKind(aiworkbench.ContentTaskKind) || !a.store.CanPrepareDirectContent(ctx) {
		return ready
	}
	identity, err := a.agent.freshChatIdentity(ctx)
	if err != nil || chat.Scope != (aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}) ||
		a.store.ConversationMember(ctx, chat.Scope, chat.ID, identity.EffectiveMemberID) != nil {
		return ready
	}
	if chat.BusinessScope.Kind != "general" {
		if chat.BusinessScope.Kind != "project" {
			return ready
		}
		frozen, err := a.scopes.reader.Freeze(ctx, chat.Scope, chat.ID, identity.EffectiveMemberID, *chat.BusinessScope)
		if err != nil {
			return ready
		}
		active, err := a.checkProjectStepPlanning(authidentity.WithAuthenticatedIdentity(ctx, identity), &frozen)
		if err != nil || !active {
			return ready
		}
	}
	actor := agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
	mode, err := a.agent.configuration.ReadExecutionMode(ctx, actor, a.agent.modeSubject())
	if err != nil || mode.Mode != agent.ModeDefault {
		return ready
	}
	configuration, err := a.agent.configuration.ReadAgent(ctx, agent.Scope{OrganizationID: actor.OrganizationID, ActorID: actor.ActorID}, a.agent.definition.ID)
	if err != nil || configuration.Activation != "ENABLED" {
		return ready
	}
	if chat.BusinessScope.Kind == "general" && !chat.BusinessScope.TrialQuoteOnly &&
		a.agent.nativeWorkbenchTitle != nil &&
		(a.agent.isolatedNativeSellingPointsAvailable() || a.agent.isolatedNativeDescriptionAvailable()) {
		if a.agent.isolatedNativeSellingPointsAvailable() {
			base, err := a.agent.selectedProfile(ctx, actor.OrganizationID, aicapability.ContentSellingPoints)
			ready.sellingPoints = err == nil && agentconfig.NativeTextWorkbenchProfile(nativeTextExecutionProfile(base, agentconfig.NativeSellingPointsPromptVersion))
		}
		if a.agent.isolatedNativeDescriptionAvailable() {
			base, err := a.agent.selectedProfile(ctx, actor.OrganizationID, aicapability.ContentDescription)
			ready.description = err == nil && agentconfig.NativeTextWorkbenchProfile(nativeTextExecutionProfile(base, agentconfig.NativeDescriptionPromptVersion))
		}
	}
	if chat.BusinessScope.Kind == "general" && !chat.BusinessScope.TrialQuoteOnly &&
		a.agent.nativeWorkbenchTitle != nil && a.agent.formalTitleSelected(actor.OrganizationID) {
		_, _, err := a.agent.currentFormalTitle(ctx, actor.OrganizationID)
		ready.acquisitionTitle = err == nil && a.store.CanPrepareTitleHistory(ctx)
	}
	if chat.BusinessScope.Kind == "general" && !chat.BusinessScope.TrialQuoteOnly &&
		a.agent.nativeWorkbenchTitle != nil && a.agent.platformTextDescriptionSelected(actor.OrganizationID) {
		_, _, err := a.agent.currentPlatformTextDescription(ctx, actor.OrganizationID)
		ready.description = err == nil
	}
	if chat.BusinessScope.Kind == "general" && !chat.BusinessScope.TrialQuoteOnly &&
		a.agent.nativeWorkbenchTitle != nil && a.agent.platformTextSellingPointsSelected(actor.OrganizationID) {
		_, _, err := a.agent.currentPlatformTextSellingPoints(ctx, actor.OrganizationID)
		ready.sellingPoints = err == nil
	}
	if a.agent.titleRoutes == nil || a.agent.bailianContentPreRead == nil || !a.agent.config.Limits.Valid() {
		return ready
	}
	for _, purpose := range aicapability.OperationPurposes(aicapability.OperationProductContentDecision) {
		if a.agent.config.ContentTitleOnly && purpose != aicapability.ContentTitle {
			continue
		}
		route, err := a.agent.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: actor.OrganizationID, Operation: aicapability.OperationProductContentDecision, ModelPurpose: purpose})
		if err != nil {
			continue
		}
		profile := agentconfig.ScopedContentProfile(route.Profile)
		if a.agent.config.Limits.Currency == profile.Currency && route.TextCapacity.CurrentAt(time.Now()) && route.TextCapacity.MatchesProfile(profile) {
			ready.purposes = append(ready.purposes, purpose)
		}
	}
	return ready
}
