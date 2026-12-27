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
	reused            bool
	Version, Snapshot string
	MaxInput          int64
}

func ownedInferenceSHA(m credential.Metadata) string {
	hash := sha256.Sum256([]byte(ownedInferenceBase(m)))
	return hex.EncodeToString(hash[:])
}

func ownedTestEvidence(t textTestTarget, r testrates.Observation) *ai.OwnedTextTestEvidence {
	raw, _ := json.Marshal([]any{testrates.SourceVersion, r.Source, r.PublicModel, r.Document, r.Detail, r.EnterpriseSharedMode, r.ValidBefore})
	digest := sha256.Sum256(raw)
	v := &ai.OwnedTextTestEvidence{Template: t.source, InferenceSHA: ownedInferenceSHA(t.meta), SourceSHA: hex.EncodeToString(digest[:]), MaxInput: r.EnterpriseMaxInput}
	if t.enterpriseOpenAI {
		v.Snapshot = r.Snapshot
		if v.Snapshot == "" {
			v.Snapshot = t.model
		}
	}
	if ai.IsCommerceActionAbility(t.ability) && r.ConfirmedSnapshot == v.Snapshot && r.CommerceLimits != (testrates.OpenAIModelLimits{}) {
		// The fetched model card and rate documents are the same ones that
		// signed the test offer. The original receipt is the durable owner.
		observed := r.Until.Add(-time.Minute)
		until := observed.Add(ai.CommerceModelCapacityLifetime)
		if !r.ValidBefore.IsZero() && r.ValidBefore.Before(until) {
			until = r.ValidBefore
		}
		fact := ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: r.PublicModel, Snapshot: v.Snapshot, ContextTokens: r.CommerceLimits.Context, InputTokens: r.CommerceLimits.Input, OutputTokens: r.CommerceLimits.Output, PriceDocumentSHA: hex.EncodeToString(r.Document[:]), ModelCardSHA: hex.EncodeToString(r.Detail[:]), SourceSHA: v.SourceSHA, ObservedAt: observed.Unix(), ValidUntil: until.Unix()}
		if fact.Valid() {
			v.CommerceCapacity = fact
		}
	}
	return v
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
	if !found {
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
