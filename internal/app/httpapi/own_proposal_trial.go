package httpapi

import (
	"context"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
)

type ownedProposalRoute struct {
	trial   aiworkbench.OwnProductAnalysis
	current governed.RoutePolicyReader
}

func (r ownedProposalRoute) ReadPolicy(ctx context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	if key.OrganizationID != r.trial.Organization || key.Operation != aicapability.OperationOwnProductIntake {
		return governed.RoutePolicy{}, agent.ErrUnavailable
	}
	// The current company-owned text choice supplies the connection identity.
	// The confirmed new purpose uses its own frozen model, protocol and limits.
	base, err := r.current.ReadPolicy(ctx, governed.RouteKey{OrganizationID: key.OrganizationID, Operation: aicapability.OperationProductContentDecision})
	p := base.ShapeProfile()
	endpoint := governed.EndpointIdentityDigest(governed.TitlePilotOpenAIEndpoint)
	if err != nil || base.CredentialOwner != "" || p.BillingMode != aicapability.ModelUsageOnly ||
		p.ProviderID != "openai" || p.AdapterKind != string(governed.AdapterOpenAICompatible) ||
		p.AdapterPolicyVersion != governed.OpenAIMiniTextAdapterPolicy || p.UsageMappingVersion != "openai-text-v1" ||
		p.ConnectionID != r.trial.Connection || p.CredentialVersion != r.trial.Credential || p.EndpointIdentityDigest != endpoint {
		return governed.RoutePolicy{}, agent.ErrUnavailable
	}
	revision, _ := json.Marshal([]string{key.OrganizationID, p.ConnectionID, p.CredentialVersion, p.RoutingPolicyVersion, aicapability.IntakeProposalPromptV2, aicapability.IntakeProposalOutputExpansion, intakeDigest([]byte(aicapability.IntakeResponseFormat(aicapability.ExpansionProposalSchema()))), intakeDigest([]byte(galleryExpansionSystem))})
	profile := aicapability.ModelProfile{
		BillingMode: aicapability.ModelUsageOnly, ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel,
		ConnectionID: p.ConnectionID, ClientName: aicapability.ScopedCommandID("um-", "intake-trial", key.OrganizationID, p.ConnectionID, aicapability.IntakeProposalOutputV2),
		AdapterKind: string(governed.AdapterOpenAICompatible), AdapterPolicyVersion: aicapability.ChatImageAdapterPolicy,
		PromptVersion: aicapability.IntakeProposalPromptV2, OutputSchemaVersion: aicapability.IntakeProposalOutputExpansion,
		UsageMappingVersion: "openai-text-v1", RoutingPolicyVersion: galleryExpansionPolicy + intakeDigest(revision),
		MaximumPromptTokens: 32000, MaximumCompletionTokens: 4000,
		MaximumInputBytes: aicapability.MaximumChatImageWire, MaximumOutputBytes: 28 << 10, DeadlineBound: 45 * time.Second,
	}
	policy := governed.RoutePolicy{Profile: profile, AdmittedCredentialVersion: r.trial.Credential, AdmittedEndpointIdentityDigest: endpoint}
	if !governed.ValidRouteProfile(policy.ShapeProfile(), key.Operation) {
		return governed.RoutePolicy{}, agent.ErrUnavailable
	}
	return policy, nil
}

func (chat *aiWorkbenchApplication) installOwnProductAnalysis(ctx context.Context, root *productAgentApplication, cfg *AIWorkbenchDependencies, read ownIntakeMediaReader) error {
	trial := cfg.OwnProductAnalysis
	if trial == nil {
		return nil
	}
	parent := chat.agent
	if !trial.Valid() || parent == nil || root == nil || root.content != parent || !parent.config.ContentImageConfigurationOnly ||
		parent.config.CurrentTextPolicies == nil || parent.config.ChannelCredentials == nil ||
		!slices.Equal(cfg.AllowedOrganizationIDs, []string{trial.Organization}) || workstore.VerifyOwnDrafts(ctx, cfg.DB) != nil {
		return agent.ErrUnavailable
	}
	policy := ownedProposalRoute{trial: *trial, current: parent.config.CurrentTextPolicies}
	resolver, err := governed.NewManagedOrganizationRouteResolver(parent.config.ChannelCredentials, policy)
	if err != nil {
		return err
	}
	if err = chat.mountIntakeProposal(trial.Organization, cfg.ChatImages, read, resolver.Resolve,
		governed.NewRegisteredChannelTransport(), func(_ context.Context, p proposalContext) bool {
			return p.Analysis != nil && p.Hash == p.Analysis.Hash() && trial.AllowsAnalysis(p.Card.Scope, p.Card.Member, p.Card.Conversation, p.Card.Message, *p.Analysis)
		}, policy); err != nil {
		return err
	}
	chat.proposals.preflight = func(ctx context.Context, c proposalContext, group [][]byte) error {
		current, err := policy.ReadPolicy(ctx, governed.RouteKey{OrganizationID: c.Card.Scope.OrganizationID, Operation: aicapability.OperationOwnProductIntake})
		if err != nil {
			return err
		}
		return preflightGallery(current.ShapeProfile(), c, group, parent.config.Limits.Tokens)
	}
	root.ownProductAnalysis = &policy
	return nil
}

// Quote before reserving the message. Source aliases have fixed-width digest
// suffixes. This size check is never used as the actual dispatch quote.
func preflightGallery(profile aicapability.ModelProfile, c proposalContext, group [][]byte, limit int64) error {
	in, err := proposalTransient(c, group)
	if err != nil {
		return err
	}
	var sizing agentconfig.Snapshot
	sizing.Digest = strings.Repeat("0", 64)
	sizing.ExecutionModelProfile = profile
	sizing.Request.PromptVersion = profile.PromptVersion
	sizing.Request.Limits.Tokens = limit
	_, _, err = proposalQuote(sizing, in, aicapability.TextInputIdentity{OrganizationID: c.Card.Scope.OrganizationID, ActorID: c.Card.Scope.ActorID, MemberID: c.Card.Member,
		Operation: aicapability.OperationOwnProductIntake, AgentRunID: c.Request, Profile: profile})
	if err != nil {
		return errOwnIntakeInputRejected
	}
	return nil
}
