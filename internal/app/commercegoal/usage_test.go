package commercegoal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

func usageExample(t *testing.T, mode ai.ModelBillingMode) (agent.Record, ai.InvocationRecord) {
	t.Helper()
	b, err := agent.NewMessageGoalBinding("a56f45e6-ad55-4d2e-8bbc-757da810b4fa", "a56f45e6-ad55-4d2e-8bbc-757da810b4fb", "member", "")
	require.NoError(t, err)
	f := ai.InvocationRecord{TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run",
		InvocationID: agent.StepCallID("run", 1), Operation: ai.OperationCommerceGoalDecision,
		Capability: ai.CapabilityAIWorkbenchChatPlanning, BillingMode: mode, ProviderID: "openai", ModelID: "same-model",
		MaximumPromptTokens: 100, MaximumCompletionTokens: 50, ConfigurationVersion: "frozen", CredentialReference: "reference",
		UsageKnown: true, TotalTokens: 23, Outcome: ai.InvocationSucceeded}
	if mode == ai.ModelPlatformPoints {
		f.PromptKey, f.PromptVersion = ai.CommerceDecisionSchema, ai.CommerceDecisionPrompt
		f.RoutingKey, f.SettlementVersion, f.Currency, f.PolicyVersion = "channel", ai.InvocationDirectSettlementV1, "USD", "synthetic"
		f.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: f.PolicyVersion, FXVersion: "synthetic-fx",
			Currency: f.Currency, CNYMicrosPerCurrencyUnit: 7000000, Model: f.ModelID, Channel: "openai-direct",
			UsageVersion: "openai-text-v1", Rates: ai.OfficialModelRates{InputText: 100, OutputText: 500}}
	} else {
		f.PromptKey, f.PromptVersion = ai.CommerceDecisionSchemaV2, ai.CommerceDecisionPromptV2
		f.RoutingKey, f.PolicyVersion = ai.ScopedCommandID("um-commerce-", "test", "org", "actor", "route"), "openai-text-v1"
	}
	require.True(t, f.ValidCommerceGoalBinding())
	limits := agent.Limits{Steps: 8, ModelCalls: 4, Tokens: 4000, CostMicros: 180, Currency: "USD", Runtime: time.Minute}
	req := Request(b.ContextID, b, "Own tray SKU A and SKU B", limits, ai.ModelProfile{OutputSchemaVersion: f.PromptKey})
	o := agent.Observation{Step: 1, CallID: f.InvocationID, InvocationID: f.InvocationID,
		ObservedUsage: &agent.ObservedUsage{Known: true, Tokens: int64(f.TotalTokens), UsageOnly: mode == ai.ModelUsageOnly}}
	r := agent.Record{State: agent.State{RunID: f.AgentRunID, Scope: agent.Scope{OrganizationID: f.TenantID, ActorID: f.UserID},
		Request: req, Phase: agent.HumanReviewRequired, Usage: agent.Usage{Steps: 2, ModelCalls: 1, Tokens: int64(f.TotalTokens)}, History: []agent.Observation{o}}}
	setUsageResult(t, &r, goalresult.Result{Text: "Answer"})
	return r, f
}

func setUsageResult(t *testing.T, r *agent.Record, answer goalresult.Result) {
	t.Helper()
	raw, err := json.Marshal(answer)
	require.NoError(t, err)
	r.State.DomainProposal = &agent.DomainProposal{Kind: goalresult.Kind, Payload: raw}
	proposal, err := json.Marshal(r.State.DomainProposal)
	require.NoError(t, err)
	hash := sha256.Sum256(proposal)
	r.State.Validation = &agent.Validation{Valid: true, PolicyVersion: r.State.Request.PolicyVersion, CandidateHash: hex.EncodeToString(hash[:])}
}

func TestUsagePurposeRequiresOriginalAnswerOrRecordedRead(t *testing.T) {
	for _, mode := range []ai.ModelBillingMode{ai.ModelUsageOnly, ai.ModelPlatformPoints} {
		r, f := usageExample(t, mode)
		require.Equal(t, "chat_reply", UsagePurpose(r, f))
		setUsageResult(t, &r, goalresult.Result{Text: "Suggestion only", ListingSuggested: true})
		require.Equal(t, "chat_reply", UsagePurpose(r, f))
		setUsageResult(t, &r, goalresult.Result{Text: "Suggestion only", RevisionHint: "title"})
		require.Equal(t, "chat_reply", UsagePurpose(r, f))
		s := &r.State
		s.Phase, s.StopReason = agent.Stopped, agent.StopMessageGoalLocalOnly
		s.DomainProposal, s.Validation = nil, nil
		s.History = append(s.History, agent.Observation{Step: 2, CallID: agent.StepCallID(s.RunID, 2), Tool: goalread.DiscoverRef(), AuditStatus: commercetool.AuditStatusRecorded})
		require.Empty(t, UsagePurpose(r, f), "an audited refusal is not a successful business read")
		s.History[1].Output = json.RawMessage(`{"status":"READY","rows":[],"proof":{"goal":"other","pins":[]}}`)
		require.Empty(t, UsagePurpose(r, f), "a different message's proof is not usable")
		proof := collection.Digest(struct {
			B agent.Binding
			S collection.Scope
		}{s.Request.Binding, collection.Scope{OrganizationID: f.TenantID, ActorID: f.UserID, MemberID: f.MemberID}})
		s.History[1].Output = json.RawMessage(`{"status":"READY","rows":[],"proof":{"goal":"` + proof + `","pins":[]}}`)
		require.Equal(t, "commerce_goal", UsagePurpose(r, f), "even an empty local result proves a completed read")
		next := f
		next.InvocationID = agent.StepCallID(s.RunID, 3)
		s.History = append(s.History, agent.Observation{Step: 3, CallID: next.InvocationID, InvocationID: next.InvocationID, ObservedUsage: s.History[0].ObservedUsage})
		s.Usage.Steps, s.Usage.ModelCalls = 4, 2
		s.Phase, s.StopReason = agent.HumanReviewRequired, ""
		setUsageResult(t, &r, goalresult.Result{Text: "No matches", Sources: []agent.ObservationInput{{CallID: s.History[1].CallID}}})
		require.Equal(t, "commerce_goal", UsagePurpose(r, f))
		require.Equal(t, "commerce_goal", UsagePurpose(r, next))
		require.False(t, FinalChatReply(r, next))
	}
}

func TestFinalChatReplyRequiresSettledLastAnswer(t *testing.T) {
	r, f := usageExample(t, ai.ModelUsageOnly)
	require.True(t, FinalChatReply(r, f))
	first := r.State.History[0]
	second := first
	second.Step = 2
	second.InvocationID = agent.StepCallID(f.AgentRunID, 2)
	second.CallID = second.InvocationID
	r.State.History = append(r.State.History, second)
	r.State.Usage.ModelCalls++
	r.State.Usage.Steps++
	r.State.Usage.Tokens *= 2
	require.Equal(t, "chat_reply", UsagePurpose(r, f), "usage labels alone can describe an earlier step")
	require.False(t, FinalChatReply(r, f))
	for _, change := range []func(*agent.State, *ai.InvocationRecord){
		func(s *agent.State, f *ai.InvocationRecord) { f.Outcome = ai.InvocationFailed },
		func(s *agent.State, f *ai.InvocationRecord) { f.Outcome = ai.InvocationDispatched },
		func(s *agent.State, f *ai.InvocationRecord) { s.History[0].ObservedUsage.CostMicros = 1 },
		func(s *agent.State, f *ai.InvocationRecord) { s.Phase = agent.Stopped },
		func(s *agent.State, f *ai.InvocationRecord) { s.PendingInvocationID = f.InvocationID },
	} {
		r, f := usageExample(t, ai.ModelUsageOnly)
		change(&r.State, &f)
		require.False(t, FinalChatReply(r, f))
	}
}

func TestUsagePurposeDoesNotInferFromIncompleteEvidence(t *testing.T) {
	for _, change := range []func(*agent.State, *ai.InvocationRecord){
		func(s *agent.State, f *ai.InvocationRecord) { f.TenantID = "other" },
		func(s *agent.State, f *ai.InvocationRecord) { f.UserID = "other" },
		func(s *agent.State, f *ai.InvocationRecord) { f.MemberID = "other" },
		func(s *agent.State, f *ai.InvocationRecord) { s.Request.Key = "other" },
		func(s *agent.State, f *ai.InvocationRecord) { f.AgentRunID = "other" },
		func(s *agent.State, f *ai.InvocationRecord) { f.InvocationID = agent.StepCallID("run", 3) },
		func(s *agent.State, f *ai.InvocationRecord) { s.History[0].Step = 3 },
		func(s *agent.State, f *ai.InvocationRecord) { s.History = append(s.History, s.History[0]) },
		func(s *agent.State, f *ai.InvocationRecord) { s.History[0].NotDispatched = true },
		func(s *agent.State, f *ai.InvocationRecord) { s.History[0].ObservedUsage.UsageOnly = false },
		func(s *agent.State, f *ai.InvocationRecord) { s.Validation.CandidateHash = "wrong" },
		func(s *agent.State, f *ai.InvocationRecord) { s.Phase = agent.Interrupted },
		func(s *agent.State, f *ai.InvocationRecord) { s.PendingInvocationID = f.InvocationID },
		func(s *agent.State, f *ai.InvocationRecord) { f.BusinessTaskID = "task" },
	} {
		r, f := usageExample(t, ai.ModelUsageOnly)
		change(&r.State, &f)
		require.Empty(t, UsagePurpose(r, f))
		require.False(t, FinalChatReply(r, f))
	}
	r, f := usageExample(t, ai.ModelUsageOnly)
	setUsageResult(t, &r, goalresult.Result{Text: "Unverified", Sources: []agent.ObservationInput{{CallID: "unbound"}}})
	require.Empty(t, UsagePurpose(r, f))
}

func TestUsagePurposeRecognizesValidatedBusinessPreparation(t *testing.T) {
	r, f := usageExample(t, ai.ModelUsageOnly)
	c, err := intake.DecodeTextPreparation([]byte(`{"title":"Tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[],"evidence":"SKU A","sku":"A","priceSuggestion":null,"stockSuggestion":null},{"attributes":[],"evidence":"SKU B","sku":"B","priceSuggestion":null,"stockSuggestion":null}],"questions":["Which colors?"]}`), r.State.Request.GoalSummary)
	require.NoError(t, err)
	args, err := json.Marshal(c)
	require.NoError(t, err)
	p := &goalresult.Preparation{Operation: commercetool.ToolRef{ID: intake.ChatCreateOperation, Version: intake.ChatCreateVersion}, Args: args}
	setUsageResult(t, &r, goalresult.Result{Preparation: p})
	require.Equal(t, "commerce_goal", UsagePurpose(r, f))
	require.False(t, FinalChatReply(r, f))
	p.Args = json.RawMessage(`{}`)
	setUsageResult(t, &r, goalresult.Result{Preparation: p})
	require.Empty(t, UsagePurpose(r, f))
}
