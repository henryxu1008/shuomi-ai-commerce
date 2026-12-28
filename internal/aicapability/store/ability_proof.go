package store

import (
	"context"
	"errors"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"gorm.io/gorm"
)

// Filter before ordering. A model can have an independent current receipt for
// each ability. Only the original text probe omits this JSON field.
func testAbility(query *gorm.DB, ability string) *gorm.DB {
	if query.Dialector.Name() == "sqlite" {
		return query.Where("COALESCE(json_extract(official_tariff_json, '$.probe.textTest.ability'), '') = ?", ability)
	}
	return query.Where("COALESCE(official_tariff_json::jsonb #>> '{probe,textTest,ability}', '') = ?", ability)
}

// AbilityProof returns an internal attestation for the exact credential owner.
// A more recent failed or pending attempt invalidates a previous success. The
// caller independently authorizes platform publication or use by the tenant.
func (r *GormInvocationRecorder) AbilityProof(ctx context.Context, m cred.Metadata, model, version, policy, project, ability string, registration int64) (ai.InvocationRecord, bool, error) {
	return r.abilityProof(ctx, m, model, version, policy, project, ability, registration, "")
}

// PlatformAbilityProof includes only the predecessor established by the caller's
// paired first-price publications. Each non-text ability has its own request
// key. Ordinary text instead requires the publication's exact original key.
func (r *GormInvocationRecorder) PlatformAbilityProof(ctx context.Context, m cred.Metadata, model, version, policy, project, ability string, registration int64, prior string) (ai.InvocationRecord, bool, error) {
	if m.OrganizationID != cred.PlatformOwner || ability == "" {
		return ai.InvocationRecord{}, false, ai.ErrInvalidInvocationUsage
	}
	return r.abilityProof(ctx, m, model, version, policy, project, ability, registration, prior)
}

// PlatformTextTestProof considers the exact predecessor independently verified
// by the first price-link publication. Order before checking success so that a
// newer failure or pending attempt cannot resurrect the initial receipt.
func (r *GormInvocationRecorder) PlatformTextTestProof(ctx context.Context, m cred.Metadata, model, version, policy, project string, registration int64, prior, requestKey string) (ai.InvocationRecord, bool, error) {
	if m.OrganizationID != cred.PlatformOwner || prior != "" && !ai.ValidOpenAIResponsesRequestKey(requestKey) {
		return ai.InvocationRecord{}, false, ai.ErrInvalidInvocationUsage
	}
	f, ok, err := r.abilityProof(ctx, m, model, version, policy, project, "", registration, prior)
	if ok && f.ConfigurationVersion != version && (f.ConfigurationVersion != prior || f.PlatformVerification.TextTest.RequestKey != requestKey) {
		return ai.InvocationRecord{}, false, nil
	}
	return f, ok, err
}

func (r *GormInvocationRecorder) abilityProof(ctx context.Context, m cred.Metadata, model, version, policy, project, ability string, registration int64, prior string) (ai.InvocationRecord, bool, error) {
	var empty ai.InvocationRecord
	if ctx == nil || r == nil || r.db == nil || !cred.ValidID(m.OrganizationID) || !cred.IsRegisteredConnection(m.ConnectionID) ||
		!m.KeyPresent || !m.Enabled || m.Revision < 1 || m != m.WithIdentity() || registration < 1 ||
		!ai.ValidRegisteredPlatformTextModel(model) || version == "" || policy == "" || project == "" || ai.TestAbilityLimit(m.Provider, model, ability) <= 0 {
		return empty, false, ai.ErrInvalidInvocationUsage
	}
	versions := []string{version}
	if prior != "" {
		versions = append(versions, prior)
	}
	query := testAbility(r.db.WithContext(ctx).Model(&invocationRow{}), ability).
		Where("provider_id=? AND model_id=? AND credential_reference=? AND configuration_version IN ? AND policy_version=?",
			m.Provider, model, m.Reference, versions, policy)
	owned := m.OrganizationID != cred.PlatformOwner
	account := ai.TextTestAccount(m.Provider)
	if owned {
		account = ai.OwnedTextTestAccount(m.OrganizationID, m.Provider)
		query = query.Where("tenant_id=? AND billing_mode=? AND operation=? AND prompt_version=?",
			m.OrganizationID, ai.ModelUsageOnly, ai.OperationOwnedTextVerification, ai.OwnedTextTestVersion)
	} else {
		query = query.Where("billing_mode=? AND operation=? AND prompt_version=?",
			ai.ModelPlatformVerification, ai.OperationPlatformModelVerification, ai.TextTestVersion)
	}
	var latest struct {
		Row      invocationRow `gorm:"embedded"`
		Observed bool
	}
	err := query.Select("*, shared_usage_observed_at IS NOT NULL AND settlement_due_at IS NULL AS observed").
		Where("shared_dispatch_account=?", account).Order("started_at DESC, invocation_id DESC").Take(&latest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return empty, false, nil
	}
	if err != nil {
		return empty, false, err
	}
	if !latest.Observed || latest.Row.Outcome != string(ai.InvocationSucceeded) {
		return empty, false, nil
	}
	f, err := validateModelFact(latest.Row)
	if err != nil {
		return empty, false, err
	}
	p := f.PlatformVerification
	if p == nil || !p.Passed || p.Account != account || p.ConnectionID != m.ConnectionID || p.EndpointSHA != m.EndpointDigest || p.TextTest == nil {
		return empty, false, nil
	}
	q := p.TextTest
	if q.Project != project || q.Ability != ability || q.CredentialRevision != m.Revision || q.RegistrationRevision != registration || (q.Owned != nil) != owned {
		return empty, false, nil
	}
	if ability == ai.CommerceActionTestAbilityV2 && m.Provider != "openai" {
		e := q.PlatformCommerce
		if owned {
			e = q.Owned
		}
		if e == nil || e.CommerceCapacity.Channel != m.Channel {
			return empty, false, nil
		}
	}
	if owned && m.Provider == "bailian" {
		base := cred.EnterpriseBailianInferenceBase(m.BaseURL)
		if base == "" || q.Owned.InferenceSHA != verificationSchemaDigest(base) {
			return empty, false, nil
		}
	}
	return f, true, nil
}
