package einomodel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
	"github.com/stretchr/testify/require"
)

func TestDirectTitleSourceEvidenceUsesFrozenInput(t *testing.T) {
	identity := authidentity.AuthenticatedIdentity{
		TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member",
		TokenExpiresAt: time.Now().Add(time.Hour),
	}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	mode := agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: uuid.NewString(), Digest: strings.Repeat("b", 64)}
	profile := aicapability.ModelProfile{
		ClientName: "content", ProviderID: "synthetic", AdapterKind: string(governed.AdapterBailianResponses), ModelID: "model",
		EndpointIdentityDigest: "endpoint", CredentialVersion: "credential", RoutingPolicyVersion: "routing", AdapterPolicyVersion: governed.BailianResponsesPolicy,
		PromptVersion: agentconfig.BailianContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion,
		UsageMappingVersion: "usage", CostPricingVersion: "cost", Currency: "CNY",
		InputMicrosPerMillion: 10000, OutputMicrosPerMillion: 10000, MaximumPromptTokens: 8000,
		MaximumCompletionTokens: 500, MaximumInputBytes: 64 << 10, MaximumOutputBytes: 4096, DeadlineBound: time.Minute,
		OfficialTariff: aicapability.OfficialModelTariff{
			UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points", FXVersion: "fixture-fx-identity",
			Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "model", Channel: "fixture-channel",
			UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000},
		},
	}
	binding := agent.Binding{
		ContextKind: "own_product", ContextID: "context", ProductKey: "product",
		CatalogVersion: "7", PublicationID: "current-publication", TargetPlatform: "product",
	}
	selection := reviewproposal.ContentSelection{TargetLanguage: "de-DE", Title: true}
	snapshot := agentconfig.Snapshot{
		AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion,
		MemberID: identity.EffectiveMemberID, ExecutionModelProfile: profile,
		Request: agent.Request{
			RuntimeVersion: agent.RuntimeADKFixedReadV2, Binding: binding, ContentSelection: selection, ModeSnapshotRef: mode,
			PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: profile.PromptVersion,
			Limits: agent.Limits{Steps: 4, ModelCalls: 1, Tokens: 17000, CostMicros: 17000, Currency: "CNY", Runtime: time.Minute},
		},
	}
	executor := &contentTextFixture{response: "{\"Kind\":\"propose\",\"Candidate\":{\"Changes\":[{\"Field\":\"title\",\"Value\":\"Trinkbecher\",\"EvidenceIDs\":[\"source-1\"]}]}}"}
	model, err := NewContentAgentTextModel(executor, testSnapshotReader{snapshot},
		func(context.Context, string) (aicapability.ModelProfile, error) { return profile, nil },
		func(context.Context, string) TextRouteReadiness { return TextRouteAvailable },
		contentagent.ModelTools(), func(context.Context) (authidentity.AuthenticatedIdentity, error) { return identity, nil },
	)
	require.NoError(t, err)
	sourceReference := sourceevidenceinspect.CatalogReference{
		ProductKey: binding.ProductKey, Version: binding.CatalogVersion, PublicationID: binding.PublicationID,
	}
	source := sourceevidenceinspect.Output{
		Requested: sourceReference, ProductKey: binding.ProductKey, CatalogVersion: "1",
		PublicationID: "earlier-publication", CatalogPublicationID: "earlier-publication",
		Warnings:           []sourceevidenceinspect.Warning{{Kind: "source_warning", Field: "brand"}},
		MissingFacts:       []sourceevidenceinspect.MissingFact{{Field: "attributes"}},
		Disclosure:         sourceevidenceinspect.Disclosure{DiagnosticsPartial: true},
		PublicationLineage: &sourceevidenceinspect.PublicationLineage{Schema: "publication-lineage"},
	}
	sourceWire, err := json.Marshal(source)
	require.NoError(t, err)
	input := agent.ModelInput{
		ModeSnapshotRef: mode, Binding: binding, ContentSelection: selection, AgentRunID: uuid.NewString(),
		AgentID: snapshot.AgentID, AgentVersion: snapshot.AgentVersion, PolicyVersion: snapshot.Request.PolicyVersion,
		PromptVersion: profile.PromptVersion,
		ConfigurationSnapshotRef: agent.ConfigurationSnapshotRef{
			Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: strings.Repeat("a", 64),
		},
		History: []agent.Observation{
			{Tool: contentagent.CanonicalEvidenceTool(), CallID: "canonical", AuditStatus: commercetool.AuditStatusRecorded,
				Output: json.RawMessage("{\"product_key\":\"product\",\"catalog_version\":\"7\",\"catalog_publication_id\":\"current-publication\",\"snapshot\":{\"title\":\"Tumbler\",\"sources\":[{\"detail\":\"source-1\"}]}}")},
			{Tool: sourceevidenceinspect.Definition().Ref, CallID: "source", AuditStatus: commercetool.AuditStatusRecorded, Output: sourceWire},
		},
	}

	legacySnapshot := snapshot
	legacySnapshot.Request.RuntimeVersion = agent.RuntimeADKFixedReadV1
	model.snapshots = testSnapshotReader{legacySnapshot}
	legacyQuote, err := model.Quote(ctx, input)
	require.NoError(t, err)
	legacyInput := input
	legacyInput.InvocationID, legacyInput.UpperBound = "legacy-invocation", legacyQuote
	_, err = model.Decide(ctx, legacyInput)
	require.NoError(t, err)
	require.Contains(t, executor.input.Prompt, "earlier-publication")
	var oldPrompt struct {
		Input struct{ History []agent.Observation }
	}
	require.NoError(t, json.Unmarshal([]byte(executor.input.Prompt), &oldPrompt))
	require.Len(t, oldPrompt.Input.History, 2)

	model.snapshots = testSnapshotReader{snapshot}
	initial := input
	initial.History = nil
	require.NoError(t, model.CheckInitialDirectTitleQuote(ctx, initial))
	_, err = model.Quote(ctx, initial)
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.ErrorIs(t, model.CheckInitialDirectTitleQuote(ctx, input), agent.ErrInvalid)
	require.Equal(t, 1, executor.calls, "the pre-run quote must not dispatch")
	quote, err := model.Quote(ctx, input)
	require.NoError(t, err)
	v2Input := input
	v2Input.InvocationID, v2Input.UpperBound = "new-invocation", quote
	result, err := model.Decide(ctx, v2Input)
	require.NoError(t, err)
	require.Equal(t, "Trinkbecher", result.Action.Candidate.Changes[0].Value)
	require.Less(t, quote.Tokens, legacyQuote.Tokens)
	require.NotEqual(t, legacyQuote.Reference, quote.Reference)
	require.NotContains(t, executor.input.Prompt, "earlier-publication")
	require.NotContains(t, executor.input.Prompt, "requested_reference")
	var newPrompt struct {
		Input struct{ History []agent.Observation }
	}
	require.NoError(t, json.Unmarshal([]byte(executor.input.Prompt), &newPrompt))
	require.Len(t, newPrompt.Input.History, 2)
	require.Equal(t, oldPrompt.Input.History[0], newPrompt.Input.History[0])
	require.JSONEq(t, "{\"warnings\":[{\"kind\":\"source_warning\",\"field\":\"brand\"}],\"missing_facts\":[{\"field\":\"attributes\"}],\"diagnostics_partial\":true}", string(newPrompt.Input.History[1].Output))
	require.Equal(t, sourceWire, []byte(input.History[1].Output), "projection leaves the recorded audit untouched")

	initialRelease := source
	initialRelease.CatalogVersion, initialRelease.PublicationID, initialRelease.CatalogPublicationID = sourceReference.Version, sourceReference.PublicationID, sourceReference.PublicationID
	initialRelease.PublicationLineage = nil
	v2Input.History = append([]agent.Observation(nil), input.History...)
	v2Input.History[1].Output, err = json.Marshal(initialRelease)
	require.NoError(t, err)
	initialQuote, err := model.Quote(ctx, v2Input)
	require.NoError(t, err)
	require.Equal(t, quote, initialQuote, "only the requested reference and public diagnostics contribute")

	source.Warnings[0].Field = "description"
	v2Input.History[1].Output, err = json.Marshal(source)
	require.NoError(t, err)
	_, err = model.Decide(ctx, v2Input)
	require.ErrorIs(t, err, agent.ErrUnavailable, "changed public diagnostic invalidates the earlier quote")

	large := source
	large.Warnings = make([]sourceevidenceinspect.Warning, 160)
	for i := range large.Warnings {
		large.Warnings[i] = sourceevidenceinspect.Warning{Kind: "source_warning", Field: "attributes"}
	}
	v2Input.History[1].Output, err = json.Marshal(large)
	require.NoError(t, err)
	_, err = model.Quote(ctx, v2Input)
	require.ErrorIs(t, err, agent.ErrContentInputLimit, "do not silently truncate an observation's public diagnostics")
	_, err = model.Decide(ctx, v2Input)
	require.ErrorIs(t, err, agent.ErrUnavailable)
	require.Equal(t, 2, executor.calls)

	for _, tc := range []struct {
		name string
		edit func(*agent.Observation, *sourceevidenceinspect.Output)
	}{
		{"wrong product", func(_ *agent.Observation, s *sourceevidenceinspect.Output) { s.Requested.ProductKey = "other-product" }},
		{"wrong version", func(_ *agent.Observation, s *sourceevidenceinspect.Output) { s.Requested.Version = "1" }},
		{"wrong publication", func(_ *agent.Observation, s *sourceevidenceinspect.Output) {
			s.Requested.PublicationID = "earlier-publication"
		}},
		{"missing audit", func(o *agent.Observation, _ *sourceevidenceinspect.Output) { o.AuditStatus = "" }},
		{"missing diagnostics", func(_ *agent.Observation, s *sourceevidenceinspect.Output) { s.MissingFacts = nil }},
		{"different tool version", func(o *agent.Observation, _ *sourceevidenceinspect.Output) { o.Tool.Version = "unknown" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed, modified := input.History[1], source
			tc.edit(&observed, &modified)
			observed.Output, err = json.Marshal(modified)
			require.NoError(t, err)
			v2Input.History[1] = observed
			_, err = model.Quote(ctx, v2Input)
			require.ErrorIs(t, err, agent.ErrInvalid)
			_, err = model.Decide(ctx, v2Input)
			require.ErrorIs(t, err, agent.ErrUnavailable)
			require.Equal(t, 2, executor.calls)
		})
	}
}
