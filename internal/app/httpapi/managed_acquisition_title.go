package httpapi

import (
	"context"
	"errors"
	"slices"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
)

// The title consumer and ordinary Chat are both installed in this one
// managed composition. A test approval or a saved provider is not sufficient.
func (a *productAgentApplication) managedChatProductOrganization(org string) bool {
	return a != nil && org != "" && a.config.Enabled && a.config.ContentOnly && a.config.ContentImageConfigurationOnly &&
		!a.config.ContentTitleOnly && a.config.OwnedTitleOptimization && a.config.CurrentTextPolicies != nil &&
		slices.Contains(a.config.AllowedOrganizationIDs, org)
}

func (a *productAgentApplication) managedAcquisitionTitle(org string) bool {
	return a.managedChatProductOrganization(org) && a.workbenchScopes.plainReplyEnabled(org) &&
		a.workbenchScopes.agent == a && agentconfig.SameOrganizations(a.config.AllowedOrganizationIDs, a.workbenchScopes.allowedOrganizationIDs)
}

func (a *productAgentApplication) currentManagedAcquisitionTitle(ctx context.Context, org string) (ai.ModelProfile, error) {
	if !a.managedAcquisitionTitle(org) || a.titleRoutes == nil || !a.config.Limits.Valid() ||
		a.config.BailianAcquisitionTitle != nil || a.config.nativeTitle != nil || a.platformTextTitleSelected(org) {
		return ai.ModelProfile{}, aiworkbench.ErrUnavailable
	}
	// Use the shared title choice through the title agent's own admission
	// and budget. A revoked pin must never fall back to a different payer.
	profile, err := a.titleRoutes.ProductTitleProfile(ctx, org)
	if err != nil || !profile.IsSharedProductTitle() {
		return ai.ModelProfile{}, aiworkbench.ErrUnavailable
	}
	return profile, nil
}

// A managed title uses the current product Agent's one-call envelope. Native
// ADK has already read the saved canonical facts and keeps the task history,
// confirmation and manual Review. No second turn or provider tool is needed.
func managedAcquisitionTitleQuote(in agent.ModelInput, member agent.ExecutionIdentity, profile ai.ModelProfile, limits agent.Limits, messages []*schema.Message) (ai.TextInputIdentity, ai.TextQuote, error) {
	var input ai.TextInputIdentity
	if !limits.Valid() || !profile.IsSharedProductTitle() || in.UsageBeforeDecision.ModelCalls != 0 ||
		in.UsageBeforeDecision.Tokens != 0 || in.UsageBeforeDecision.CostMicros != 0 ||
		len(in.History) != 1 || in.History[0].Tool != canonicalinspect.Definition().Ref || in.History[0].AuditStatus != commercetool.AuditStatusRecorded ||
		len(messages) != 2 || messages[0] == nil || messages[0].Role != schema.System || messages[1] == nil || messages[1].Role != schema.User ||
		len(messages[0].ToolCalls) != 0 || len(messages[1].ToolCalls) != 0 {
		return input, ai.TextQuote{}, agent.ErrModelNotDispatched
	}
	input = ai.TextInputIdentity{
		OrganizationID: member.OrganizationID, ActorID: member.ActorID, MemberID: member.MemberID,
		AgentRunID: in.AgentRunID, InvocationID: in.InvocationID, Operation: ai.OperationProductAgentDecision,
		System: messages[0].Content, Prompt: messages[1].Content, Profile: profile,
	}
	quote, err := ai.QuoteText(input)
	if err != nil {
		return input, ai.TextQuote{}, err
	}
	usage := in.UsageBeforeDecision
	if usage.Reserve(limits, agent.Quote{Known: true, Tokens: quote.MaximumTokens, CostMicros: quote.MaximumCostMicros,
		Currency: quote.Currency, UsageOnly: quote.BillingMode == ai.ModelUsageOnly}) != "" {
		return input, ai.TextQuote{}, ai.ErrTextInputLimit
	}
	return input, quote, nil
}

func (a *productAgentApplication) generateManagedAcquisitionTitle(ctx context.Context, executor *governed.Executor,
	in agent.ModelInput, member agent.ExecutionIdentity, snap agentconfig.Snapshot, task aiworkbench.BusinessTask,
	messages []*schema.Message, validateTerminal func(string) bool, beforeSend func(context.Context) error,
) (*schema.Message, error) {
	if !a.managedAcquisitionTitle(member.OrganizationID) || !agentconfig.NativeTitleWorkbenchRequest(snap.Request) ||
		scheduledExecutionContext(ctx) || listingAgentContext(ctx) || validateTerminal == nil || beforeSend == nil {
		return nil, agent.ErrModelNotDispatched
	}
	input, quote, err := managedAcquisitionTitleQuote(in, member, snap.ExecutionModelProfile, a.config.Limits, messages)
	if err != nil {
		if errors.Is(err, ai.ErrTextInputLimit) {
			return nil, errors.Join(agent.ErrModelNotDispatched, agent.ErrContentInputLimit, err)
		}
		return nil, errors.Join(agent.ErrModelNotDispatched, err)
	}
	// BusinessTaskID belongs to the Workbench permission check. The existing
	// Product Processing invocation uses the Run as its accounting identity.
	check := input
	check.BusinessTaskID = task.ID
	request := snap.Request
	request.ConfigurationSnapshotRef = in.ConfigurationSnapshotRef
	round := platformTextTitleRound{request: request, beforeSend: beforeSend}
	gate := func(live context.Context) error {
		current, e := a.currentManagedAcquisitionTitle(live, member.OrganizationID)
		if e != nil || current != input.Profile {
			return governed.ErrNotDispatched
		}
		mode, e := a.configuration.CheckRegisteredTextExecutionMode(live, member, in.ConfigurationSnapshotRef, in.ModeSnapshotRef)
		if e != nil || mode.Mode != agent.ModeDefault {
			return governed.ErrNotDispatched
		}
		return a.authorizeNativeWorkbenchRound(live, check, round, agentconfig.NativeTitleWorkbenchRequest)
	}
	if err = gate(ctx); err != nil {
		return nil, errors.Join(agent.ErrModelNotDispatched, err)
	}
	output, err := executor.GenerateWithGates(ctx, input, quote, func(content string) error {
		if !validateTerminal(content) {
			return governed.ErrInvalid
		}
		return nil
	}, gate, func(live context.Context) (func(), error) { return nil, gate(live) })
	if err != nil && !errors.Is(err, governed.ErrObservedInvalidSettled) {
		if errors.Is(err, governed.ErrNotDispatched) && !errors.Is(err, governed.ErrOutcomeUnknown) {
			return nil, errors.Join(agent.ErrModelNotDispatched, err)
		}
		return nil, err
	}
	reply := schema.AssistantMessage(output.Content, nil)
	reply.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{
		PromptTokens: output.Usage.PromptTokens, CompletionTokens: output.Usage.CompletionTokens, TotalTokens: output.Usage.TotalTokens}}
	if err != nil {
		return reply, errors.Join(agent.ErrModelInvalidOutput, err)
	}
	return reply, nil
}

func (a *productAgentApplication) readManagedTitleReceipt(ctx context.Context, identity authidentity.AuthenticatedIdentity, runID string, p ai.ModelProfile) ([]workbenchContentUsageReceipt, error) {
	reader, ok := a.config.Ledger.(interface {
		ReadAcquisitionTitleRunInvocation(context.Context, string, string, string, string) (ai.InvocationRecord, bool, error)
	})
	if !ok {
		return nil, aiworkbench.ErrUnavailable
	}
	f, found, err := reader.ReadAcquisitionTitleRunInvocation(ctx, identity.TenantID, identity.UserID, identity.EffectiveMemberID, runID)
	if err != nil || !found {
		return nil, err
	}
	if f.TenantID != identity.TenantID || f.UserID != identity.UserID || f.MemberID != identity.EffectiveMemberID ||
		f.AgentRunID != runID || f.BusinessTaskID != "" || f.Operation != ai.OperationProductAgentDecision || f.BillingMode != p.BillingMode ||
		f.CredentialReference != p.CredentialVersion || f.ConfigurationVersion != p.RoutingPolicyVersion ||
		f.ProviderID != p.ProviderID || f.ModelID != p.ModelID || f.PromptVersion != p.PromptVersion || f.PromptKey != p.OutputSchemaVersion {
		return nil, aiworkbench.ErrUnavailable
	}
	receipt := workbenchContentUsageReceipt{InvocationID: f.InvocationID, UsageKnown: f.UsageKnown && !f.NotSent(), NotSent: f.NotSent(), singleRound: true}
	if receipt.UsageKnown {
		if f.BillingMode == ai.ModelUsageOnly {
			receipt.SettlementConfirmed = f.Outcome == ai.InvocationSucceeded || f.Outcome == ai.InvocationUsageObservedFailed
		} else if a.points != nil {
			hold, e := a.points.InspectModelInvocationReservation(ctx, identity.TenantID, f.InvocationID)
			receipt.SettlementConfirmed = e == nil && hold.State == "committed" && hold.SettledAt != nil && hold.MemberID == identity.EffectiveMemberID
		}
		if receipt.SettlementConfirmed {
			receipt.Tokens = f.TotalTokens
		}
	}
	return []workbenchContentUsageReceipt{receipt}, nil
}
