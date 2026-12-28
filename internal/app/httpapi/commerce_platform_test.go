package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"math"
	"testing"
	"time"
)

func TestPlatformCommerceGrantNeverExpandsChatOrRuntimeLimit(t *testing.T) {
	limits := agent.Limits{Steps: 10, Tokens: 10000, ModelCalls: 4, Runtime: time.Minute, Currency: "USD", CostMicros: 15000}
	p := ai.ModelProfile{PlatformTextLimits: ai.TextPurposeSpendLimits{MaximumCostMicros: 12000}, OfficialTariff: ai.OfficialModelTariff{CNYMicrosPerCurrencyUnit: 7_000_000}}
	task, points := commercePlatformLimits(limits, p)
	require.Equal(t, int64(12000), task.CostMicros)
	require.Equal(t, int64(8_400_000), points)
	limits.Currency = "CNY"
	p.PlatformTextLimits.MaximumMicropoints = 500_000
	task, points = commercePlatformLimits(limits, p)
	require.Equal(t, "USD", task.Currency)
	require.Equal(t, int64(2142), task.CostMicros)
	require.Equal(t, int64(500_000), points)
	limits.Currency = "EUR"
	_, points = commercePlatformLimits(limits, p)
	require.Zero(t, points)
	limits.Currency = "USD"
	limits.CostMicros = math.MaxInt64
	p.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: math.MaxInt64}
	_, points = commercePlatformLimits(limits, p)
	require.Zero(t, points)
	p.OfficialTariff.CNYMicrosPerCurrencyUnit = 0
	_, points = commercePlatformLimits(limits, p)
	require.Zero(t, points)
}
