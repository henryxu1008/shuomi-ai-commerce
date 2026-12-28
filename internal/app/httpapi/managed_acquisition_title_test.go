package httpapi

import (
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/stretchr/testify/require"
)

func managedAcquisitionProfile() ai.ModelProfile {
	return ai.ModelProfile{
		ClientName:   ai.ScopedCommandID("um-", "fixture", "org", "owner", "model"),
		ConnectionID: ai.ScopedCommandID("uc-", "fixture", "org", "owner", "account"),
		ProviderID:   "openai", ModelID: ai.SingleImageMiniModel, AdapterKind: "openai-compatible",
		BillingMode: ai.ModelUsageOnly, AdapterPolicyVersion: governed.OpenAIMiniTextAdapterPolicy, UsageMappingVersion: "openai-text-v1",
		CredentialVersion: "current-credential", EndpointIdentityDigest: governed.EndpointIdentityDigest(cred.OfficialOpenAIBaseURL),
		PromptVersion: ai.ProductTitleProfilePrompt, OutputSchemaVersion: ai.ProductTitleProfileOutput, RoutingPolicyVersion: "title-purpose",
		MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, MaximumInputBytes: 65536, MaximumOutputBytes: 16384, DeadlineBound: time.Minute,
	}
}

func TestManagedAcquisitionTitleSelection(t *testing.T) {
	a := &productAgentApplication{config: ProductAgentDependencies{Enabled: true, ContentOnly: true, OwnedTitleOptimization: true, ContentImageConfigurationOnly: true,
		CurrentTextPolicies: protectedTextLegacyPolicy{}, AllowedOrganizationIDs: []string{"org"},
		Limits: agent.Limits{Steps: 8, Runtime: time.Minute, ModelCalls: 3, Tokens: 40960, CostMicros: 61440, Currency: "USD"}}}
	require.True(t, a.hasFormalTitleAssembly())
	require.False(t, a.formalTitleSelected("org"))
	a.workbenchScopes = &aiWorkbenchApplication{agent: a, plainReplyOrganizationID: "org", allowedOrganizationIDs: []string{"org"}, plan: &workbenchPlanner{routes: &governed.OrganizationRouteResolver{}, text: &governed.Executor{}}}
	require.True(t, a.formalTitleSelected("org"))
	require.False(t, a.formalTitleSelected("other"))
	a.config.AllowedOrganizationIDs = []string{"other", "org"}
	require.False(t, a.formalTitleSelected("org"), "mismatched deployment scopes")
	a.workbenchScopes.allowedOrganizationIDs = []string{"org", "other"}
	require.True(t, a.hasFormalTitleAssembly())
	require.True(t, a.formalTitleSelected("org"))
	require.False(t, a.formalTitleSelected("other"), "ordinary Chat remains pinned")
	_, _, err := a.currentFormalTitle(t.Context(), "org")
	require.Error(t, err, "unavailable product processing must not use a content or approval model")
	a.config.OwnedTitleOptimization = false
	require.False(t, a.formalTitleSelected("org"))
}

func TestManagedAcquisitionFrozenProfile(t *testing.T) {
	p := managedAcquisitionProfile()
	require.True(t, p.IsSharedProductTitle())
	require.True(t, agentconfig.NativeTitleProfile(p))
	p.PromptVersion, p.OutputSchemaVersion = agentconfig.ContentPromptVersion, agentconfig.ContentActionVersion
	require.False(t, agentconfig.NativeTitleProfile(p))
}

func TestManagedAcquisitionTitleOneBoundedRound(t *testing.T) {
	member := agent.ExecutionIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
	input := agent.ModelInput{AgentRunID: "run", InvocationID: "inv", History: []agent.Observation{
		{Tool: canonicalinspect.Definition().Ref, AuditStatus: commercetool.AuditStatusRecorded},
	}}
	messages := []*schema.Message{schema.SystemMessage("Write an English title"), schema.UserMessage("Recorded product facts")}
	limits := agent.Limits{Steps: 8, Runtime: time.Minute, ModelCalls: 3, Tokens: 40960, CostMicros: 61440, Currency: "USD"}
	p := managedAcquisitionProfile()
	request, quote, err := managedAcquisitionTitleQuote(input, member, p, limits, messages)
	require.NoError(t, err)
	require.Equal(t, ai.OperationProductAgentDecision, request.Operation)
	require.Empty(t, request.BusinessTaskID)
	require.Empty(t, request.ModelPurpose)
	require.Equal(t, ai.ModelUsageOnly, quote.BillingMode)
	require.Zero(t, quote.MaximumCostMicros)
	low := limits
	low.Tokens = quote.MaximumTokens - 1
	_, _, err = managedAcquisitionTitleQuote(input, member, p, low, messages)
	require.Error(t, err)
	_, _, err = managedAcquisitionTitleQuote(input, member, p, limits, append(messages, schema.UserMessage("more")))
	require.Error(t, err)
	input.UsageBeforeDecision.ModelCalls = 1
	_, _, err = managedAcquisitionTitleQuote(input, member, p, limits, messages)
	require.Error(t, err)
	input.UsageBeforeDecision.ModelCalls = 0
	messages[1] = schema.UserMessage(strings.Repeat("x", 65537))
	_, _, err = managedAcquisitionTitleQuote(input, member, p, limits, messages)
	require.Error(t, err)
}
