package store

import (
	"context"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"gorm.io/gorm"
)

// LatestTextReply reads the original ledger only. A match can avoid buying a
// redundant probe. It never creates a test receipt, authorizes a route, or
// establishes whether a commerce decision was delivered as a chat reply.
func (r *GormInvocationRecorder) LatestTextReply(ctx context.Context, m cred.Metadata, org, registeredModel, version string, profile ai.ModelProfile, op ai.Operation, confirm func(context.Context, ai.InvocationRecord) (bool, error)) (ai.InvocationRecord, bool, error) {
	var empty ai.InvocationRecord
	if ctx == nil || r == nil || r.db == nil || !cred.ValidID(org) || org == cred.PlatformOwner || !cred.IsRegisteredConnection(m.ConnectionID) || !m.Enabled || !m.KeyPresent || m.Revision < 1 || m != m.WithIdentity() || !ai.ValidRegisteredPlatformTextModel(registeredModel) || !d.ValidFact(version, 128) {
		return empty, false, ai.ErrInvalidInvocationUsage
	}
	if (op == ai.OperationCommerceGoalDecision) != (confirm != nil) || !textReplyTarget(m, org, registeredModel, version, profile, op) {
		return empty, false, nil
	}
	if confirm != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
	}
	// Select by identity before looking at success. An in-flight, failed,
	// unmetered or unsettled call must not reveal an older successful reply.
	type candidate struct {
		Row     invocationRow `gorm:"embedded"`
		Pending bool
	}
	query := r.db.WithContext(ctx).Model(&invocationRow{}).
		Select("*, settlement_due_at IS NOT NULL OR (shared_dispatch_account IS NOT NULL AND shared_usage_observed_at IS NULL) AS pending").
		Where("tenant_id=? AND billing_mode=? AND credential_reference=? AND provider_id=? AND model_id=? AND operation=? AND configuration_version=?",
			org, profile.BillingMode, m.Reference, m.Provider, profile.ModelID, op, profile.RoutingPolicyVersion).
		Order("started_at DESC, invocation_id DESC").Session(&gorm.Session{})
	// A later successful tool decision is not a reply, but also does not
	// invalidate a previous answer. Never page past an unresolved call.
	limit := 1
	if confirm != nil {
		limit = 16
	}
	var cursor *candidate
	for {
		page := query
		if cursor != nil {
			row := cursor.Row
			page = page.Where("started_at < ? OR (started_at = ? AND invocation_id < ?)", row.StartedAt, row.StartedAt, row.InvocationID)
		}
		var rows []candidate
		if err := page.Limit(limit).Find(&rows).Error; err != nil {
			return empty, false, err
		}
		for i := range rows {
			latest := &rows[i]
			if latest.Pending || latest.Row.Outcome != string(ai.InvocationSucceeded) || !latest.Row.UsageKnown || latest.Row.OutputHash == "" {
				return empty, false, nil
			}
			f, err := validateModelFact(latest.Row)
			if err != nil {
				return empty, false, err
			}
			if !matchesTextReply(f, profile) || op == ai.OperationCommerceGoalDecision && !RetainsOwnedCommerceInvocation(f, latest.Row.OfficialTariffJSON) {
				return empty, false, nil
			}

			if confirm != nil {
				match, err := confirm(ctx, f)
				if err != nil {
					return empty, false, err
				}
				if !match {
					continue
				}
			}
			blocked, err := r.newerTextFailure(ctx, m, registeredModel, version, f)
			if err != nil || blocked {
				return empty, false, err
			}
			return f, true, nil
		}
		if len(rows) < limit {
			return empty, false, nil
		}
		cursor = &rows[len(rows)-1]
	}
}

// The route owner supplies the digest of the current, qualified profile.
// The ledger's configuration_version is that digest, not a model draft ID.
func textReplyTarget(m cred.Metadata, org, model, version string, p ai.ModelProfile, op ai.Operation) bool {
	if p.ConnectionID != m.ConnectionID || p.CredentialVersion != m.Reference || p.ProviderID != m.Provider || p.EndpointIdentityDigest != m.EndpointDigest || p.ClientName == "" || p.PromptVersion == "" || p.OutputSchemaVersion == "" || !d.ValidFact(p.RoutingPolicyVersion, 128) || !ai.ValidOwnedTextUsageMapping(p.UsageMappingVersion) {
		return false
	}
	if op == ai.OperationCommerceGoalDecision {
		exact := p.ProviderID == "openai" && p.UsageMappingVersion == "openai-text-v1" ||
			p.ProviderID != "openai" && m.OwnedTextAccount() && p.ModelID == model && p.UsageMappingVersion == ai.ReferenceTextTotalsV1
		return m.OrganizationID == org && p.BillingMode == ai.ModelUsageOnly && exact && p.OutputSchemaVersion == ai.CommerceDecisionSchemaV2 && p.PromptVersion == ai.CommerceDecisionPromptV2 &&
			p.ClientName == d.CommerceActionReference(org, m.ConnectionID, model, version, m.Reference, p.ModelID).ID
	}
	if op != ai.OperationAIWorkbenchChatPlan && op != ai.OperationProductContentDecision || p.ModelID != model || ai.IsCommerceProtocolClaim(p.OutputSchemaVersion, p.PromptVersion) {
		return false
	}
	if m.OrganizationID == cred.PlatformOwner {
		return p.BillingMode == ai.ModelPlatformPoints && p.OfficialTariff.Valid() && p.CostPricingVersion != "" && p.OfficialTariff.UsageVersion == p.UsageMappingVersion &&
			(p.ClientName == ai.PlatformTextBindingID(m.ConnectionID, model) || model == ai.OpenAIFixedMiniDiagnosticModel && p.ClientName == (d.PlatformChannel{ConnectionID: m.ConnectionID}).Reference().ID)
	}
	return m.OrganizationID == org && p.BillingMode == ai.ModelUsageOnly && p.ClientName == d.OwnedTextReference(org, m.ConnectionID, model, version, p.OwnedTextEvidence).ID
}

func matchesTextReply(f ai.InvocationRecord, p ai.ModelProfile) bool {
	if f.CacheStatus != ai.CacheStatusNotApplicable && f.CacheStatus != ai.CacheStatusMiss || f.ImageCount != 0 || f.PlatformVerification != nil || f.ErrorCategory != "" || f.ErrorCode != "" ||
		f.InvocationID == "" || f.UserID == "" || f.MemberID == "" || f.InputHash == "" || !safeVerificationDigest(f.OutputHash) || f.OutputHash == verificationSchemaDigest("") ||
		f.StartedAt.IsZero() || f.FinishedAt.Before(f.StartedAt) || f.FinishedAt.After(time.Now().UTC()) {
		return false
	}
	capability := ai.CapabilityAIWorkbenchChatPlanning
	if f.Operation == ai.OperationProductContentDecision {
		capability = ai.CapabilityProductEnrichText
	}
	native := f.PromptKey == p.OutputSchemaVersion && f.PromptVersion == p.PromptVersion
	plain := f.Operation == ai.OperationAIWorkbenchChatPlan && f.PromptKey == ai.PlainReplyOutput && f.PromptVersion == p.SharedPlainReplyPrompt()
	if f.Capability != capability || !native && !plain {
		return false
	}
	u := f.BillableUsage
	if u == nil || u.Validate() != nil || u.MappingVersion != p.UsageMappingVersion || u.InputText <= 0 || u.OutputText <= 0 || u.InputText != int64(f.PromptTokens) || u.OutputText != int64(f.CompletionTokens) || u.InputText+u.OutputText != int64(f.TotalTokens) || u.InputText > f.MaximumPromptTokens || u.OutputText > f.MaximumCompletionTokens || u.InputImage != 0 || u.OutputImage != 0 || u.OutputImageItems != 0 {
		return false
	}
	if f.BillingMode == ai.ModelUsageOnly {
		return f.RoutingKey == p.ClientName && f.PolicyVersion == p.UsageMappingVersion
	}
	_, err := f.OfficialTariff.SettlementMicropoints(*u)
	return err == nil && f.RoutingKey == "" && f.OfficialTariff == p.OfficialTariff && f.PolicyVersion == p.CostPricingVersion && f.Currency == p.Currency
}

// A newer unsuccessful ordinary test blocks reuse, independently of price
// policy changes. Media tests and unrelated registration versions do not.
func (r *GormInvocationRecorder) newerTextFailure(ctx context.Context, m cred.Metadata, model, version string, f ai.InvocationRecord) (bool, error) {
	q := r.db.WithContext(ctx).Model(&invocationRow{}).
		Where("credential_reference=? AND provider_id=? AND started_at>=?", m.Reference, m.Provider, f.StartedAt)
	probe := q.Session(&gorm.Session{}).Where("model_id=? AND configuration_version=?", model, version)
	if m.OrganizationID == cred.PlatformOwner {
		probe = probe.Where("operation=? AND billing_mode=? AND prompt_version=?", ai.OperationPlatformModelVerification, ai.ModelPlatformVerification, ai.TextTestVersion)
	} else {
		probe = probe.Where("tenant_id=? AND operation=? AND billing_mode=? AND prompt_version=?", f.TenantID, ai.OperationOwnedTextVerification, ai.ModelUsageOnly, ai.OwnedTextTestVersion)
	}
	var count int64
	err := testAbility(probe, "").Where("outcome<>? OR usage_known IS NOT TRUE OR settlement_due_at IS NOT NULL OR shared_usage_observed_at IS NULL", ai.InvocationSucceeded).Count(&count).Error
	if err != nil || count > 0 {
		return count > 0, err
	}
	// A failed real text call in another operation must also prevent reuse.
	// Only the executor rechecking its own freshly acquired, still dispatched
	// ordinary call can omit that exact row. A separate claim, failure or pending
	// settlement (including on the same account) continues to block reuse.
	if active, ok := ai.OwnedTextClaim(ctx); ok && f.BillingMode == ai.ModelUsageOnly && f.TenantID == active.TenantID && active.CredentialReference == m.Reference && active.ProviderID == m.Provider && active.ModelID == model {
		q = q.Where("NOT (invocation_id=? AND user_id=? AND member_id=? AND operation=? AND model_id=? AND configuration_version=? AND routing_key=? AND input_hash=? AND outcome=? AND usage_known IS FALSE AND settlement_due_at IS NULL)",
			active.InvocationID, active.UserID, active.MemberID, active.Operation, active.ModelID, active.ConfigurationVersion, active.RoutingKey, active.InputHash, ai.InvocationDispatched)
	}
	err = q.Where("tenant_id=? AND billing_mode=? AND model_id IN ? AND operation IN ? AND (outcome<>? OR usage_known IS NOT TRUE OR settlement_due_at IS NOT NULL)", f.TenantID, f.BillingMode, []string{model, f.ModelID}, []ai.Operation{ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision, ai.OperationCommerceGoalDecision}, ai.InvocationSucceeded).Count(&count).Error
	return count > 0, err
}
