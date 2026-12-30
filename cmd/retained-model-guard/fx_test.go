package main

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	fx "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/automaticfx"
	"github.com/stretchr/testify/require"
)

var fxStart = time.Date(2026, 12, 14, 2, 0, 0, 123456789, time.UTC)

func fxBase(t *testing.T, rates ...d.PublishedFXRate) d.Revision {
	t.Helper()
	now := fxStart.Add(-time.Hour)
	price := d.PublishedModelPrice{
		PlatformConnectionID: ai.ScopedCommandID("uc-", "test", "platform", "admin", "rates"),
		Provider:             "openai", Model: "future", Channel: "openai-direct", Region: "global",
		ID: "test-auto", Currency: "USD", UsageVersion: ai.ReferenceTextTotalsV1, ServiceType: "standard-sync",
		Rates:      ai.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000},
		SourceURL:  "https://developers.openai.com/api/docs/pricing.md",
		VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(30 * 24 * time.Hour),
	}
	s, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}, FX: rates}, "base", nil, now)
	require.NoError(t, err)
	s.Automatic = []d.AutomaticTextPrice{{PriceID: price.ID, PriceVersion: s.Prices[0].Version,
		Model: price.Model, ModelVersion: "release", ConnectionID: price.PlatformConnectionID,
		CredentialRevision: 1, SourceDigest: strings.Repeat("a", 64), MaxInput: 272000}}
	require.NoError(t, s.Validate(now))
	return d.Revision{ID: "base", Scope: d.PlatformPricesScope(), Payload: d.Payload{PlatformPrices: &s}, PublishedAt: now}
}

func fxRate(currency string, from, until time.Time) d.PublishedFXRate {
	return d.PublishedFXRate{Currency: currency, SourceURL: "https://www.chinamoney.com.cn/chinese/bkccpr/",
		RateDate: from.Format(time.DateOnly), CNYMicrosPerCurrencyUnit: 7_000_000,
		VerifiedAt: from, EffectiveFrom: from, EffectiveUntil: until}
}

func fxNext(t *testing.T, before d.Revision, at time.Time) d.Revision {
	t.Helper()
	obs := fx.Observation{Date: at.Format(time.DateOnly), CNYMicrosPerUSD: 6_717_400}
	prior := before.Payload.PlatformPrices
	in, changed, err := fx.PrepareWeeklyPublication(before.ID, *prior, obs, at)
	require.NoError(t, err)
	require.True(t, changed)
	next := d.Revision{ID: "rate-" + obs.Date, Parent: before.ID, Scope: d.PlatformPricesScope(),
		PublishedAt: at.Add(time.Second).Truncate(time.Microsecond),
		ActorID:     "system:fx:frankfurter-cfets-v1", Key: "fx-cfets-usd-v1:" + obs.Date + ":1"}
	next.Fingerprint, err = d.PlatformPricesDeadlineFingerprint(next.ActorID, in, at.Add(30*time.Second))
	require.NoError(t, err)
	s, err := d.FreezePlatformPrices(in, next.ID, prior, next.PublishedAt)
	require.NoError(t, err)
	next.Payload.PlatformPrices = &s
	return next
}

func TestFXWeeklyPublicationPreservesModelPrices(t *testing.T) {
	start := fxStart.Add(-24 * time.Hour)
	before := fxBase(t, fxRate("EUR", start, fxStart.Add(time.Hour)), fxRate("USD", start, fxStart.Add(time.Hour)))
	first := fxNext(t, before, fxStart)
	require.True(t, validFX(before, first))
	rates := first.Payload.PlatformPrices.FX
	require.Equal(t, before.Payload.PlatformPrices.FX[0], rates[0])
	require.Equal(t, fxStart, rates[1].EffectiveUntil)
	require.Equal(t, before.Payload.PlatformPrices.Automatic, first.Payload.PlatformPrices.Automatic)
	second := fxNext(t, first, rates[2].EffectiveUntil)
	second.Key = "fx-cfets-usd-v1:2026-12-21:100"
	require.True(t, validFX(first, second))
	// The lower-level builder can cut an overlapping rate, but the worker
	// never replaces a weekly publication before its due date.
	early := fxNext(t, first, rates[2].EffectiveUntil.Add(-time.Second))
	require.False(t, validFX(first, early))
}

func TestFXAtCapacityRetiresOnlyOldestEndedUSD(t *testing.T) {
	var rates []d.PublishedFXRate
	for n := 9; n > 1; n-- {
		start := fxStart.AddDate(0, 0, -n)
		rates = append(rates, fxRate("USD", start, start.Add(24*time.Hour)))
	}
	before := fxBase(t, rates...)
	next := fxNext(t, before, fxStart)
	require.True(t, validFX(before, next))
	require.Equal(t, before.Payload.PlatformPrices.FX[1:], next.Payload.PlatformPrices.FX[:7])
	next.Payload.PlatformPrices.FX[0] = before.Payload.PlatformPrices.FX[0]
	require.False(t, validFX(before, next))
}

func TestFXRejectsRecomputedReceiptForAlteredPublication(t *testing.T) {
	prior := fxBase(t)
	for name, alter := range map[string]func(*d.PlatformPricesInput){
		"model price":       func(in *d.PlatformPricesInput) { in.Prices[0].Rates.InputText++ },
		"shortened week":    func(in *d.PlatformPricesInput) { in.FX[0].EffectiveUntil = fxStart.Add(24 * time.Hour) },
		"stale observation": func(in *d.PlatformPricesInput) { in.FX[0].RateDate = "2026-12-06" },
	} {
		t.Run(name, func(t *testing.T) {
			next := fxNext(t, prior, fxStart)
			old := prior.Payload.PlatformPrices
			in, changed, err := fx.PrepareWeeklyPublication(prior.ID, *old, fx.Observation{Date: "2026-12-14", CNYMicrosPerUSD: 6_717_400}, fxStart)
			require.NoError(t, err)
			require.True(t, changed)
			alter(&in)
			next.Key = "fx-cfets-usd-v1:" + in.FX[0].RateDate + ":1"
			next.Fingerprint, err = d.PlatformPricesDeadlineFingerprint(next.ActorID, in, fxStart.Add(30*time.Second))
			require.NoError(t, err)
			s, err := d.FreezePlatformPrices(in, next.ID, old, next.PublishedAt)
			require.NoError(t, err)
			require.NoError(t, s.Validate(next.PublishedAt))
			next.Payload.PlatformPrices = &s
			require.False(t, validFX(prior, next))
		})
	}
}

func TestFXRejectsUnprovenOrMixedPublication(t *testing.T) {
	for name, alter := range map[string]func(*d.Revision){
		"manual actor":       func(r *d.Revision) { r.ActorID = "editor" },
		"manual key":         func(r *d.Revision) { r.Key = "manual:2026-12-14:1" },
		"wrong day":          func(r *d.Revision) { r.Key = "fx-cfets-usd-v1:2026-12-13:1" },
		"zero":               func(r *d.Revision) { r.Key = "fx-cfets-usd-v1:2026-12-14:0" },
		"noncanonical":       func(r *d.Revision) { r.Key = "fx-cfets-usd-v1:2026-12-14:01" },
		"over limit":         func(r *d.Revision) { r.Key = "fx-cfets-usd-v1:2026-12-14:101" },
		"fingerprint":        func(r *d.Revision) { r.Fingerprint = strings.Repeat("b", 64) },
		"before observation": func(r *d.Revision) { r.PublishedAt = fxStart.Add(-time.Second) },
		"late":               func(r *d.Revision) { r.PublishedAt = fxStart.Add(30 * time.Second) },
		"manual model price": func(r *d.Revision) { r.Payload.PlatformPrices.Prices[0].Rates.OutputText++ },
		"link":               func(r *d.Revision) { r.Payload.PlatformPrices.Automatic[0].MaxInput++ },
		"lost link":          func(r *d.Revision) { r.Payload.PlatformPrices.Automatic = nil },
		"extra payload":      func(r *d.Revision) { r.Payload.BindingID = "other" },
		"source":             func(r *d.Revision) { r.Payload.PlatformPrices.FX[0].SourceURL = "https://example.invalid" },
		"amount":             func(r *d.Revision) { r.Payload.PlatformPrices.FX[0].CNYMicrosPerCurrencyUnit++ },
		"missing":            func(r *d.Revision) { r.Payload.PlatformPrices.FX = nil },
		"missing prices":     func(r *d.Revision) { r.Payload.PlatformPrices = nil },
	} {
		t.Run(name, func(t *testing.T) {
			before := fxBase(t)
			next := fxNext(t, before, fxStart)
			require.True(t, validFX(before, next))
			alter(&next)
			require.False(t, validFX(before, next))
		})
	}
}
