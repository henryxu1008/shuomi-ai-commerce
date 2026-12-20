package aicapability

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestLowImageSettlement(t *testing.T) {
	rates := OfficialModelRates{InputText: 5000000, InputImage: 8000000, OutputImage: 30000000}
	p := OfficialModelTariff{Channel: "openai-direct", Model: "image-next", WireModel: "image-next-2026-01-01", UnitVersion: AIPointMicrounitV1, UsageVersion: OpenAIImageTokensV1, Currency: "USD", Rates: rates, FXVersion: "fx", PriceVersion: "rate", CNYMicrosPerCurrencyUnit: 7_000_000}
	b := OfficialModelBilling{OfficialTariff: p, BoundEvidenceVersion: "test", UsageBound: OpenAIImageEstimate(true)}
	usd, ok := OpenAIImageCost(rates, b.UsageBound)
	require.True(t, ok)
	require.EqualValues(t, 83968, usd)
	n, err := b.ReservationMicropoints(p.Model)
	require.NoError(t, err)
	require.EqualValues(t, 70_000_000, n)
	u := BillableModelUsage{MappingVersion: OpenAIImageTokensV1, Complete: true, InputText: 100, InputImage: 300, OutputImage: 196}
	n, err = b.ActualMicropoints(p.Model, u)
	require.NoError(t, err)
	require.EqualValues(t, 6146000, n)
	u.OutputImage = 6400
	raw, err := p.SettlementMicropoints(u)
	require.NoError(t, err)
	require.Greater(t, raw, int64(70_000_000))
	n, err = b.ActualMicropoints(p.Model, u)
	require.NoError(t, err)
	require.EqualValues(t, 70_000_000, n)
	b.OfficialTariff.CNYMicrosPerCurrencyUnit = 10_000_000
	_, err = b.ReservationMicropoints(p.Model)
	require.Error(t, err)
	b.OfficialTariff.CNYMicrosPerCurrencyUnit = 0
	b.OfficialTariff.FXVersion = ""
	require.True(t, b.ValidOwnedOpenAIImage(p.Model, true))
	require.False(t, b.ValidOwnedOpenAIImage(p.Model, false))
	_, err = b.ReservationMicropoints(p.Model)
	require.Error(t, err)
	u.OutputImageItems = 1
	_, ok = OpenAIImageCost(rates, u)
	require.False(t, ok)
}
