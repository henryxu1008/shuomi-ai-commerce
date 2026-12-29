package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func directIntakeExample() (agentconfig.Snapshot, ownIntakeTransient) {
	p := ai.ModelProfile{ClientName: ai.ScopedCommandID("um-vision-", "chat", "org", "acct", "future"), ConnectionID: ai.ScopedCommandID("uc-", "acct", "org", "acct", "version"), ProviderID: "openai", AdapterKind: "openai-compatible",
		ModelID: "future", VisionSnapshot: "future", EndpointIdentityDigest: strings.Repeat("c", 64), CredentialVersion: "cred", RoutingPolicyVersion: "route", AdapterPolicyVersion: ai.SharedProductVisionPolicy,
		PromptVersion: ai.OwnIntakeImagePrompt, OutputSchemaVersion: ai.OwnIntakeImageResult, UsageMappingVersion: "openai-text-v1", BillingMode: ai.ModelUsageOnly, DirectVisionCurrency: "CNY", DirectVisionMaxCostMicros: 110000,
		MaximumPromptTokens: 12288, MaximumCompletionTokens: 512, MaximumInputBytes: 1 << 20, MaximumOutputBytes: 16384, DeadlineBound: time.Second * 30}
	s := agentconfig.Snapshot{Scope: agent.Scope{OrganizationID: "org", ActorID: "user"}, MemberID: "member", Digest: "snap", ExecutionModelProfile: p, Request: agent.Request{PromptVersion: p.PromptVersion, Limits: agent.Limits{CostMicros: 110000, Currency: "CNY", Tokens: 12800, Steps: 4, ModelCalls: 1, Runtime: time.Minute}}}
	in := ownIntakeTransient{image: &ai.SingleImageInput{SelectionDigest: strings.Repeat("a", 64), ContentSHA256: strings.Repeat("b", 64), MediaType: "image/png", Width: 64, Height: 64, ByteLength: 512}}
	return s, in
}

func TestOwnedIntakeDirectQuotePreservesTaskCeiling(t *testing.T) {
	s, in := directIntakeExample()
	_, q, err := ownIntakeQuote(s, in, "run")
	require.NoError(t, err)
	require.True(t, modelIntakeQuote(q).UsageOnly)
	require.Empty(t, q.Currency)
	require.Zero(t, q.MaximumCostMicros)
	for _, mutate := range []func(*agentconfig.Snapshot){
		func(v *agentconfig.Snapshot) { v.Request.Limits.CostMicros-- },
		func(v *agentconfig.Snapshot) { v.Request.Limits.Currency = "USD" },
		func(v *agentconfig.Snapshot) { v.Request.Limits.Tokens = 1 },
	} {
		v := s
		mutate(&v)
		_, _, err = ownIntakeQuote(v, in, "run")
		require.Error(t, err)
	}
	in.image = nil
	_, _, err = ownIntakeQuote(s, in, "run")
	require.Error(t, err)
}

type directIntakeReceipt struct{ f ai.InvocationRecord }

func (r directIntakeReceipt) FindInvocation(context.Context, string, string, string, string) (ai.InvocationRecord, bool, error) {
	return r.f, true, nil
}

func TestOwnedIntakeReceiptBindsProofAndUsage(t *testing.T) {
	s, _ := directIntakeExample()
	p := s.ExecutionModelProfile
	f := ai.InvocationRecord{InvocationID: "id", TenantID: "org", MemberID: "member", UserID: "user", AgentRunID: "run", InputHash: "in", ConfigurationVersion: p.RoutingPolicyVersion, RoutingKey: p.ClientName, CredentialReference: p.CredentialVersion, ModelID: p.ModelID, ProviderID: p.ProviderID, PolicyVersion: p.UsageMappingVersion,
		PromptVersion: p.PromptVersion, PromptKey: p.OutputSchemaVersion, BillingMode: ai.ModelUsageOnly, Operation: ai.OperationOwnProductIntake, Capability: ai.CapabilityProductEnrichText, Outcome: ai.InvocationSucceeded, UsageKnown: true, TotalTokens: 15, PromptTokens: 11, CompletionTokens: 4, OutputHash: intakeDigest([]byte("ok"))}
	f.BillableUsage = &ai.BillableModelUsage{Complete: true, MappingVersion: p.UsageMappingVersion, InputText: 11, OutputText: 4}
	b, err := json.Marshal(ownIntakeProposal{Output: "ok", InvocationID: "id", RunID: "run", InputHash: "in", ConfigurationDigest: s.Digest})
	require.NoError(t, err)
	observedDirect := true
	check := func(f ai.InvocationRecord) error {
		a := ownIntakeApplication{receipts: directIntakeReceipt{f}}
		_, err := a.validatedReceipt(t.Context(), s, agent.DomainProposal{Kind: a.proposalKind(), Payload: b}, []agent.Observation{{InvocationID: "id", ObservedUsage: &agent.ObservedUsage{UsageOnly: observedDirect, Known: true, Tokens: 15}}})
		return err
	}
	require.NoError(t, check(f))
	for _, mutate := range []func(*ai.InvocationRecord){
		func(r *ai.InvocationRecord) { r.BillingMode = ai.ModelPlatformPoints },
		func(r *ai.InvocationRecord) { r.CredentialReference = "other" },
		func(r *ai.InvocationRecord) { r.ConfigurationVersion = "old" },
		func(r *ai.InvocationRecord) { r.TotalTokens++ },
		func(r *ai.InvocationRecord) { r.UserID = "other" },
		func(r *ai.InvocationRecord) { r.EstimatedCostKnown = true },
		func(r *ai.InvocationRecord) { r.BillableUsage = nil },
	} {
		v := f
		mutate(&v)
		require.Error(t, check(v))
	}
	for _, mode := range []ai.ModelBillingMode{"", ai.ModelPlatformPoints} {
		s.ExecutionModelProfile = ai.ModelProfile{BillingMode: mode}
		observedDirect = false
		require.Error(t, check(f), "platform request cannot replay a direct receipt")
		paid := f
		paid.BillingMode = mode
		paid.BillableUsage = nil
		observedDirect = true
		require.Error(t, check(paid), "direct observation cannot replay a platform receipt")
		observedDirect = false
		require.NoError(t, check(paid))
	}
}
