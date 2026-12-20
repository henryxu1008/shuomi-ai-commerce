package routeconfiguration

import (
	"context"
	"encoding/json"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

func (c *SharedCatalog) ReadImageDispatch(ctx context.Context, org, binding string) (d.AbilityImageOption, error) {
	var empty d.AbilityImageOption
	kind := d.ImageBindingAbility(binding)
	if c == nil || c.Platform == nil || kind == "" || binding == "" {
		return empty, d.ErrUnavailable
	}
	rows, err := c.Platform.selectAbilities(ctx, org, kind, binding)
	if err != nil || len(rows) != 1 {
		return empty, d.ErrUnavailable
	}
	a := rows[0]
	var fx []d.PublishedFXRate
	if a.Owner == cred.PlatformOwner {
		fx = c.Platform.publishedImageFX(ctx)
	}
	row, ok := a.controlledOption(c.Platform.AbilityMaximumMicropoints, fx)
	if !ok || row.BindingID != binding || c.Platform.openAIImageStopped(ctx, a.Target.meta) {
		return empty, d.ErrUnavailable
	}
	now := time.Now()
	current, ok := c.Platform.TextTests.rates.CurrentAbility(a.Target.meta.Provider, a.Target.model, kind, now)
	if !ok || current != a.Rate || !now.Before(c.Platform.TextTests.cfg.Until) {
		return empty, d.ErrUnavailable
	}
	return row, nil
}

func (s *PlatformChannels) openAIImageStopped(ctx context.Context, m cred.Metadata) bool {
	if s == nil || s.OpenAIImageStop == nil || m.Provider != "openai" && !ai.PresetImageProvider(m.Provider) || ctx.Err() != nil {
		return true
	}
	stopped, err := s.OpenAIImageStop(ctx, m.OrganizationID, m.ConnectionID)
	return err != nil || stopped
}

func (s *PlatformChannels) publishedImageFX(ctx context.Context) []d.PublishedFXRate {
	if s.Catalog == nil || s.Catalog.Prices == nil {
		return nil
	}
	rev, err := s.Catalog.Prices.Current(ctx)
	if err != nil || rev.Payload.PlatformPrices == nil {
		return nil
	}
	return rev.Payload.PlatformPrices.FX
}

func lowImageTariff(r testrates.Observation, fx []d.PublishedFXRate, platform bool) (ai.OfficialModelTariff, bool) {
	p := ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, Channel: cred.OfficialOpenAIChannel, Currency: "USD", UsageVersion: ai.OpenAIImageTokensV1,
		Model: r.Model, WireModel: r.Snapshot, Rates: openAIImageRates(r)}
	if !r.ImageCandidate || r.Provider != "openai" || r.Snapshot == "" || r.ImageMicros != 0 || r.Input != 0 || r.Output != 0 || r.Cached != 0 {
		return p, false
	}
	if !platform {
		return p, true
	}
	now := time.Now()
	found := false
	for _, rate := range fx {
		if rate.Currency == "USD" && !now.Before(rate.EffectiveFrom) && now.Before(rate.EffectiveUntil) {
			if found {
				return p, false
			}
			p.FXVersion, p.CNYMicrosPerCurrencyUnit = rate.Version, rate.CNYMicrosPerCurrencyUnit
			found = true
		}
	}
	return p, found
}

func (a admittedAbility) openAIOption(maximum int64, fx []d.PublishedFXRate) (d.AbilityImageOption, bool) {
	var empty d.AbilityImageOption
	t, m := a.Target, a.Target.meta
	platform := a.Owner == cred.PlatformOwner
	if !t.openAIImageTest() || !t.enterpriseOpenAI || m.OrganizationID != a.Owner || m.Channel != cred.OfficialOpenAIChannel || m.BaseURL != cred.OfficialOpenAIBaseURL || m.Region != "global" ||
		!platform && !m.OwnedTextAccount() || m != m.WithIdentity() || !m.Enabled || !m.KeyPresent || m.Revision < 1 || t.model != a.Rate.Model || a.Version == "" || a.Proof == "" {
		return empty, false
	}
	price, ok := lowImageTariff(a.Rate, fx, platform)
	binding := d.AbilityImageBinding(t.ability, a.Owner, m.ConnectionID, t.model)
	if !ok || binding == "" {
		return empty, false
	}
	data, _ := json.Marshal([]any{a.Version, price, a.Proof, d.OpenAIAbilityImageProtocol})
	version := ai.ScopedCommandID("media-", "low-image-v1", a.Owner, binding, string(data))
	price.PriceVersion = version
	billing := ai.OfficialModelBilling{OfficialTariff: price, BoundEvidenceVersion: a.Proof, UsageBound: ai.OpenAIImageEstimate(t.ability == "editing")}
	p := d.ImageProfile{ConnectionID: m.ConnectionID, DeadlineSeconds: 180, Provider: m.Provider, Model: t.model, Protocol: d.OpenAIAbilityImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: version, Billing: billing}
	if platform {
		points, err := billing.ReservationMicropoints(t.model)
		if err != nil || points > maximum {
			return empty, false
		}
		p.Points, p.PriceVersion = points, version
	} else if !billing.ValidOwnedOpenAIImage(t.model, t.ability == "editing") {
		return empty, false
	}
	return d.AbilityImageOption{BindingID: binding, RevisionID: version, Ability: t.ability, CredentialOwner: a.Owner, BaseURL: m.BaseURL, ChannelName: a.Name, Credential: m, Profile: p}, true
}
