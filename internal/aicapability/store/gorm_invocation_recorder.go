// Package store provides private persistence adapters for AI capability data.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GormInvocationRecorder persists non-sensitive invocation metadata.
// It deliberately has no retry policy: callers decide whether recorder failures
// should affect their request path.
type GormInvocationRecorder struct {
	db                     *gorm.DB
	usageSettler           aicapability.InvocationUsageSettler
	directSettlement       bool
	sharedPlatformDispatch bool
}

func (r *GormInvocationRecorder) ClaimInvocation(ctx context.Context, record aicapability.InvocationRecord) (bool, error) {
	if record.IsDirectStoreRouteDecision() || record.BillingMode == aicapability.ModelPlatformVerification || record.Operation == aicapability.OperationOwnedTextVerification {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	if record.Operation == aicapability.OperationCommerceGoalDecision {
		return false, aicapability.ErrInvalidInvocationUsage
	}
	return r.claimInvocation(ctx, record)
}

func (r *GormInvocationRecorder) claimInvocation(ctx context.Context, record aicapability.InvocationRecord) (bool, error) {
	return r.claimWithPrivateGrant(ctx, record, nil)
}
func (r *GormInvocationRecorder) claimWithPrivateGrant(ctx context.Context, record aicapability.InvocationRecord, grant *aicapability.InvocationTaskBudget) (bool, error) {
	if (record.Operation == aicapability.OperationCommerceGoalDecision) != (grant != nil) || grant != nil && !grant.ValidForCommerceGoal(record) {
		return false, aicapability.ErrInvalidInvocationUsage
	}

	if r == nil || r.db == nil {
		return false, fmt.Errorf("ai invocation recorder database is nil")
	}
	for _, value := range []string{record.InvocationID, record.TenantID, record.UserID, record.MemberID, record.InputHash, string(record.Operation)} {
		if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
			return false, fmt.Errorf("invalid dispatch identity")
		}
	}
	if record.SettlementVersion != "" && !r.directSettlement {
		return false, fmt.Errorf("direct model settlement is unavailable")
	}
	if !validPricedTextOperationIdentity(record) {
		return false, fmt.Errorf("invalid dispatch operation identity")
	}
	if record.PlatformVerification != nil && record.PlatformVerification.Sent {
		return false, aicapability.ErrInvalidInvocationUsage
	}
	if record.Outcome != aicapability.InvocationDispatched || record.StartedAt.IsZero() || !record.FinishedAt.IsZero() || record.UsageKnown || record.BillableUsage != nil || record.PromptTokens != 0 || record.CompletionTokens != 0 || record.TotalTokens != 0 || record.ImageCount != 0 || record.EstimatedCostKnown || record.EstimatedCostMicros != 0 {
		return false, fmt.Errorf("invalid initial dispatch fact")
	}
	if err := validateUsage(record); err != nil {
		return false, err
	}
	row := invocationRowFromRecord(record)
	publicRow := row
	if grant != nil {
		raw, err := json.Marshal(commerceTaskPricing{Version: commerceTaskPriceVersion, Tariff: record.OfficialTariff, Budget: *grant, ReserveBeforeSend: record.ReserveBeforeSend})
		if err != nil {
			return false, err
		}
		row.OfficialTariffJSON = string(raw)
	}
	insert := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "invocation_id"}}, DoNothing: true}).Create(&row)
	if insert.Error != nil {
		return false, insert.Error
	}
	if insert.RowsAffected == 1 {
		return true, nil
	}
	existing, found, err := r.findInvocation(ctx, record.TenantID, record.MemberID, record.InvocationID, record.InputHash, record.BillingMode == aicapability.ModelPlatformVerification)
	if err != nil {
		return false, err
	}
	if !found || existing.UserID != record.UserID || existing.AgentRunID != record.AgentRunID || existing.Operation != record.Operation {
		return false, fmt.Errorf("ai invocation identity conflict")
	}
	if (existing.BillingMode != "" || record.BillingMode != "" || existing.OfficialTariff.Valid() || record.OfficialTariff.Valid()) && !samePointDispatchMetadata(invocationRowFromRecord(existing), publicRow) {
		return false, fmt.Errorf("ai invocation frozen charge identity conflict")
	}
	return false, nil
}

// SetUsageSettler attaches the commercial accounting adapter. It is kept as
// an explicit composition seam because invocation observation and commercial
// accounting may use different database pools.
func (r *GormInvocationRecorder) SetUsageSettler(settler aicapability.InvocationUsageSettler) {
	if r != nil {
		r.usageSettler = settler
	}
}

func (r *GormInvocationRecorder) AuthorizeEstimatedTextSend(ctx context.Context, record aicapability.InvocationRecord) error {
	authorizer, ok := r.usageSettler.(aicapability.EstimatedTextSendAuthorizer)
	if !ok {
		return fmt.Errorf("estimated text send authority is unavailable")
	}
	return authorizer.AuthorizeEstimatedTextSend(ctx, record)
}

func (r *GormInvocationRecorder) ReserveAIInvocationUsage(ctx context.Context, tenantID, memberID, invocationID string, maximumTokens int64, occurredAt time.Time) error {
	reservation, ok := r.usageSettler.(aicapability.InvocationUsageReservation)
	if !ok {
		return fmt.Errorf("ai invocation usage reservation is unavailable")
	}
	return reservation.ReserveAIInvocationUsage(ctx, tenantID, memberID, invocationID, maximumTokens, occurredAt)
}

func (r *GormInvocationRecorder) ReleaseAIInvocationUsage(ctx context.Context, tenantID, invocationID string) error {
	reservation, ok := r.usageSettler.(aicapability.InvocationUsageReservation)
	if !ok {
		return fmt.Errorf("ai invocation usage reservation is unavailable")
	}
	return reservation.ReleaseAIInvocationUsage(ctx, tenantID, invocationID)
}

func (r *GormInvocationRecorder) FindInvocation(ctx context.Context, tenantID, memberID, invocationID, inputHash string) (aicapability.InvocationRecord, bool, error) {
	return r.findInvocation(ctx, tenantID, memberID, invocationID, inputHash, false)
}

func (r *GormInvocationRecorder) findInvocation(ctx context.Context, tenantID, memberID, invocationID, inputHash string, platformProbe bool) (aicapability.InvocationRecord, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(tenantID) == "" || strings.TrimSpace(memberID) == "" || strings.TrimSpace(invocationID) == "" {
		return aicapability.InvocationRecord{}, false, fmt.Errorf("ai invocation lookup input is invalid")
	}
	var row invocationRow
	query := r.db.WithContext(ctx).Where("invocation_id = ? AND tenant_id = ? AND member_id = ?", invocationID, tenantID, memberID)
	if platformProbe {
		query = query.Where("billing_mode = ?", aicapability.ModelPlatformVerification)
	} else {
		query = query.Where("operation IS DISTINCT FROM ? AND operation IS DISTINCT FROM ?", aicapability.OperationPlatformModelVerification, aicapability.OperationOwnedTextVerification)
	}
	if err := query.Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return aicapability.InvocationRecord{}, false, nil
		}
		return aicapability.InvocationRecord{}, false, err
	}
	if inputHash != "" && row.InputHash != strings.TrimSpace(inputHash) {
		return aicapability.InvocationRecord{}, false, fmt.Errorf("ai invocation identity conflict")
	}
	fact, err := invocationRecordFromRow(row)
	if err != nil {
		return aicapability.InvocationRecord{}, false, err
	}
	return fact, true, nil
}

// ResolveDispatchedInvocation closes the only safe recovery gap after a
// provider call has crossed the durable dispatch boundary but its response
// was lost. Resolution is explicit and terminal: a confirmed failure releases
// the reservation, while a confirmed success must carry provider-observed
// token usage and is settled through the commercial owner. It never calls a
// provider and is idempotent for the same terminal fact.
func (r *GormInvocationRecorder) ResolveDispatchedInvocation(ctx context.Context, record aicapability.InvocationRecord) error {
	if record.ErrorCode == aicapability.SkillAuthoringOpenAIParameterRejectedV1 || record.ErrorCode == aicapability.ChatIntentOpenAIParameterRejectedV1 {
		return aicapability.ErrProviderRejectionProof
	}
	if retiredModelReviewIdentity(string(record.Capability), string(record.Operation)) {
		return fmt.Errorf("retired model review fact")
	}
	if record.TextEstimate != (aicapability.TextEstimate{}) && record.BillingMode != aicapability.ModelPlatformPoints {
		return fmt.Errorf("estimated text settlement requires platform points")
	}
	if r == nil || r.db == nil {
		return fmt.Errorf("ai invocation recorder database is nil")
	}
	if strings.TrimSpace(record.InvocationID) == "" || strings.TrimSpace(record.TenantID) == "" || strings.TrimSpace(record.MemberID) == "" {
		return fmt.Errorf("ai invocation recovery identity is required")
	}
	if record.Outcome != aicapability.InvocationSucceeded && record.Outcome != aicapability.InvocationFailed && record.Outcome != aicapability.InvocationUsageObservedFailed {
		return fmt.Errorf("ai invocation recovery outcome must be terminal")
	}
	if record.FinishedAt.IsZero() {
		return fmt.Errorf("ai invocation recovery finished_at is required")
	}
	if record.BillingMode != aicapability.ModelUsageOnly && (record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed) && (!record.UsageKnown || record.TotalTokens <= 0 && !record.HasBillableZeroUsage() || record.PromptTokens < 0 || record.CompletionTokens < 0 || record.PromptTokens+record.CompletionTokens != record.TotalTokens) {
		return fmt.Errorf("successful or observed-failed ai invocation recovery requires observed token usage")
	}
	existing, found, err := r.FindInvocation(ctx, record.TenantID, record.MemberID, record.InvocationID, record.InputHash)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("ai invocation recovery requires a durable dispatched record")
	}
	if existing.Outcome != aicapability.InvocationDispatched && existing.Outcome != record.Outcome {
		return fmt.Errorf("ai invocation recovery outcome conflict")
	}
	if record.Outcome == aicapability.InvocationUsageObservedFailed && !aicapability.SupportsObservedUsageFailure(existing.Operation) {
		return fmt.Errorf("observed-failed ai invocation operation is unsupported")
	}
	if existing.BillingMode == aicapability.ModelUsageOnly {
		return r.RecordInvocation(ctx, record)
	}
	if existing.Outcome != aicapability.InvocationDispatched && existing.SettlementVersion == "" {
		if existing.ProviderRejectionProof != nil || record.ProviderRejectionProof != nil {
			if !sameImmutableInvocationFact(invocationRowFromRecord(existing), invocationRowFromRecord(record)) {
				return fmt.Errorf("ai invocation recovery proof conflict")
			}
		}
		// Re-run only the durable commercial settlement/release for the
		// already-recorded terminal fact. Never ask the provider again.
		return r.RecordInvocation(ctx, existing)
	}
	if existing.OfficialTariff.Valid() && (existing.Outcome == aicapability.InvocationDispatched || existing.SettlementVersion == aicapability.InvocationDirectSettlementV1) {
		resolved := existing
		resolved.ProviderRejectionProof = record.ProviderRejectionProof
		resolved.Outcome, resolved.FinishedAt = record.Outcome, record.FinishedAt
		resolved.UsageKnown, resolved.EstimatedCostKnown, resolved.EstimatedCostMicros = record.UsageKnown, record.EstimatedCostKnown, record.EstimatedCostMicros
		resolved.PromptTokens, resolved.CompletionTokens, resolved.TotalTokens = record.PromptTokens, record.CompletionTokens, record.TotalTokens
		resolved.BillableUsage = nil
		if record.BillableUsage != nil {
			usage := *record.BillableUsage
			resolved.BillableUsage = &usage
		}
		resolved.ErrorCategory, resolved.ErrorCode, resolved.OutputHash, resolved.ProviderRequestID = record.ErrorCategory, record.ErrorCode, record.OutputHash, record.ProviderRequestID
		return r.RecordInvocation(ctx, resolved)
	}
	if existing.Outcome == aicapability.InvocationDispatched {
		// Preserve the original dispatch identity and metadata while applying
		// only the terminal, operator-observed result.
		if record.Outcome == aicapability.InvocationUsageObservedFailed {
			resolved := existing
			resolved.Outcome, resolved.FinishedAt = record.Outcome, record.FinishedAt
			resolved.UsageKnown = record.UsageKnown
			resolved.PromptTokens, resolved.CompletionTokens, resolved.TotalTokens = record.PromptTokens, record.CompletionTokens, record.TotalTokens
			if record.BillableUsage != nil {
				usage := *record.BillableUsage
				resolved.BillableUsage = &usage
			}
			resolved.ErrorCategory, resolved.ErrorCode = record.ErrorCategory, record.ErrorCode
			return r.RecordInvocation(ctx, resolved)
		}
		record.AgentRunID = existing.AgentRunID
		record.UserID = existing.UserID
		record.BusinessTaskID = existing.BusinessTaskID
		record.StartedAt = existing.StartedAt
		record.Capability = existing.Capability
		record.Operation = existing.Operation
		record.ProviderID = existing.ProviderID
		record.ModelID = existing.ModelID
		record.InputHash = existing.InputHash
	}
	return r.RecordInvocation(ctx, record)
}

// NewGormInvocationRecorder creates a recorder backed by db.
func NewGormInvocationRecorder(db *gorm.DB) *GormInvocationRecorder {
	return &GormInvocationRecorder{db: db}
}

// AutoMigrateInvocationLedger installs a fresh ledger or verifies the current
// exact column contract. It never upgrades or reinterprets an existing ledger.
func AutoMigrateInvocationLedger(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("ai invocation ledger database is nil")
	}
	if db.Migrator().HasTable(&invocationRow{}) {
		return VerifyModelPointInvocationSchema(context.Background(), db)
	}
	return db.AutoMigrate(&invocationRow{})
}

// RecordInvocation stores safe operational metadata only. It never accepts or
// creates columns for prompts, responses, credentials, cookies, or image bytes.
func (r *GormInvocationRecorder) RecordInvocation(ctx context.Context, record aicapability.InvocationRecord) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("ai invocation recorder database is nil")
	}
	if db := r.InvocationTerminalDB(ctx, record.TenantID, record.InvocationID, r.db); db != r.db {
		bound := *r
		bound.db = db
		r = &bound
	}
	if record.SettlementVersion != "" && !r.directSettlement {
		return fmt.Errorf("direct model settlement is unavailable")
	}
	if strings.TrimSpace(record.InvocationID) == "" {
		return fmt.Errorf("invocation_id is required")
	}
	if err := validateUsage(record); err != nil {
		return err
	}
	if record.ProviderRejectionProof != nil {
		verifier, ok := r.usageSettler.(aicapability.ProviderRejectionReservationVerifier)
		if !ok {
			return aicapability.ErrProviderRejectionProof
		}
		if err := verifier.VerifyProviderRejectionReservation(ctx, record); err != nil {
			return err
		}
	}

	row := invocationRowFromRecord(record)
	var existing invocationRow
	var dueAt *time.Time
	lookupErr := r.db.WithContext(ctx).Where("invocation_id = ?", record.InvocationID).Take(&existing).Error
	if errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		if record.IsDirectStoreRouteDecision() || record.BillingMode == aicapability.ModelPlatformVerification || record.Operation == aicapability.OperationOwnedTextVerification || record.Operation == aicapability.OperationCommerceGoalDecision {
			return fmt.Errorf("invocation requires the original shared dispatch claim")
		}
		if (record.OfficialTariff.Valid() || record.BillingMode != "") && record.Outcome != aicapability.InvocationDispatched {
			return fmt.Errorf("priced invocation requires a durable dispatch fact")
		}
		if record.Outcome == aicapability.InvocationUsageObservedFailed {
			return fmt.Errorf("observed-failed invocation requires a durable dispatched invocation")
		}
		if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
			return err
		}
	} else if lookupErr != nil {
		return lookupErr
	} else {
		if err := validateCurrentInvocationRow(existing); err != nil {
			return err
		}
		if existing.TenantID != strings.TrimSpace(record.TenantID) || existing.UserID != strings.TrimSpace(record.UserID) || existing.MemberID != strings.TrimSpace(record.MemberID) || existing.InputHash != strings.TrimSpace(record.InputHash) {
			return fmt.Errorf("ai invocation identity conflict")
		}
		if record.Outcome == aicapability.InvocationUsageObservedFailed && existing.Operation != row.Operation {
			return fmt.Errorf("ai invocation identity conflict")
		}
		if record.Operation == aicapability.OperationCommerceGoalDecision {
			orig, err := invocationRecordFromRow(existing)
			if err != nil || orig.Operation != record.Operation || !samePointDispatchMetadata(invocationRowFromRecord(orig), row) {
				return aicapability.ErrInvalidInvocationUsage
			}
			row.OfficialTariffJSON = existing.OfficialTariffJSON
		}
		if (existing.BillingMode != nil || row.BillingMode != nil) && !samePointDispatchMetadata(existing, row) {
			return fmt.Errorf("ai invocation frozen billing identity conflict")
		}
		if p := record.ProviderRejectionProof; p != nil && p.Version == aicapability.BailianPublicVisionRejectionProofV1 &&
			existing.Outcome == string(aicapability.InvocationDispatched) {
			dispatched, err := invocationRecordFromRow(existing)
			if err != nil || !aicapability.CanRecoverBailianProductImageRejection(dispatched) || dispatched.ProviderRequestID != record.ProviderRequestID {
				return aicapability.ErrProviderRejectionProof
			}
		}
		if existing.Outcome == string(aicapability.InvocationSucceeded) && record.Outcome == aicapability.InvocationDispatched {
			return nil
		}
		if existing.Outcome != string(aicapability.InvocationDispatched) && existing.Outcome != strings.TrimSpace(string(record.Outcome)) {
			return fmt.Errorf("ai invocation outcome conflict")
		}
		if existing.Outcome != string(aicapability.InvocationDispatched) {
			if !sameImmutableInvocationFact(existing, row) {
				return fmt.Errorf("ai invocation identity conflict")
			}
			// The already persisted terminal fact is authoritative. A replay may
			// retry commercial settlement, but may never overwrite observed usage.
			current, err := invocationRecordFromRow(existing)
			if err != nil {
				return err
			}
			record = current
			if record.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
				dueAt, err = r.directSettlementDueAt(ctx, record)
				if err != nil {
					return err
				}
			}
		} else {
			if existing.OfficialTariffJSON != "" && existing.OfficialTariffJSON != "null" && !samePointDispatchMetadata(existing, row) {
				return fmt.Errorf("ai invocation frozen charge identity conflict")
			}
			if record.SettlementVersion == aicapability.InvocationDirectSettlementV1 && record.UsageKnown &&
				(record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed) {
				at := record.FinishedAt.UTC().Truncate(time.Microsecond)
				dueAt = &at
			}
			updated, err := r.commitInvocationTerminal(ctx, row, dueAt, existing.OfficialTariffJSON)
			if err != nil {
				return err
			}
			if !updated {
				var winner invocationRow
				if err := r.db.WithContext(ctx).Where("invocation_id = ?", row.InvocationID).Take(&winner).Error; err != nil {
					return err
				}
				if err := validateCurrentInvocationRow(winner); err != nil {
					return err
				}
				if !sameImmutableInvocationFact(winner, row) {
					return fmt.Errorf("ai invocation terminal identity conflict")
				}
				current, err := invocationRecordFromRow(winner)
				if err != nil {
					return err
				}
				record = current
				if record.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
					dueAt, err = r.directSettlementDueAt(ctx, record)
					if err != nil {
						return err
					}
				}
			}

		}
	}
	if record.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
		if record.ReserveBeforeSend && record.NotSent() {
			return r.ReleaseAIInvocationUsage(ctx, record.TenantID, record.InvocationID)
		}
		if dueAt == nil || r.usageSettler == nil {
			return nil
		}
		confirmer, ok := r.usageSettler.(directModelReceiptVerifier)
		if !ok {
			return fmt.Errorf("direct model settlement receipt verifier is unavailable")
		}
		if err := aicapability.SettleSuccessfulInvocation(ctx, record, r.usageSettler); err != nil {
			return err
		}
		if err := confirmer.ConfirmDirectModelSettlement(ctx, record.TenantID, record.InvocationID); err != nil {
			return err
		}
		return r.AcknowledgeModelSettlement(ctx, aicapability.DueModelSettlement{TenantID: record.TenantID, InvocationID: record.InvocationID, DueAt: *dueAt})
	}
	if record.BillingMode != aicapability.ModelUsageOnly && record.BillingMode != aicapability.ModelPlatformVerification && r.usageSettler != nil {
		if err := aicapability.SettleSuccessfulInvocation(ctx, record, r.usageSettler); err != nil {
			return err
		}
		// An unknown-usage success retains the pre-dispatch reservation. Releasing
		// it would let repeated successful calls bypass the member and enterprise
		// token limits before the usage fact can be reconciled.
		if record.Outcome != aicapability.InvocationSucceeded && record.Outcome != aicapability.InvocationDispatched && record.Outcome != aicapability.InvocationUsageObservedFailed && record.ProviderRejectionProof == nil &&
			!record.IsWorkbenchOpenAIParameterRejection() {
			if reservation, ok := r.usageSettler.(aicapability.InvocationUsageReservation); ok {
				return reservation.ReleaseAIInvocationUsage(ctx, record.TenantID, record.InvocationID)
			}
		}
	}
	return nil
}

func sameImmutableInvocationFact(existing, replay invocationRow) bool {
	normalize := func(row invocationRow) invocationRow {
		row.StartedAt = row.StartedAt.UTC().Truncate(time.Microsecond)
		row.FinishedAt = row.FinishedAt.UTC().Truncate(time.Microsecond)
		return row
	}
	return reflect.DeepEqual(normalize(existing), normalize(replay))
}

func samePointDispatchMetadata(original, proposed invocationRow) bool {
	if verificationRow(original) {
		initial, firstOK := decodePlatformVerificationPricing([]byte(original.OfficialTariffJSON))
		observed, secondOK := decodePlatformVerificationPricing([]byte(proposed.OfficialTariffJSON))
		if !firstOK || !secondOK {
			return false
		}
		observed.Probe.Sent, observed.Probe.Passed = initial.Probe.Sent, initial.Probe.Passed
		// InputCount can only change through CommitTextTestCount. A sent
		// receipt cannot be rewritten into a different refusal or window.
		if a, b := initial.Probe.TextTest, observed.Probe.TextTest; a != nil && b != nil {
			if original.Outcome == string(aicapability.InvocationDispatched) {
				if initial.Probe.Sent && !validSentProbeUpdate(a, original, proposed) {
					return false
				}
				// Only the first observation can attach response evidence.
				// A later priced observation replaces the pending receipt.
				if !initial.Probe.Sent || proposed.UsageKnown {
					b.ReturnedAt, b.ResponseStatus = a.ReturnedAt, a.ResponseStatus
				}
				b.ReplyOK, b.CachedTokens = a.ReplyOK, a.CachedTokens
			}
		}
		if !reflect.DeepEqual(initial, observed) {
			return false
		}
		proposed.OfficialTariffJSON = original.OfficialTariffJSON
	}
	proposed.ProviderRejectionProofJSON = original.ProviderRejectionProofJSON
	proposed.BillableUsageJSON = original.BillableUsageJSON
	proposed.FinishedAt = original.FinishedAt
	proposed.LatencyMilliseconds = original.LatencyMilliseconds
	proposed.PromptTokens, proposed.CompletionTokens, proposed.TotalTokens = original.PromptTokens, original.CompletionTokens, original.TotalTokens
	proposed.ImageCount = original.ImageCount
	proposed.EstimatedCostMicros, proposed.EstimatedCostKnown, proposed.UsageKnown = original.EstimatedCostMicros, original.EstimatedCostKnown, original.UsageKnown
	proposed.Outcome, proposed.ErrorCategory, proposed.ErrorCode = original.Outcome, original.ErrorCategory, original.ErrorCode
	proposed.RouteErrorCategory = original.RouteErrorCategory
	proposed.ProviderRequestID, proposed.UpstreamJobID, proposed.OutputHash = original.ProviderRequestID, original.UpstreamJobID, original.OutputHash
	return sameImmutableInvocationFact(original, proposed)
}

func validateUsage(record aicapability.InvocationRecord) error {
	if record.ReserveBeforeSend {
		if _, err := record.ReservedDispatchMicropoints(); err != nil {
			return err
		}
	}
	if record.Operation == aicapability.OperationCommerceGoalDecision {
		if !record.ValidCommerceGoalBinding() {
			return aicapability.ErrInvalidInvocationUsage
		}
		switch {
		case record.Outcome == aicapability.InvocationDispatched:
		case record.NotSent():
			if record.UsageKnown != (record.BillingMode == aicapability.ModelPlatformPoints) || record.FinishedAt.Before(record.StartedAt) ||
				record.ProviderRequestID != "" || record.UpstreamJobID != "" || record.OutputHash != "" || record.BillableUsage != nil ||
				record.PromptTokens != 0 || record.CompletionTokens != 0 || record.TotalTokens != 0 {
				return aicapability.ErrInvalidInvocationUsage
			}
		case record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed:
			u := record.BillableUsage
			mapping := record.OfficialTariff.UsageVersion
			if record.BillingMode == aicapability.ModelUsageOnly {
				mapping = record.PolicyVersion
			}
			if !record.UsageKnown || u == nil || u.MappingVersion != mapping || u.InputImage != 0 || u.OutputImage != 0 ||
				u.OutputImageItems != 0 || record.FinishedAt.Before(record.StartedAt) || record.OutputHash == "" {
				return aicapability.ErrInvalidInvocationUsage
			}
		default:
			return aicapability.ErrInvalidInvocationUsage
		}
	}
	if record.Operation == aicapability.OperationOwnedTextVerification {
		return validateTextTestUsage(record)
	}
	if record.PlatformVerification != nil || record.BillingMode == aicapability.ModelPlatformVerification || record.Operation == aicapability.OperationPlatformModelVerification {
		return validatePlatformProbeUsage(record)
	}
	if (record.ErrorCode == aicapability.SkillAuthoringOpenAIParameterRejectedV1 || record.ErrorCode == aicapability.ChatIntentOpenAIParameterRejectedV1) && !record.IsWorkbenchOpenAIParameterRejection() {
		return aicapability.ErrProviderRejectionProof
	}
	if retiredModelReviewIdentity(string(record.Capability), string(record.Operation)) {
		return fmt.Errorf("retired model review fact")
	}
	if record.SettlementVersion != "" && (record.SettlementVersion != aicapability.InvocationDirectSettlementV1 ||
		record.BillingMode != aicapability.ModelPlatformPoints || !record.AllowsDirectModelSettlement() ||
		record.TextEstimate != (aicapability.TextEstimate{}) || record.ProviderRejectionProof != nil || record.ImageCount != 0 ||
		record.ErrorCode == aicapability.SkillAuthoringOpenAIParameterRejectedV1 || record.ErrorCode == aicapability.ChatIntentOpenAIParameterRejectedV1) {
		return fmt.Errorf("invalid direct model settlement identity")
	}
	switch record.BillingMode {
	case aicapability.ModelUsageOnly:
		return validateOwnedUsage(record)
	case aicapability.ModelPlatformPoints:
		if !record.OfficialTariff.Valid() {
			return fmt.Errorf("platform invocation requires a tariff")
		}
	case "":
	default:
		return fmt.Errorf("invalid invocation billing mode")
	}
	if record.ProviderRejectionProof != nil {
		if err := aicapability.ValidateProviderRejection(record); err != nil {
			return err
		}
	} else if record.ErrorCode == aicapability.ProviderRejectedUnbilledCode {
		return aicapability.ErrProviderRejectionProof
	}
	if record.OfficialTariff.IsReferenceEstimate() && (record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed) &&
		(record.BillableUsage == nil || record.BillableUsage.MappingVersion != record.OfficialTariff.UsageVersion) {
		return fmt.Errorf("reference terminal requires its explicit basic usage proof")
	}
	if record.ErrorCode == aicapability.CommerceCountWithoutGenerationCode && !record.CommerceCountWithoutGeneration() {
		return aicapability.ErrInvalidInvocationUsage
	}
	if usage := record.BillableUsage; usage != nil {
		if usage.Validate() != nil || !record.UsageKnown || record.Outcome == aicapability.InvocationDispatched ||
			usage.InputText+usage.InputImage != int64(record.PromptTokens) || usage.OutputText+usage.OutputImage != int64(record.CompletionTokens) ||
			int64(record.PromptTokens)+int64(record.CompletionTokens) != int64(record.TotalTokens) ||
			record.Outcome == aicapability.InvocationSucceeded && record.TotalTokens <= 0 && !record.HasBillableZeroUsage() ||
			record.ErrorCode == "rejected_before_dispatch" || record.ErrorCode == "reservation_failed_before_dispatch" {
			return fmt.Errorf("invalid billable usage metadata")
		}
	}
	if estimate := record.TextEstimate; estimate != (aicapability.TextEstimate{}) {
		if record.BillingMode != aicapability.ModelPlatformPoints || !validPricedTextOperationIdentity(record) ||
			!estimate.AllowsInvocation(record) ||
			record.ProviderRejectionProof != nil && record.ProviderRejectionProof.Version != aicapability.GRSaiPublicVisionRejectionProofV1 ||
			!estimate.Valid(record.OfficialTariff) ||
			!record.OfficialTariff.MatchesWireModel(record.ModelID) || estimate.Capacity.InputTokens != record.MaximumPromptTokens ||
			estimate.OutputLimit != record.MaximumCompletionTokens {
			return fmt.Errorf("invalid frozen estimated text settlement")
		}
		if record.UsageKnown && (record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed) {
			exceeded := estimate.UsageExceedsCapacity(int64(record.PromptTokens), int64(record.CompletionTokens))
			if exceeded != (record.Outcome == aicapability.InvocationUsageObservedFailed && record.ErrorCode == aicapability.TextEstimatedUsageExceededCode) {
				return fmt.Errorf("estimated text usage is inconsistent with the execution outcome")
			}
		}
	} else if record.OfficialTariff != (aicapability.OfficialModelTariff{}) || record.MaximumPromptTokens != 0 || record.MaximumCompletionTokens != 0 {
		if !validPricedTextOperationIdentity(record) || !record.OfficialTariff.Valid() || !record.OfficialTariff.MatchesWireModel(record.ModelID) || !record.ValidPointInvocationCapacity() {
			return fmt.Errorf("invalid frozen model point policy")
		}
		if record.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
			switch record.Outcome {
			case aicapability.InvocationDispatched:
			case aicapability.InvocationFailed:
				if !record.NotSent() || !record.UsageKnown || !record.ReserveBeforeSend && record.ErrorCode == "reservation_failed_before_dispatch" ||
					record.ProviderRequestID != "" || record.UpstreamJobID != "" || record.OutputHash != "" ||
					record.BillableUsage != nil || record.PromptTokens != 0 || record.CompletionTokens != 0 ||
					record.TotalTokens != 0 || record.EstimatedCostMicros != 0 || record.FinishedAt.Before(record.StartedAt) {
					return aicapability.ErrInvalidInvocationUsage
				}
			case aicapability.InvocationSucceeded, aicapability.InvocationUsageObservedFailed:
				if !record.UsageKnown {
					return aicapability.ErrInvalidInvocationUsage
				}
				u := record.BillableUsage
				if u == nil || u.MappingVersion != record.OfficialTariff.UsageVersion || u.InputImage != 0 || u.OutputImage != 0 ||
					u.OutputImageItems != 0 || record.FinishedAt.IsZero() || record.FinishedAt.Before(record.StartedAt) {
					return fmt.Errorf("direct terminal requires explicit trusted text usage")
				}
			default:
				return aicapability.ErrInvalidInvocationUsage
			}
		} else if _, err := record.OfficialTariff.ReserveTextMicropoints(record.MaximumPromptTokens, record.MaximumCompletionTokens); err != nil {
			return err
		}
		if record.SettlementVersion == "" && record.UsageKnown && (record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed) && (int64(record.PromptTokens) > record.MaximumPromptTokens || int64(record.CompletionTokens) > record.MaximumCompletionTokens || record.PromptTokens+record.CompletionTokens != record.TotalTokens) {
			return fmt.Errorf("observed model usage exceeds frozen bound")
		}
	}

	if record.PromptTokens < 0 || record.CompletionTokens < 0 || record.TotalTokens < 0 || record.ImageCount < 0 || record.EstimatedCostMicros < 0 {
		return fmt.Errorf("invocation usage and cost counters must not be negative")
	}
	if record.Outcome == aicapability.InvocationUsageObservedFailed && (!aicapability.SupportsObservedUsageFailure(record.Operation) || !record.UsageKnown || record.TotalTokens <= 0 && !record.HasBillableZeroUsage() || record.PromptTokens+record.CompletionTokens != record.TotalTokens || record.FinishedAt.IsZero()) {
		return fmt.Errorf("observed-failed invocation requires internally consistent provider token usage")
	}
	return nil
}

func ownedIntakeProposal(record aicapability.InvocationRecord) bool {
	return record.Operation == aicapability.OperationOwnProductIntake && record.BillingMode == aicapability.ModelUsageOnly &&
		record.AgentRunID != "" && record.BusinessTaskID == "" && record.Capability == aicapability.CapabilityProductEnrichText &&
		record.ProviderID == "openai" && record.ModelID == aicapability.SingleImageMiniModel && record.PolicyVersion == "openai-text-v1" &&
		aicapability.IsIntakeVersion(record.PromptVersion, record.PromptKey)
}
func ownedProductVisionFact(record aicapability.InvocationRecord) bool {
	return record.BillingMode == aicapability.ModelUsageOnly && aicapability.IsScopedCommandID("um-vision-", record.RoutingKey) &&
		(record.Operation == aicapability.OperationOwnProductIntake || record.Operation == aicapability.OperationProductImageAnalysis)
}

func validateOwnedUsage(record aicapability.InvocationRecord) error {
	if record.OfficialTariff != (aicapability.OfficialModelTariff{}) || record.Currency != "" || record.EstimatedCostKnown || record.EstimatedCostMicros != 0 ||
		record.ProviderRejectionProof != nil || record.ImageCount != 0 || !validPricedTextOperationIdentity(record) ||
		aicapability.VisionTextOperation(record.Operation) && !ownedIntakeProposal(record) && !ownedProductVisionFact(record) && record.Operation != aicapability.OperationAIWorkbenchChatImages || !aicapability.ValidOwnedTextUsageMapping(record.PolicyVersion) ||
		!strings.HasPrefix(record.RoutingKey, "um-") || record.CredentialReference == "" || record.ConfigurationVersion == "" ||
		record.MaximumPromptTokens < 1 || record.MaximumCompletionTokens < 1 || record.StartedAt.IsZero() {
		return fmt.Errorf("invalid owned model invocation")
	}
	switch record.Outcome {
	case aicapability.InvocationDispatched, aicapability.InvocationFailed:
		if record.UsageKnown || record.BillableUsage != nil || record.PromptTokens != 0 || record.CompletionTokens != 0 || record.TotalTokens != 0 ||
			(record.Outcome == aicapability.InvocationFailed && !record.NotSent()) {
			return fmt.Errorf("invalid owned model no-usage fact")
		}
	case aicapability.InvocationSucceeded, aicapability.InvocationUsageObservedFailed:
		u := record.BillableUsage
		if !record.UsageKnown || u == nil || u.Validate() != nil || u.MappingVersion != record.PolicyVersion ||
			u.InputImage != 0 || u.OutputImage != 0 || u.OutputImageItems != 0 ||
			int64(record.PromptTokens) != u.InputText || int64(record.CompletionTokens) != u.OutputText || int64(record.TotalTokens) != u.InputText+u.OutputText ||
			u.InputText > record.MaximumPromptTokens || u.OutputText > record.MaximumCompletionTokens || record.FinishedAt.IsZero() || record.OutputHash == "" {
			return fmt.Errorf("invalid owned model observed usage")
		}
	default:
		return fmt.Errorf("invalid owned model outcome")
	}
	return nil
}

func validPricedTextOperationIdentity(record aicapability.InvocationRecord) bool {
	if record.Operation == aicapability.OperationCommerceGoalDecision {
		return record.ValidCommerceGoalBinding()
	}
	ownedVision := aicapability.IsScopedCommandID("um-vision-", record.RoutingKey)
	if ownedVision || aicapability.IsScopedCommandID("vision-", record.RoutingKey) {
		if record.BusinessTaskID != "" || !aicapability.ValidRegisteredPlatformTextModel(record.ModelID) || record.MaximumCompletionTokens > 4096 || record.ImageCount != 0 ||
			record.CredentialReference == "" || record.ConfigurationVersion == "" || aicapability.VisionPurpose(record.PromptVersion, record.PromptKey) != record.Operation {
			return false
		}
		switch record.Operation {
		case aicapability.OperationAIWorkbenchChatImages:
			if record.AgentRunID != "" || record.Capability != aicapability.CapabilityAIWorkbenchChatPlanning {
				return false
			}
		case aicapability.OperationProductImageAnalysis:
			if record.AgentRunID == "" || record.Capability != aicapability.CapabilityProductImageAnalysis {
				return false
			}
		case aicapability.OperationOwnProductIntake:
			if record.AgentRunID == "" || record.Capability != aicapability.CapabilityProductEnrichText {
				return false
			}
		default:
			return false
		}
		if ownedVision {
			p, ok := providerpreset.PlatformTextService(record.ProviderID)
			return record.BillingMode == aicapability.ModelUsageOnly && (record.ProviderID == "openai" && record.PolicyVersion == "openai-text-v1" ||
				(record.ProviderID == "bailian" || ok && p.SupportsVision()) && record.PolicyVersion == aicapability.ReferenceTextTotalsV1)
		}
		t := record.OfficialTariff
		p, ok := providerpreset.PlatformTextProfile(t.Channel)
		return record.BillingMode == aicapability.ModelPlatformPoints && t.MatchesWireModel(record.ModelID) &&
			(record.ProviderID == "openai" && t.Channel == "openai-direct" && t.UsageVersion == "openai-text-v1" && t.Currency == "USD" ||
				record.ProviderID == "bailian" && t.Channel == providerpreset.PlatformBailianTextSetup && t.UsageVersion == aicapability.ReferenceTextTotalsV1 && t.Currency == "CNY" ||
				ok && p.SupportsVision() && p.BillingService == record.ProviderID && p.Currency == t.Currency && t.UsageVersion == aicapability.ReferenceTextTotalsV1 && t.WireModel == "")
	}
	if record.Operation == aicapability.OperationOwnedTextVerification {
		return validTextTestIdentity(record)
	}
	if aicapability.HasIntakeVersion(record.PromptVersion, record.PromptKey) {
		return ownedIntakeProposal(record)
	}
	if record.IsDirectStoreRouteDecision() || validPlatformProbeIdentity(record) {
		return true
	}
	switch record.Operation {
	case aicapability.OperationProductImageAnalysis:
		return record.AgentRunID != "" && record.Capability == aicapability.CapabilityProductImageAnalysis &&
			record.OfficialTariff.MatchesWireModel(record.ModelID) &&
			(record.OfficialTariff.IsReferenceEstimate() || record.ModelID == aicapability.SingleImageMiniModel &&
				record.OfficialTariff.Channel == "openai-direct" && record.OfficialTariff.UsageVersion == "openai-text-v1")
	case aicapability.OperationProductImagePlanning:
		if record.TextEstimate != (aicapability.TextEstimate{}) {
			return record.BillingMode == aicapability.ModelPlatformPoints && record.Capability == aicapability.CapabilityProductImageAnalysis &&
				record.OfficialTariff.IsReferenceEstimate() && record.OfficialTariff.MatchesWireModel(record.ModelID) &&
				record.TextEstimate.AllowsInvocation(record)
		}
		tariff := record.OfficialTariff
		if record.AgentRunID != "" || record.BusinessTaskID == "" || record.Capability != aicapability.CapabilityProductImageAnalysis ||
			!tariff.MatchesWireModel(record.ModelID) {
			return false
		}
		if tariff.IsBailianProductVisionTariff() {
			return record.ProviderID == "bailian" && record.BillingMode == aicapability.ModelPlatformPoints &&
				record.PromptKey == aicapability.ProductImageEvidenceSchemaVersion && record.PromptVersion == aicapability.GRSaiPublicProductImagePromptVersion &&
				record.PolicyVersion == tariff.PriceVersion && record.Currency == tariff.Currency &&
				record.MaximumPromptTokens <= aicapability.BailianProductVisionInputTokens &&
				record.MaximumCompletionTokens <= aicapability.BailianProductVisionOutputTokens
		}
		return record.ModelID == aicapability.SingleImageMiniModel &&
			tariff.Channel == "openai-direct" && tariff.UsageVersion == "openai-text-v1"
	case aicapability.OperationOwnProductIntake:
		if record.BillingMode == aicapability.ModelUsageOnly {
			return ownedIntakeProposal(record)
		}
		return record.AgentRunID != "" && record.Capability == aicapability.CapabilityProductEnrichText && record.OfficialTariff.MatchesWireModel(record.ModelID)
	case aicapability.OperationAIWorkbenchChatImages:
		return record.AgentRunID == "" && record.BusinessTaskID == "" &&
			record.Capability == aicapability.CapabilityAIWorkbenchChatPlanning &&
			record.ModelID == aicapability.SingleImageMiniModel && record.OfficialTariff.MatchesWireModel(record.ModelID) &&
			record.OfficialTariff.Channel == "openai-direct" && record.OfficialTariff.UsageVersion == "openai-text-v1"
	case aicapability.OperationProductAgentDecision, aicapability.OperationProductContentDecision, aicapability.OperationListingMaterialsDecision, aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision, aicapability.OperationShopDiagnosisDecision:
		return record.AgentRunID != ""
	case aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchStoreRoute, aicapability.OperationAIWorkbenchChatIntent, aicapability.OperationAIWorkbenchSkillAuthoring, aicapability.OperationAIWorkbenchProjectPlan:
		return record.AgentRunID == "" && record.BusinessTaskID == "" &&
			record.Capability == aicapability.CapabilityAIWorkbenchChatPlanning
	default:
		return false
	}
}

type invocationRow struct {
	BillableUsageJSON       string `gorm:"column:billable_usage_json;type:text;not null;default:'null'"`
	OfficialTariffJSON      string `gorm:"column:official_tariff_json;type:text;not null;default:'null'"`
	MaximumPromptTokens     int64  `gorm:"column:maximum_prompt_tokens;not null;default:0"`
	MaximumCompletionTokens int64  `gorm:"column:maximum_completion_tokens;not null;default:0"`

	InvocationID               string                         `gorm:"column:invocation_id;primaryKey;size:128"`
	ParentInvocationID         string                         `gorm:"column:parent_invocation_id;size:128"`
	AgentRunID                 string                         `gorm:"column:agent_run_id;size:128"`
	TenantID                   string                         `gorm:"column:tenant_id;size:128;index:idx_ai_invocations_tenant_started,priority:1"`
	UserID                     string                         `gorm:"column:user_id;size:128"`
	MemberID                   string                         `gorm:"column:member_id;size:128"`
	BusinessTaskID             string                         `gorm:"column:business_task_id;size:128;index:idx_ai_invocations_business_task_id"`
	TraceID                    string                         `gorm:"column:trace_id;size:128"`
	Capability                 string                         `gorm:"column:capability;size:128;index:idx_ai_invocations_capability_started,priority:1"`
	Operation                  string                         `gorm:"column:operation;size:128"`
	RouteMode                  string                         `gorm:"column:route_mode;size:32"`
	RouteOutcome               string                         `gorm:"column:route_outcome;size:64"`
	CacheStatus                string                         `gorm:"column:cache_status;size:32"`
	ProviderID                 string                         `gorm:"column:provider_id;size:128;index:idx_ai_invocations_provider_model_started,priority:1"`
	ModelID                    string                         `gorm:"column:model_id;size:256;index:idx_ai_invocations_provider_model_started,priority:2"`
	RequestedRoutingKey        string                         `gorm:"column:requested_routing_key;size:256"`
	RoutingKey                 string                         `gorm:"column:routing_key;size:256"`
	CredentialReference        string                         `gorm:"column:credential_reference;size:256"`
	PolicyVersion              string                         `gorm:"column:policy_version;size:128"`
	ConfigurationVersion       string                         `gorm:"column:configuration_version;size:128"`
	PromptKey                  string                         `gorm:"column:prompt_key;size:256"`
	PromptVersion              string                         `gorm:"column:prompt_version;size:128"`
	PromptScope                string                         `gorm:"column:prompt_scope;size:128"`
	PromptHash                 string                         `gorm:"column:prompt_hash;size:128"`
	StartedAt                  time.Time                      `gorm:"column:started_at;index:idx_ai_invocations_tenant_started,priority:2;index:idx_ai_invocations_capability_started,priority:2;index:idx_ai_invocations_provider_model_started,priority:3"`
	FinishedAt                 time.Time                      `gorm:"column:finished_at"`
	LatencyMilliseconds        int64                          `gorm:"column:latency_milliseconds"`
	Attempt                    int                            `gorm:"column:attempt"`
	FallbackIndex              int                            `gorm:"column:fallback_index"`
	PromptTokens               int                            `gorm:"column:prompt_tokens"`
	CompletionTokens           int                            `gorm:"column:completion_tokens"`
	TotalTokens                int                            `gorm:"column:total_tokens"`
	ImageCount                 int                            `gorm:"column:image_count"`
	EstimatedCostMicros        int64                          `gorm:"column:estimated_cost_micros"`
	EstimatedCostKnown         bool                           `gorm:"column:estimated_cost_known"`
	UsageKnown                 bool                           `gorm:"column:usage_known"`
	Currency                   string                         `gorm:"column:currency;size:16"`
	Outcome                    string                         `gorm:"column:outcome;size:32"`
	ErrorCategory              string                         `gorm:"column:error_category;size:64"`
	RouteErrorCategory         string                         `gorm:"column:route_error_category;size:64"`
	ErrorCode                  string                         `gorm:"column:error_code;size:128"`
	ProviderRequestID          string                         `gorm:"column:provider_request_id;size:256;index:idx_ai_invocations_provider_request_id"`
	UpstreamJobID              string                         `gorm:"column:upstream_job_id;size:256;index:idx_ai_invocations_upstream_job_id"`
	InputHash                  string                         `gorm:"column:input_hash;size:128"`
	OutputHash                 string                         `gorm:"column:output_hash;size:128"`
	ReviewScore                float64                        `gorm:"column:review_score"`
	ReviewNeedsHuman           bool                           `gorm:"column:review_needs_human"`
	ReviewReasonsJSON          string                         `gorm:"column:review_reasons;type:text"`
	ProviderRejectionProofJSON *string                        `gorm:"column:provider_rejection_proof_json;type:text"`
	BillingMode                *aicapability.ModelBillingMode `gorm:"column:billing_mode;type:text;check:ai_invocations_billing_mode_check,billing_mode IN ('platform_points','usage_only')"`
}

func (invocationRow) TableName() string { return "ai_invocations" }

// The native price slot carries the new contract as an envelope. The original
// direct tariff representation is unchanged, and has no valid tariff fields
// at the envelope root that an older process could settle as a strict record.
type directInvocationPricing struct {
	Version           string                           `json:"version"`
	ReserveBeforeSend bool                             `json:"reserveBeforeSend,omitempty"`
	Tariff            aicapability.OfficialModelTariff `json:"tariff"`
}

type estimatedInvocationPricing struct {
	Version  string                           `json:"version"`
	Tariff   aicapability.OfficialModelTariff `json:"tariff"`
	Estimate aicapability.TextEstimate        `json:"estimate"`
}

const estimatedInvocationPricingVersion = "responses-estimated-text-pricing-v1"

func invocationRowFromRecord(record aicapability.InvocationRecord) invocationRow {
	var rejection *string
	if record.ProviderRejectionProof != nil {
		proof := *record.ProviderRejectionProof
		proof.MemberMonth = proof.MemberMonth.UTC()
		proof.ObservedAt = proof.ObservedAt.UTC().Truncate(time.Microsecond)
		proof.Evidence.RejectedAt = proof.Evidence.RejectedAt.UTC().Truncate(time.Microsecond)
		raw, _ := json.Marshal(proof)
		value := string(raw)
		rejection = &value
	}
	billable, _ := json.Marshal(record.BillableUsage)
	official := []byte("null")
	if record.PlatformVerification != nil {
		version := platformVerificationPricingVersion
		if record.PlatformVerification.TextTest != nil {
			version = aicapability.TextTestVersion
			if record.PlatformVerification.TextTest.Owned != nil {
				version = aicapability.OwnedTextTestVersion
			}
		} else if record.PlatformVerification.OpenAI != nil {
			version = aicapability.OpenAITextProbeVersion
		} else if record.PlatformVerification.BailianPlain != nil {
			version = aicapability.BailianPlainChatVerificationVersion
		}
		official, _ = json.Marshal(platformVerificationPricing{Version: version, Tariff: record.OfficialTariff, Probe: *record.PlatformVerification})
	} else if record.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
		official, _ = json.Marshal(directInvocationPricing{Version: record.SettlementVersion, Tariff: record.OfficialTariff, ReserveBeforeSend: record.ReserveBeforeSend})
	} else if record.TextEstimate != (aicapability.TextEstimate{}) {
		official, _ = json.Marshal(estimatedInvocationPricing{Version: estimatedInvocationPricingVersion, Tariff: record.OfficialTariff, Estimate: record.TextEstimate})
	} else if record.OfficialTariff != (aicapability.OfficialModelTariff{}) {
		official, _ = json.Marshal(record.OfficialTariff)
	}
	startedAt := record.StartedAt.UTC()
	finishedAt := record.FinishedAt.UTC()
	if record.ProviderRejectionProof != nil {
		finishedAt = finishedAt.Truncate(time.Microsecond)
	}
	latencyMilliseconds := record.LatencyMilliseconds
	if latencyMilliseconds == 0 && !record.StartedAt.IsZero() && !record.FinishedAt.IsZero() {
		latencyMilliseconds = record.FinishedAt.Sub(record.StartedAt).Milliseconds()
	}
	cacheStatus := aicapability.CacheStatus(trim(string(record.CacheStatus)))
	if cacheStatus == "" {
		cacheStatus = aicapability.CacheStatusNotApplicable
	}
	var billingMode *aicapability.ModelBillingMode
	if record.BillingMode != "" {
		mode := record.BillingMode
		billingMode = &mode
	}
	return invocationRow{
		BillingMode:                billingMode,
		ProviderRejectionProofJSON: rejection,
		BillableUsageJSON:          string(billable),
		OfficialTariffJSON:         string(official), MaximumPromptTokens: record.MaximumPromptTokens, MaximumCompletionTokens: record.MaximumCompletionTokens,

		EstimatedCostKnown: record.EstimatedCostKnown, UsageKnown: record.UsageKnown,
		InvocationID: trim(record.InvocationID), ParentInvocationID: trim(record.ParentInvocationID), AgentRunID: trim(record.AgentRunID),
		TenantID: trim(record.TenantID), UserID: trim(record.UserID), MemberID: trim(record.MemberID), BusinessTaskID: trim(record.BusinessTaskID), TraceID: trim(record.TraceID),
		Capability: trim(string(record.Capability)), Operation: trim(string(record.Operation)), RouteMode: trim(string(record.RouteMode)), RouteOutcome: trim(string(record.RouteOutcome)), CacheStatus: string(cacheStatus),
		ProviderID: trim(record.ProviderID), ModelID: trim(record.ModelID), RequestedRoutingKey: trim(record.RequestedRoutingKey), RoutingKey: trim(record.RoutingKey), CredentialReference: trim(record.CredentialReference),
		PolicyVersion: trim(record.PolicyVersion), ConfigurationVersion: trim(record.ConfigurationVersion),
		PromptKey: trim(record.PromptKey), PromptVersion: trim(record.PromptVersion), PromptScope: trim(record.PromptScope), PromptHash: trim(record.PromptHash),
		StartedAt: startedAt, FinishedAt: finishedAt, LatencyMilliseconds: latencyMilliseconds,
		Attempt: record.Attempt, FallbackIndex: record.FallbackIndex, PromptTokens: record.PromptTokens, CompletionTokens: record.CompletionTokens, TotalTokens: record.TotalTokens, ImageCount: record.ImageCount, EstimatedCostMicros: record.EstimatedCostMicros, Currency: trim(record.Currency),
		Outcome: trim(string(record.Outcome)), ErrorCategory: trim(string(record.ErrorCategory)), RouteErrorCategory: trim(string(record.RouteErrorCategory)), ErrorCode: trim(record.ErrorCode),
		ProviderRequestID: trim(record.ProviderRequestID), UpstreamJobID: trim(record.UpstreamJobID), InputHash: trim(record.InputHash), OutputHash: trim(record.OutputHash), ReviewReasonsJSON: "null",
	}
}

func invocationRecordFromRow(row invocationRow) (aicapability.InvocationRecord, error) {
	if err := validateCurrentInvocationRow(row); err != nil {
		return aicapability.InvocationRecord{}, err
	}
	var billable *aicapability.BillableModelUsage
	var rejection *aicapability.ProviderRejectionProof
	if row.ProviderRejectionProofJSON != nil {
		raw := []byte(*row.ProviderRejectionProofJSON)
		if len(raw) > 8<<10 {
			return aicapability.InvocationRecord{}, aicapability.ErrProviderRejectionProof
		}
		if err := json.Unmarshal(raw, &rejection); err != nil || rejection == nil {
			return aicapability.InvocationRecord{}, aicapability.ErrProviderRejectionProof
		}
		// This private fact is written only by invocationRowFromRecord. Requiring
		// its exact owner encoding also rejects duplicate/unknown fields without
		// broadening the capability module's dependency boundary.
		canonical, err := json.Marshal(rejection)
		if err != nil || !bytes.Equal(raw, canonical) {
			return aicapability.InvocationRecord{}, aicapability.ErrProviderRejectionProof
		}
	}
	var taskBudget *aicapability.InvocationTaskBudget
	var official aicapability.OfficialModelTariff
	var estimate aicapability.TextEstimate
	var settlementVersion string
	var reserveBeforeSend bool
	var verification *aicapability.PlatformVerificationEvidence
	rawPrice := []byte(row.OfficialTariffJSON)
	switch {
	case verificationRow(row):
		price, ok := decodePlatformVerificationPricing(rawPrice)
		if !ok {
			return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted platform verification price or evidence")
		}
		official, verification = price.Tariff, &price.Probe
	case row.Operation == string(aicapability.OperationCommerceGoalDecision):
		p, valid := decodeCommerceTaskPricing(row)
		if !valid {
			return aicapability.InvocationRecord{}, aicapability.ErrInvalidInvocationUsage
		}
		official, taskBudget, reserveBeforeSend = p.Tariff, &p.Budget, p.ReserveBeforeSend
		if row.BillingMode != nil && *row.BillingMode == aicapability.ModelPlatformPoints {
			settlementVersion = aicapability.InvocationDirectSettlementV1
		}
	case bytes.HasPrefix(rawPrice, []byte(`{"version":"actual-model-usage-v1"`)):
		var pricing directInvocationPricing
		if len(rawPrice) > 8<<10 || json.Unmarshal(rawPrice, &pricing) != nil || pricing.Version != aicapability.InvocationDirectSettlementV1 {
			return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted direct model price")
		}
		canonical, err := json.Marshal(pricing)
		if err != nil || !bytes.Equal(canonical, rawPrice) {
			return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted direct model price encoding")
		}
		official, settlementVersion, reserveBeforeSend = pricing.Tariff, pricing.Version, pricing.ReserveBeforeSend
	case bytes.HasPrefix(rawPrice, []byte(`{"version":`)):
		var pricing estimatedInvocationPricing
		if len(rawPrice) > 8<<10 || json.Unmarshal(rawPrice, &pricing) != nil || pricing.Version != estimatedInvocationPricingVersion ||
			!pricing.Estimate.Valid(pricing.Tariff) {
			return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted estimated text price")
		}
		canonical, err := json.Marshal(pricing)
		if err != nil || !bytes.Equal(canonical, rawPrice) {
			return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted estimated text price encoding")
		}
		official, estimate = pricing.Tariff, pricing.Estimate
	case row.OfficialTariffJSON != "" && row.OfficialTariffJSON != "null" && json.Unmarshal(rawPrice, &official) != nil:
		return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted official price")
	}
	if row.BillableUsageJSON != "" && json.Unmarshal([]byte(row.BillableUsageJSON), &billable) != nil {
		return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted billable usage")
	}
	record := aicapability.InvocationRecord{
		PlatformVerification:   verification,
		TextEstimate:           estimate,
		SettlementVersion:      settlementVersion,
		ReserveBeforeSend:      reserveBeforeSend,
		ProviderRejectionProof: rejection,
		BillableUsage:          billable,
		OfficialTariff:         official, MaximumPromptTokens: row.MaximumPromptTokens, MaximumCompletionTokens: row.MaximumCompletionTokens,
		InvocationID: row.InvocationID, ParentInvocationID: row.ParentInvocationID, AgentRunID: row.AgentRunID, TenantID: row.TenantID, UserID: row.UserID, MemberID: row.MemberID, BusinessTaskID: row.BusinessTaskID, TraceID: row.TraceID,
		Capability: aicapability.Capability(row.Capability), Operation: aicapability.Operation(row.Operation), RouteMode: aicapability.RoutingMode(row.RouteMode), RouteOutcome: aicapability.RouteOutcome(row.RouteOutcome), CacheStatus: aicapability.CacheStatus(row.CacheStatus), ProviderID: row.ProviderID, ModelID: row.ModelID, RequestedRoutingKey: row.RequestedRoutingKey, RoutingKey: row.RoutingKey, CredentialReference: row.CredentialReference, PolicyVersion: row.PolicyVersion, ConfigurationVersion: row.ConfigurationVersion, PromptKey: row.PromptKey, PromptVersion: row.PromptVersion, PromptScope: row.PromptScope, PromptHash: row.PromptHash, StartedAt: row.StartedAt, FinishedAt: row.FinishedAt, LatencyMilliseconds: row.LatencyMilliseconds, Attempt: row.Attempt, FallbackIndex: row.FallbackIndex, PromptTokens: row.PromptTokens, CompletionTokens: row.CompletionTokens, TotalTokens: row.TotalTokens, ImageCount: row.ImageCount, EstimatedCostMicros: row.EstimatedCostMicros, EstimatedCostKnown: row.EstimatedCostKnown, UsageKnown: row.UsageKnown, Currency: row.Currency, Outcome: aicapability.InvocationOutcome(row.Outcome), ErrorCategory: aicapability.ErrorCategory(row.ErrorCategory), RouteErrorCategory: aicapability.ErrorCategory(row.RouteErrorCategory), ErrorCode: row.ErrorCode, ProviderRequestID: row.ProviderRequestID, UpstreamJobID: row.UpstreamJobID, InputHash: row.InputHash, OutputHash: row.OutputHash,
	}
	if row.BillingMode != nil {
		if *row.BillingMode == "" {
			return aicapability.InvocationRecord{}, fmt.Errorf("invalid persisted billing mode")
		}
		record.BillingMode = *row.BillingMode
	}
	if taskBudget != nil && !validStoredCommerceGrant(*taskBudget, record) {
		return aicapability.InvocationRecord{}, aicapability.ErrInvalidInvocationUsage
	}
	if err := validateUsage(record); err != nil {
		return aicapability.InvocationRecord{}, err
	}
	return record, nil
}

func trim(value string) string { return strings.TrimSpace(value) }

// The physical audit columns stay intact. A retired payload never becomes a
// current fact that could overwrite a row, settle tokens or release a reserve.
func retiredModelReviewIdentity(capability, operation string) bool {
	return trim(capability) == "productimage.scene_generation" || trim(operation) == "productimage_review"
}
func validateCurrentInvocationRow(row invocationRow) error {
	if retiredModelReviewIdentity(row.Capability, row.Operation) || row.ReviewScore != 0 || row.ReviewNeedsHuman || (row.ReviewReasonsJSON != "" && row.ReviewReasonsJSON != "null") {
		return fmt.Errorf("retired model review fact")
	}
	return nil
}
