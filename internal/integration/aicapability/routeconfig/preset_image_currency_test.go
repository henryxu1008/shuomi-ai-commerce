package routeconfiguration

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestOverLimitImagePriceKeepsCurrency(t *testing.T) {
	s := &TextTests{cfg: TextTestConfig{UnifiedText: true}}
	plan := ai.PresetImage{Provider: "volcengine", Model: "ark-example", Ability: "generation", Variant: "ark-single-v1", Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}, Rates: ai.OfficialModelRates{OutputImagePerItem: 710000}}
	target := textTestTarget{meta: cred.Metadata{Provider: plan.Provider}, model: plan.Model, ability: plan.Ability, preset: true, version: "v1"}
	q, why := s.abilityQuote(target, "preview", testrates.Observation{Preset: plan}, PlatformOpenAITextProbeOperator{}, false, "one", "https://ark.cn-beijing.volces.com/api/v3")
	require.Equal(t, "over-limit", why)
	require.Equal(t, "CNY", q.currency)
}
