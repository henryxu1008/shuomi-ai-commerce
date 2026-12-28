package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// CommerceDecisionEvidence is a privately held operator attestation for this
// exact wire schema, model and account generation. It is neither a supplier
// probe nor a publication, credential, customer price or model selection.
type CommerceDecisionEvidence struct {
	OrganizationID      string                  `json:"organizationId"`
	CredentialOwner     string                  `json:"credentialOwner"`
	Reference           d.ModelBindingReference `json:"reference"`
	ConnectionID        string                  `json:"connectionId"`
	CredentialReference string                  `json:"credentialReference"`
	Model               string                  `json:"model"`
	Protocol            string                  `json:"protocol"`
	SchemaVersion       string                  `json:"schemaVersion"`
	SchemaSHA256        string                  `json:"schemaSha256"`
	UsageMappingVersion string                  `json:"usageMappingVersion"`
	ProofSHA256         string                  `json:"proofSha256"`
	Capacity            ai.TextCapacityEvidence `json:"capacity"`
}

func CommerceDecisionSchemaDigest() string {
	hash := sha256.Sum256([]byte(ai.CommerceDecisionFormat))
	return hex.EncodeToString(hash[:])
}

func commerceDigest(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == sha256.Size && s == hex.EncodeToString(raw)
}

func (e CommerceDecisionEvidence) valid() bool {
	credentialDigest, hasPrefix := strings.CutPrefix(e.CredentialReference, "channel-credential-v1:")
	if !commerceDigest(e.ProofSHA256) || !hasPrefix || !commerceDigest(credentialDigest) || !commerceDigest(e.Capacity.EndpointDigest) || !credential.ValidID(e.OrganizationID) || e.OrganizationID == credential.PlatformOwner ||
		!credential.IsRegisteredConnection(e.ConnectionID) ||
		!ai.ValidRegisteredPlatformTextModel(e.Model) || !d.ValidFact(e.Reference.Version, 128) ||
		e.Protocol != "openai-responses" || e.SchemaVersion != ai.CommerceDecisionSchema || e.SchemaSHA256 != CommerceDecisionSchemaDigest() || e.UsageMappingVersion != "openai-text-v1" ||
		!e.Capacity.Valid() || e.Capacity.UsesEstimate() {
		return false
	}
	if e.CredentialOwner == credential.PlatformOwner {
		return e.Reference.ID == ai.PlatformTextBindingID(e.ConnectionID, e.Model) && e.Capacity.PriceVersion != string(ai.ModelUsageOnly)
	}
	return e.CredentialOwner == e.OrganizationID && d.OwnedTextConnection(e.Reference) == e.ConnectionID && e.Capacity.PriceVersion == string(ai.ModelUsageOnly)
}

func ValidateCommerceDecisionEvidence(all []CommerceDecisionEvidence) error {
	if len(all) > 128 {
		return d.ErrInvalid
	}
	type key struct {
		Org string
		Ref d.ModelBindingReference
	}
	seen := map[key]bool{}
	for _, e := range all {
		k := key{e.OrganizationID, e.Reference}
		if !e.valid() || seen[k] {
			return d.ErrInvalid
		}
		seen[k] = true
	}
	return nil
}

func (c *SharedCatalog) commerceDecisionEnabled(org string) bool {
	if c == nil || c.PurposeEnabled == nil || !c.PurposeEnabled(org, ai.OperationCommerceGoalDecision) {
		return false
	}
	for _, e := range c.CommerceDecisionEvidence {
		if e.OrganizationID == org {
			return true
		}
	}
	return false
}

// Reuse only an opened base Responses profile. A text receipt or registered
// TextOnly route cannot provide the independent strict decision evidence.
// Owned bases use the existing empty CredentialOwner convention (= current org).
func (c *SharedCatalog) QualifyCommerceDecision(ctx context.Context, org string, q d.ModelQualification) (d.ModelQualification, error) {
	if ctx == nil || ctx.Err() != nil || c == nil {
		return d.ModelQualification{}, d.ErrUnavailable
	}
	if !q.Ready || q.Text == nil || q.Category != d.ModelCategoryText || q.OrganizationID != org {
		return d.ModelQualification{}, d.ErrInvalid
	}
	deny := func(reason string) (d.ModelQualification, error) { q.Ready = false; q.Reason = reason; return q, nil }
	if q.Source == "platform" && c.Platform != nil && c.Platform.OwnedCommerceActionEnabled(org) &&
		c.PurposeEnabled != nil && c.PurposeEnabled(org, ai.OperationCommerceGoalDecision) && !c.commerceDecisionEnabled(org) {
		plan := q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
		if q.CredentialOwner != credential.PlatformOwner || !(plan.PlatformOpenAIText() || plan.PlatformBailianText() || plan.PlatformPresetText()) ||
			plan.ClientName != q.Reference.ID || plan.ModelID != q.Model || plan.OfficialTariff != q.Price {
			return deny("OPEN_CONSUMER_MISSING")
		}
		proof, err := c.Platform.platformCommerceConfiguration(ctx, plan.ConnectionID, q.Model)
		if errors.Is(err, d.ErrNotFound) || errors.Is(err, d.ErrNeedsConfiguration) || errors.Is(err, credential.ErrNotFound) {
			return deny("MODEL_EVIDENCE_MISSING")
		}
		if err != nil {
			return d.ModelQualification{}, err
		}
		if proof.OrganizationID != credential.PlatformOwner || proof.CredentialOwner != credential.PlatformOwner || proof.Source != "platform" ||
			proof.Reference.ID != q.Reference.ID || proof.Reference.Version != q.CommerceRegistrationVersion() || proof.Model != q.Model || proof.Channel != q.Channel {
			return deny("MODEL_EVIDENCE_MISSING")
		}
		if !proof.Ready || proof.CommerceConfiguration == nil {
			if proof.Reason == "MODEL_CAPACITY_MISSING" {
				q.BoundEvidenceVersion = proof.BoundEvidenceVersion
				return deny(proof.Reason)
			}
			return deny("MODEL_EVIDENCE_MISSING")
		}
		q.CommerceConfiguration = proof.CommerceConfiguration
		return q, nil
	}
	if !c.commerceDecisionEnabled(org) {
		return deny("OPEN_CONSUMER_MISSING")
	}
	var receipt *CommerceDecisionEvidence
	for i := range c.CommerceDecisionEvidence {
		e := &c.CommerceDecisionEvidence[i]
		if e.OrganizationID == org && e.Reference == q.Reference {
			if receipt != nil || !e.valid() {
				return deny("MODEL_EVIDENCE_MISSING")
			}
			receipt = e
		}
	}
	// Select a known business-text base, not whichever scope a map visited first.
	p, ok := q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
	if receipt == nil || !ok || q.Model != p.ModelID || p.ClientName != q.Reference.ID || p.AdapterPolicyVersion != ai.PlatformOpenAITextPolicy {
		return deny("MODEL_EVIDENCE_MISSING")
	}
	e := *receipt
	if p.CredentialVersion != e.CredentialReference || p.ConnectionID != e.ConnectionID {
		return deny("CREDENTIAL_NOT_ADMITTED")
	}
	if p.ModelID != e.Model || p.AdapterKind != e.Protocol || p.UsageMappingVersion != e.UsageMappingVersion || p.EndpointIdentityDigest != e.Capacity.EndpointDigest || !e.Capacity.CurrentAt(c.now()) {
		return deny("MODEL_EVIDENCE_MISSING")
	}
	if p.BillingMode == ai.ModelUsageOnly {
		if e.CredentialOwner != org || q.Source != "enterprise" || q.CredentialOwner != "" || !p.OwnedEnterpriseText() || q.Price != (ai.OfficialModelTariff{}) {
			return deny("CONSUMER_NOT_QUALIFIED")
		}
	} else {
		if e.CredentialOwner != credential.PlatformOwner || q.Source != "platform" || q.CredentialOwner != credential.PlatformOwner || !p.PlatformOpenAIText() {
			return deny("CONSUMER_NOT_QUALIFIED")
		}
		if e.Capacity.PriceVersion != p.OfficialTariff.PriceVersion {
			return deny("PRICE_APPLICABILITY_MISSING")
		}
	}
	p.PromptVersion, p.OutputSchemaVersion, p.CommerceDecisionEvidence = ai.CommerceDecisionPrompt, ai.CommerceDecisionSchema, e.ProofSHA256
	p.MaximumCompletionTokens = min(p.MaximumCompletionTokens, e.Capacity.OutputTokens, 4096)
	p.MaximumPromptTokens = min(p.MaximumPromptTokens, e.Capacity.InputTokens, e.Capacity.ContextTokens-p.MaximumCompletionTokens)
	// The strict receipt bounds one token per wire byte plus the certified
	// context/billing framing. Keep both inside the same frozen input ceiling.
	wireLimit := min(e.Capacity.WireBytes, p.MaximumPromptTokens-max(e.Capacity.ContextFraming, e.Capacity.BillingFraming))
	p.MaximumInputBytes = min(p.MaximumInputBytes, int(wireLimit))
	if !p.CommerceDecisionShape() || p.Validate() != nil {
		return deny("MODEL_EVIDENCE_MISSING")
	}
	raw, err := json.Marshal(struct {
		OriginalBound string
		Evidence      CommerceDecisionEvidence
	}{q.BoundEvidenceVersion, e})
	if err != nil {
		return d.ModelQualification{}, d.ErrInvalid
	}
	h := sha256.Sum256(raw)
	q.BoundEvidenceVersion = hex.EncodeToString(h[:])
	op := string(ai.OperationCommerceGoalDecision)
	q.Text, q.PlainChatReady = &p, false
	q.TextProfiles = map[string]ai.ModelProfile{op: p}
	q.TextCapacities = map[string]ai.TextCapacityEvidence{op: e.Capacity}
	q.TextPurposeSpendLimits = nil
	if p.BillingMode == ai.ModelPlatformPoints {
		q.TextPurposeSpendLimits = map[string]ai.TextPurposeSpendLimits{op: p.PlatformTextLimits}
	}
	return q, nil
}
