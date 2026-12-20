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
	if !cfg.UnifiedText || t.preset || !ValidMediaAbility(t.ability) {
		return q, "unsupported-protocol"
	}
	switch m.Provider {
	case "bailian":
		if !cfg.BailianEnterpriseText || owned && t.source != credential.EnterpriseBailianCatalog || !owned && t.source != providerpreset.PlatformBailianTextSetup {
			return q, "unsupported-protocol"
		}
		q.currency = "CNY"
	case "openai":
		if !cfg.OpenAIEnterpriseText || !t.enterpriseOpenAI || t.ability != "vision" {
			return q, "unsupported-protocol"
		}
	default:
		return q, "unsupported-protocol"
	}
	if t.ability == "vision" {
		q.input, q.output = 4096, 32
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
	raw, _ := json.Marshal([]any{op, cfg.Version, cfg.From, cfg.Until, key, t.source, m.ConnectionID, m.Revision, t.registration, m.Reference, m.EndpointDigest, t.version, cfg.Source, t.ability, r, q.currency, q.input, q.output, q.worst, wire.Digest()})
	q.id = ai.ScopedCommandID("oaip-offer-", version, op.Organization, op.Actor, string(raw))
	return q, ""
}
