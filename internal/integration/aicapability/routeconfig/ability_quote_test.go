package routeconfiguration

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAbilityVisionReceiptDoesNotFollowAlias(t *testing.T) {
	t1 := textTestTarget{model: "gpt-future", ability: "vision", meta: credential.Metadata{Provider: "openai"}}
	price := testrates.Observation{Price: testrates.Price{Snapshot: "gpt-future-2026-12-01"}}
	proof := t1.visionSnapshot(price)
	require.Equal(t, price.Snapshot, proof)
	price.Snapshot = "gpt-future-2026-12-02"
	require.NotEqual(t, proof, t1.visionSnapshot(price))
	price.Snapshot = ""
	require.Equal(t, t1.model, t1.visionSnapshot(price))
	t1.ability = ""
	require.Empty(t, t1.visionSnapshot(price))
}

func TestOpenAIImageQuoteFreezesSnapshotAndRatesWithinReserve(t *testing.T) {
	op := PlatformOpenAITextProbeOperator{"org", "project", "operator", "member"}
	p := TextTests{cfg: TextTestConfig{OpenAIEnterpriseText: true, UnifiedText: true, OwnedText: true, Operator: op}}
	target := textTestTarget{model: "image-model", ability: "generation", source: "registered-text", enterpriseOpenAI: true, version: "v1", registration: 1,
		meta: credential.Metadata{Provider: "openai", Channel: credential.OfficialOpenAIChannel, Region: "global", BaseURL: credential.OfficialOpenAIBaseURL, Revision: 1,
			OrganizationID: credential.PlatformOwner, ConnectionID: ai.ScopedCommandID("uc-", "fixture", "org", "user", "one"), Account: "default", KeyPresent: true, Enabled: true}.WithIdentity()}
	rate := testrates.Observation{Price: testrates.Price{Provider: "openai", Model: target.model, Snapshot: "image-model-2026-01-01"}, ImageCandidate: true,
		ImageTokens: testrates.ImageTokenRate{TextInput: 5_000_000, ImageInput: 8_000_000, ImageOutput: 32_000_000}, Until: time.Now().Add(time.Minute)}
	ids := map[string]bool{}
	for _, owned := range []bool{false, true} {
		if owned {
			target.meta.OrganizationID, target.source = op.Organization, credential.OfficialMiniTemplate
			target.meta = target.meta.WithIdentity()
		}
		for _, kind := range []string{"generation", "editing"} {
			target.ability = kind
			q, why := p.quoteFor(target, "first", rate, op, owned)
			require.Empty(t, why)
			require.EqualValues(t, 100_000, q.worst)
			require.Equal(t, "USD", q.currency)
			require.NotEmpty(t, q.id)
			require.False(t, ids[q.id])
			ids[q.id] = true
			for _, change := range []func(*testrates.Observation){
				func(r *testrates.Observation) { r.ImageTokens.TextInput++ },
				func(r *testrates.Observation) { r.ImageTokens.ImageInput++ },
				func(r *testrates.Observation) { r.ImageTokens.ImageOutput++ },
				func(r *testrates.Observation) { r.Snapshot = "image-model-2026-02-01" },
			} {
				changed := rate
				change(&changed)
				q2, why := p.quoteFor(target, "first", changed, op, owned)
				require.Empty(t, why)
				require.NotEqual(t, q.id, q2.id)
			}
			for _, change := range []func(*testrates.Observation){
				func(r *testrates.Observation) { r.ImageMicros = 1 },
				func(r *testrates.Observation) { r.Input = 1 },
				func(r *testrates.Observation) { r.ImageCandidate = false },
				func(r *testrates.Observation) { r.Snapshot = "" },
				func(r *testrates.Observation) { r.ImageTokens.ImageInput = 0 },
				func(r *testrates.Observation) { r.ImageTokens.ImageOutput = 100_000_000 },
			} {
				changed := rate
				change(&changed)
				_, why := p.quoteFor(target, "first", changed, op, owned)
				require.NotEmpty(t, why)
			}
			changed := rate
			changed.ImageTokens.ImageInput = 12_000_000
			_, why = p.quoteFor(target, "first", changed, op, owned)
			require.Equal(t, kind == "editing", why == "over-limit")
			changed = rate
			changed.ImageTokens.ImageOutput = 77_656_250
			if kind == "editing" {
				changed.ImageTokens.ImageOutput = 45_656_250
			}
			_, why = p.quoteFor(target, "first", changed, op, owned)
			require.Empty(t, why, "exact US$0.10 estimate")
			changed.ImageTokens.ImageOutput++
			_, why = p.quoteFor(target, "first", changed, op, owned)
			require.Equal(t, "over-limit", why)
		}
	}
}

func TestModelAbilityQuotesIsolateCosts(t *testing.T) {
	p := TextTests{cfg: TextTestConfig{BailianEnterpriseText: true, UnifiedText: true, OwnedText: true, Operator: PlatformOpenAITextProbeOperator{"owner", "project", "op", "member"}}}
	target := textTestTarget{source: providerpreset.PlatformBailianTextSetup, model: "tomorrow", registration: 2, version: "v1", meta: credential.Metadata{Provider: "bailian", Channel: providerpreset.PlatformBailianTextSetup, Region: "cn-beijing", BaseURL: "https://llm-example.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Revision: 2}}
	price := testrates.Observation{Price: testrates.Price{Provider: "bailian", Model: "tomorrow"}, ImageMicros: 700000, Until: time.Now().Add(time.Minute)}
	ids := map[string]bool{}
	for _, kind := range []string{"generation", "editing"} {
		target.ability = kind
		q, why := p.quote(target, "first", price)
		require.Empty(t, why)
		require.NotEmpty(t, q.id)
		require.False(t, ids[q.id])
		ids[q.id] = true
		require.EqualValues(t, 700000, q.worst)
		bad := price
		bad.ImageMicros++
		_, why = p.quote(target, "first", bad)
		require.Equal(t, "over-limit", why)
	}
	target.ability = "vision"
	_, why := p.quote(target, "first", price)
	require.NotEmpty(t, why)
	price.ImageMicros = 0
	price.Input = 2_000_000
	price.Output = 5_000_000
	price.EnterpriseMaxInput = 8192
	q, why := p.quote(target, "first", price)
	require.Empty(t, why)
	require.EqualValues(t, 4096, q.input)
	require.EqualValues(t, 32+ai.BailianPlainChatVerificationOutputTolerance, q.output)
	require.LessOrEqual(t, q.worst, int64(70000))
	target.ability = "editing"
	_, why = p.quote(target, "first", price)
	require.NotEmpty(t, why)
}
