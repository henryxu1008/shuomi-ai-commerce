package routeconfiguration

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// An execution candidate is short lived. Never persist this projection, a
// provider endpoint, or an API key in the enterprise choice.
type admittedAbility struct {
	Target                      textTestTarget
	Rate                        testrates.Observation
	Name, Version, Proof, Owner string
	Grant                       d.ModelAbilityGrant
	Registration                cred.Registration
}

func (s *PlatformChannels) admittedAbilities(ctx context.Context, org, kind string) ([]admittedAbility, error) {
	return s.admittedMedia(ctx, org, kind, true)
}

func (s *PlatformChannels) admittedMedia(ctx context.Context, org, kind string, refresh bool) ([]admittedAbility, error) {
	return s.imageCandidates(ctx, org, kind, "", refresh)
}
func (s *PlatformChannels) selectAbilities(ctx context.Context, org, kind, binding string) ([]admittedAbility, error) {
	return s.imageCandidates(ctx, org, kind, binding, false)
}
func (s *PlatformChannels) imageCandidates(ctx context.Context, org, kind, binding string, refresh bool) ([]admittedAbility, error) {
	if s == nil || s.TextTests == nil || !ValidMediaAbility(kind) || org == "" || org != s.PresetEnterpriseOrganization() || s.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Registrations == nil || s.Reader == nil {
		return nil, nil
	}
	p := s.TextTests
	if p.ledger == nil || p.rates == nil {
		return nil, nil
	}
	var out []admittedAbility
	for _, owner := range []string{cred.PlatformOwner, org} {
		owned := owner == org
		if owned && s.OwnedTextOrganization() != org || !owned && kind != "vision" && s.AbilityMaximumMicropoints <= 0 {
			continue
		}
		regs, err := s.Catalog.Managed.Registrations.Registrations(ctx, owner)
		if err != nil {
			return nil, err
		}
		for _, reg := range regs {
			if reg.OrganizationID != owner {
				return nil, d.ErrUnavailable
			}
			conn := reg.ConnectionID
			profile, imagePreset := providerpreset.PlatformTextProfile(reg.Template)
			extra := kind == "vision" && imagePreset && profile.SupportsVision() || kind != "vision" && (imagePreset && ai.PresetImageProvider(profile.BillingService) || owned && reg.Template == cred.GRSaiImageTemplate)
			if !(extra || reg.Template == cred.OfficialMiniTemplate || owned && reg.Template == cred.EnterpriseBailianCatalog || !owned && reg.Template == providerpreset.PlatformBailianTextSetup) {
				continue
			}
			var grants []d.ModelAbilityGrant
			if owned {
				a, e := s.readOwnedAccount(ctx, org, conn)
				if errors.Is(e, d.ErrNeedsConfiguration) || errors.Is(e, cred.ErrNotFound) {
					continue
				}
				if e != nil {
					return nil, e
				}
				for _, m := range a.drafts.Models {
					grants = append(grants, d.ModelAbilityGrant{Model: m.Model, Ability: kind, Organization: org, Version: m.Version})
				}
			} else {
				list, _, e := currentAbilities(ctx, s.Reader, conn)
				if e != nil {
					return nil, e
				}
				grants = list.Grants
			}
			for _, g := range grants {
				if g.Organization != org || g.Ability != kind {
					continue
				}
				if binding != "" {
					id := d.AbilityImageBinding(kind, owner, conn, g.Model)
					if kind == "vision" {
						id = visionBinding(org, owner, conn, g.Model)
					}
					if binding != id {
						continue
					}
				}
				if !owned && g.Proof == "" {
					continue
				}
				t, e := s.abilityTarget(ctx, org, conn, g.Model, kind, owned)
				if e != nil || t.registration != reg.Revision || !reg.Matches(t.meta) || !owned && !p.cfg.unifiedAccount(t.meta, time.Now()) {
					continue
				}
				proof, testedVersion, e := s.mediaProof(ctx, t, nil)
				if e != nil {
					return nil, e
				}
				if proof == "" || !owned && g.Proof != proof || t.controlledImage() && s.openAIImageStopped(ctx, t.meta) {
					continue
				}
				valid := func(c context.Context) bool {
					return c.Err() == nil && s.TextTests == p && s.PresetEnterpriseOrganization() == org && time.Now().Before(p.cfg.Until)
				}
				if !valid(ctx) {
					continue
				}
				// Overview reads and publication under the channel lock must remain local.
				rate, cached := p.rates.CurrentAbility(t.meta.Provider, g.Model, kind, time.Now())
				var why string
				if refresh && kind == "vision" {
					rate, why = p.rates.ResolveVerifiedVision(ctx, t.meta.Provider, g.Model, valid)
				} else if refresh {
					rate, why = p.rates.ResolveAbility(ctx, t.meta.Provider, g.Model, kind, valid)
				} else if !cached {
					continue
				}
				if why != "" || !time.Now().Before(rate.Until) || !rate.ValidBefore.IsZero() && !time.Now().Before(rate.ValidBefore) {
					continue
				}
				op := p.cfg.Operator
				if owned {
					op.Organization = org
				}
				if _, why = p.quoteFor(t, "business", rate, op, owned); why != "" {
					continue
				}
				// Re-read after external price lookup. No stored selection may silently
				// float to a different tenant, re-grant, account, protocol or price.
				current, e := s.abilityTarget(ctx, org, conn, g.Model, kind, owned)
				if e != nil || current != t || !valid(ctx) {
					continue
				}
				if !owned {
					now, _, err := currentAbilities(ctx, s.Reader, conn)
					if err != nil {
						return nil, err
					}
					found := false
					for _, grant := range now.Grants {
						if grant == g {
							found = true
							break
						}
					}
					if !found {
						continue
					}
				}
				if fresh, err := s.abilityProof(ctx, t, &rate); err != nil || fresh != proof {
					continue
				}
				identity, _ := json.Marshal([]any{owner, conn, t.registration, testedVersion, t.meta.Reference, t.meta.EndpointDigest, t.source, g, proof, rate.Source, rate.Price, rate.ImageMicros, rate.EnterpriseMaxInput})
				revision := ai.ScopedCommandID("media-", "account-ability-v1", org, kind, string(identity))
				out = append(out, admittedAbility{Target: t, Rate: rate, Name: reg.Name, Version: revision, Proof: proof, Owner: owner, Grant: g, Registration: reg})
				if binding != "" {
					return out, nil
				}
			}
		}
	}
	return out, nil
}

func (a admittedAbility) imageOption(maximum int64) (d.AbilityImageOption, bool) {
	t := a.Target
	m := t.meta
	if m.OrganizationID != a.Owner || m.Provider != "bailian" || a.Rate.ImageMicros <= 0 || a.Rate.ImageMicros > ai.TestAbilityLimit(m.Provider, t.model, t.ability) || t.ability != "generation" && t.ability != "editing" {
		return d.AbilityImageOption{}, false
	}
	binding := d.AbilityImageBinding(t.ability, a.Owner, m.ConnectionID, t.model)
	if binding == "" || a.Version == "" || a.Proof == "" {
		return d.AbilityImageOption{}, false
	}
	base := m.BaseURL
	profile := d.ImageProfile{ConnectionID: m.ConnectionID, DeadlineSeconds: 120, Provider: m.Provider, Model: t.model, Protocol: d.AbilityImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: a.Version}
	if a.Owner == cred.PlatformOwner {
		price := ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: a.Version, FXVersion: "cny-native-v1", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: t.model, Channel: m.Channel, UsageVersion: ai.QwenImageCountV1, Rates: ai.OfficialModelRates{OutputImagePerItem: a.Rate.ImageMicros}}
		profile.PriceVersion = a.Version
		profile.Billing = ai.OfficialModelBilling{OfficialTariff: price, UsageBound: ai.BillableModelUsage{MappingVersion: price.UsageVersion, Complete: true, OutputImageItems: 1}, BoundEvidenceVersion: a.Proof}
		points, e := profile.Billing.ReservationMicropoints(t.model)
		if e != nil || points <= 0 || points > maximum {
			return d.AbilityImageOption{}, false
		}
		profile.Points = points
	} else {
		base = ownedInferenceBase(m)
	}
	if base == "" || cred.BailianResponsesBaseURL(base) != base {
		return d.AbilityImageOption{}, false
	}
	return d.AbilityImageOption{BindingID: binding, RevisionID: a.Version, Ability: t.ability, CredentialOwner: a.Owner, BaseURL: base, ChannelName: a.Name, Credential: m, Profile: profile}, true
}
func (c *SharedCatalog) ReadAbilityImages(ctx context.Context, org string) ([]d.AbilityImageOption, error) {
	if c == nil || c.Platform == nil {
		return nil, nil
	}
	var out []d.AbilityImageOption
	for _, kind := range []string{"generation", "editing"} {
		options, err := c.Platform.admittedAbilities(ctx, org, kind)
		if err != nil {
			return nil, err
		}
		for _, a := range options {
			if row, ok := c.Platform.qualifiedImageOption(ctx, a); ok {
				out = append(out, row)
			}
		}
	}
	return out, nil
}

func (s *PlatformChannels) qualifiedImageOption(ctx context.Context, a admittedAbility) (d.AbilityImageOption, bool) {
	if !a.Target.controlledImage() {
		return a.imageOption(s.AbilityMaximumMicropoints)
	}
	var fx []d.PublishedFXRate
	if a.Owner == cred.PlatformOwner {
		fx = s.publishedImageFX(ctx)
	}
	return a.controlledOption(s.AbilityMaximumMicropoints, fx)
}
