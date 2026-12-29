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

// A response can replace the short OK probe only on the exact account,
// registration, strict v2 receipt and snapshot used for the delivered reply.
// Existing ordinary receipts always win, preserving published choice IDs.
func (s *PlatformChannels) ownedTextEvidence(ctx context.Context, t textTestTarget, known *d.ModelQualification) (ownedTextProof, error) {
	p := s.TextTests
	proof, err := p.ownedProof(ctx, t)
	if !errors.Is(err, d.ErrNotFound) || s.ConfirmChatReply == nil || t.ability != "" ||
		t.meta.OrganizationID != s.OwnedTextOrganization() || !s.OwnedCommerceActionEnabled(t.meta.OrganizationID) ||
		t.enterpriseOpenAI && !p.cfg.OpenAIEnterpriseText || !t.enterpriseOpenAI && boundedCommerceProvider(t.meta.Channel) != t.meta.Provider ||
		time.Now().Before(p.cfg.From) || !time.Now().Before(p.cfg.Until) {
		return proof, err
	}
	strict := t
	strict.ability = ai.CommerceActionTestAbilityV2
	if known == nil {
		q, e := s.commerceTestQualification(ctx, strict, "")
		if e != nil {
			return ownedTextProof{}, e
		}
		known = &q
	}
	var maxInput int64
	profile, ok := ownedReplyProfile(ctx, t, *known)
	if ok {
		maxInput = known.CommerceConfiguration.PriceMaxInput
	} else if t.enterpriseOpenAI && known.BoundEvidenceVersion != "" && (known.Reason == "MODEL_CAPACITY_MISSING" || known.CommerceConfiguration != nil && known.CommerceConfiguration.SchemaVersion == "") {
		// Selection may still prefer v1 while the v2 public terms are cold.
		// Do not use that selection as evidence. Read the v2 receipt itself.
		f, id, e := s.currentCommerceReceipt(ctx, strict)
		if e != nil {
			return ownedTextProof{}, e
		}
		if id != "" {
			receipt := f.PlatformVerification.TextTest
			profile, ok = protocolReplyProfile(t, receipt, id)
			maxInput = receipt.Owned.MaxInput
		}
	}
	if !ok {
		return proof, err
	}
	reply, found, e := p.ledger.LatestTextReply(ctx, t.meta, t.meta.OrganizationID, t.model, t.version, profile, ai.OperationCommerceGoalDecision, s.ConfirmChatReply)
	if e != nil {
		return ownedTextProof{}, d.ErrUnavailable
	}
	if !found {
		return proof, err
	}
	snapshot := ""
	if t.enterpriseOpenAI {
		snapshot = profile.ModelID
	}
	result := p.ordinaryEvidence(t, snapshot, maxInput)
	result.replyID = reply.InvocationID
	return result, nil
}

// Only the identity fields used by the ledger. This is deliberately not an
// executable profile. The business purpose owner still qualifies every use.
func ownedReplyProfile(ctx context.Context, t textTestTarget, q d.ModelQualification) (ai.ModelProfile, bool) {
	e, m := q.CommerceConfiguration, t.meta
	if e == nil || !q.Ready || q.OrganizationID != m.OrganizationID || q.Channel != m.Channel || e.SchemaVersion != ai.CommerceDecisionSchemaV2 ||
		!m.OwnedTextAccount() || e.ConnectionID != m.ConnectionID ||
		e.CredentialReference != m.Reference || e.CredentialRevision != m.Revision || e.RegistrationRevision != t.registration ||
		e.Model != t.model || e.ModelVersion != t.version || ai.TextTestLimit(m.Provider, t.model) != ai.TextTestLimit(m.Provider, e.Capacity.Snapshot) {
		return ai.ModelProfile{}, false
	}
	if c := e.Capacity; c.Bounded() {
		if t.enterpriseOpenAI || t.source != m.Channel || boundedCommerceProvider(m.Channel) != m.Provider || c.Provider != m.Provider ||
			c.Channel != m.Channel || c.EndpointDigest != m.EndpointDigest || c.InferenceDigest != ownedInferenceSHA(m) || c.Snapshot != t.model {
			return ai.ModelProfile{}, false
		}
	} else if !t.enterpriseOpenAI || t.source != cred.OfficialMiniTemplate || m.Provider != "openai" {
		return ai.ModelProfile{}, false
	}
	digest, err := q.TextReplyRevision(ctx, nil)
	if err != nil {
		return ai.ModelProfile{}, false
	}
	return replyIdentity(m, q.Reference.ID, e.Capacity.Snapshot, digest), true
}

// Only receipts with no original capacity use this digest. No limits or
// runnable profile can be inferred from the later, now missing public card.
func protocolReplyProfile(t textTestTarget, receipt *ai.TextTestEvidence, proof string) (ai.ModelProfile, bool) {
	m := t.meta
	if !t.enterpriseOpenAI || !m.OwnedTextAccount() || m.Provider != "openai" || t.source != cred.OfficialMiniTemplate ||
		receipt == nil || receipt.Ability != ai.CommerceActionTestAbilityV2 || !receipt.ReplyOK ||
		receipt.RegistrationRevision != t.registration || receipt.CredentialRevision != m.Revision {
		return ai.ModelProfile{}, false
	}
	e := receipt.Owned
	if e == nil || e.Template != t.source || e.InferenceSHA != m.EndpointDigest || e.CommerceCapacity != (ai.CommerceModelCapacity{}) ||
		e.MaxInput < ai.CommerceActionTestInput || e.MaxInput > 1_000_000_000 || ai.TextTestLimit(m.Provider, t.model) != ai.TextTestLimit(m.Provider, e.Snapshot) {
		return ai.ModelProfile{}, false
	}
	ref := d.CommerceActionReference(m.OrganizationID, m.ConnectionID, t.model, t.version, m.Reference, e.Snapshot)
	digest, err := d.CommerceProtocolReceiptRevision(m.OrganizationID, ref, proof)
	if err != nil {
		return ai.ModelProfile{}, false
	}
	return replyIdentity(m, ref.ID, e.Snapshot, digest), true
}

func replyIdentity(m cred.Metadata, client, snapshot, digest string) ai.ModelProfile {
	usage := ai.ReferenceTextTotalsV1
	if m.Provider == "openai" {
		usage = "openai-text-v1"
	}
	return ai.ModelProfile{ClientName: client, ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, ProviderID: m.Provider, ModelID: snapshot,
		RoutingPolicyVersion: digest, EndpointIdentityDigest: m.EndpointDigest, UsageMappingVersion: usage, BillingMode: ai.ModelUsageOnly,
		PromptVersion: ai.CommerceDecisionPromptV2, OutputSchemaVersion: ai.CommerceDecisionSchemaV2}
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
