package routeconfiguration

import (
	"context"
	"time"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

type PendingAbilityPrice struct {
	Model        string   `json:"model"`
	ModelVersion string   `json:"modelVersion"`
	Abilities    []string `json:"abilities"`
}

// Only a settled test for this ability or an eligible delivered reply for
// owned text can authorize an anonymous refresh. Never use these identities
// as a quote, publication, or a new test receipt.
type rateEvidence struct {
	id, snapshot, replyVersion string
}

func (s *PlatformChannels) abilityRateEvidence(ctx context.Context, t textTestTarget) rateEvidence {
	p, m := s.TextTests, t.meta
	now := time.Now().UTC()
	if p == nil || !p.rates.SupportsAbility(m.Provider, t.ability) || p.ledger == nil || ctx.Err() != nil || !m.Enabled || !m.KeyPresent || t.version == "" {
		return rateEvidence{}
	}
	if m.OrganizationID == cred.PlatformOwner {
		if t.ability == "" || p.eligible(t, now) != "" {
			return rateEvidence{}
		}
	} else if !p.cfg.OwnedText || now.Before(p.cfg.From) || !now.Before(p.cfg.Until) || m.OrganizationID != s.OwnedTextOrganization() {
		return rateEvidence{}
	}
	if t.ability == "" {
		// The ordinary eligibility reader can reuse older settled evidence.
		// For recovery, first select the latest attempt, then verify settlement.
		f, ok, err := s.abilityReceipt(ctx, t, p.cfg.Version, p.cfg.Operator.Project)
		if err != nil {
			return rateEvidence{}
		}
		if !ok {
			if s.ConfirmChatReply == nil {
				return rateEvidence{}
			}
			// Require the same strict, delivered chat answer as the capability
			// reader. Its stable binding alone cannot distinguish two replies.
			reused, err := s.ownedTextEvidence(ctx, t, nil)
			if err != nil || reused.replyID == "" {
				return rateEvidence{}
			}
			return rateEvidence{id: reused.replyID, snapshot: reused.Snapshot, replyVersion: reused.Version}
		}
		proof := f.PlatformVerification.TextTest.Owned
		if proof == nil || proof.Template != t.source || proof.InferenceSHA != ownedInferenceSHA(m) ||
			t.enterpriseOpenAI && p.rates.OwnedTextSnapshotChanged(t.model, proof.Snapshot) {
			return rateEvidence{}
		}
		return rateEvidence{id: f.InvocationID, snapshot: proof.Snapshot}
	}
	if !ValidMediaAbility(t.ability) {
		return rateEvidence{}
	}
	proof, err := s.abilityProof(ctx, t, nil)
	if err != nil || proof == "" || t.controlledImage() && s.openAIImageStopped(ctx, m) {
		return rateEvidence{}
	}
	return rateEvidence{id: proof}
}

func (s *PlatformChannels) pendingAbilityPrice(ctx context.Context, t textTestTarget) bool {
	p := s.TextTests
	if p == nil || !p.rates.SupportsAbility(t.meta.Provider, t.ability) {
		return false
	}
	if t.ability == "" {
		// List rows already passed text eligibility. Avoid a second ledger
		// walk for a current rate. Unconfirmed aliases still need the proof.
		r, ok := p.rates.CurrentTextReference(t.meta.Provider, t.model, s.Catalog.now())
		if ok && (!t.preset || r.EnterpriseMaxInput >= 1024) &&
			(!t.enterpriseOpenAI || r.ConfirmedSnapshot != "" && r.ConfirmedSnapshot == textSnapshot(r)) {
			return false
		}
		proof := s.abilityRateEvidence(ctx, t)
		return proof.id != "" && s.ownedTextReference(t, proof) == nil
	}
	if r, ok := p.rates.CurrentAbility(t.meta.Provider, t.model, t.ability, time.Now().UTC()); ok {
		if !t.unconfirmedVision(r) {
			return false
		}
		evidence, err := s.mediaEvidence(ctx, t, &r)
		if err != nil || !evidence.snapshotPending {
			return false
		}
	}
	return s.abilityRateEvidence(ctx, t).id != ""
}

// The list is a local projection. The authorized single-ability read below
// re-resolves the registered target, independent of the list and selection.
func (s *PlatformChannels) pendingAbilityPrices(ctx context.Context, models []categoryModel) []PendingAbilityPrice {
	var out []PendingAbilityPrice
	for _, row := range models {
		if ctx.Err() != nil || len(out) >= 128 {
			break
		}
		t := row.target
		item := PendingAbilityPrice{Model: t.model, ModelVersion: t.version}
		add := func(kind string) {
			if s.pendingAbilityPrice(ctx, s.withAbility(t, kind)) {
				if kind == "" {
					kind = "text"
				}
				item.Abilities = append(item.Abilities, kind)
			}
		}
		if t.meta.OrganizationID != cred.PlatformOwner && row.text {
			add("")
		}
		for _, kind := range []string{"vision", "generation", "editing"} {
			add(kind)
		}
		if len(item.Abilities) > 0 {
			out = append(out, item)
		}
	}
	return out
}

func (s *PlatformChannels) ProjectPendingAbilityPrices(ctx context.Context, op PlatformOpenAITextProbeOperator, rows []PlatformChannelView) {
	p := s.TextTests
	if p == nil || p.cfg.Operator != op || p.rates == nil || p.ledger == nil {
		return
	}
	for i, row := range rows {
		if row.Connection.ReadOnly || !row.Connection.Enabled || !row.Connection.KeyPresent {
			continue
		}
		models := platformCategoryModels(row)
		valid := models[:0]
		for _, item := range models {
			if ctx.Err() != nil {
				return
			}
			t, err := s.textTestTarget(ctx, row.Connection.ConnectionID, item.target.model)
			if err != nil || t.meta != item.target.meta || t.version != item.target.version || t.registration != item.target.registration {
				continue
			}
			valid = append(valid, categoryModel{target: t})
		}
		rows[i].PendingAbilityPrices = s.pendingAbilityPrices(ctx, valid)
	}
}

// The display is not an offer. In particular, exceeding the test budget
// cannot hide an otherwise valid official price for the verified version.
func (s *PlatformChannels) ownedTextReference(t textTestTarget, proof rateEvidence) *DirectoryRate {
	if proof.id == "" || t.ability != "" || t.meta.OrganizationID == cred.PlatformOwner {
		return nil
	}
	r, ok := s.TextTests.rates.CurrentTextReference(t.meta.Provider, t.model, s.Catalog.now())
	if !ok || t.preset && r.EnterpriseMaxInput < 1024 {
		return nil
	}
	if t.enterpriseOpenAI && (proof.snapshot == "" || textSnapshot(r) != proof.snapshot || snapshotChanged(proof.snapshot, r)) {
		return nil
	}
	return &DirectoryRate{describeTextAccount(t.meta).Currency, r.Input, r.Output, r.Cached}
}

func (v *AccountAbilities) projectOwnedTextPrice(ctx context.Context, s *PlatformChannels, t textTestTarget, op PlatformOpenAITextProbeOperator) {
	if t.ability != "" || t.meta.OrganizationID != op.Organization {
		return
	}
	proof := s.abilityRateEvidence(ctx, t)
	if proof.id != "" {
		v.TextRate = s.ownedTextReference(t, proof)
		v.TextPricePending = v.TextRate == nil
	}
}

// RecoverAbilityPrice refreshes just the anonymous rate used by the normal
// detail and admission readers. It cannot issue an offer, publish or send.
func (s *PlatformChannels) RecoverAbilityPrice(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, model, kind, version string, revision int64, owned bool, authorize func(context.Context) bool) (string, error) {
	p := s.TextTests
	if !ValidMediaAbility(kind) && !(owned && kind == "text") || !d.ValidFact(version, 128) || revision <= 0 {
		return "", d.ErrInvalid
	}
	if kind == "text" {
		kind = ""
	}
	allowed := func(c context.Context) bool {
		if p == nil || p != s.TextTests || p.rates == nil || p.ledger == nil {
			return false
		}
		if owned {
			return s.ownedTestActor(c, op, authorize)
		}
		return op == p.cfg.Operator && s.openAIProbeActor(op, authorize, c)
	}
	if !allowed(ctx) {
		return "", ErrModelQueryForbidden
	}
	target := func(c context.Context) (textTestTarget, error) {
		return s.abilityTarget(c, op.Organization, conn, model, kind, owned)
	}
	t, err := target(ctx)
	if err != nil {
		return "", err
	}
	if t.meta.Revision != revision || t.version != version {
		return "changed", nil
	}
	proof := s.abilityRateEvidence(ctx, t)
	if proof.id == "" {
		return "changed", nil
	}
	live := func(c context.Context) bool {
		if !allowed(c) {
			return false
		}
		current, e := target(c)
		return e == nil && current == t && s.abilityRateEvidence(c, current) == proof
	}
	var rate testrates.Observation
	var why string
	if kind == "" {
		if s.ownedTextReference(t, proof) == nil {
			_, why = p.rates.ResolveAbility(ctx, t.meta.Provider, t.model, kind, live)
		}
	} else if kind == "vision" && t.meta.Provider == "openai" && s.pendingAbilityPrice(ctx, t) {
		rate, why = p.rates.ResolveVisionSnapshot(ctx, t.model, live)
	} else {
		rate, why = p.rates.ResolveAbility(ctx, t.meta.Provider, t.model, kind, live)
	}
	if !live(ctx) {
		if !allowed(ctx) {
			return "", ErrModelQueryForbidden
		}
		return "changed", nil
	}
	if why == "price-unavailable" || why == "price-missing" {
		return "pending", nil
	}
	if why != "" {
		return "blocked", nil
	}
	if kind == "" {
		if s.ownedTextReference(t, proof) == nil {
			return "pending", nil
		}
		return "current", nil
	}
	current, ok := p.rates.CurrentAbility(t.meta.Provider, t.model, kind, time.Now().UTC())
	if !ok || current != rate {
		return "pending", nil
	}
	if _, why = p.quoteFor(t, "preview", current, op, owned); why != "" {
		return "blocked", nil
	}
	evidence, err := s.mediaEvidence(ctx, t, &current)
	if err != nil {
		return "", err
	}
	if evidence.snapshotPending {
		return "pending", nil
	}
	if evidence.proof != proof.id {
		return "changed", nil
	}
	if !owned && !s.permitsAbilityPublication(ctx, kind, current) {
		return "blocked", nil
	}
	return "current", nil
}
