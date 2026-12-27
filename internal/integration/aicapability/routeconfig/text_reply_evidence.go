package routeconfiguration

import (
	"context"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// A response can replace the short OK probe only when the original account
// and the current independently verified limits still identify the same wire.
// Existing ordinary receipts always win, preserving published choice IDs.
func (s *PlatformChannels) ownedTextEvidence(ctx context.Context, t textTestTarget, known *d.ModelQualification) (ownedTextProof, error) {
	p := s.TextTests
	proof, err := p.ownedProof(ctx, t)
	if !errors.Is(err, d.ErrNotFound) || s.ConfirmChatReply == nil || !t.enterpriseOpenAI || t.ability != "" ||
		t.meta.OrganizationID != s.OwnedTextOrganization() || !s.OwnedCommerceActionEnabled(t.meta.OrganizationID) ||
		!p.cfg.OpenAIEnterpriseText || time.Now().Before(p.cfg.From) || !time.Now().Before(p.cfg.Until) {
		return proof, err
	}
	if known == nil {
		strict := t
		strict.ability = ai.CommerceActionTestAbilityV2
		q, e := s.commerceTestQualification(ctx, strict, "")
		if e != nil {
			return ownedTextProof{}, e
		}
		known = &q
	}
	profile, ok := ownedReplyProfile(ctx, t, *known)
	if !ok {
		return proof, err
	}
	_, found, e := p.ledger.LatestTextReply(ctx, t.meta, t.meta.OrganizationID, t.model, t.version, profile, ai.OperationCommerceGoalDecision, s.ConfirmChatReply)
	if e != nil {
		return ownedTextProof{}, d.ErrUnavailable
	}
	if !found {
		return proof, err
	}
	result := p.ordinaryEvidence(t, profile.ModelID, known.CommerceConfiguration.PriceMaxInput)
	result.reused = true
	return result, nil
}

// Only the identity fields used by the ledger. This is deliberately not an
// executable profile. The business purpose owner still qualifies every use.
func ownedReplyProfile(ctx context.Context, t textTestTarget, q d.ModelQualification) (ai.ModelProfile, bool) {
	e, m := q.CommerceConfiguration, t.meta
	if e == nil || !q.Ready || q.OrganizationID != m.OrganizationID || q.Channel != m.Channel || e.SchemaVersion != ai.CommerceDecisionSchemaV2 ||
		!m.OwnedTextAccount() || t.source != cred.OfficialMiniTemplate || m.Provider != "openai" || e.ConnectionID != m.ConnectionID ||
		e.CredentialReference != m.Reference || e.CredentialRevision != m.Revision || e.RegistrationRevision != t.registration ||
		e.Model != t.model || e.ModelVersion != t.version || ai.TextTestLimit(m.Provider, t.model) != ai.TextTestLimit(m.Provider, e.Capacity.Snapshot) {
		return ai.ModelProfile{}, false
	}
	digest, err := q.TextReplyRevision(ctx, nil)
	if err != nil {
		return ai.ModelProfile{}, false
	}
	return ai.ModelProfile{ClientName: q.Reference.ID, ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, ProviderID: m.Provider, ModelID: e.Capacity.Snapshot,
		RoutingPolicyVersion: digest, EndpointIdentityDigest: m.EndpointDigest, UsageMappingVersion: "openai-text-v1", BillingMode: ai.ModelUsageOnly,
		PromptVersion: ai.CommerceDecisionPromptV2, OutputSchemaVersion: ai.CommerceDecisionSchemaV2}, true
}

// Reconstruct an admitted route, not just an equal display name. In particular,
// publication or a price by itself cannot take the place of a successful call.
func (s *PlatformChannels) platformReply(ctx context.Context, t textTestTarget, rate *testrates.Observation) (bool, error) {
	if s.FixedMiniPurposes == nil || !s.FixedMiniPurposes.Valid() || s.Catalog == nil || s.Catalog.Platform == nil || s.Catalog.Catalog == nil || t.version == d.NoRevision {
		return false, nil
	}
	org := s.FixedMiniPurposes.OrganizationID
	m := t.meta
	ref := d.ModelBindingReference{ID: ai.PlatformTextBindingID(m.ConnectionID, t.model), Version: t.version}
	if t.source == cred.OfficialMiniTemplate && t.model == miniModel {
		pub, rev, err := s.read(ctx, m.ConnectionID)
		if err != nil {
			return false, err
		}
		if rev != t.version {
			return false, nil
		}
		ref = pub.Reference()
	}
	q, err := s.Catalog.QualifyExplicitText(ctx, org, ref)
	if errors.Is(err, d.ErrNotFound) || errors.Is(err, d.ErrNeedsConfiguration) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !q.Ready || q.OrganizationID != org || q.Source != "platform" || q.CredentialOwner != cred.PlatformOwner || q.Reference != ref || q.Model != t.model ||
		q.Category != d.ModelCategoryText || !q.Price.Valid() || t.enterpriseOpenAI && rate != nil && rate.Snapshot != "" && q.Price.Model != rate.Snapshot {
		return false, nil
	}
	rev, err := q.TextReplyRevision(ctx, s.Reader)
	if err != nil {
		return false, err
	}
	for _, op := range []ai.Operation{ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision} {
		p, ok := q.TextProfiles[string(op)]
		if !ok || p.OfficialTariff != q.Price || p.CredentialVersion != m.Reference || p.ConnectionID != m.ConnectionID {
			continue
		}
		p.RoutingPolicyVersion = rev
		_, found, err := s.TextTests.ledger.LatestTextReply(ctx, m, org, t.model, t.version, p, op, nil)
		if err != nil {
			return false, d.ErrUnavailable
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}
