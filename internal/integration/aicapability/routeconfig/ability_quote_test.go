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
