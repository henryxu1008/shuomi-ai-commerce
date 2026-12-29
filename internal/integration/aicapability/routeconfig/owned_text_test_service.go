package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// OwnedTextTest is reachable only from enterprise management. Neither the payer
// nor the registered credential owner is selected by the request body.
func (s *PlatformChannels) OwnedTextTest(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, model, key string, receipt bool, in *FixedMiniInput, authorize func(context.Context) bool) (TextTestView, error) {
	return s.TestAccountAbility(ctx, op, conn, model, key, "", receipt, in, authorize, true)
}

func (s *PlatformChannels) ownedTestActor(ctx context.Context, op PlatformOpenAITextProbeOperator, authorize func(context.Context) bool) bool {
	return s != nil && ctx != nil && ctx.Err() == nil && s.TextTests != nil && s.TextTests.cfg.OwnedText &&
		credential.ValidID(op.Organization) && op.Organization != credential.PlatformOwner && op.Organization == s.OwnedTextOrganization() &&
		op.Project == s.TextTests.cfg.Operator.Project && d.ValidFact(op.Project, 128) &&
		credential.ValidID(op.Actor) && credential.ValidID(op.Member) && authorize != nil && authorize(ctx)
}

type ownedTextProof struct {
	replyID           string
	Version, Snapshot string
	MaxInput          int64
}

func ownedInferenceSHA(m credential.Metadata) string {
	hash := sha256.Sum256([]byte(ownedInferenceBase(m)))
	return hex.EncodeToString(hash[:])
}

func ownedSourceDigest(r testrates.Observation) string {
	raw, _ := json.Marshal([]any{testrates.SourceVersion, r.Source, r.PublicModel, r.Document, r.Detail, r.EnterpriseSharedMode, r.ValidBefore})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

// The clock always comes from an actual official observation. Re-reading a
// receipt or selecting a model cannot advance the execution window.
func commerceCapacity(r testrates.Observation, snapshot string) ai.CommerceModelCapacity {
	if r.ConfirmedSnapshot == snapshot && r.CommerceLimits != (testrates.OpenAIModelLimits{}) {
		observed := r.Until.Add(-time.Minute)
		until := observed.Add(ai.CommerceModelCapacityLifetime)
		if !r.ValidBefore.IsZero() && r.ValidBefore.Before(until) {
			until = r.ValidBefore
		}
		fact := ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: r.PublicModel, Snapshot: snapshot, ContextTokens: r.CommerceLimits.Context, InputTokens: r.CommerceLimits.Input, OutputTokens: r.CommerceLimits.Output, PriceDocumentSHA: hex.EncodeToString(r.Document[:]), ModelCardSHA: hex.EncodeToString(r.Detail[:]), SourceSHA: ownedSourceDigest(r), ObservedAt: observed.Unix(), ValidUntil: until.Unix()}
		if fact.Valid() {
			return fact
		}
	}
	return ai.CommerceModelCapacity{}
}

func ownedTestEvidence(t textTestTarget, r testrates.Observation) *ai.OwnedTextTestEvidence {
	v := &ai.OwnedTextTestEvidence{Template: t.source, InferenceSHA: ownedInferenceSHA(t.meta), SourceSHA: ownedSourceDigest(r), MaxInput: r.EnterpriseMaxInput}
	if t.meta.OrganizationID == credential.PlatformOwner {
		v.InferenceSHA = t.meta.EndpointDigest
	}
	if t.enterpriseOpenAI {
		v.Snapshot = r.Snapshot
		if v.Snapshot == "" {
			v.Snapshot = t.model
		}
	}
	if ai.IsCommerceActionAbility(t.ability) {
		if t.enterpriseOpenAI {
			v.CommerceCapacity = commerceCapacity(r, v.Snapshot)
		} else if t.ability == ai.CommerceActionTestAbilityV2 {
			m := t.meta
			v.Snapshot = t.model
			v.CommerceCapacity = boundedCommerceTerms(m.Provider, m.Channel, t.model, m.EndpointDigest, v.InferenceSHA, describeTextAccount(m).Currency, r)
		}
	}
	return v
}

// This is the existing text route's conservative spending envelope, never
// an assertion that a provider published a fixed snapshot or context size.
func boundedCommerceTerms(provider, channel, model, endpoint, inference, currency string, r testrates.Observation) ai.CommerceModelCapacity {
	if r.Provider != provider || r.Model != model || r.Snapshot != "" || r.ConfirmedSnapshot != "" || r.ImageCandidate ||
		r.Document == ([32]byte{}) || r.EnterpriseMaxInput < ai.CommerceActionTestInput {
		return ai.CommerceModelCapacity{}
	}
	fact := ai.NewBoundedCommerceCapacity(provider, channel, model, endpoint, inference, currency, ownedSourceDigest(r), r.EnterpriseMaxInput, r.Until.Add(-time.Minute))
	if !r.ValidBefore.IsZero() && r.ValidBefore.Unix() < fact.ValidUntil {
		fact.ValidUntil = r.ValidBefore.Unix()
	}
	return fact
}

// The offer's lifetime bounds a manual test only. Enterprise usage is recorded
// separately at the provider and never consumes a platform price or grant.
func (p *TextTests) ownedProof(ctx context.Context, t textTestTarget) (ownedTextProof, error) {
	var empty ownedTextProof
	now := time.Now().UTC()
	m := t.meta
	if p == nil || p.ledger == nil || !p.cfg.OwnedText || now.Before(p.cfg.From) || !now.Before(p.cfg.Until) ||
		!m.OwnedTextAccount() || ownedInferenceBase(m) == "" {
		return empty, d.ErrNotFound
	}
	proof, found, err := p.ledger.OwnedTextTestProof(ctx, m, t.model, t.version, p.cfg.Version, p.cfg.Operator.Project, t.source, ownedInferenceSHA(m), t.registration)
	if err != nil {
		return empty, d.ErrUnavailable
	}
	if !found || t.enterpriseOpenAI && p.rates.OwnedTextSnapshotChanged(t.model, proof.Snapshot) {
		return empty, d.ErrNotFound
	}
	return p.ordinaryEvidence(t, proof.Snapshot, proof.MaxInput), nil
}

func (p *TextTests) ordinaryEvidence(t textTestTarget, snapshot string, maxInput int64) ownedTextProof {
	m := t.meta
	// Repeating the same verified protocol must not invalidate an active choice.
	// Changed credentials, model registrations or response snapshots always do.
	data, _ := json.Marshal([]any{m.Reference, t.source, t.registration, t.model, t.version, p.cfg.Operator.Project, p.cfg.Version, ownedInferenceSHA(m), snapshot, maxInput})
	id := ai.ScopedCommandID("owned-proof-", ai.OwnedTextTestVersion, m.OrganizationID, m.ConnectionID, string(data))
	return ownedTextProof{Version: id, Snapshot: snapshot, MaxInput: maxInput}
}
