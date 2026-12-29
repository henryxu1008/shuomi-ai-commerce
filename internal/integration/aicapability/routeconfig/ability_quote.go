package routeconfiguration

import (
	"context"
	"encoding/json"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

func (t textTestTarget) visionSnapshot(rate testrates.Observation) string {
	if t.ability != "vision" || t.meta.Provider != "openai" {
		return ""
	}
	if rate.Snapshot != "" {
		return rate.Snapshot
	}
	return t.model
}

func ValidMediaAbility(ability string) bool {
	return ability == "vision" || ability == "generation" || ability == "editing"
}

func openAIImageRates(r testrates.Observation) ai.OfficialModelRates {
	return ai.OfficialModelRates{InputText: r.ImageTokens.TextInput, InputImage: r.ImageTokens.ImageInput, OutputImage: r.ImageTokens.ImageOutput}
}

func (t textTestTarget) openAIImageTest() bool {
	return t.meta.Provider == "openai" && (t.ability == "generation" || t.ability == "editing")
}

func (t textTestTarget) presetImage() bool {
	return ai.PresetImageProvider(t.meta.Provider) && (t.ability == "generation" || t.ability == "editing")
}
func (t textTestTarget) controlledImage() bool { return t.presetImage() || t.openAIImageTest() }
func (s *PlatformChannels) abilityTarget(ctx context.Context, org, conn, model, ability string, owned bool) (textTestTarget, error) {
	var t textTestTarget
	var err error
	if owned {
		t, err = s.ownedTextTarget(ctx, org, conn, model)
	} else {
		t, err = s.textTestTarget(ctx, conn, model)
	}
	return s.withAbility(t, ability), err
}

func (s *PlatformChannels) withAbility(t textTestTarget, ability string) textTestTarget {
	t.ability = ability
	if ability == "vision" && t.meta.OrganizationID == credential.PlatformOwner && t.source == credential.OfficialMiniTemplate && t.model == miniModel {
		t.enterpriseOpenAI = s.openAIEnterpriseAccount(t.meta.ConnectionID, t.meta.Revision)
	}
	return t
}

// The signed offer includes the exact wire and the independently resolved
// capability tariff. A text quote can never purchase an image or vice versa.
func (p *TextTests) abilityQuote(t textTestTarget, key string, r testrates.Observation, op PlatformOpenAITextProbeOperator, owned bool, version, base string) (textTestQuote, string) {
	cfg, m := p.cfg, t.meta
	q := textTestQuote{price: r.Price, currency: "USD"}
	if cfg.UnifiedText && t.presetImage() {
		plan := r.Preset
		q.currency = plan.Currency()
		profile, ok := providerpreset.PlatformTextService(m.Provider)
		if !ok || !t.preset && !(owned && m.Provider == "grsai") || t.version == "" || base != profile.BaseURL() ||
			!plan.Matches(m.Provider, t.model, t.ability) || r.ImageCandidate || r.Input != 0 || r.Output != 0 || r.ImageMicros != 0 {
			return q, "unsupported-protocol"
		}
		wire, ok := governed.NewPresetImageProbe(plan, base)
		if !ok {
			return q, "unsupported-protocol"
		}
		cost, ok := plan.Cost(plan.Bound)
		q.worst = ai.TestAbilityLimit(m.Provider, t.model, t.ability)
		if !ok || cost > q.worst {
			return q, "over-limit"
		}
		q.wire = wire
		raw, _ := json.Marshal([]any{op, cfg.Version, cfg.From, cfg.Until, key, t.source, m.ConnectionID, m.Revision, t.registration, m.Reference, m.EndpointDigest, t.version, cfg.Source, t.ability, r, q.currency, q.worst, wire.Digest()})
		q.id = ai.ScopedCommandID("oaip-offer-", version, op.Organization, op.Actor, string(raw))
		return q, ""
	}
	if !cfg.UnifiedText || t.preset && t.ability != "vision" || !ValidMediaAbility(t.ability) {
		return q, "unsupported-protocol"
	}
	switch m.Provider {
	case "bailian":
		if !cfg.BailianEnterpriseText || owned && t.source != credential.EnterpriseBailianCatalog || !owned && t.source != providerpreset.PlatformBailianTextSetup {
			return q, "unsupported-protocol"
		}
		q.currency = "CNY"
	case "openai":
		if !cfg.OpenAIEnterpriseText || !t.enterpriseOpenAI {
			return q, "unsupported-protocol"
		}
	default:
		profile, ok := providerpreset.PlatformTextProfile(m.Channel)
		if !ok || !t.preset || t.ability != "vision" || !profile.SupportsVision() || profile.BillingService != m.Provider || profile.BaseURL() != base {
			return q, "unsupported-protocol"
		}
		if !r.VisionInput {
			return q, "price-missing"
		}
		q.currency = profile.Currency
	}
	if t.openAIImageTest() {
		// Tests spend only the provider's USD. FX applies to point settlement.
		usd, ok := lowImageTariff(r, nil, false)
		if !ok {
			return q, "price-missing"
		}
		estimate, ok := ai.OpenAIImageCost(usd.Rates, ai.OpenAIImageEstimate(t.ability == "editing"))
		if !ok {
			return q, "price-missing"
		}
		// This protocol has no hard token limit. Always reserve the whole
		// rolling budget, even when the estimate is much smaller.
		q.worst = ai.TestAbilityLimit(m.Provider, t.model, t.ability)
		if estimate > q.worst {
			return q, "over-limit"
		}
	} else if r.ImageCandidate || r.ImageTokens != (testrates.ImageTokenRate{}) {
		return q, "price-missing"
	} else if t.ability == "vision" {
		q.input, q.output = ai.VisionProbeInput(m.Provider, r.Input, r.Output), 32
		if q.input == 0 {
			return q, "over-limit"
		}
		if m.Provider == "bailian" {
			q.output += ai.BailianPlainChatVerificationOutputTolerance
		}
		if r.ImageMicros != 0 || r.EnterpriseMaxInput < q.input {
			return q, "price-missing"
		}
		cost, ok := ai.TextTestCost(q.input, q.output, 0, r.Input, r.Output, r.Cached)
		if !ok {
			return q, "price-missing"
		}
		q.worst = cost
	} else {
		if r.ImageMicros <= 0 || r.Input != 0 || r.Output != 0 || r.Cached != 0 {
			return q, "price-missing"
		}
		q.worst = r.ImageMicros
	}
	if q.worst <= 0 || q.worst > ai.TestAbilityLimit(m.Provider, t.model, t.ability) {
		return q, "over-limit"
	}
	wire, ok := governed.NewAbilityProbe(m.Provider, base, t.model, r.Snapshot, t.ability)
	if !ok {
		return q, "unsupported-protocol"
	}
	q.wire = wire
	fields := []any{op, cfg.Version, cfg.From, cfg.Until, key, t.source, m.ConnectionID, m.Revision, t.registration, m.Reference, m.EndpointDigest, t.version, cfg.Source, t.ability, r, q.currency, q.input, q.output, q.worst, wire.Digest()}
	if t.openAIImageTest() {
		// The public Observation projection intentionally omits ImageTokens.
		fields = append(fields, ai.OpenAIImageTokensV1, openAIImageRates(r))
	}
	raw, _ := json.Marshal(fields)
	q.id = ai.ScopedCommandID("oaip-offer-", version, op.Organization, op.Actor, string(raw))
	return q, ""
}
