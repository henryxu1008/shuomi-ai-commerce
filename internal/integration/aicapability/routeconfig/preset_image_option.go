package routeconfiguration

import (
	"encoding/json"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"net/http"
	"time"
)

func (c *SharedCatalog) PresetImageTransport(owned bool, provider string) http.RoundTripper {
	if c == nil || c.Platform == nil || c.Platform.TextTests == nil || !ai.PresetImageProvider(provider) {
		return nil
	}
	p := c.Platform.TextTests
	tr := p.presetTransport
	if owned {
		if !p.cfg.OwnedText {
			return nil
		}
		tr = p.ownedTransport()
		if provider == "grsai" {
			tr = governed.NewOwnedImageTransport(p.cfg.ModelPins)
		}
	}
	if tr == nil {
		return nil
	}
	return governed.GuardImageAddress(tr)
}

func presetTariff(p ai.PresetImage, fx []d.PublishedFXRate, platform bool) (ai.OfficialModelTariff, bool) {
	t := ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, Channel: p.Provider, Currency: p.Currency(), Model: p.Model, UsageVersion: p.Bound.MappingVersion, Rates: p.Rates}
	if !p.Valid() {
		return t, false
	}
	if !platform {
		return t, true
	}
	if t.Currency == "CNY" {
		t.FXVersion, t.CNYMicrosPerCurrencyUnit = "cny-native-v1", 1000000
		return t, true
	}
	found := false
	now := time.Now()
	for _, v := range fx {
		if v.Currency == t.Currency && !now.Before(v.EffectiveFrom) && now.Before(v.EffectiveUntil) {
			if found {
				return t, false
			}
			t.CNYMicrosPerCurrencyUnit, t.FXVersion = v.CNYMicrosPerCurrencyUnit, v.Version
			found = true
		}
	}
	return t, found
}
func (a admittedAbility) controlledOption(maximum int64, fx []d.PublishedFXRate) (d.AbilityImageOption, bool) {
	if a.Target.openAIImageTest() {
		return a.openAIOption(maximum, fx)
	}
	var empty d.AbilityImageOption
	t, m, plan := a.Target, a.Target.meta, a.Rate.Preset
	profile, ok := providerpreset.PlatformTextService(m.Provider)
	platform := a.Owner == cred.PlatformOwner
	base := m.BaseURL
	if !platform {
		base = ownedInferenceBase(m)
	}
	if !ok || !plan.Matches(m.Provider, t.model, t.ability) || !t.presetImage() || !t.preset && !(m.OwnedGRSaiImageAccount() && !platform) || m.OrganizationID != a.Owner ||
		m != m.WithIdentity() || !m.Enabled || !m.KeyPresent || m.Revision < 1 || base != profile.BaseURL() || a.Version == "" || a.Proof == "" {
		return empty, false
	}
	cost, valid := plan.Cost(plan.Bound)
	price, ok := presetTariff(plan, fx, platform)
	binding := d.AbilityImageBinding(t.ability, a.Owner, m.ConnectionID, t.model)
	if !valid || cost > ai.TestAbilityLimit(m.Provider, t.model, t.ability) || !ok || binding == "" {
		return empty, false
	}
	price.Channel = m.Channel
	data, _ := json.Marshal([]any{a.Version, price, a.Proof, plan, d.PresetImageProtocol})
	version := ai.ScopedCommandID("media-", d.PresetImageProtocol, a.Owner, binding, string(data))
	price.PriceVersion = version
	billing := ai.OfficialModelBilling{OfficialTariff: price, UsageBound: plan.Bound, ImageVariant: plan.Variant, ImageRoute: plan.Route, BoundEvidenceVersion: a.Proof}
	p := d.ImageProfile{ConnectionID: m.ConnectionID, DeadlineSeconds: 180, Provider: m.Provider, Model: t.model, Protocol: d.PresetImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: version, Billing: billing}
	if platform {
		points, e := billing.ReservationMicropoints(t.model)
		if e != nil || points > maximum {
			return empty, false
		}
		p.Points, p.PriceVersion = points, version
	}
	return d.AbilityImageOption{BindingID: binding, RevisionID: version, Ability: t.ability, CredentialOwner: a.Owner, BaseURL: m.BaseURL, ChannelName: a.Name, Credential: m, Profile: p}, true
}
