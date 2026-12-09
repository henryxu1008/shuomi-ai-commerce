package routeconfig

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestPlatformGRSaiImagePriceRequiresDedicatedConnectionAndOneOutputRate(t *testing.T) {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	price := PublishedModelPrice{
		ID: "synthetic-platform-grsai", PlatformConnectionID: aicapability.ScopedCommandID("uc-", "test", "platform", "admin", "grsai"),
		Region: "cn", ServiceType: "image-async", Provider: "grsai", Channel: aicapability.GRSaiPlatformImageChannel,
		Model: aicapability.GRSaiFlareProductImageModel, Currency: "CNY", UsageVersion: aicapability.GRSaiImageCountV1,
		Image: &OfficialImagePriceScope{Width: 1024, Height: 1024, Quality: "auto"},
		Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000}, SourceURL: "https://grsai.ai/models",
		VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
	}
	snapshot, err := FreezePlatformPrices(PlatformPricesInput{Prices: []PublishedModelPrice{price}}, "synthetic-revision", nil, now)
	require.NoError(t, err)
	tariff, err := snapshot.Resolve(price.ID, price.Model, price.Channel, now)
	require.NoError(t, err)
	points, err := tariff.ReservationMicropoints(aicapability.BillableModelUsage{
		MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1,
	})
	require.NoError(t, err)
	require.EqualValues(t, 13_000_000, points)

	for _, change := range []func(*PublishedModelPrice){
		func(p *PublishedModelPrice) { p.PlatformConnectionID = "" },
		func(p *PublishedModelPrice) { p.Model = "gpt-image-2.6" },
		func(p *PublishedModelPrice) { p.Currency = "USD" },
		func(p *PublishedModelPrice) { p.Rates.InputImage = 1 },
		func(p *PublishedModelPrice) { p.SourceURL = "https://grsai.ai:444/models" },
		func(p *PublishedModelPrice) { p.SourceURL = "https://grsai.ai/models?" },
	} {
		changed := price
		change(&changed)
		_, err := FreezePlatformPrices(PlatformPricesInput{Prices: []PublishedModelPrice{changed}}, "synthetic-revision", nil, now)
		require.ErrorIs(t, err, ErrInvalid)
	}
}

func TestDeepSeekOfficialPriceSourcesRemainExact(t *testing.T) {
	for _, raw := range []string{"https://api-docs.deepseek.com/zh-cn/news/news260910/", "https://deepseek.com/", "https://www.deepseek.com/"} {
		require.True(t, officialPriceHost(raw, "deepseek"), raw)
	}
	for _, raw := range []string{"https://api-docs.deepseek.com.evil.test/", "http://api-docs.deepseek.com/", "https://user@api-docs.deepseek.com/", "https://api-docs.deepseek.com/#fragment", "https://help.aliyun.com/zh/model-studio/"} {
		require.False(t, officialPriceHost(raw, "deepseek"), raw)
	}
}

func TestOfficialPriceSnapshotKeepsEmptyCollectionsAsWireArrays(t *testing.T) {
	now := time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)
	cny := PublishedModelPrice{ID: "synthetic-cny", Region: "global", ServiceType: "standard-sync", Provider: "openai", Channel: "openai-direct", Model: "synthetic-mini", Currency: "CNY", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 20000}, SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)}
	for _, input := range []PlatformPricesInput{{Prices: []PublishedModelPrice{cny}}, {}} {
		snapshot, err := FreezePlatformPrices(input, "synthetic-revision", nil, now)
		require.NoError(t, err)
		wire, err := json.Marshal(snapshot)
		require.NoError(t, err)
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(wire, &fields))
		require.JSONEq(t, "[]", string(fields["fx"]), "CNY and empty publications must satisfy the existing array wire contract")
		if len(input.Prices) == 0 {
			require.JSONEq(t, "[]", string(fields["prices"]))
		}
	}
}

func TestOfficialPriceAndFXSnapshotsStaySeparateFromEnterpriseChoices(t *testing.T) {
	now := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	input := PlatformPricesInput{ExpectedRevision: NoRevision, Prices: []PublishedModelPrice{{ID: "mini-standard", Region: "global", ServiceType: "standard-sync", Provider: "openai", Channel: "openai-direct", Model: "synthetic-mini", Currency: "USD", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 750000, CachedInputText: 75000, OutputText: 4500000}, SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(24 * time.Hour)}}, FX: []PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, SourceURL: "https://www.chinamoney.com.cn/", RateDate: "2026-11-03", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(24 * time.Hour)}}}
	snapshot, err := FreezePlatformPrices(input, "revision-1", nil, now)
	require.NoError(t, err)
	price, err := snapshot.Resolve("mini-standard", "synthetic-mini", "openai-direct", now)
	require.NoError(t, err)
	require.Equal(t, "USD", price.Currency)
	require.EqualValues(t, 7000000, price.CNYMicrosPerCurrencyUnit)
	require.NotEmpty(t, price.PriceVersion)
	require.NotEmpty(t, price.FXVersion)
	_, err = snapshot.Resolve("mini-standard", "synthetic-mini", "another-channel", now)
	require.Error(t, err)
	_, err = snapshot.Resolve("mini-standard", "synthetic-mini", "openai-direct", now.Add(24*time.Hour))
	require.Error(t, err)
	next, err := FreezePlatformPrices(input, "revision-2", &snapshot, now)
	require.NoError(t, err)
	require.Equal(t, snapshot.Prices[0].Version, next.Prices[0].Version, "unmodified price facts are reused without invalidating an unrelated category")
	input.Prices[0].Rates.OutputText++
	changed, err := FreezePlatformPrices(input, "revision-3", &next, now)
	require.NoError(t, err)
	require.NotEqual(t, next.Prices[0].Version, changed.Prices[0].Version)
	input.Prices = append(input.Prices, input.Prices[0])
	_, err = FreezePlatformPrices(input, "bad", nil, now)
	require.Error(t, err, "overlapping applicable price ranges cannot be ambiguous")
}
