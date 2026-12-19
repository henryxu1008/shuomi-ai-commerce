package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"gorm.io/gorm"
)

func validFixedMiniCount(q *aicapability.OpenAITextProbeEvidence, version string, sent bool) bool {
	m := q.Mini
	if !fixedMiniPriceFenceReceiptValid(m.PriceFenceVersion, version) {
		return false
	}
	if m.PriceFenceVersion == "" {
		return m.InputCount == 0 && m.CountFailure == ""
	}
	if q.WorstCaseUSDMicros != 240 || q.Price.InputUSDMicros != 750000 || q.Price.OutputUSDMicros != 4500000 {
		return false
	}
	if m.CountFailure == "" {
		return m.InputCount >= 0 && m.InputCount <= 128 && (!sent || m.InputCount > 0)
	}
	switch m.CountFailure {
	case "input-count-failed", "input-count-rejected", "input-count-unknown", "input-count-exceeded", "input-count-authentication", "input-count-permission", "input-count-model-unavailable", "input-count-rate-limit":
		return !sent && m.InputCount == 0
	}
	return false
}

// CommitFixedMiniCount changes the original, previously claimed row once.
// A lost commit acknowledgement never grants permission to send. The exact
// original JSON contains the account, wire, operator, expiry, price and UUID.
func (r *GormInvocationRecorder) CommitFixedMiniCount(ctx context.Context, fact aicapability.InvocationRecord, policy aicapability.OpenAITextProbeBudgetPolicy, n int64, failure string, current func(context.Context) bool) error {
	stopped := aicapability.ErrSharedPlatformSendStopped
	if r == nil || !r.sharedPlatformDispatch || ctx == nil || current == nil || !validOpenAITextProbeIdentity(fact) || fact.PlatformVerification.Sent ||
		fact.Outcome != aicapability.InvocationDispatched || policy.FixedMiniPriceFenceV2 == nil || !fixedMiniPriceFencePolicy(fact, policy) {
		return stopped
	}
	q := fact.PlatformVerification.OpenAI
	if q.Mini.InputCount != 0 || q.Mini.CountFailure != "" || q.GrantFingerprint != policy.GrantFingerprint || q.GrantVersion != policy.GrantVersion || n == 0 && failure == "" {
		return stopped
	}
	before := invocationRowFromRecord(fact).OfficialTariffJSON
	m := *q.Mini
	m.InputCount, m.CountFailure = n, failure
	evidence := *q
	evidence.Mini = &m
	probe := *fact.PlatformVerification
	probe.OpenAI = &evidence
	fact.PlatformVerification = &probe
	if !validOpenAITextProbeIdentity(fact) {
		return stopped
	}
	after := invocationRowFromRecord(fact).OfficialTariffJSON
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		if failure == "" {
			for _, lock := range []string{"model-shared-dispatch:" + aicapability.OpenAITextProbeAccount, "channel-current:" + credential.PlatformOwner + ":" + probe.ConnectionID} {
				if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", lock).Error; err != nil {
					return err
				}
			}
			if err := claimOpenAIProbePriceHead(ctx, tx, q.PriceHead, policy); err != nil {
				return err
			}
			var now time.Time
			if tx.Raw("SELECT clock_timestamp()").Scan(&now).Error != nil || !now.Before(m.Expires) || !policy.Active(now) || !q.Price.Active(now) || !current(ctx) {
				return stopped
			}
		}
		result := tx.Exec(`UPDATE public.ai_invocations SET official_tariff_json=?
 WHERE invocation_id=? AND tenant_id=? AND user_id=? AND member_id=? AND billing_mode=? AND shared_dispatch_account=?
 AND shared_usage_observed_at IS NULL AND outcome=? AND official_tariff_json=?`, after, fact.InvocationID, fact.TenantID, fact.UserID, fact.MemberID,
			aicapability.ModelPlatformVerification, aicapability.OpenAITextProbeAccount, aicapability.InvocationDispatched, before)
		if result.Error != nil || result.RowsAffected != 1 {
			return stopped
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}
