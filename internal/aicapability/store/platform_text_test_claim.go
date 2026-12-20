package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func lockTextTest(tx *gorm.DB, fact ai.InvocationRecord) error {
	p := fact.PlatformVerification
	owner := credential.PlatformOwner
	if fact.Operation == ai.OperationOwnedTextVerification {
		owner = fact.TenantID
	}
	if err := authoritativeInvocationPrimary(tx); err != nil {
		return err
	}
	for _, lock := range []string{"model-shared-dispatch:" + p.Account, "channel-current:" + owner + ":" + p.ConnectionID} {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", lock).Error; err != nil {
			return err
		}
	}
	check, err := readInvocationBillingCheck(tx)
	if err != nil || check != InvocationPlatformVerificationBillingModeCheck {
		return ai.ErrSharedPlatformSendStopped
	}
	return nil
}

// ClaimTextTest elects one sender. The payer and channel locks end before
// the input count or generation request. A lost commit is never a permit.
func (r *GormInvocationRecorder) ClaimTextTest(ctx context.Context, fact ai.InvocationRecord, current func(context.Context) bool) (bool, error) {
	stop := ai.ErrSharedPlatformSendStopped
	p := fact.PlatformVerification
	if ctx == nil || r == nil || r.db == nil || !r.sharedPlatformDispatch || current == nil ||
		p == nil || p.TextTest == nil || p.TextTest.InputCount != 0 || p.Sent || fact.Outcome != ai.InvocationDispatched || validateTextTestUsage(fact) != nil {
		return false, stop
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var claimed bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockTextTest(tx, fact); err != nil {
			return err
		}
		scoped := *r
		scoped.db = tx
		var old ai.InvocationRecord
		var found bool
		var err error
		if fact.Operation == ai.OperationOwnedTextVerification {
			old, found, err = scoped.FindOwnedTextTest(ctx, fact.TenantID, fact.MemberID, fact.InvocationID)
		} else {
			old, found, err = scoped.FindPlatformVerificationInvocation(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, "")
		}
		if err != nil {
			return err
		}
		if found {
			if old.UserID != fact.UserID || old.InputHash != fact.InputHash || old.PlatformVerification.TextTest == nil ||
				old.PlatformVerification.Reference != p.Reference || old.PlatformVerification.ConnectionID != p.ConnectionID ||
				old.ProviderID != fact.ProviderID || old.ModelID != fact.ModelID || old.PlatformVerification.TextTest.Project != p.TextTest.Project ||
				old.PlatformVerification.TextTest.Ability != p.TextTest.Ability {
				return ai.ErrInvalidInvocationUsage
			}
			return nil
		}
		if !current(ctx) {
			return stop
		}
		var now time.Time
		if err := tx.Raw("SELECT clock_timestamp()").Scan(&now).Error; err != nil {
			return err
		}
		if now.IsZero() || !now.Before(p.TextTest.Expires) {
			return stop
		}
		if err := checkTextTestBudget(tx, fact, now); err != nil {
			return err
		}
		if !current(ctx) {
			return stop
		}
		ok, err := scoped.claimInvocation(ctx, fact)
		if err != nil || !ok {
			return err
		}
		marked := tx.Model(&invocationRow{}).Where("invocation_id=? AND shared_dispatch_account IS NULL", fact.InvocationID).
			UpdateColumn(SharedDispatchAccountColumn, p.Account)
		if marked.Error != nil || marked.RowsAffected != 1 {
			return stop
		}
		claimed = true
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return claimed && err == nil, err
}

// ErrTextTestCountRejected means the original claim matched, but its
// authorization expired or changed. The transaction did not request a
// commit. Only the original zero-count claim may be marked unsent.
var ErrTextTestCountRejected = errors.New("text test no longer authorized after input count")

// CommitTextTestCount advances the original OpenAI claim exactly once. A
// missing acknowledgement leaves the payer blocked, never cleared to resend.
func (r *GormInvocationRecorder) CommitTextTestCount(ctx context.Context, fact ai.InvocationRecord, n int64, current func(context.Context) bool) error {
	p := fact.PlatformVerification
	if r == nil || r.db == nil || !r.sharedPlatformDispatch || ctx == nil || current == nil ||
		fact.ProviderID != "openai" || fact.Outcome != ai.InvocationDispatched || p == nil || p.TextTest == nil || p.TextTest.ImageTest() ||
		p.Sent || p.TextTest.InputCount != 0 || n < 1 || n > fact.MaximumPromptTokens || validateTextTestUsage(fact) != nil {
		return ai.ErrSharedPlatformSendStopped
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockTextTest(tx, fact); err != nil {
			return err
		}
		if err := commitTextTestCountRow(tx, fact, n); err != nil {
			return err
		}
		var now time.Time
		if tx.Raw("SELECT clock_timestamp()").Scan(&now).Error != nil || now.IsZero() {
			return ai.ErrSharedPlatformSendStopped
		}
		if !now.Before(p.TextTest.Expires) || !current(ctx) {
			return ErrTextTestCountRejected
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

func commitTextTestCountRow(tx *gorm.DB, fact ai.InvocationRecord, n int64) error {
	prior := invocationRowFromRecord(fact)
	probe := *fact.PlatformVerification
	evidence := *probe.TextTest
	evidence.InputCount = n
	probe.TextTest = &evidence
	fact.PlatformVerification = &probe
	next := invocationRowFromRecord(fact)
	// Lock and compare the entire original invocation, including its operator,
	// wire, prices and offer. A concurrent no-send terminal wins or loses here.
	var row invocationRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("invocation_id=? AND shared_dispatch_account=? AND shared_usage_observed_at IS NULL", fact.InvocationID, probe.Account).
		Take(&row).Error
	if err != nil || !sameImmutableInvocationFact(prior, row) {
		return ai.ErrSharedPlatformSendStopped
	}
	result := tx.Model(&invocationRow{}).Where("invocation_id=? AND outcome=? AND official_tariff_json=?", fact.InvocationID, ai.InvocationDispatched, prior.OfficialTariffJSON).
		UpdateColumn("official_tariff_json", next.OfficialTariffJSON)
	if result.Error != nil || result.RowsAffected != 1 {
		return ai.ErrSharedPlatformSendStopped
	}
	return nil
}

// OpenAIImageTestStopped reads the original overrun fact across all models,
// abilities and key revisions of the same registered account. A platform
// operator's tenant is not the owner of the platform credential.
func (r *GormInvocationRecorder) OpenAIImageTestStopped(ctx context.Context, owner, connection string) (bool, error) {
	if r == nil || r.db == nil || ctx == nil || !credential.ValidID(owner) || !credential.IsRegisteredConnection(connection) {
		return false, ai.ErrInvalidInvocationUsage
	}
	return imageTestStopped(r.db.WithContext(ctx), owner, connection)
}

func imageTestStopped(db *gorm.DB, owner, connection string) (bool, error) {
	query := db.Model(&invocationRow{}).Where("error_code=?", ai.OpenAIImageTestOverrun)
	if owner == credential.PlatformOwner {
		query = query.Where("billing_mode=? AND operation=?", ai.ModelPlatformVerification, ai.OperationPlatformModelVerification)
	} else {
		query = query.Where("tenant_id=? AND billing_mode=? AND operation=?", owner, ai.ModelUsageOnly, ai.OperationOwnedTextVerification)
	}
	if db.Dialector.Name() == "sqlite" {
		query = query.Where("json_extract(official_tariff_json, '$.probe.connectionId') = ?", connection)
	} else {
		query = query.Where("official_tariff_json::jsonb #>> '{probe,connectionId}' = ?", connection)
	}
	var hit []string
	err := query.Limit(1).Pluck("invocation_id", &hit).Error
	return len(hit) != 0, err
}

// NewTextTestAfter is the earliest time a *new* manual test can be
// considered. Only a synchronous response with a provider request digest
// closes the sending phase. Neither its cost nor its result is resolved.
// The quote deadline bounds the original send. Hold the whole payer window
// for another minute. ClaimTextTest still checks the ledger under its lock.
func NewTextTestAfter(f ai.InvocationRecord) *time.Time {
	if f.Outcome != ai.InvocationDispatched || f.ProviderID != "openai" || f.ErrorCode != "probe_usage_unverified" ||
		f.ProviderRequestID == "" || validateTextTestUsage(f) != nil {
		return nil
	}
	p := f.PlatformVerification
	if !p.Sent || p.TextTest.Ability != "" || p.TextTest.InputCount <= 0 {
		return nil
	}
	after := p.TextTest.Expires.UTC().Add(time.Minute)
	return &after
}

func checkTextTestBudget(tx *gorm.DB, fact ai.InvocationRecord, now time.Time) error {
	p := fact.PlatformVerification
	if (fact.ProviderID == "openai" || ai.PresetImageProvider(fact.ProviderID)) && p.TextTest.ImageTest() {
		owner := credential.PlatformOwner
		if p.TextTest.Owned != nil {
			owner = fact.TenantID
		}
		if stopped, err := imageTestStopped(tx, owner, p.ConnectionID); err != nil || stopped {
			return ai.ErrSharedPlatformSendStopped
		}
	}
	// Older Beijing probes may have an individually named payer. Do not
	// lose an unresolved supplier call when enabling protocol-based tests.
	payer := tx.Model(&invocationRow{}).Where("shared_dispatch_account=?", p.Account)
	if fact.ProviderID == "bailian" && fact.BillingMode == ai.ModelPlatformVerification {
		payer = tx.Model(&invocationRow{}).Where("(shared_dispatch_account=? OR (billing_mode=? AND provider_id=?))", p.Account, ai.ModelPlatformVerification, "bailian")
	}
	const limit = 10_000
	rows, err := payer.Select("*, settlement_due_at IS NOT NULL AS pending, shared_usage_observed_at IS NOT NULL AS observed").Where("(outcome=? OR error_code=? OR settlement_due_at IS NOT NULL OR shared_usage_observed_at>=?)",
		ai.InvocationDispatched, "probe_usage_bound_exceeded", now.Add(-time.Minute)).Limit(limit + 1).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	left := ai.TestAbilityLimit(fact.ProviderID, "", p.TextTest.Ability)
	for i := 0; rows.Next(); i++ {
		if i >= limit {
			return ErrOpenAITextProbeBudget
		}
		var current struct {
			Row      invocationRow `gorm:"embedded"`
			Pending  bool
			Observed bool
		}
		if err := tx.ScanRows(rows, &current); err != nil {
			return err
		}
		row := current.Row
		if current.Pending || row.ErrorCode == "probe_usage_bound_exceeded" {
			return ai.ErrPlatformVerificationPayerBusy
		}
		old, err := validateModelFact(row)
		if err != nil || old.PlatformVerification == nil || old.Currency != fact.Currency ||
			fact.Operation == ai.OperationOwnedTextVerification && (old.Operation != fact.Operation || old.ProviderID != fact.ProviderID || old.TenantID != fact.TenantID || old.PlatformVerification.Account != p.Account) {
			return ai.ErrPlatformVerificationPayerBusy
		}
		if old.Outcome == ai.InvocationDispatched {
			after := NewTextTestAfter(old)
			if current.Observed || after == nil || now.Before(*after) || old.Operation != fact.Operation || old.ProviderID != fact.ProviderID ||
				old.BillingMode != fact.BillingMode || old.PlatformVerification.Account != p.Account {
				return ai.ErrPlatformVerificationPayerBusy
			}
			// Do not write a terminal result. A later confirmed charge must still
			// enter its own observed-usage window.
			continue
		}
		if !old.UsageKnown {
			return ai.ErrPlatformVerificationPayerBusy
		}
		// Split text/vision and generation/editing only after validation.
		previous := old.PlatformVerification.TextTest
		if previous.ImageTest() != p.TextTest.ImageTest() {
			continue
		}
		switch {
		case old.PlatformVerification.TextTest != nil:
			cost, ok := ai.TestReceiptCost(old)
			if !ok {
				return ai.ErrInvalidInvocationUsage
			}
			left -= cost
		case old.PlatformVerification.OpenAI != nil:
			left -= old.PlatformVerification.OpenAI.WorstCaseUSDMicros
		default:
			// A previous Beijing probe charged under its own tariff. Wait for the
			// window to end if the original currency cost cannot be reconstructed.
			return ErrOpenAITextProbeBudget
		}
		if left < p.TextTest.WorstMicros {
			return ErrOpenAITextProbeBudget
		}
	}
	return rows.Err()
}
