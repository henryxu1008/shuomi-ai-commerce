package store

import (
	"context"
	"errors"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"gorm.io/gorm"
)

func verificationRow(row invocationRow) bool {
	return row.BillingMode != nil && (*row.BillingMode == ai.ModelPlatformVerification ||
		*row.BillingMode == ai.ModelUsageOnly && row.Operation == string(ai.OperationOwnedTextVerification))
}

func validOwnedTestIdentity(f ai.InvocationRecord, p *ai.PlatformVerificationEvidence, q *ai.TextTestEvidence) bool {
	e := q.Owned
	if f.Operation != ai.OperationOwnedTextVerification || f.Capability != ai.CapabilityOwnedTextVerification ||
		f.PromptVersion != ai.OwnedTextTestVersion || f.BillingMode != ai.ModelUsageOnly ||
		f.InvocationID != ai.OwnedTextTestInvocationID(f.TenantID, q.RequestKey) ||
		p.Account != ai.OwnedTextTestAccount(f.TenantID, f.ProviderID) {
		return false
	}
	protocol, _ := ai.CommerceProtocolForAbility(q.Ability)
	if !validTestModelEvidence(f, e, protocol.TestPolicy) {
		return false
	}
	if f.ProviderID == "openai" {
		return e.Template == credential.OfficialMiniTemplate && e.InferenceSHA == p.EndpointSHA &&
			ai.ValidRegisteredPlatformTextModel(e.Snapshot) && ai.TextTestLimit(f.ProviderID, e.Snapshot) == ai.TextTestLimit(f.ProviderID, f.ModelID)
	}
	if e.Snapshot != "" && q.Ability != ai.CommerceActionTestAbilityV2 {
		return false
	}
	if f.ProviderID == "bailian" {
		return e.Template == credential.EnterpriseBailianCatalog && e.InferenceSHA != p.EndpointSHA
	}
	if q.ImageTest() && f.ProviderID == "grsai" {
		return e.Template == credential.GRSaiImageTemplate && e.InferenceSHA == verificationSchemaDigest(credential.GRSaiResponsesBaseURL)
	}
	profile, ok := providerpreset.Lookup(e.Template)
	return ok && profile.BillingService == f.ProviderID && e.InferenceSHA == p.EndpointSHA && (f.ProviderID != "siliconflow" || q.ImageTest())
}

func validTestModelEvidence(f ai.InvocationRecord, e *ai.OwnedTextTestEvidence, policy string) bool {
	if e == nil || !safeVerificationDigest(e.InferenceSHA) || !safeVerificationDigest(e.SourceSHA) ||
		e.MaxInput < f.MaximumPromptTokens || e.MaxInput > 1_000_000_000 {
		return false
	}
	c := e.CommerceCapacity
	if f.ProviderID != "openai" && f.PlatformVerification.TextTest.Ability == ai.CommerceActionTestAbilityV2 {
		if c.Version != ai.CommerceBoundedCapacityV1 || !c.CurrentAt(f.StartedAt) || c.Provider != f.ProviderID || c.Currency != f.Currency ||
			c.SourceSHA != e.SourceSHA || c.InputTokens != min(e.MaxInput, 1<<20) || c.Snapshot != e.Snapshot || e.Snapshot != f.ModelID ||
			c.EndpointDigest != f.PlatformVerification.EndpointSHA || c.InferenceDigest != e.InferenceSHA ||
			policy == "" || f.PolicyVersion != policy {
			return false
		}
		if f.Operation == ai.OperationOwnedTextVerification {
			return e.Template == c.Channel
		}
		if f.ProviderID == "bailian" {
			return e.Template == providerpreset.PlatformBailianTextSetup && e.Template == c.Channel
		}
		return e.Template == "registered-text"
	}
	return c == (ai.CommerceModelCapacity{}) || policy != "" && f.PolicyVersion == policy && f.ProviderID == "openai" &&
		c.Version == ai.CommerceModelCapacityVersion && c.Valid() && c.SourceSHA == e.SourceSHA && c.Snapshot == e.Snapshot && c.ObservedAt <= f.StartedAt.Unix() &&
		c.ValidUntil > f.StartedAt.Unix() && (c.PublicModel == f.ModelID || c.Snapshot == f.ModelID)
}

// Receipts are personal. Other members can only use a current binding proof,
// never the original operator's command or receipt.
func (r *GormInvocationRecorder) FindOwnedTextTest(ctx context.Context, org, member, id string) (ai.InvocationRecord, bool, error) {
	if r == nil || r.db == nil || ctx == nil || org == "" || org == credential.PlatformOwner || member == "" || id == "" {
		return ai.InvocationRecord{}, false, ai.ErrInvalidInvocationUsage
	}
	return readOwnedTest(r.db.WithContext(ctx).Where("tenant_id=? AND member_id=? AND invocation_id=?", org, member, id))
}

func readOwnedTest(query *gorm.DB) (ai.InvocationRecord, bool, error) {
	var row invocationRow
	err := query.Where("billing_mode=? AND operation=? AND prompt_version=?", ai.ModelUsageOnly, ai.OperationOwnedTextVerification, ai.OwnedTextTestVersion).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ai.InvocationRecord{}, false, nil
	}
	if err != nil {
		return ai.InvocationRecord{}, false, err
	}
	f, err := validateModelFact(row)
	return f, err == nil, err
}

// OwnedTextTestProof omits the actor, member and request key. The reference
// includes the tenant, connection, registered origin and precise key revision.
func (r *GormInvocationRecorder) OwnedTextTestProof(ctx context.Context, m credential.Metadata, model, version, policy, project, template, endpoint string, registration int64) (ai.OwnedTextTestEvidence, bool, error) {
	var empty ai.OwnedTextTestEvidence
	if r == nil || r.db == nil || ctx == nil || m.OrganizationID == "" || m.OrganizationID == credential.PlatformOwner || !m.Enabled || !m.KeyPresent || m != m.WithIdentity() || m.Revision < 1 || !credential.IsRegisteredConnection(m.ConnectionID) {
		return empty, false, ai.ErrInvalidInvocationUsage
	}
	f, found, err := readOwnedTest(testAbility(r.db.WithContext(ctx), "").
		Where("tenant_id=? AND shared_dispatch_account=? AND provider_id=? AND model_id=?", m.OrganizationID, ai.OwnedTextTestAccount(m.OrganizationID, m.Provider), m.Provider, model).
		Where("credential_reference=? AND configuration_version=? AND policy_version=?", m.Reference, version, policy).
		Where("outcome=? AND shared_usage_observed_at IS NOT NULL AND settlement_due_at IS NULL", ai.InvocationSucceeded).
		Order("shared_usage_observed_at DESC, invocation_id DESC"))
	if err != nil || !found {
		return empty, false, err
	}
	p := f.PlatformVerification
	q := p.TextTest
	if q.Ability != "" || p.ConnectionID != m.ConnectionID || p.EndpointSHA != m.EndpointDigest || q.Owned.InferenceSHA != endpoint ||
		q.Project != project || q.Owned.Template != template || q.CredentialRevision != m.Revision || q.RegistrationRevision != registration {
		return empty, false, nil
	}
	return *q.Owned, true, nil
}
