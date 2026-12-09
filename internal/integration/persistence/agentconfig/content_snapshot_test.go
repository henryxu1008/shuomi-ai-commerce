package agentconfigpersistence

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestContentConfigurationReplayBindsLanguageAndFieldSet(t *testing.T) {
	db, store, runs := fixture(t)
	ctx := context.Background()
	scope := agent.Scope{OrganizationID: "content-org", ActorID: "content-actor"}
	enable := command(scope, "enable", 0)
	enable.AgentID, enable.Absent = agentconfig.ContentAgentID, true
	_, err := store.Execute(ctx, enable)
	require.NoError(t, err)
	selection, err := reviewproposal.NewContentSelection("en-US", []string{"title", "description"})
	require.NoError(t, err)
	profile := aicapability.ModelProfile{ClientName: "content", ProviderID: "synthetic", AdapterKind: "openai-compatible", ModelID: "model", EndpointIdentityDigest: "endpoint", CredentialVersion: "credential", RoutingPolicyVersion: "routing", AdapterPolicyVersion: "adapter", PromptVersion: agentconfig.ContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion, UsageMappingVersion: "usage", CostPricingVersion: "cost", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000, MaximumPromptTokens: 1000, MaximumCompletionTokens: 100, MaximumInputBytes: 4096, MaximumOutputBytes: 4096, DeadlineBound: time.Minute}
	start := agentconfig.StartCommand{Scope: scope, MemberID: "member", ExpectedModeRevision: "0", AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion, ExecutionModelProfile: profile,
		Request: agent.Request{ContentSelection: selection, Key: uuid.NewString(), Binding: agent.Binding{ContextKind: "acquisition", ContextID: uuid.NewString(), ProductKey: "product", CatalogVersion: "1", PublicationID: "source-publication", TargetPlatform: "product"}, PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: agentconfig.ContentPromptVersion, Limits: agent.Limits{Steps: 4, ModelCalls: 2, Tokens: 100, CostMicros: 100, Currency: "CNY", Runtime: time.Minute}}}
	frozen, err := store.Prepare(ctx, start)
	require.NoError(t, err)
	require.Equal(t, selection, frozen.Request.ContentSelection)
	ref := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: frozen.ID, Digest: frozen.Digest}
	for _, changed := range []reviewproposal.ContentSelection{{TargetLanguage: "de", Title: true, Description: true}, {TargetLanguage: "en-US", Title: true}} {
		command := start
		command.Request.ContentSelection = changed
		_, err = store.Prepare(ctx, command)
		require.ErrorIs(t, err, agentconfig.ErrConflict)
		_, err = store.Match(ctx, command, ref)
		require.ErrorIs(t, err, agentconfig.ErrConflict)
	}
	replay, err := store.Prepare(ctx, start)
	require.NoError(t, err)
	require.Equal(t, frozen, replay)
	loaded, err := store.LoadSnapshot(ctx, scope, ref)
	require.NoError(t, err)
	require.Equal(t, frozen, loaded)
	wrong := start
	wrong.AgentID = "product.title.agent"
	_, err = store.Prepare(ctx, wrong)
	require.ErrorIs(t, err, agentconfig.ErrInvalid)
	skillStart := start
	skillStart.Request.Key = uuid.NewString()
	skillStart.Request.ContentSelection = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
	skillStart.Request.SkillVersionRef = agent.SkillVersionRef{Kind: "skill-version-v1", ID: uuid.NewString(), OwnerKind: "USER", OwnerID: scope.ActorID, Version: 1, Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", PolicyVersion: "skill-method-v1"}
	skillSnapshot, err := store.Prepare(ctx, skillStart)
	require.NoError(t, err)
	changedSkill := skillStart
	changedSkill.Request.SkillVersionRef.Version = 2
	_, err = store.Prepare(ctx, changedSkill)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
	skillRef := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: skillSnapshot.ID, Digest: skillSnapshot.Digest}
	_, err = store.Match(ctx, changedSkill, skillRef)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
	unsupported := skillStart
	unsupported.Request.Key = uuid.NewString()
	unsupported.Request.ContentSelection.Description = true
	_, err = store.Prepare(ctx, unsupported)
	require.ErrorIs(t, err, agentconfig.ErrInvalid)
	guard, err := NewGuard(db, store, runs, func(string, string) (agent.Limits, error) { return skillStart.Request.Limits, nil }, func(context.Context) (agent.ExecutionIdentity, error) {
		return agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: "member"}, nil
	})
	require.NoError(t, err)
	request := skillSnapshot.Request
	request.ConfigurationSnapshotRef = skillRef
	_, acquired, err := guard.Claim(ctx, agent.Record{State: agent.State{Scope: scope, Request: request}}, 0)
	require.ErrorIs(t, err, agentconfig.ErrUnavailable)
	require.False(t, acquired)

	direct := start
	direct.Request.Key = uuid.NewString()
	direct.Request.Binding.ContextKind = "own_product"
	direct.Request.ContentSelection = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
	original, err := store.Prepare(ctx, direct)
	require.NoError(t, err)
	require.Equal(t, agent.RuntimeADKFixedReadV2, original.Request.RuntimeVersion)

	legacy := original
	legacy.Digest = ""
	legacy.Request.RuntimeVersion = ""
	legacyPayload, err := json.Marshal(legacy)
	require.NoError(t, err)
	legacy.Digest = digest(legacyPayload)
	legacyRow := db.Model(&snapshotRow{}).Where("id = ?", legacy.ID).
		Updates(map[string]any{"payload": legacyPayload, "digest": legacy.Digest})
	require.NoError(t, legacyRow.Error)
	require.EqualValues(t, 1, legacyRow.RowsAffected)
	legacyRef := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: legacy.ID, Digest: legacy.Digest}
	historical, err := store.LoadSnapshot(ctx, scope, legacyRef)
	require.NoError(t, err)
	require.Equal(t, legacy, historical)
	_, err = store.Prepare(ctx, direct)
	require.ErrorIs(t, err, agentconfig.ErrUnavailable)

	// Seed an already frozen v1 snapshot, using the same command fingerprint
	// and envelope that the previous writer stored before creating a Run.
	v1 := original
	v1.Digest = ""
	v1.Request.RuntimeVersion = agent.RuntimeADKFixedReadV1
	v1.Request.Limits.ModelCalls = 1
	payload, err := json.Marshal(v1)
	require.NoError(t, err)
	v1.Digest = digest(payload)
	result := db.Model(&snapshotRow{}).Where("id = ?", v1.ID).Updates(map[string]any{"payload": payload, "digest": v1.Digest})
	require.NoError(t, result.Error)
	require.EqualValues(t, 1, result.RowsAffected)
	v1Replay, err := store.Prepare(ctx, direct)
	require.NoError(t, err)
	require.Equal(t, v1, v1Replay, "an earlier fixed-read snapshot without a Run must retain the original v1 input")

	direct.Request.Key = uuid.NewString()
	newDirect, err := store.Prepare(ctx, direct)
	require.NoError(t, err)
	require.Equal(t, agent.RuntimeADKFixedReadV2, newDirect.Request.RuntimeVersion)
	require.Equal(t, 1, newDirect.Request.Limits.ModelCalls)
	restarted, err := store.Prepare(ctx, direct)
	require.NoError(t, err)
	require.Equal(t, newDirect, restarted, "a replay preserves the original frozen ADK request")
	changed := direct
	changed.Request.ContentSelection.TargetLanguage = "de"
	_, err = store.Prepare(ctx, changed)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
}
