package routeconfiguration

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// testVerified is a reason to skip a paid test only. It cannot publish or
// authorize a model, or substitute a new request key for the original receipt.
func (s *PlatformChannels) testVerified(ctx context.Context, t textTestTarget, rate *testrates.Observation) (bool, error) {
	p := s.TextTests
	switch {
	case ai.IsCommerceActionAbility(t.ability):
		q, err := s.commerceTestQualification(ctx, t, "")
		return q.BoundEvidenceVersion != "", err
	case t.ability != "":
		evidence, err := s.mediaEvidence(ctx, t, rate)
		return evidence.proof != "" || evidence.snapshotPending, err
	case t.meta.OrganizationID != cred.PlatformOwner:
		proof, err := s.ownedTextEvidence(ctx, t, nil)
		if errors.Is(err, d.ErrNotFound) {
			return false, nil
		}
		return proof.Version != "", err
	}
	prior, key, err := s.firstTestPriceLink(ctx, t)
	if err != nil {
		return false, err
	}
	m, op := t.meta, p.cfg.Operator
	f, ok, err := p.ledger.PlatformTextTestProof(ctx, m, t.model, t.version, p.cfg.Version, op.Project, t.registration, prior, key)
	if err != nil {
		return false, d.ErrUnavailable
	}
	if !ok {
		return s.platformReply(ctx, t, rate)
	}
	if !p.matchesPlatformTextTest(t, f) {
		return false, nil
	}
	if rate != nil && snapshotChanged(f.PlatformVerification.TextTest.TextSnapshot, *rate) {
		return false, nil
	}
	if t.enterpriseOpenAI && p.cfg.EnterpriseRates {
		// The alias snapshot is outside the wire body. An explicit change
		// invalidates the old test. Missing publication alone never does.
		book, err := s.Reader.Current(ctx, d.PlatformPricesScope())
		if err != nil && !errors.Is(err, d.ErrNotFound) {
			return false, err
		}
		a := findAuto(book.Payload.PlatformPrices, m.ConnectionID, t.model)
		if a != nil && a.ModelVersion == t.version && a.CredentialRevision == m.Revision {
			if a.OpenAIProtocol == ai.PlatformOpenAITextPolicy {
				return rate == nil || rate.ConfirmedSnapshot == "" && rate.Snapshot == "" || a.OpenAISnapshot == rate.Snapshot, nil
			}
			if book.PublishedAt.After(f.FinishedAt) {
				return false, nil
			}
		}
	}
	return true, nil
}

// A first automatic price may advance the model version in the same
// transaction. Trust only paired immutable publications, and only for the
// request that created them. No manual edits or later revisions qualify.
func (s *PlatformChannels) firstTestPriceLink(ctx context.Context, t textTestTarget) (prior, key string, err error) {
	mini := t.source == cred.OfficialMiniTemplate && t.model == miniModel
	if s.Writer == nil || t.version == d.NoRevision || !mini && t.source != "registered-text" && t.source != cred.BailianResponsesTemplate {
		return "", "", nil
	}
	conn := t.meta.ConnectionID
	scope := d.PlatformChannelScope(conn)
	if t.registeredScope {
		scope = d.PlatformRegisteredTextScope(conn)
	}
	child, err := s.Writer.Revision(ctx, scope, t.version)
	if errors.Is(err, d.ErrNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	key, ok := strings.CutPrefix(child.Key, "auto-rate-")
	actor := s.TextTests.cfg.Operator.Actor
	if !ok || !ai.ValidOpenAIResponsesRequestKey(key) || child.ActorID != actor || child.Scope != scope || child.ID != t.version || child.Fingerprint == "" || child.RollbackFrom != "" || child.Payload.PlatformChannel == nil || t.registeredScope && child.Payload.PlatformRegisteredTextCredentialRevision != t.meta.Revision {
		return "", "", nil
	}
	book, err := s.Writer.Receipt(ctx, d.PlatformPricesScope(), child.Key)
	if err != nil {
		return "", "", err
	}
	a := findAuto(book.Payload.PlatformPrices, conn, t.model)
	price := ai.ScopedCommandID("text-", "auto-price-v1", conn, actor, t.model)
	if book.Scope != d.PlatformPricesScope() || book.Key != child.Key || book.ActorID != actor || book.Fingerprint != child.Fingerprint || a == nil || a.ModelVersion != t.version || a.CredentialRevision != t.meta.Revision || a.PriceID != price {
		return "", "", nil
	}
	expected := d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}
	if child.Parent != d.NoRevision {
		parent, err := s.Writer.Revision(ctx, scope, child.Parent)
		if err != nil {
			return "", "", err
		}
		if parent.ID != child.Parent || parent.Scope != scope || parent.Payload.PlatformChannel == nil {
			return "", "", nil
		}
		expected = *parent.Payload.PlatformChannel
		expected.TextModels = slices.Clone(expected.TextModels)
	}
	if expected.Validate(conn) != nil || expected.PriceID != "" || len(expected.Organizations) != 0 {
		return "", "", nil
	}
	if mini {
		if len(expected.TextModels) != 0 {
			return "", "", nil
		}
		prior = child.Parent
		expected.PriceID = price
	} else {
		for _, m := range expected.TextModels {
			if m.Model == t.model && m.PriceID == "" && len(m.Organizations) == 0 {
				prior = m.Version
			}
		}
		if expected.SetTextModel(d.PlatformTextModelInput{Model: t.model, PriceID: price, Organizations: []string{}}, t.version) != nil {
			return "", "", nil
		}
	}
	if prior == "" || prior == t.version || !reflect.DeepEqual(&expected, child.Payload.PlatformChannel) {
		return "", "", nil
	}
	return prior, key, nil
}

// This hint is deliberately absent from receipt lookups and replays.
func (s *PlatformChannels) nextTestVersion(ctx context.Context, t textTestTarget, key string) string {
	next, err := s.textTestTarget(ctx, t.meta.ConnectionID, t.model)
	if err != nil || next.version == t.version {
		return ""
	}
	prior, original, err := s.firstTestPriceLink(ctx, next)
	if err != nil || original != key || prior != t.version {
		return ""
	}
	t.version = next.version
	if t != next {
		return ""
	}
	return next.version
}

// The ledger has already checked account, registration, version and settled usage.
func (p *TextTests) matchesPlatformTextTest(t textTestTarget, f ai.InvocationRecord) bool {
	op := p.cfg.Operator
	if f.TenantID != op.Organization || f.UserID != op.Actor || f.MemberID != op.Member {
		return false
	}

	// Reconstruct the original output limit. A price change alone does not
	// invalidate a successful test but switching to a structured protocol does.
	output := f.MaximumCompletionTokens
	if t.meta.Provider == "bailian" {
		output -= ai.BailianPlainChatVerificationOutputTolerance
	}
	wire, ok := p.textTestWire(t, t.meta.BaseURL, "", int(output), false)
	if !ok || f.InputHash != wire.Digest() {
		return false
	}
	return true
}
