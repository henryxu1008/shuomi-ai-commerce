package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"gorm.io/gorm"
)

// Historical receipts are validated structurally; authoritative Responses pricing is checked only for a new claim.
func validOpenAITextProbeIdentity(f aicapability.InvocationRecord) bool {
	p := f.PlatformVerification
	if p == nil || p.OpenAI == nil || p.BailianPlain != nil || p.TextTest != nil {
		return false
	}
	q := p.OpenAI
	endpoint := sha256.Sum256([]byte(credential.OfficialOpenAIBaseURL))
	want := aicapability.OpenAIPlatformVerificationReference(q.Purpose, p.ConnectionID, f.CredentialReference, p.EndpointSHA, f.ModelID, q.ModelRevision)
	version, invocation := aicapability.OpenAITextProbeVersion, aicapability.OpenAITextProbeInvocationID(want)
	switch q.Purpose {
	case "":
		if q.PriceHead != "" || q.Mini != nil {
			return false
		}
		if r := q.Confirmation; r != nil && (r.Version != aicapability.OpenAIResponsesConfirmationVersion ||
			f.ModelID != "gpt-6.2-sol" || !aicapability.ValidOpenAIResponsesRequestKey(r.RequestKey) ||
			!routeconfig.ValidFact(r.Project, 128) || r.RegistrationRevision < 1 ||
			!aicapability.IsScopedCommandID("oaip-offer-", r.OfferID) ||
			!f.StartedAt.Before(r.Expires) || r.Expires.After(q.Price.ValidUntil) ||
			r.Expires.Sub(f.StartedAt) > aicapability.OpenAIResponsesConfirmationWindow) {
			return false
		}
	case aicapability.OpenAIPlainChatVerificationPurpose:
		version = aicapability.OpenAIPlainChatVerificationVersion
		if q.Mini != nil || q.Confirmation != nil || !routeconfig.ValidFact(q.PriceHead, 128) || q.PriceHead == routeconfig.NoRevision {
			return false
		}
	case aicapability.OpenAIFixedMiniDiagnosticPurpose:
		version = f.PromptVersion
		if version != aicapability.OpenAIFixedMiniDiagnosticVersion && version != aicapability.OpenAIFixedMiniResponsesVersion {
			return false
		}
		want = aicapability.OpenAIFixedMiniReference(p.ConnectionID, f.CredentialReference, p.EndpointSHA, q.ModelRevision)
		invocation = aicapability.OpenAIFixedMiniInvocationID(p.ConnectionID)
		if q.Confirmation != nil || q.Mini == nil || !validFixedMiniCount(q, version, p.Sent) || !aicapability.ValidOpenAIFixedMiniRequestKey(q.Mini.RequestKey) || !routeconfig.ValidFact(q.Mini.Project, 128) ||
			q.Mini.RegistrationRevision <= 0 || !aicapability.IsScopedCommandID("oaip-offer-", q.Mini.OfferID) ||
			!f.StartedAt.Before(q.Mini.Expires) || q.Mini.Expires.After(q.Price.ValidUntil) || !routeconfig.ValidFact(q.PriceHead, 128) ||
			q.PriceHead == routeconfig.NoRevision || f.ModelID != aicapability.OpenAIFixedMiniDiagnosticModel ||
			f.MaximumPromptTokens != aicapability.OpenAITextProbeMaximumInput || f.MaximumCompletionTokens != aicapability.OpenAITextProbeMaximumOutput {
			return false
		}
	default:
		return false
	}
	cost, costOK := q.Price.Cost(f.MaximumPromptTokens, f.MaximumCompletionTokens)
	return p.Reference == want && f.InvocationID == invocation &&
		p.ClaimRevision == q.GrantVersion && p.Account == aicapability.OpenAITextProbeAccount && p.EndpointSHA == hex.EncodeToString(endpoint[:]) &&
		p.SchemaSHA == "" && p.PriceID == q.Price.Reference && q.Price.Model == f.ModelID &&
		q.WireSHA == f.InputHash && safeVerificationDigest(q.WireSHA) && credential.IsRegisteredConnection(p.ConnectionID) &&
		routeconfig.ValidFact(q.GrantVersion, 128) && aicapability.ValidOpenAITextProbeGrantFingerprint(q.GrantFingerprint) && routeconfig.ValidFact(q.ModelRevision, 128) && routeconfig.ValidFact(q.BoundsProofVersion, 128) &&
		q.CredentialRevision > 0 && costOK && q.Price.Active(f.StartedAt) && cost == q.WorstCaseUSDMicros && cost > 0 &&
		cost <= aicapability.OpenAITextProbeMaximumBudgetUSDMicros &&
		f.MaximumPromptTokens > 0 && f.MaximumCompletionTokens >= 16 && aicapability.ValidRegisteredPlainChatModel(f.ModelID) &&
		f.Operation == aicapability.OperationPlatformModelVerification && f.Capability == aicapability.CapabilityPlatformModelVerification &&
		f.BillingMode == aicapability.ModelPlatformVerification && f.ProviderID == "openai" && f.Currency == "USD" &&
		f.PromptVersion == version && f.ConfigurationVersion == q.ModelRevision &&
		f.PolicyVersion == q.GrantVersion && f.Attempt == 1 && f.FallbackIndex == 0 &&
		f.TenantID != credential.PlatformOwner && routeconfig.ValidFact(f.TenantID, 128) &&
		routeconfig.ValidFact(f.UserID, 128) && routeconfig.ValidFact(f.MemberID, 128) &&
		routeconfig.ValidFact(f.CredentialReference, 128) && strings.HasPrefix(f.CredentialReference, "channel-credential-v1:") &&
		safeVerificationDigest(f.InputHash) && f.AgentRunID == "" && f.BusinessTaskID == "" && f.ParentInvocationID == "" &&
		f.SettlementVersion == "" && f.OfficialTariff == (aicapability.OfficialModelTariff{}) &&
		f.TextEstimate == (aicapability.TextEstimate{}) && f.ProviderRejectionProof == nil &&
		!f.EstimatedCostKnown && f.EstimatedCostMicros == 0 && f.ImageCount == 0 && f.UpstreamJobID == ""
}

func validateOpenAITextProbeUsage(f aicapability.InvocationRecord) error {
	bad := aicapability.ErrInvalidInvocationUsage
	if !validOpenAITextProbeIdentity(f) || f.OutputHash != "" ||
		(f.ProviderRequestID != "" && !safeVerificationDigest(f.ProviderRequestID)) {
		return bad
	}
	p := f.PlatformVerification
	switch f.Outcome {
	case aicapability.InvocationDispatched, aicapability.InvocationFailed:
		if p.Passed || f.UsageKnown || f.BillableUsage != nil || f.PromptTokens != 0 || f.CompletionTokens != 0 || f.TotalTokens != 0 {
			return bad
		}
		if f.Outcome == aicapability.InvocationFailed {
			if p.Sent || !f.NotSent() || f.ErrorCode != "rejected_before_dispatch" ||
				f.ProviderRequestID != "" || f.FinishedAt.IsZero() || f.FinishedAt.Before(f.StartedAt) {
				return bad
			}
			return nil
		}
		if !f.FinishedAt.IsZero() || !p.Sent && (f.ErrorCode != "" || f.ProviderRequestID != "") {
			return bad
		}
		if p.Sent {
			switch f.ErrorCode {
			case "probe_invalid_request", "probe_provider_error", "probe_quota":
				if f.PromptVersion != aicapability.OpenAIFixedMiniResponsesVersion {
					return bad
				}
			case "probe_authentication", "probe_permission", "probe_model_not_accessible", "probe_rate_limit", "probe_unknown", "probe_usage_unverified", "probe_reply_unverified":
			default:
				return bad
			}
		}
	case aicapability.InvocationSucceeded, aicapability.InvocationUsageObservedFailed:
		u := f.BillableUsage
		if !p.Sent || p.Passed != (f.Outcome == aicapability.InvocationSucceeded) || f.FinishedAt.IsZero() || f.FinishedAt.Before(f.StartedAt) ||
			!f.UsageKnown || u == nil || u.Validate() != nil || u.MappingVersion != aicapability.ReferenceTextTotalsV1 ||
			*u != (aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: int64(f.PromptTokens), OutputText: int64(f.CompletionTokens)}) ||
			f.PromptTokens <= 0 || f.TotalTokens != f.PromptTokens+f.CompletionTokens {
			return bad
		}
		over := int64(f.PromptTokens) > f.MaximumPromptTokens || int64(f.CompletionTokens) > f.MaximumCompletionTokens
		if p.Passed && (f.ErrorCode != "" || f.CompletionTokens <= 0 || over) ||
			!p.Passed && ((!over && f.ErrorCode != "probe_reply_unverified") || (over && f.ErrorCode != "probe_usage_bound_exceeded")) {
			return bad
		}
	default:
		return bad
	}
	return nil
}

var ErrOpenAITextProbeBudget = errors.New("platform OpenAI test budget unavailable")
var ErrOpenAITextProbePending = errors.New("platform OpenAI test cost awaits confirmation")
var ErrOpenAIResponsesOriginalClaimed = errors.New("original Responses confirmation or model slot already used")
var ErrOpenAIFixedMiniRequestKey = errors.New("fixed Mini request key already used")

// FindOpenAITextProbe is called only after the live platform-maintainer
// authorization and exact current registered target have been resolved. The
// returned recorder fact is private and never directly serialized.
func (r *GormInvocationRecorder) FindOpenAITextProbe(ctx context.Context, org, invocation string) (aicapability.InvocationRecord, bool, error) {
	var zero aicapability.InvocationRecord
	if r == nil || r.db == nil || ctx == nil || !routeconfig.ValidFact(org, 128) || org == credential.PlatformOwner ||
		!aicapability.IsScopedCommandID("oaip-", invocation) {
		return zero, false, aicapability.ErrSharedPlatformSendStopped
	}
	var fact aicapability.InvocationRecord
	var found bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Ready without a row permits an explicit resume. A standby, RLS, or
		// wrong schema must never be interpreted as no original record.
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		var err error
		fact, found, err = findOpenAITextProbe(tx, org, invocation)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	return fact, found && err == nil, err
}

// FindOpenAIResponsesOriginalReceipt is a narrow authenticated read projection
// of the same immutable invocation. It never accesses provider credentials.
func (r *GormInvocationRecorder) FindOpenAIResponsesOriginalReceipt(ctx context.Context, org, actor, member, project, connection, key string) (aicapability.InvocationRecord, bool, error) {
	var z aicapability.InvocationRecord
	if r == nil || r.db == nil || ctx == nil || org == credential.PlatformOwner ||
		!routeconfig.ValidFact(org, 128) || !routeconfig.ValidFact(actor, 128) || !routeconfig.ValidFact(member, 128) || !routeconfig.ValidFact(project, 128) ||
		!credential.IsRegisteredConnection(connection) || !aicapability.ValidOpenAIResponsesRequestKey(key) {
		return z, false, aicapability.ErrSharedPlatformSendStopped
	}
	var result aicapability.InvocationRecord
	var found bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		var rows []invocationRow
		if err := tx.Where(`shared_dispatch_account=? AND tenant_id=? AND user_id=? AND member_id=? AND billing_mode=? AND provider_id='openai' AND prompt_version=?
   AND (official_tariff_json::jsonb #>> '{probe,connectionId}')=?
   AND (official_tariff_json::jsonb #>> '{probe,openAI,confirmation,project}')=?
   AND (official_tariff_json::jsonb #>> '{probe,openAI,confirmation,requestKey}')=?`,
			aicapability.OpenAITextProbeAccount, org, actor, member, aicapability.ModelPlatformVerification, aicapability.OpenAITextProbeVersion,
			connection, project, key).Limit(2).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if len(rows) != 1 {
			return aicapability.ErrInvalidInvocationUsage
		}
		f, err := invocationRecordFromRow(rows[0])
		if err != nil || validateOpenAITextProbeUsage(f) != nil {
			return aicapability.ErrInvalidInvocationUsage
		}
		evidence := f.PlatformVerification.OpenAI.Confirmation
		if evidence == nil || evidence.RequestKey != key || evidence.Project != project || f.TenantID != org || f.UserID != actor || f.MemberID != member || f.PlatformVerification.ConnectionID != connection {
			return aicapability.ErrInvalidInvocationUsage
		}
		result, found = f, true
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	if err != nil {
		return z, false, err
	}
	return result, found, nil
}

// OpenAIResponsesSolSlotClaimed exposes only the stable once-per-account
// state to an already authorized caller. No credential or old result is read.
func (r *GormInvocationRecorder) OpenAIResponsesSolSlotClaimed(ctx context.Context, connection string) (bool, error) {
	if r == nil || r.db == nil || ctx == nil || !credential.IsRegisteredConnection(connection) {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	var taken bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		return tx.Raw(`SELECT EXISTS(SELECT 1 FROM ai_invocations WHERE shared_dispatch_account=? AND prompt_version=?
       AND model_id='gpt-6.2-sol' AND (official_tariff_json::jsonb #>> '{probe,connectionId}')=?)`,
			aicapability.OpenAITextProbeAccount, aicapability.OpenAITextProbeVersion, connection).Scan(&taken).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	return taken && err == nil, err
}

// The backing transaction must have established authoritative primary visibility.
func findOpenAITextProbe(tx *gorm.DB, org, invocation string) (aicapability.InvocationRecord, bool, error) {
	var zero aicapability.InvocationRecord
	var row invocationRow
	err := tx.Where("invocation_id = ? AND tenant_id = ? AND billing_mode = ? AND provider_id = ?",
		invocation, org, aicapability.ModelPlatformVerification, "openai").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	fact, err := invocationRecordFromRow(row)
	if err != nil || validateOpenAITextProbeUsage(fact) != nil {
		return zero, false, aicapability.ErrInvalidInvocationUsage
	}
	return fact, true, nil
}

// ClaimOpenAITextProbe holds the same payer lock across the budget check and
// the original invocation insert. Different channels, actors, credentials
// and model IDs do not receive a separate budget. Unknown never releases it.
func (r *GormInvocationRecorder) ClaimOpenAITextProbe(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.OpenAITextProbeBudgetPolicy, current func(context.Context) bool) (bool, error) {
	if ctx == nil || r == nil || !r.sharedPlatformDispatch || current == nil || !validOpenAITextProbeIdentity(fact) ||
		fact.PlatformVerification.Sent || fact.Outcome != aicapability.InvocationDispatched || fact.PlatformVerification.OpenAI.GrantVersion != policy.GrantVersion ||
		fact.PlatformVerification.OpenAI.GrantFingerprint != policy.GrantFingerprint ||
		!fixedMiniPriceFencePolicy(fact, policy) ||
		(fact.PlatformVerification.OpenAI.Confirmation != nil) != policy.RequireResponsesConfirmation ||
		(fact.ModelID == "gpt-6.2-sol" && fact.PlatformVerification.OpenAI.Purpose == "" && !policy.RequireResponsesConfirmation) {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var claimed bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))",
			"model-shared-dispatch:"+aicapability.OpenAITextProbeAccount).Error; err != nil {
			return err
		}
		billing, err := readInvocationBillingCheck(tx)
		if err != nil || billing != InvocationPlatformVerificationBillingModeCheck {
			return aicapability.ErrSharedPlatformSendStopped
		}
		if fact.PlatformVerification.OpenAI.Purpose == aicapability.OpenAIPlainChatVerificationPurpose || fact.PlatformVerification.OpenAI.Purpose == aicapability.OpenAIFixedMiniDiagnosticPurpose || policy.RequireResponsesConfirmation {
			// The durable send permit shares the control-plane credential and
			// model lock. Pricing publications serialize on their current row.
			// No lock is held over the network. A completed permit has at most
			// one dispatch; controls after it cannot create a second one.
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "channel-current:"+credential.PlatformOwner+":"+fact.PlatformVerification.ConnectionID).Error; err != nil {
				return err
			}
			if !policy.RequireResponsesConfirmation {
				if err := claimOpenAIProbePriceHead(ctx, tx, fact.PlatformVerification.OpenAI.PriceHead, policy); err != nil {
					return err
				}
			}
		}
		var now time.Time
		if err = tx.Raw("SELECT clock_timestamp()").Scan(&now).Error; err != nil {
			return err
		}
		if now.IsZero() || !current(ctx) {
			return aicapability.ErrSharedPlatformSendStopped
		}
		if binding := fact.PlatformVerification.OpenAI.Confirmation; binding != nil {
			if binding.Expires.After(policy.ValidUntil) || !now.Before(binding.Expires) {
				return aicapability.ErrSharedPlatformSendStopped
			}
			var taken bool
			// Same payer lock as the claim. The existing shared account index
			// scopes the query. A different key/credential/grant cannot reopen
			// the account-model slot, nor can a UUID be reassigned elsewhere.
			err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM ai_invocations WHERE shared_dispatch_account=? AND prompt_version=?
              AND ((official_tariff_json::jsonb #>> '{probe,openAI,confirmation,requestKey}')=?
              OR ((official_tariff_json::jsonb #>> '{probe,connectionId}')=? AND model_id=?)))`,
				aicapability.OpenAITextProbeAccount, aicapability.OpenAITextProbeVersion, binding.RequestKey, fact.PlatformVerification.ConnectionID, fact.ModelID).Scan(&taken).Error
			if err != nil {
				return err
			}
			if taken {
				return ErrOpenAIResponsesOriginalClaimed
			}
		}
		scoped := *r
		scoped.db = tx
		old, found, err := findOpenAITextProbe(tx, fact.TenantID, fact.InvocationID)
		if err != nil || found {
			if err == nil && (old.InputHash != fact.InputHash || old.PlatformVerification.Reference != fact.PlatformVerification.Reference) {
				return aicapability.ErrInvalidInvocationUsage
			}
			return err
		}
		evidence := fact.PlatformVerification.OpenAI
		if evidence.Purpose == aicapability.OpenAIFixedMiniDiagnosticPurpose {
			// The same payer transaction arbitrates both the stable business slot and
			// original-key reuse, even across two same-named connections or grant epochs.
			var existingKey bool
			err = tx.Raw(`SELECT EXISTS(SELECT 1 FROM ai_invocations
      WHERE shared_dispatch_account=? AND prompt_version IN (?,?)
      AND (official_tariff_json::jsonb #>> '{probe,openAI,mini,requestKey}')=?)`,
				aicapability.OpenAITextProbeAccount, aicapability.OpenAIFixedMiniDiagnosticVersion, aicapability.OpenAIFixedMiniResponsesVersion, evidence.Mini.RequestKey).Scan(&existingKey).Error
			if err != nil {
				return err
			}
			if existingKey {
				return ErrOpenAIFixedMiniRequestKey
			}
			if evidence.Mini.InputCount != 0 || evidence.Mini.CountFailure != "" {
				return aicapability.ErrSharedPlatformSendStopped
			}
			if policy.MiniReview == nil || policy.MiniWireApproved == nil ||
				!policy.MiniWireApproved(fact.PlatformVerification.ConnectionID, fact.PromptVersion, *evidence, fact.MaximumPromptTokens, fact.MaximumCompletionTokens) {
				return aicapability.ErrSharedPlatformSendStopped
			}
			rate, ok := policy.MiniReview(fact.InputHash, evidence.BoundsProofVersion, fact.MaximumPromptTokens, fact.MaximumCompletionTokens)
			if !ok || !evidence.Price.MatchesReviewed(rate) || policy.ValidFrom.Before(evidence.Price.ValidFrom) || policy.ValidUntil.After(evidence.Price.ValidUntil) ||
				evidence.Mini.Expires.After(rate.ValidUntil) || evidence.Mini.Expires.After(policy.ValidUntil) || !now.Before(evidence.Mini.Expires) {
				return aicapability.ErrSharedPlatformSendStopped
			}
		}
		if evidence.Purpose == "" {
			rate, proven := policy.Bounds.ReviewedRate(fact.ModelID, evidence.Price.ServiceTier, fact.InputHash, evidence.BoundsProofVersion, fact.MaximumPromptTokens, fact.MaximumCompletionTokens)
			if !proven || !evidence.Price.MatchesReviewed(rate) || policy.ValidFrom.Before(evidence.Price.ValidFrom) || policy.ValidUntil.After(evidence.Price.ValidUntil) {
				return aicapability.ErrSharedPlatformSendStopped
			}
		}
		if !policy.Active(now) || !evidence.Price.Active(now) {
			return ErrOpenAITextProbeBudget
		}
		if err = openAITextProbeBudget(tx, fact, policy); err != nil {
			return err
		}
		if !current(ctx) {
			return aicapability.ErrSharedPlatformSendStopped
		}
		ok, err := scoped.claimInvocation(ctx, fact)
		if err != nil || !ok {
			return err
		}
		update := tx.Model(&invocationRow{}).Where("invocation_id=? AND shared_dispatch_account IS NULL", fact.InvocationID).
			UpdateColumn(SharedDispatchAccountColumn, aicapability.OpenAITextProbeAccount)
		if update.Error != nil || update.RowsAffected != 1 {
			return aicapability.ErrSharedPlatformSendStopped
		}
		claimed = true
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return claimed && err == nil, err
}

func openAITextProbeBudget(tx *gorm.DB, fact aicapability.InvocationRecord, policy aicapability.OpenAITextProbeBudgetPolicy) error {
	const limit = 512
	rows, err := tx.Model(&invocationRow{}).Where("shared_dispatch_account=? AND (policy_version=? OR outcome=? OR error_code=?)",
		aicapability.OpenAITextProbeAccount, policy.GrantVersion, aicapability.InvocationDispatched, "probe_usage_bound_exceeded").
		Order("invocation_id").Limit(limit + 1).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	left := policy.LimitUSD
	for i := 0; rows.Next(); i++ {
		if i >= limit {
			return ErrOpenAITextProbeBudget
		}
		var row invocationRow
		if err := tx.ScanRows(rows, &row); err != nil {
			return err
		}
		f, err := invocationRecordFromRow(row)
		if err != nil || validateOpenAITextProbeUsage(f) != nil {
			return aicapability.ErrInvalidInvocationUsage
		}
		if f.Outcome == aicapability.InvocationDispatched || f.ErrorCode == "probe_usage_bound_exceeded" {
			return ErrOpenAITextProbePending
		}
		if f.PlatformVerification.OpenAI.GrantFingerprint != policy.GrantFingerprint ||
			(f.PlatformVerification.ConnectionID == fact.PlatformVerification.ConnectionID && f.ModelID == fact.ModelID) {
			return ErrOpenAITextProbeBudget
		}
		// Keep even known/rejected attempts charged against the conservative
		// test ceiling; this is not a claim about the supplier's actual bill.
		left -= f.PlatformVerification.OpenAI.WorstCaseUSDMicros
		if left < 0 {
			return ErrOpenAITextProbeBudget
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if left < fact.PlatformVerification.OpenAI.WorstCaseUSDMicros {
		return ErrOpenAITextProbeBudget
	}
	return nil
}
