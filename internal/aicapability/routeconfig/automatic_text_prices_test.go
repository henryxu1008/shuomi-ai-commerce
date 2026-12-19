package routeconfig

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestAutomaticPriceSurvivesFXButNotManualPriceChange(t *testing.T) {
	now := time.Now().UTC()
	p := PublishedModelPrice{PlatformConnectionID: ai.ScopedCommandID("uc-", "test", "platform", "admin", "rates"), Provider: "openai", Model: "future", Channel: "openai-direct", Region: "global", ID: "test-auto", Currency: "USD", UsageVersion: ai.ReferenceTextTotalsV1, ServiceType: "standard-sync", Rates: ai.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000}, SourceURL: "https://developers.openai.com/api/docs/pricing.md", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)}
	in := PlatformPricesInput{Prices: []PublishedModelPrice{p}}
	first, err := FreezePlatformPrices(in, "first", nil, now)
	require.NoError(t, err)
	first.Automatic = []AutomaticTextPrice{{PriceID: p.ID, PriceVersion: first.Prices[0].Version, Model: p.Model, ModelVersion: "release", ConnectionID: p.PlatformConnectionID, CredentialRevision: 1, SourceDigest: strings.Repeat("a", 64), MaxInput: 272000}}
	require.NoError(t, first.Validate(now))
	in.FX = []PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, SourceURL: "https://www.chinamoney.com.cn/chinese/bkccpr/", RateDate: now.Format(time.DateOnly), VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)}}
	fx, err := FreezePlatformPrices(in, "fx", &first, now)
	require.NoError(t, err)
	require.Equal(t, first.Automatic, fx.Automatic)
	in.Prices[0].Rates.OutputText++
	manual, err := FreezePlatformPrices(in, "manual", &fx, now)
	require.NoError(t, err)
	require.Empty(t, manual.Automatic)
	require.Len(t, fx.Automatic, 1)
	manual.Automatic = fx.Automatic
	require.Error(t, manual.Validate(now))
}
