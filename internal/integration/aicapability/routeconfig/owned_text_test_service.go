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
	return v
}

// The offer's lifetime bounds a manual test only. Enterprise usage is recorded
// separately at the provider and never consumes a platform price or grant.
func (p *TextTests) ownedProof(ctx context.Context, t textTestTarget) (ownedTextProof, error) {
	var empty ownedTextProof
	now := time.Now().UTC()
	m := t.meta
	if p == nil || p.ledger == nil || !p.cfg.OwnedText || now.Before(p.cfg.From) || !now.Before(p.cfg.Until) ||
		m.OrganizationID == credential.PlatformOwner || !m.Enabled || !m.KeyPresent || m != m.WithIdentity() || ownedInferenceBase(m) == "" {
		return empty, d.ErrNotFound
	}
	proof, found, err := p.ledger.OwnedTextTestProof(ctx, m, t.model, t.version, p.cfg.Version, p.cfg.Operator.Project, t.source, ownedInferenceSHA(m), t.registration)
	if err != nil {
		return empty, d.ErrUnavailable
	}
	if !found {
		return empty, d.ErrNotFound
	}
	// Repeating the same verified protocol must not invalidate an active choice.
	// Changed credentials, model registrations or response snapshots always do.
	data, _ := json.Marshal([]any{m.Reference, t.source, t.registration, t.model, t.version, p.cfg.Operator.Project, p.cfg.Version, proof.InferenceSHA, proof.Snapshot, proof.MaxInput})
	id := ai.ScopedCommandID("owned-proof-", ai.OwnedTextTestVersion, m.OrganizationID, m.ConnectionID, string(data))
	return ownedTextProof{Version: id, Snapshot: proof.Snapshot, MaxInput: proof.MaxInput}, nil
}
