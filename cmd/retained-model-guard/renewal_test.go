package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	preset "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

var renewalNow = time.Date(2026, 12, 30, 2, 1, 0, 123456789, time.UTC)

func renewalBase(t *testing.T, channel string, remaining time.Duration) d.Revision {
	t.Helper()
	at := renewalNow.Add(-3 * 24 * time.Hour)
	conn := ai.ScopedCommandID("uc-", "test", "platform", "admin", channel)
	p := d.PublishedModelPrice{PlatformConnectionID: conn, Provider: "openai", Model: "future", Channel: cred.OfficialOpenAIChannel, Region: "global",
		ID: "auto", Currency: "USD", UsageVersion: ai.ReferenceTextTotalsV1, ServiceType: "standard-sync",
		Rates: ai.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000}, SourceURL: "https://developers.openai.com/api/docs/pricing.md", VerifiedAt: at, EffectiveFrom: at, EffectiveUntil: renewalNow.Add(remaining)}
	manual := p
	manual.ID, manual.Model = "manual", "other"
	manual.PlatformConnectionID = ai.ScopedCommandID("uc-", "test", "platform", "admin", "manual")
	a := d.AutomaticTextPrice{ConnectionID: conn, Model: p.Model, CredentialRevision: 1, ModelVersion: "release", SourceDigest: strings.Repeat("a", 64), MaxInput: 64000}
	switch channel {
	case "plain":
	case ai.OpenAIFixedMiniDiagnosticModel:
		p.Model, a.Model = ai.OpenAIFixedMiniDiagnosticModel, ai.OpenAIFixedMiniDiagnosticModel
		p.UsageVersion, p.Rates.CachedInputText = "openai-text-v1", 100000
		p.SourceURL = "https://developers.openai.com/api/docs/models/gpt-5.4-mini"
	case cred.OfficialOpenAIChannel:
		a.OpenAIProtocol, a.OpenAISnapshot = ai.PlatformOpenAITextPolicy, "future-snapshot"
		p.UsageVersion, p.Rates.CachedInputText = "openai-text-v1", 100000
	case cred.BailianResponsesChannel, preset.PlatformBailianTextSetup:
		if channel == cred.BailianResponsesChannel {
			p.Model, a.Model = cred.BailianResponsesModel, cred.BailianResponsesModel
		}
		p.Channel, p.Provider, p.Region, p.Currency, p.SourceURL = channel, "qwen", cred.BailianResponsesRegion, "CNY", "https://help.aliyun.com/price"
	default:
		profile, ok := preset.PlatformTextProfile(channel)
		require.True(t, ok)
		p.Channel, p.Provider, p.Region, p.Currency, p.SourceURL = channel, profile.BillingService, profile.Region, profile.Currency, preset.OfficialTextPriceURL(profile.BillingService)
		a.PresetProtocol = preset.PresetTextPolicy
	}
	fx := d.PublishedFXRate{Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, SourceURL: "https://www.chinamoney.com.cn/chinese/bkccpr/", RateDate: at.Format(time.DateOnly), VerifiedAt: at, EffectiveFrom: at, EffectiveUntil: at.Add(7 * 24 * time.Hour)}
	s, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{p, manual}, FX: []d.PublishedFXRate{fx}}, "existing", nil, at)
	require.NoError(t, err)
	a.PriceID, a.PriceVersion = p.ID, s.Prices[0].Version
	draft := d.AutomaticTextPrice{ConnectionID: conn, Model: "draft", CredentialRevision: 1, ModelVersion: "draft-release", SourceDigest: a.SourceDigest, MaxInput: 32768,
		Draft: &d.DraftTextEstimate{Currency: p.Currency, InputText: 5, OutputText: 10, VerifiedAt: at, EffectiveUntil: p.EffectiveUntil}}
	s.Automatic = []d.AutomaticTextPrice{a, draft}
	require.NoError(t, s.Validate(at))
	return d.Revision{ID: "existing", Scope: d.PlatformPricesScope(), PublishedAt: at, Payload: d.Payload{PlatformPrices: &s}}
}

// Generate even the forbidden changes with real price versions. A digest check
// alone cannot distinguish a legitimate renewal from a repricing.
func renewalNext(t *testing.T, prev d.Revision, index int, change func(*d.PlatformPricesInput, *d.AutomaticTextPrice)) d.Revision {
	return renewalWithID(t, prev, index, change, "next-"+prev.ID, "existing")
}

func renewalWithID(t *testing.T, prev d.Revision, index int, change func(*d.PlatformPricesInput, *d.AutomaticTextPrice), id, start string) d.Revision {
	t.Helper()
	at := renewalNow.Add(-time.Second)
	until := at.Add(7 * 24 * time.Hour)
	s := prev.Payload.PlatformPrices
	a := s.Automatic[index]
	a.SourceDigest = strings.Repeat("b", 64)
	in := d.PlatformPricesInput{ExpectedRevision: prev.ID, Prices: slices.Clone(s.Prices), FX: slices.Clone(s.FX)}
	for i := range in.Prices {
		in.Prices[i].Version = ""
	}
	for i := range in.FX {
		in.FX[i].Version = ""
	}
	if a.Draft != nil {
		estimate := *a.Draft
		estimate.VerifiedAt, estimate.EffectiveUntil = at, until
		a.Draft = &estimate
	} else {
		p := &in.Prices[0]
		p.VerifiedAt, p.EffectiveFrom, p.EffectiveUntil = at, at, until
	}
	if change != nil {
		change(&in, &a)
	}
	r := d.Revision{ID: id, Parent: prev.ID, Scope: prev.Scope, PublishedAt: renewalNow.Truncate(time.Microsecond),
		ActorID: "platform-official-text-prices", Key: "auto-rate-" + ai.ScopedCommandID("", "refresh-text-rate", a.ConnectionID, start, a.Model+at.Add(time.Minute).Format(time.RFC3339Nano))}
	next, err := d.FreezePlatformPrices(in, r.ID, s, r.PublishedAt)
	require.NoError(t, err)
	if a.Draft == nil {
		a.PriceVersion = next.Prices[0].Version
	}
	next.Automatic = append(slices.Delete(slices.Clone(s.Automatic), index, index+1), a)
	require.NoError(t, next.Validate(r.PublishedAt))
	r.Payload.PlatformPrices = &next
	return r
}

func TestRenewalPerProviderAndBatchAncestor(t *testing.T) {
	templates := []string{"plain", ai.OpenAIFixedMiniDiagnosticModel, cred.OfficialOpenAIChannel, cred.BailianResponsesChannel, preset.PlatformBailianTextSetup}
	for _, channel := range append(preset.Templates(), preset.PlatformTextSetupTemplates()...) {
		if _, ok := preset.PlatformTextProfile(channel); ok {
			templates = append(templates, channel)
		}
	}
	for _, channel := range templates {
		t.Run(channel, func(t *testing.T) {
			base := renewalBase(t, channel, time.Hour)
			priced := renewalNext(t, base, 0, nil)
			require.True(t, validRenewal(base, priced, []string{base.ID}))
			draft := renewalNext(t, priced, 0, nil)
			require.True(t, validRenewal(priced, draft, []string{base.ID, priced.ID}))
			require.False(t, validRenewal(priced, draft, []string{priced.ID}))
			require.NoError(t, base.Payload.PlatformPrices.Validate(base.PublishedAt))
			require.NoError(t, priced.Payload.PlatformPrices.Validate(priced.PublishedAt))
		})
	}
}

func TestRenewalWindowsAndCapacity(t *testing.T) {
	for _, i := range []int{0, 1} {
		base := renewalBase(t, preset.PlatformBailianTextSetup, 72*time.Hour)
		require.False(t, validRenewal(base, renewalNext(t, base, i, nil), []string{base.ID}))
		changed := renewalNext(t, base, i, func(_ *d.PlatformPricesInput, a *d.AutomaticTextPrice) { a.MaxInput = 32000 })
		require.True(t, validRenewal(base, changed, []string{base.ID}))
		for _, hours := range []int{1, 72} {
			capacity := renewalNext(t, base, i, func(in *d.PlatformPricesInput, a *d.AutomaticTextPrice) {
				a.MaxInput = 32000
				until := renewalNow.Add(time.Duration(hours) * time.Hour)
				if a.Draft != nil {
					a.Draft.EffectiveUntil = until
				} else {
					in.Prices[0].EffectiveUntil = until
				}
			})
			require.Equal(t, hours == 72, validRenewal(base, capacity, []string{base.ID}))
		}
		expired := renewalBase(t, "plain", -time.Hour)
		require.True(t, validRenewal(expired, renewalNext(t, expired, i, nil), []string{expired.ID}))
	}
}

func TestRenewalRejectsOtherChanges(t *testing.T) {
	base := renewalBase(t, cred.OfficialOpenAIChannel, time.Hour)
	for name, change := range map[string]func(*d.PlatformPricesInput, *d.AutomaticTextPrice){
		"charge": func(in *d.PlatformPricesInput, _ *d.AutomaticTextPrice) { in.Prices[0].Rates.InputText++ },
		"cache":  func(in *d.PlatformPricesInput, _ *d.AutomaticTextPrice) { in.Prices[0].Rates.CachedInputText++ },
		"manual": func(in *d.PlatformPricesInput, _ *d.AutomaticTextPrice) { in.Prices[1].Rates.OutputText++ },
		"fx":     func(in *d.PlatformPricesInput, _ *d.AutomaticTextPrice) { in.FX[0].CNYMicrosPerCurrencyUnit++ },
		"backdated": func(in *d.PlatformPricesInput, _ *d.AutomaticTextPrice) {
			in.Prices[0].EffectiveFrom = base.PublishedAt
		},
		"extended": func(in *d.PlatformPricesInput, _ *d.AutomaticTextPrice) {
			in.Prices[0].EffectiveUntil = renewalNow.Add(7 * 24 * time.Hour)
		},
		"snapshot":   func(_ *d.PlatformPricesInput, a *d.AutomaticTextPrice) { a.OpenAISnapshot = "" },
		"credential": func(_ *d.PlatformPricesInput, a *d.AutomaticTextPrice) { a.CredentialRevision++ },
		"model":      func(_ *d.PlatformPricesInput, a *d.AutomaticTextPrice) { a.ModelVersion = "other" },
		"ineligible": func(_ *d.PlatformPricesInput, a *d.AutomaticTextPrice) { a.MaxInput = 16383 },
		"protocol": func(in *d.PlatformPricesInput, a *d.AutomaticTextPrice) {
			a.OpenAIProtocol, a.OpenAISnapshot = "", ""
			in.Prices[0].UsageVersion = ai.ReferenceTextTotalsV1
			in.Prices[0].Rates.CachedInputText = 0
		},
		"link": func(in *d.PlatformPricesInput, a *d.AutomaticTextPrice) {
			a.PriceID = "new-link"
			in.Prices[0].ID = a.PriceID
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.False(t, validRenewal(base, renewalNext(t, base, 0, change), []string{base.ID}))
		})
	}
	alteredDraft := renewalNext(t, base, 1, func(_ *d.PlatformPricesInput, a *d.AutomaticTextPrice) { a.Draft.InputText++ })
	require.False(t, validRenewal(base, alteredDraft, []string{base.ID}))
	for name, edit := range map[string]func(*d.Revision, *d.PlatformPricesSnapshot){
		"actor":  func(r *d.Revision, _ *d.PlatformPricesSnapshot) { r.ActorID = "operator" },
		"key":    func(r *d.Revision, _ *d.PlatformPricesSnapshot) { r.Key += "x" },
		"stale":  func(r *d.Revision, _ *d.PlatformPricesSnapshot) { r.PublishedAt = renewalNow.Add(time.Minute) },
		"second": func(_ *d.Revision, s *d.PlatformPricesSnapshot) { s.Automatic[0].MaxInput++ },
		"version": func(_ *d.Revision, s *d.PlatformPricesSnapshot) {
			s.Prices[0].Version = base.Payload.PlatformPrices.Prices[0].Version
			s.Automatic[1].PriceVersion = s.Prices[0].Version
		},
	} {
		t.Run(name, func(t *testing.T) {
			next := renewalNext(t, base, 0, nil)
			edit(&next, next.Payload.PlatformPrices)
			require.False(t, validRenewal(base, next, []string{base.ID}))
		})
	}
	next := renewalNext(t, base, 0, nil)
	base.Payload.PlatformPrices.Automatic = base.Payload.PlatformPrices.Automatic[1:]
	require.False(t, validRenewal(base, next, []string{base.ID}))
}

func TestRenewalDraftOnlyAndAmbiguousHistory(t *testing.T) {
	base := renewalBase(t, "plain", time.Hour)
	book := base.Payload.PlatformPrices
	book.Prices = []d.PublishedModelPrice{}
	book.FX = []d.PublishedFXRate{}
	book.Automatic = book.Automatic[1:]
	require.NoError(t, book.Validate(base.PublishedAt))
	require.True(t, validRenewal(base, renewalNext(t, base, 0, nil), []string{base.ID}))

	for _, duplicateID := range []bool{true, false} {
		base = renewalBase(t, cred.OfficialOpenAIChannel, time.Hour)
		book = base.Payload.PlatformPrices
		prior := book.Prices[0]
		prior.Version = "earlier"
		prior.EffectiveUntil = prior.EffectiveFrom
		prior.EffectiveFrom = prior.EffectiveFrom.Add(-time.Hour)
		prior.VerifiedAt = prior.EffectiveFrom
		if duplicateID {
			prior.Model = "another"
		} else {
			prior.ID = "another"
		}
		book.Prices = append(book.Prices, prior)
		require.NoError(t, book.Validate(base.PublishedAt))
		require.False(t, validRenewal(base, renewalNext(t, base, 0, nil), []string{base.ID}))
	}
}
