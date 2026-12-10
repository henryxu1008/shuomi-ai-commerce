package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

type descriptionPilotMessageKey struct{}

func (a *productAgentApplication) descriptionPilotContext(ctx context.Context, owner aiworkbench.Scope, member, conversation, key string) (context.Context, error) {
	if a == nil || a.config.PlatformChannels == nil || a.config.PlatformChannels.DescriptionPilot == nil {
		return ctx, aiworkbench.ErrUnavailable
	}
	scope := qualified.BailianDescriptionPilotScope{OrganizationID: owner.OrganizationID, MemberID: member, ConversationID: conversation, CommandKey: key}
	if a.config.PlatformChannels.DescriptionPilot.Scope != scope {
		return ctx, aiworkbench.ErrUnavailable
	}
	return context.WithValue(ctx, descriptionPilotScopeKey{}, scope), nil
}

func (a *productAgentApplication) checkWorkbenchDefaultContentMode(ctx context.Context, owner aiworkbench.Scope, member string) error {
	i, err := a.freshIdentity(ctx)
	if err != nil || i.TenantID != owner.OrganizationID || i.UserID != owner.ActorID || i.EffectiveMemberID != member {
		return aiworkbench.ErrUnavailable
	}
	s := agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}
	settings, err := a.configuration.ReadAgent(ctx, s, a.definition.ID)
	if err != nil || settings.Activation != "ENABLED" {
		return aiworkbench.ErrUnavailable
	}
	mode, err := a.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{
		OrganizationID: owner.OrganizationID, ActorID: owner.ActorID, MemberID: member,
	}, a.modeSubject())
	if err != nil || mode.Mode != agent.ModeDefault {
		return agent.ErrManualReviewRequired
	}
	return nil
}

type descriptionPilotOffer struct {
	CommandKey    string `json:"commandKey"`
	MaximumPoints int64  `json:"maximumMicropoints"`
}

func (w *aiWorkbenchApplication) descriptionPilotOffer(ctx context.Context, c aiworkbench.Conversation) *descriptionPilotOffer {
	a := w.agent
	if a == nil || !a.workbenchKind(aiworkbench.ContentTaskKind) || a.config.PlatformChannels == nil ||
		a.config.PlatformChannels.DescriptionPilot == nil || c.Archived || c.NextSequence != 1 ||
		c.BusinessScope == nil || c.BusinessScope.Kind != "general" {
		return nil
	}
	i, err := a.freshChatIdentity(ctx)
	if err != nil || i.TenantID != c.Scope.OrganizationID || i.UserID != c.Scope.ActorID {
		return nil
	}
	p := a.config.PlatformChannels
	scope := p.DescriptionPilot.Scope
	if scope.OrganizationID != c.Scope.OrganizationID || scope.MemberID != i.EffectiveMemberID || scope.ConversationID != c.ID {
		return nil
	}
	policies, err := p.QualifyDescriptionPilot(ctx, scope)
	if err != nil || a.checkWorkbenchDefaultContentMode(ctx, c.Scope, i.EffectiveMemberID) != nil {
		return nil
	}
	cap := func(p aicapability.ModelProfile) int64 {
		points, _ := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
		return points
	}
	return &descriptionPilotOffer{CommandKey: scope.CommandKey, MaximumPoints: cap(policies.Planning.Profile) + int64(descriptionPilotLimits(a.config.Limits).ModelCalls)*cap(policies.Content.Profile)}
}

func descriptionPilotLimits(limits agent.Limits) agent.Limits {
	limits.ModelCalls = min(limits.ModelCalls, 1)
	return limits
}

func (w *aiWorkbenchApplication) descriptionPilotProposalContext(ctx context.Context, i authidentity.AuthenticatedIdentity, p aiworkbench.ExecutionProposal) (context.Context, error) {
	ref := p.WorkbenchContextRef
	if w == nil || w.agent == nil || !ref.Valid() || ref.ConversationID != p.ConversationID ||
		p.Scope != (aiworkbench.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}) {
		return ctx, aiworkbench.ErrUnavailable
	}
	cmd, err := w.store.GetCommand(ctx, p.Scope, ref.CommandKey)
	selection := p.Selection()
	if err != nil || !cmd.WorkScope.ValidShortDescriptionPilot() || cmd.MemberID != i.EffectiveMemberID ||
		cmd.ScopeRef() != ref || cmd.SourceSequence != 1 || cmd.ProposalID != p.ID ||
		cmd.AssistantMessageID != p.AssistantMessageID || selection == nil || *selection != *cmd.WorkScope.TaskSelection {
		return ctx, aiworkbench.ErrUnavailable
	}
	return w.agent.descriptionPilotContext(ctx, p.Scope, cmd.MemberID, cmd.ConversationID, cmd.IdempotencyKey)
}

func (a *productAgentApplication) descriptionPilotTaskContext(ctx context.Context, scope agent.Scope, r agent.Request) (context.Context, error) {
	if !agentconfig.IsShortDescriptionPilotPrompt(r.PromptVersion) {
		return ctx, nil
	}
	if r.PromptVersion != agentconfig.ShortDescriptionPilotPromptVersion || a.descriptionPilotFixed == nil {
		return ctx, aiworkbench.ErrUnavailable
	}
	w := a.workbenchScopes
	if w == nil || !r.ManualReviewOnly || !r.ScheduledSource.Absent() {
		return ctx, aiworkbench.ErrUnavailable
	}
	i, err := a.freshIdentity(ctx)
	if err != nil || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return ctx, aiworkbench.ErrUnavailable
	}
	o := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	task, err := w.store.TaskForExecution(ctx, o, r.Key)
	if err != nil || task.Scope != o || task.ExecutionRequestKey != r.Key || task.ScheduledOccurrenceID != "" ||
		task.WorkbenchContextRef != r.WorkbenchContextRef || task.ConfigurationSnapshotRef != r.ConfigurationSnapshotRef {
		return ctx, aiworkbench.ErrUnavailable
	}
	p, err := w.store.GetProposal(ctx, o, task.ProposalID)
	if err != nil || !p.MatchesRequest(r) || p.WorkbenchContextRef != task.WorkbenchContextRef ||
		p.OperationID != r.Binding.ContextID || p.ProductKey != r.Binding.ProductKey || p.CatalogVersion != r.Binding.CatalogVersion ||
		p.PublicationID != r.Binding.PublicationID || p.TargetPlatform != r.Binding.TargetPlatform {
		return ctx, aiworkbench.ErrUnavailable
	}
	return w.descriptionPilotProposalContext(ctx, i, p)
}
