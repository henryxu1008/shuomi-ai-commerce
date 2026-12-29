package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type workbenchPlanningChoices struct {
	profile ai.ModelProfile
	allowed string
}

func (c *workbenchPlanningChoices) ReadCategory(context.Context, string, d.ModelCategory) (d.ModelQualification, string, error) {
	return d.ModelQualification{}, "", d.ErrNotFound
}

func (c *workbenchPlanningChoices) ReadModelPurpose(_ context.Context, _ string, op ai.Operation, purpose string) (d.ModelQualification, string, error) {
	if op == ai.OperationProductContentDecision && purpose != ai.ContentDescription {
		return d.ModelQualification{}, "", d.ErrNeedsConfiguration
	}
	p := c.profile
	if op == ai.OperationAIWorkbenchChatPlan {
		p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-chat-plan-v3", "ai-workbench-plan-decision-v1"
	}
	return d.ModelQualification{Ready: true, TextProfiles: map[string]ai.ModelProfile{string(op): p}}, "fixture-route-v1", nil
}

func (c *workbenchPlanningChoices) ReadWorkbenchPlanning(ctx context.Context, org, source string) (d.ModelQualification, string, error) {
	if source != c.allowed {
		return d.ModelQualification{}, "", d.ErrNeedsConfiguration
	}
	return c.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, "")
}

func TestWorkbenchReadinessRequiresPlanningAndExecutionForSameField(t *testing.T) {
	a, _, row, _ := selectionTextWiringFixture(t)
	a.definition.ID = agentconfig.ContentAgentID
	choices := &workbenchPlanningChoices{profile: selectionTextWiringPolicy(row, false).ShapeProfile(), allowed: ai.ContentTitle}
	resolver, err := governed.NewManagedOrganizationRouteResolver(a.config.ChannelCredentials, qualified.SharedTextReader{Service: choices})
	require.NoError(t, err)
	a.titleRoutes = resolver
	module := aiWorkbenchModule{application: &aiWorkbenchApplication{agent: a, plan: &workbenchPlanner{agent: a, routes: resolver}}}
	require.Equal(t, "AVAILABLE", module.ExecutionReadiness(t.Context(), row.TenantID))
	require.Equal(t, "NEEDS_CONFIGURATION", module.PlanningReadiness(t.Context(), row.TenantID),
		"an unrelated title planner cannot enable description generation")
	choices.allowed = ai.ContentDescription
	require.Equal(t, "AVAILABLE", module.PlanningReadiness(t.Context(), row.TenantID))
	a.definition.ID = "product.title.agent"
	require.Equal(t, "NEEDS_CONFIGURATION", module.PlanningReadiness(t.Context(), row.TenantID))
	choices.allowed = string(ai.OperationProductAgentDecision)
	require.Equal(t, "AVAILABLE", module.PlanningReadiness(t.Context(), row.TenantID))
}

func TestWorkbenchTextSkillFreezesOwnedChatBudget(t *testing.T) {
	p := ai.ModelProfile{ProviderID: "openai", ModelID: "future-model", AdapterKind: "openai-responses", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy,
		ConnectionID: ai.ScopedCommandID("uc-", "conn", "org", "actor", "scope"), ClientName: ai.ScopedCommandID("um-", "binding", "org", "actor", "scope"),
		EndpointIdentityDigest: governed.EndpointIdentityDigest(ai.OfficialOpenAITextEndpoint), CredentialVersion: "fixture-credential", RoutingPolicyVersion: "fixture-route",
		PromptVersion: "ai-workbench-chat-plan-v4", OutputSchemaVersion: "ai-workbench-plan-decision-v1", UsageMappingVersion: "openai-text-v1",
		BillingMode: ai.ModelUsageOnly, OwnedTextEvidence: "proof", OwnedTextSnapshot: "future-model-2026-12-18",
		MaximumPromptTokens: 4096, MaximumCompletionTokens: 512, MaximumInputBytes: 16 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second}
	require.True(t, p.OwnedEnterpriseText())
	cmd := aiworkbench.PlanningCommand{Scope: aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}, MemberID: "member", PlannerInvocationID: "invocation"}
	task := ai.TextTaskBudget{Tokens: 4000, ModelCalls: 1}
	snapshot := ai.TextProfileSnapshot{Profile: p, AllocationVersion: ai.MiniTextAllocationV1, TaskBudget: task,
		Budget: ai.MiniTextBudget(p, task.Tokens, 0, 1, 0)}
	prepared, err := prepareTextSkill(cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, "note", "summarize", snapshot)
	require.NoError(t, err)
	cmd.InputHash = prepared.quote.InputHash
	restored, err := prepareFrozenTextSkill(cmd, "note", "summarize", snapshot)
	require.NoError(t, err)
	require.Equal(t, prepared.quote, restored.quote)
	require.Equal(t, ai.ModelUsageOnly, restored.quote.BillingMode)
	require.Zero(t, restored.quote.EffectiveBudget.MaximumMicropoints)
	_, err = prepareFrozenTextSkill(cmd, "note", "summarize", ai.TextProfileSnapshot{Profile: p})
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	snapshot.Profile.OwnedTextEvidence = "different"
	_, err = prepareFrozenTextSkill(cmd, "note", "summarize", snapshot)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
}

func TestWorkbenchSharedPlanningRejectsChangedPayer(t *testing.T) {
	_, _, row, _ := selectionTextWiringFixture(t)
	plan := selectionTextWiringPolicy(row, false).ShapeProfile()
	execution := plan
	execution.PromptVersion = agentconfig.ContentPromptVersion
	execution.OutputSchemaVersion = agentconfig.ContentActionVersion
	require.True(t, sameWorkbenchTextRoute(plan, execution))
	execution.BillingMode = ai.ModelUsageOnly
	require.False(t, sameWorkbenchTextRoute(plan, execution))
}
