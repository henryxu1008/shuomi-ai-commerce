package einomodel

import (
	"context"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestSelectionModelUsesExactConsumerAndFreshAllCandidateDispatchGate(t *testing.T) {
	id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), id)
	profile := aicapability.ModelProfile{ClientName: "selection", ProviderID: "synthetic", AdapterKind: "openai-compatible", ModelID: "model", EndpointIdentityDigest: "endpoint", CredentialVersion: "credential", RoutingPolicyVersion: "routing", AdapterPolicyVersion: "adapter", PromptVersion: agentconfig.SelectionPromptVersion, OutputSchemaVersion: agentconfig.SelectionActionVersion, UsageMappingVersion: "usage", CostPricingVersion: "cost", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000, MaximumPromptTokens: 16000, MaximumCompletionTokens: 100, MaximumInputBytes: 64 << 10, MaximumOutputBytes: 4096, DeadlineBound: time.Minute}
	mode := agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: uuid.NewString(), Digest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	binding := agent.Binding{ContextKind: agent.SelectionContextKind, ContextID: uuid.NewString(), TargetPlatform: "product"}
	for n := 0; n < 2; n++ {
		binding.Selection[n] = agent.SelectionProductRef{ItemID: uuid.NewString(), ItemRevision: "1", ProductKey: string(rune('a' + n)), CatalogVersion: "1", PublicationID: "source"}
	}
	if binding.Selection[0].ItemID > binding.Selection[1].ItemID {
		binding.Selection[0], binding.Selection[1] = binding.Selection[1], binding.Selection[0]
	}
	snapshot := agentconfig.Snapshot{AgentID: agentconfig.SelectionAgentID, AgentVersion: agentconfig.SelectionAgentVersion, MemberID: "member", ExecutionModelProfile: profile, Request: agent.Request{Binding: binding, ModeSnapshotRef: mode, PolicyVersion: agentconfig.SelectionPolicyVersion, PromptVersion: agentconfig.SelectionPromptVersion, Limits: agent.Limits{Steps: 6, ModelCalls: 3, Tokens: 17000, CostMicros: 17000, Currency: "CNY", Runtime: time.Minute}}}
	executor := &materialsTextFixture{response: `{"Kind":"interrupt","Unresolved":["missing candidate facts"]}`}
	checks := 0
	blocked := false
	m, err := NewSelectionAgentTextModel(executor, testSnapshotReader{snapshot}, func(context.Context, string) (aicapability.ModelProfile, error) { return profile, nil }, func(context.Context, string) TextRouteReadiness { return TextRouteAvailable }, []commercetool.ToolRef{agentconfig.SelectionInspectToolRef()}, func(context.Context) (authidentity.AuthenticatedIdentity, error) { return id, nil }, selection.ModelAdmission{}, func(_ context.Context, in agent.ModelInput) error {
		checks++
		require.Equal(t, binding, in.Binding)
		if blocked {
			return agent.ErrConflict
		}
		return nil
	})
	require.NoError(t, err)
	in := agent.ModelInput{Binding: binding, ModeSnapshotRef: mode, ConfigurationSnapshotRef: agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, PolicyVersion: agentconfig.SelectionPolicyVersion, PromptVersion: agentconfig.SelectionPromptVersion, AgentID: agentconfig.SelectionAgentID, AgentVersion: agentconfig.SelectionAgentVersion, AgentRunID: uuid.NewString()}
	quote, err := m.Quote(ctx, in)
	require.NoError(t, err)
	in.UpperBound, in.InvocationID = quote, "selection-invocation"
	_, err = m.Decide(ctx, in)
	require.NoError(t, err)
	require.Equal(t, 1, checks)
	require.Equal(t, aicapability.OperationProductSelectionDecision, executor.input.Operation)
	blocked = true
	_, err = m.Decide(ctx, in)
	require.ErrorIs(t, err, agent.ErrConflict)
	require.Equal(t, 1, executor.dispatched)
	wrong := in
	wrong.AgentID = agentconfig.ContentAgentID
	_, err = m.Quote(ctx, wrong)
	require.Error(t, err)
	blocked = false
	executor.response = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"unauthorized"}]}}`
	_, err = m.Decide(ctx, in)
	require.ErrorIs(t, err, agent.ErrModelInvalidOutput)

	t.Run("registered selection keeps strict stages", func(t *testing.T) {
		profile.ConnectionID = aicapability.ScopedCommandID("uc-", "conn", "org", "actor", "account")
		profile.ClientName = aicapability.ScopedCommandID("um-", "binding", "org", profile.ConnectionID, "model")
		profile.ProviderID, profile.AdapterKind, profile.AdapterPolicyVersion = "openai", "openai-responses", aicapability.PlatformOpenAITextPolicy
		profile.EndpointIdentityDigest = governed.EndpointIdentityDigest(aicapability.OfficialOpenAITextEndpoint)
		profile.UsageMappingVersion, profile.OwnedTextEvidence, profile.OwnedTextSnapshot = "openai-text-v1", "proof", profile.ModelID
		profile.BillingMode, profile.Currency, profile.CostPricingVersion = aicapability.ModelUsageOnly, "", ""
		profile.OfficialTariff = aicapability.OfficialModelTariff{}
		profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 0, 0
		snapshot.ExecutionModelProfile = profile
		m.snapshots = testSnapshotReader{snapshot}
		require.True(t, governed.SupportsSharedDecision(profile, aicapability.OperationProductSelectionDecision))
		in.InvocationID, in.UpperBound = "", agent.Quote{}
		q, err := m.Quote(ctx, in)
		require.NoError(t, err)
		require.True(t, q.UsageOnly)
		require.Zero(t, q.CostMicros)
		in.InvocationID, in.UpperBound = "registered-invoke", q
		executor.response = `{"action":{"Kind":"interrupt","Unresolved":["missing candidate facts"]}}`
		got, err := m.Decide(ctx, in)
		require.NoError(t, err)
		require.True(t, got.Usage.UsageOnly)
		require.EqualValues(t, 15, got.Usage.Tokens)
		want, err := governed.OwnedDecisionFormat(aicapability.OperationProductSelectionDecision, false)
		require.NoError(t, err)
		require.Equal(t, want, executor.input.DecisionFormat)
		executor.response = `{"Kind":"interrupt","Unresolved":["missing candidate facts"]}`
		_, err = m.Decide(ctx, in)
		require.ErrorIs(t, err, agent.ErrModelInvalidOutput)
		in.History = []agent.Observation{{Step: 1, Tool: agentconfig.SelectionInspectToolRef()}}
		_, err = m.Quote(ctx, in)
		require.ErrorIs(t, err, agent.ErrInvalid)
	})
}

func TestOwnedDecisionHistoryRequiresSettledSameRunInspection(t *testing.T) {
	for _, tool := range []commercetool.ToolRef{agentconfig.SelectionInspectToolRef(), agentconfig.ResearchInspectToolRef()} {
		id := agent.StepCallID("run", 1)
		first := agent.Observation{Step: 1, CallID: id, InvocationID: id, ObservedUsage: &agent.ObservedUsage{Known: true, Tokens: 30}}
		receipt := agent.Observation{Step: 2, CallID: agent.StepCallID("run", 2), Tool: tool, AuditStatus: commercetool.AuditStatusRecorded}
		in := agent.ModelInput{AgentRunID: "run", History: []agent.Observation{first, receipt}}
		require.True(t, VerifiedDecisionHistory(in, tool))
		for _, change := range []func(*agent.ModelInput){
			func(x *agent.ModelInput) { x.AgentRunID = "different" },
			func(x *agent.ModelInput) { x.History[1].CallID = agent.StepCallID("other", 2) },
			func(x *agent.ModelInput) { x.History[0].ObservedUsage = &agent.ObservedUsage{} },
			func(x *agent.ModelInput) { x.History[1].Tool = commercetool.ToolRef{} },
			func(x *agent.ModelInput) { x.History[1].AuditStatus = "" },
			func(x *agent.ModelInput) { x.History[0].NotDispatched = true },
			func(x *agent.ModelInput) { x.History[1].InvocationID = "untrusted" },
			func(x *agent.ModelInput) { x.History = append(x.History, receipt) },
			func(x *agent.ModelInput) { x.History = x.History[:1] },
		} {
			x := in
			x.History = []agent.Observation{first, receipt}
			change(&x)
			require.False(t, VerifiedDecisionHistory(x, tool))
		}
	}
}

func TestOwnedDecisionClosedActionMapping(t *testing.T) {
	const interrupt = `{"action":{"Kind":"interrupt","Unresolved":[]}}`
	const selectionDTO = `{"action":{"Kind":"propose","Unresolved":[],"DomainProposal":{"Kind":"product-selection-v1","Payload":{"overview":"Advice","recommendedItemId":null,"assessments":[{"itemId":"item","advice":"Verify","evidenceIds":["fact"]}]}}}}`
	const researchDTO = `{"action":{"Kind":"propose","Unresolved":[],"DomainProposal":{"Kind":"market-research-selection-v1","Payload":{"overview":"Advice","overviewEvidenceIds":["fact"],"recommendedCandidateId":null,"assessments":[{"candidateId":"sample","recommendation":"RESEARCH_MORE","advice":"Verify","evidenceIds":["fact"]}]}}}}`
	for _, tc := range []struct {
		op          aicapability.Operation
		good, other string
	}{
		{aicapability.OperationProductSelectionDecision, selectionDTO, researchDTO},
		{aicapability.OperationProductResearchDecision, researchDTO, selectionDTO},
	} {
		for _, observed := range []bool{false, true} {
			f, err := governed.OwnedDecisionFormat(tc.op, observed)
			require.NoError(t, err)
			inner, err := governed.UnwrapDecision(tc.op, f, interrupt)
			require.NoError(t, err)
			require.JSONEq(t, `{"Kind":"interrupt","Unresolved":[]}`, inner)
			invalid := []string{
				tc.other,
				`{"action":{"Kind":"interrupt"}}`,
				`{"action":{"Kind":"interrupt","Unresolved":null}}`,
				`{"action":{"Kind":"interrupt","Unresolved":[],"Unresolved":[]}}`,
				`{"action":{"Kind":"interrupt","Unresolved":[]},"extra":true}`,
				strings.Replace(tc.good, "null", `""`, 1),
				strings.Replace(tc.good, `"overview"`, `"overview":"a","overview"`, 1),
				strings.Replace(researchDTO, "RESEARCH_MORE", "INVALID", 1),
			}
			for _, bad := range invalid {
				_, err = governed.UnwrapDecision(tc.op, f, bad)
				require.Error(t, err, bad)
			}
			inner, err = governed.UnwrapDecision(tc.op, f, tc.good)
			if !observed {
				require.Error(t, err)
				continue
			}
			require.NoError(t, err)
			action, err := decodeModelAction(inner)
			require.NoError(t, err)
			require.NotContains(t, inner, "recommended")
			if tc.op == aicapability.OperationProductSelectionDecision {
				proposal, err := selection.ParseProposal(action.DomainProposal.Payload)
				require.NoError(t, err)
				require.Empty(t, proposal.RecommendedItemID)
			} else {
				proposal, err := analysis.ParseProposal(action.DomainProposal.Payload)
				require.NoError(t, err)
				require.Empty(t, proposal.RecommendedCandidateID)
			}
		}
	}
}
