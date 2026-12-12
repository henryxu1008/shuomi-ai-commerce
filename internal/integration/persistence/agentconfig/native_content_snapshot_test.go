package agentconfigpersistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestNativeContentSnapshotAndClaimPreserveWorkbenchBindingWithoutTaskBudget(t *testing.T) {
	db, store, runs := fixture(t)
	ctx := t.Context()
	scope := agent.Scope{OrganizationID: "content-org", ActorID: "content-actor"}
	enable := command(scope, "enable", 0)
	enable.AgentID, enable.Absent = agentconfig.ContentAgentID, true
	_, err := store.Execute(ctx, enable)
	require.NoError(t, err)
	endpoint := sha256.Sum256([]byte(aicapability.OfficialOpenAITextEndpoint))
	profile := aicapability.ModelProfile{
		ClientName: "content", ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel, AdapterKind: "openai-compatible",
		AdapterPolicyVersion: aicapability.OpenAIMiniTextPolicy, EndpointIdentityDigest: hex.EncodeToString(endpoint[:]),
		CredentialVersion: "credential", RoutingPolicyVersion: "routing", PromptVersion: agentconfig.ScopedContentPromptVersion,
		OutputSchemaVersion: agentconfig.ContentActionVersion, UsageMappingVersion: "openai-text-v1", CostPricingVersion: "cost",
		BillingMode: aicapability.ModelPlatformPoints, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000,
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "cost",
			FXVersion: "fixture-fx", Currency: "USD", CNYMicrosPerCurrencyUnit: 6716800, Model: aicapability.SingleImageMiniModel,
			Channel: "openai-direct", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 750000, CachedInputText: 75000, OutputText: 4500000}},
		MaximumPromptTokens: 4096, MaximumCompletionTokens: 100, MaximumInputBytes: 4096, MaximumOutputBytes: 4096, DeadlineBound: time.Second,
	}
	require.NoError(t, profile.Validate())
	start := agentconfig.StartCommand{
		Scope: scope, MemberID: "member", ExpectedModeRevision: "0", AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion,
		ExecutionModelProfile: profile, Request: agent.Request{
			Key: uuid.NewString(), GoalSummary: "Draft an English title", ManualReviewOnly: true, RuntimeVersion: agent.RuntimeADKNativeTitleV1,
			Binding: agent.Binding{ContextKind: "acquisition", ContextID: uuid.NewString(), ProductKey: "product",
				CatalogVersion: "1", PublicationID: "source-publication", TargetPlatform: "product"},
			WorkbenchContextRef: agent.WorkbenchContextRef{Contract: agent.WorkbenchContextContract,
				ConversationID: uuid.NewString(), CommandKey: uuid.NewString(), Digest: strings.Repeat("b", 64)},
			ContentSelection: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}, PolicyVersion: reviewproposal.ContentPolicyVersion,
			PromptVersion: agentconfig.ScopedContentPromptVersion, Limits: agent.Limits{Steps: 8, Runtime: time.Minute},
		},
	}
	snap, err := store.Prepare(ctx, start)
	require.NoError(t, err)
	require.Equal(t, agent.RuntimeADKNativeTitleV1, snap.Request.RuntimeVersion)
	require.Equal(t, start.Request.Limits, snap.Request.Limits)
	require.Equal(t, start.Request.WorkbenchContextRef, snap.Request.WorkbenchContextRef)
	ref := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: snap.ID, Digest: snap.Digest}
	loaded, err := store.LoadSnapshot(ctx, scope, ref)
	require.NoError(t, err)
	require.Equal(t, snap, loaded)
	replay, err := store.Prepare(ctx, start)
	require.NoError(t, err)
	require.Equal(t, snap, replay)
	changed := start
	changed.Request.WorkbenchContextRef.CommandKey = uuid.NewString()
	_, err = store.Prepare(ctx, changed)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
	_, err = store.Match(ctx, changed, ref)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
	for _, changedLimits := range []agent.Limits{
		{Steps: 4, Runtime: time.Minute},
		{Steps: 8, Runtime: 30 * time.Second},
	} {
		changed := start
		changed.Request.Limits = changedLimits
		_, err := store.Prepare(ctx, changed)
		require.ErrorIs(t, err, agentconfig.ErrConflict)
		_, err = store.Match(ctx, changed, ref)
		require.ErrorIs(t, err, agentconfig.ErrConflict)
	}
	legacy := start
	legacy.Request.RuntimeVersion = ""
	legacy.Request.Limits = agent.Limits{Steps: 8, ModelCalls: 3, Tokens: 1000, CostMicros: 100, Currency: "CNY", Runtime: time.Minute}
	_, err = store.Prepare(ctx, legacy)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
	_, err = store.Match(ctx, legacy, ref)
	require.ErrorIs(t, err, agentconfig.ErrConflict)

	for _, tamper := range []func(*agentconfig.StartCommand){
		func(c *agentconfig.StartCommand) { c.Request.ManualReviewOnly = false },
		func(c *agentconfig.StartCommand) { c.Request.Limits.CostMicros = 1 },
		func(c *agentconfig.StartCommand) { c.ExecutionModelProfile.BillingMode = aicapability.ModelUsageOnly },
	} {
		bad := start
		bad.Request.Key = uuid.NewString()
		tamper(&bad)
		_, err := store.Prepare(ctx, bad)
		require.ErrorIs(t, err, agentconfig.ErrInvalid)
	}
	initial := agent.Record{State: agent.State{Scope: scope, Request: snap.Request, RunID: uuid.NewString(), Phase: agent.Running,
		Fingerprint: strings.Repeat("a", 64), StartedAt: time.Now().UTC(), HumanReviewRequired: true}}
	initial.State.Deadline = initial.State.StartedAt.Add(time.Minute)
	initial.State.Request.ConfigurationSnapshotRef = ref
	member := start.MemberID
	guard, err := NewGuard(db, store, runs, func(string, string) (agent.Limits, error) { return legacy.Request.Limits, nil },
		func(_ context.Context) (agent.ExecutionIdentity, error) {
			return agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}, nil
		})
	require.NoError(t, err)
	member = "wrong-member"
	_, won, err := guard.Claim(ctx, initial, 0)
	require.ErrorIs(t, err, agentconfig.ErrForbidden)
	require.False(t, won)
	member = start.MemberID
	tight, err := NewGuard(db, store, runs, func(string, string) (agent.Limits, error) {
		return agent.Limits{Steps: 7, Runtime: time.Minute}, nil
	}, func(context.Context) (agent.ExecutionIdentity, error) {
		return agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}, nil
	})
	require.NoError(t, err)
	_, won, err = tight.Claim(ctx, initial, 0)
	require.ErrorIs(t, err, agentconfig.ErrChanged)
	require.False(t, won)
	claimed, won, err := guard.Claim(ctx, initial, 0)
	require.NoError(t, err)
	require.True(t, won)
	replayRun, won, err := guard.Claim(ctx, initial, 0)
	require.NoError(t, err)
	require.False(t, won)
	require.Equal(t, claimed.State.RunID, replayRun.State.RunID)
}
