package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestOptionalProjectPlanQualificationDoesNotChangeOrdinaryChat(t *testing.T) {
	ctx := context.Background()
	platform, repo := newBailianVerificationFixture(t)
	const org = "optional-plan-enterprise"
	const verificationID = "verified-no-thinking"
	meta := repo.meta
	target, err := platform.bailianVerificationTarget(ctx, meta.ConnectionID, governed.BailianShortTaskNormalCap)
	require.NoError(t, err)
	shortScope := d.BailianShortTaskVerificationScope(meta.ConnectionID, meta.Reference)
	sample := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true}
	receipt := &d.BailianVerification{ConnectionID: meta.ConnectionID, CredentialReference: meta.Reference,
		EndpointDigest: meta.EndpointDigest, Model: credential.BailianResponsesModel, PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion,
		Status: "verified", Mode: d.BailianShortTaskVerificationMode, Normal: sample, Capped: sample}
	repo.heads[shortScope] = d.Revision{ID: verificationID, Scope: shortScope, Payload: d.Payload{BailianVerification: receipt}}

	publication := repo.heads[d.PlatformChannelScope(meta.ConnectionID)].Payload.PlatformChannel
	require.NoError(t, publication.SetTextModel(d.PlatformTextModelInput{
		PriceID: target.priceID, Model: receipt.Model, Organizations: []string{org},
	}, "published-model"))
	ref := publication.TextModels[0].Reference(meta.ConnectionID)
	selectionScope := d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}
	repo.heads[selectionScope] = d.Revision{ID: "selected-model", Scope: selectionScope, SchemaVersion: 1, Payload: d.Payload{
		SharedModels: &d.SharedModelSelection{SchemaVersion: 2, UnitVersion: aicapability.AIPointMicrounitV1, Text: ref},
	}}

	catalog := platform.Catalog
	catalog.Platform = platform
	catalog.Credentials = &sharedMetadataFixture{credential: d.Credential{
		OrganizationID: credential.PlatformOwner, ConnectionID: meta.ConnectionID, Provider: meta.Provider,
		Channel: meta.Channel, Region: meta.Region, EndpointDigest: meta.EndpointDigest, Reference: meta.Reference,
		Enabled: true, KeyPresent: true,
	}}
	chat := aicapability.OperationAIWorkbenchChatPlan
	skill := aicapability.OperationAIWorkbenchSkillAuthoring
	project := aicapability.OperationAIWorkbenchProjectPlan
	platform.BailianTextEvidence = []BailianTextEvidence{{EndpointDigest: meta.EndpointDigest,
		ShortTaskVerificationRevision: verificationID,
		StandardResponsesTextEvidence: StandardResponsesTextEvidence{
			ConnectionID: meta.ConnectionID, CredentialReference: meta.Reference, Model: receipt.Model, ServiceTier: "default",
			Version: "ordinary-evidence", Purposes: []aicapability.Operation{chat, skill},
			MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024,
		},
		PurposeLimits: []BailianTextPurposeLimit{
			{Operation: chat, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400},
			{Operation: skill, MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024},
		},
	}}
	base := governed.RoutePolicy{Profile: aicapability.ModelProfile{
		ClientName: "anchor", ProviderID: "openai", AdapterKind: "openai-compatible", ModelID: aicapability.SingleImageMiniModel,
		PromptVersion: "fixture", OutputSchemaVersion: "fixture", RoutingPolicyVersion: "fixture",
		AdapterPolicyVersion: governed.OpenAIMiniTextAdapterPolicy, UsageMappingVersion: "openai-text-v1",
		Currency: "CNY", CostPricingVersion: "fixture", InputMicrosPerMillion: 1, OutputMicrosPerMillion: 1,
		MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024, MaximumInputBytes: 16 << 10, MaximumOutputBytes: 16 << 10,
		DeadlineBound: time.Second,
	}, AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL)}
	def := func(op aicapability.Operation, route *governed.RoutePolicy) Definition {
		return Definition{Scope: d.Scope{OrganizationID: org, Capability: string(op)}, Text: route,
			MaximumCostMicros: 300_000, MaximumMicropoints: 7_168_000}
	}
	install := func(defs ...Definition) {
		t.Helper()
		current, err := NewCatalog(defs)
		require.NoError(t, err)
		catalog.Catalog, catalog.Managed.Catalog = current, current
	}
	reader := SharedTextReader{Service: &d.SharedModelService{Repository: repo, Catalog: catalog}}
	chatKey := governed.RouteKey{OrganizationID: org, Operation: chat}
	planKey := governed.RouteKey{OrganizationID: org, Operation: project}
	install(def(chat, &base), def(skill, &base))
	previous, err := reader.ReadPolicy(ctx, chatKey)
	require.NoError(t, err)
	require.NotEmpty(t, previous.Profile.RoutingPolicyVersion)
	planAnchor := base
	planAnchor.Profile.PromptVersion = pc.PlanPromptVersion
	planAnchor.Profile.OutputSchemaVersion = pc.PlanSchemaVersion
	planDef := def(project, &planAnchor)
	planDef.OptionalProjectPlan = true
	planDef.ConnectionID, planDef.ReferenceVersion, planDef.PriceID = "plan-anchor-connection", "plan-anchor-v1", "plan-anchor-price"
	// The deployment policy can have a different client name from its
	// explicit priced binding and sort before it.
	unpricedPolicy := planAnchor
	unpricedPolicy.Profile.ClientName = "aaa-unpriced-plan"
	unpriced := def(project, &unpricedPolicy)
	unpriced.OptionalProjectPlan = true
	unpriced.MaximumMicropoints = 0
	install(def(chat, &base), def(skill, &base), unpriced, planDef)
	assertChatUnchanged := func() {
		t.Helper()
		current, err := reader.ReadPolicy(ctx, chatKey)
		require.NoError(t, err)
		require.Equal(t, previous, current)
	}
	assertNoPlan := func() {
		t.Helper()
		policy, _ := reader.ReadPolicy(ctx, planKey)
		require.Empty(t, policy.Profile.RoutingPolicyVersion)
		assertChatUnchanged()
	}
	assertNoPlan()

	evidence := &platform.BailianTextEvidence[0]
	evidence.Purposes = append(evidence.Purposes, project)
	evidence.PurposeLimits = append(evidence.PurposeLimits, BailianTextPurposeLimit{Operation: project,
		MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024})
	plan, err := reader.ReadPolicy(ctx, planKey)
	require.NoError(t, err)
	require.Equal(t, aicapability.BailianOptionalProjectPlanPolicy, plan.Profile.AdapterPolicyVersion)
	require.Equal(t, pc.PlanPromptVersion, plan.Profile.PromptVersion)
	require.NotEqual(t, previous.Profile.RoutingPolicyVersion, plan.Profile.RoutingPolicyVersion)
	require.True(t, governed.ValidRouteProfile(plan.Profile, project))
	require.False(t, governed.ValidRouteProfile(plan.Profile, chat))
	assertChatUnchanged()

	planDef.MaximumMicropoints = 0
	install(def(chat, &base), def(skill, &base), unpriced, planDef)
	automatic, err := reader.ReadPolicy(ctx, planKey)
	require.NoError(t, err)
	require.Equal(t, plan.Profile.AdapterPolicyVersion, automatic.Profile.AdapterPolicyVersion)
	assertChatUnchanged()
	planDef.MaximumMicropoints = bailianProjectPlanMaximumMicropoints - 1
	install(def(chat, &base), def(skill, &base), planDef)
	assertNoPlan()
	planDef.MaximumMicropoints++
	priceID := planDef.PriceID
	planDef.PriceID = ""
	install(def(chat, &base), def(skill, &base), planDef)
	assertNoPlan()
	planDef.PriceID = priceID
	install(def(chat, &base), def(skill, &base), planDef)
	evidence.PurposeLimits = evidence.PurposeLimits[:2]
	assertNoPlan()
	evidence.Purposes = evidence.Purposes[:2]
	assertNoPlan()
	install(def(chat, &base), def(skill, &base))
	assertNoPlan()
}
