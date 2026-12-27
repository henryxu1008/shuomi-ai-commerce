package routeconfiguration

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestDurableCommerceRefreshPreservesReceiptAndUsesFreshLimits(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	conn := ai.ScopedCommandID("uc-", "test", "org-a", "account", "one")
	original := d.CommerceActionConfiguration{ReceiptProof: "proof", SchemaVersion: ai.CommerceDecisionSchemaV2, CredentialReference: "credential", ConnectionID: conn, CredentialRevision: 3, RegistrationRevision: 2, Model: "demo", ModelVersion: "model1", PriceMaxInput: 50000, InputMicros: 1, OutputMicros: 2, Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: "demo", Snapshot: "demo-snapshot", ContextTokens: 64000, InputTokens: 50000, OutputTokens: 12000, ObservedAt: now.Unix() - 172800, ValidUntil: now.Unix() - 86400, SourceSHA: strings.Repeat("c", 64), PriceDocumentSHA: strings.Repeat("b", 64), ModelCardSHA: strings.Repeat("a", 64)}}
	r := testrates.Observation{Price: testrates.Price{Model: original.Model, Provider: "openai", Snapshot: "demo-snapshot", Input: 3, Output: 7, Cached: 2}, ConfirmedSnapshot: "demo-snapshot", CommerceLimits: testrates.OpenAIModelLimits{Context: 32768, Input: 24000, Output: 8192}, Document: [32]byte{2}, Detail: [32]byte{3}, PublicModel: "demo", EnterpriseMaxInput: 18000, Until: now.Add(time.Minute), ValidBefore: now.Add(time.Hour)}
	live, ok := projectCommerceFacts(original, r, now)
	require.True(t, ok)
	require.Equal(t, original.ReceiptProof, live.ReceiptProof)
	require.Equal(t, original.CredentialReference, live.CredentialReference)
	require.EqualValues(t, 18000, live.PriceMaxInput)
	require.EqualValues(t, 3, live.InputMicros)
	require.EqualValues(t, 7, live.OutputMicros)
	require.EqualValues(t, 2, live.CachedMicros)
	require.EqualValues(t, 32768, live.Capacity.ContextTokens)
	require.Equal(t, now.Unix(), live.Capacity.ObservedAt)
	require.Equal(t, r.ValidBefore.Unix(), live.Capacity.ValidUntil)
	require.False(t, original.Capacity.CurrentAt(now))
	renew := r
	renew.Until = r.Until.Add(10 * time.Second)
	again, ok := projectCommerceFacts(live, renew, now.Add(10*time.Second))
	require.True(t, ok)
	require.Equal(t, live, again, "identical live terms keep the shorter original window after a restart")
	renew.ValidBefore = r.ValidBefore.Add(-15 * time.Minute)
	shorter, ok := projectCommerceFacts(live, renew, now.Add(10*time.Second))
	require.True(t, ok)
	require.Equal(t, renew.ValidBefore.Unix(), shorter.Capacity.ValidUntil)
	for _, change := range []func(*testrates.Observation){
		func(o *testrates.Observation) { o.ConfirmedSnapshot = "other" },
		func(o *testrates.Observation) { o.Model = "other" },
		func(o *testrates.Observation) { o.Snapshot = "other" },
		func(o *testrates.Observation) { o.PublicModel = "other" },
		func(o *testrates.Observation) { o.ValidBefore = now },
		func(o *testrates.Observation) { o.Until = now.Add(time.Hour) },
		func(o *testrates.Observation) { o.Until = now.Add(-30 * time.Hour) },
		func(o *testrates.Observation) { o.EnterpriseMaxInput = 1 },
		func(o *testrates.Observation) { o.Output = 0 },
		func(o *testrates.Observation) { o.CommerceLimits.Input = 0 },
	} {
		altered := r
		change(&altered)
		_, ok := projectCommerceFacts(original, altered, now)
		require.False(t, ok)
	}
}
