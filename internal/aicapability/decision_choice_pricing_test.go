package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecisionChoiceOfficialPrice(t *testing.T) {
	price := officialMiniPrice()
	price.UsageVersion = DecisionChoiceUsageV1
	price.Rates = OfficialModelRates{InputText: 100000, CachedInputText: 10000, CacheWriteInputText: 125000, OutputText: 0}
	usage := BillableModelUsage{MappingVersion: price.UsageVersion, Complete: true, InputText: 120, CachedInputText: 10, CacheWriteInputText: 20, OutputText: 6}
	actual, err := price.SettlementMicropoints(usage)
	require.NoError(t, err)
	require.EqualValues(t, 8120, actual)
	actual, err = price.SettlementMicropoints(BillableModelUsage{MappingVersion: price.UsageVersion, Complete: true, OutputText: 6})
	require.NoError(t, err)
	require.Zero(t, actual)
	_, err = price.ReserveTextMicropoints(120, 6)
	require.ErrorIs(t, err, ErrOfficialModelPrice)
	_, err = price.ReservationMicropoints(usage)
	require.ErrorIs(t, err, ErrOfficialModelPrice)
	_, err = (OfficialModelBilling{OfficialTariff: price, UsageBound: usage, BoundEvidenceVersion: "old-bound"}).ActualMicropoints(price.Model, usage)
	require.ErrorIs(t, err, ErrOfficialModelPrice)
	for _, mutate := range []func(*BillableModelUsage){
		func(u *BillableModelUsage) { u.CacheWriteInputText = 111 },
		func(u *BillableModelUsage) { u.CacheWriteInputText = -1 },
		func(u *BillableModelUsage) { u.InputImage = 1 },
		func(u *BillableModelUsage) { u.Complete = false },
	} {
		bad := usage
		mutate(&bad)
		_, err = price.SettlementMicropoints(bad)
		require.ErrorIs(t, err, ErrOfficialModelPrice)
	}
	for _, mutate := range []func(*OfficialModelTariff){
		func(p *OfficialModelTariff) { p.Rates.CacheWriteInputText = 0 },
		func(p *OfficialModelTariff) { p.Rates.OutputText = 1 },
		func(p *OfficialModelTariff) { p.Rates.InputImage = 1 },
	} {
		bad := price
		mutate(&bad)
		_, err = bad.SettlementMicropoints(usage)
		require.ErrorIs(t, err, ErrOfficialModelPrice)
	}
	original := officialMiniPrice()
	oldUsage := usage
	oldUsage.MappingVersion = original.UsageVersion
	_, err = original.SettlementMicropoints(oldUsage)
	require.ErrorIs(t, err, ErrOfficialModelPrice)
	original.Rates.CacheWriteInputText = price.Rates.CacheWriteInputText
	require.ErrorIs(t, original.Validate(), ErrOfficialModelPrice)
	original.Rates.CacheWriteInputText, original.Rates.OutputText = 0, 0
	oldUsage.CacheWriteInputText = 0
	_, err = original.SettlementMicropoints(oldUsage)
	require.ErrorIs(t, err, ErrOfficialModelPrice)

	digest, err := price.Digest()
	require.NoError(t, err)
	price.Rates.CacheWriteInputText++
	changed, err := price.Digest()
	require.NoError(t, err)
	require.NotEqual(t, digest, changed)
}

func TestDecisionChoicePreservesFrozenTariffAndUsageEncoding(t *testing.T) {
	const tariff = `{"unitVersion":"ai-micropoint-v1","priceVersion":"official-mini-standard-v1","fxVersion":"synthetic-fx-7","currency":"USD","cnyMicrosPerCurrencyUnit":7000000,"model":"gpt-5.4-mini-2026-03-17","channel":"openai-direct","usageVersion":"openai-text-v1","rates":{"inputText":750000,"cachedInputText":75000,"inputImage":0,"cachedInputImage":0,"outputText":4500000,"outputImage":0}}`
	const usage = `{"MappingVersion":"openai-text-v1","Complete":true,"InputText":1000,"CachedInputText":200,"InputImage":0,"CachedInputImage":0,"OutputText":100,"OutputImage":0}`
	var p OfficialModelTariff
	require.NoError(t, json.Unmarshal([]byte(tariff), &p))
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	require.Equal(t, tariff, string(raw))
	want := sha256.Sum256([]byte(tariff))
	digest, err := p.Digest()
	require.NoError(t, err)
	require.Equal(t, hex.EncodeToString(want[:]), digest)
	var u BillableModelUsage
	require.NoError(t, json.Unmarshal([]byte(usage), &u))
	raw, err = json.Marshal(u)
	require.NoError(t, err)
	require.Equal(t, usage, string(raw))
}

func TestSystemOneChoicePricesOnlyTrustedInput(t *testing.T) {
	price := OfficialModelTariff{
		UnitVersion: AIPointMicrounitV1, PriceVersion: "fixture-systemone", FXVersion: "cny-identity-v1",
		Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: "decision-model",
		Channel: "bailian-systemone", UsageVersion: "bailian-systemone-input-v1",
		Rates: OfficialModelRates{InputText: 300_000},
	}
	usage := BillableModelUsage{MappingVersion: price.UsageVersion, Complete: true, InputText: 125}
	points, err := price.SettlementMicropoints(usage)
	require.NoError(t, err)
	require.EqualValues(t, 3750, points)
	_, err = price.ReservationMicropoints(usage)
	require.ErrorIs(t, err, ErrOfficialModelPrice)

	withOutput := price
	withOutput.Rates.OutputText = 1
	require.ErrorIs(t, withOutput.Validate(), ErrOfficialModelPrice)
	cached := usage
	cached.CachedInputText = 1
	require.ErrorIs(t, cached.Validate(), ErrOfficialModelPrice)
	usage.InputText = 0
	points, err = price.SettlementMicropoints(usage)
	require.NoError(t, err)
	require.Zero(t, points)
}
