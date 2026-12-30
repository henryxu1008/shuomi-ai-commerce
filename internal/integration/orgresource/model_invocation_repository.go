package orgresourceadapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"math"
	"time"
)

const modelPointOwner = "model_invocation_v1"

type ModelInvocationFactReader interface {
	ReadModelInvocation(context.Context, string, string) (aicapability.InvocationRecord, error)
}
type ModelInvocationAuthorizer interface {
	AuthorizeModelInvocation(context.Context, aicapability.InvocationRecord) error
}

// This adapter is fixed to native registered text invocation facts. Token arguments
// only cross-check that fact; they are never an independent charge authority.
type GormModelInvocationRepository struct {
	db         *gorm.DB
	runner     *transactionRunner
	owner      ModelInvocationFactReader
	authorizer ModelInvocationAuthorizer
	now        func() time.Time
}
type modelPointReceipt struct {
	ReservationID, MemberID, Fingerprint, PriceVersion, UnitVersion string
	Quantity, LimitVersion                                          int64
	Month                                                           time.Time
}

func NewGormModelInvocationRepository(db *gorm.DB, config TransactionConfig, owner ModelInvocationFactReader, auth ModelInvocationAuthorizer) (*GormModelInvocationRepository, error) {
	if db == nil || owner == nil || auth == nil {
		return nil, orgresource.ErrInvalidInput
	}
	return &GormModelInvocationRepository{db: db, runner: newTransactionRunner(db, config), owner: owner, authorizer: auth, now: time.Now}, nil
}

func modelPointHash(value any) string {
	raw, _ := json.Marshal(value)
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}
func modelPointKey(kind, id string) string { return "model-point-" + kind + ":" + modelPointHash(id) }
func modelPointFingerprint(fact aicapability.InvocationRecord) string {
	return modelPointFactHash(aicapability.InvocationDispatchIdentity(fact))
}
func (r *GormModelInvocationRepository) readFact(ctx context.Context, org, id string) (aicapability.InvocationRecord, error) {
	fact, err := r.owner.ReadModelInvocation(ctx, org, id)
	if err != nil {
		return fact, err
	}
	if fact.BillingMode == aicapability.ModelUsageOnly || fact.TenantID != org || fact.InvocationID != id || modelPointBusinessScope(fact) == "" || fact.MemberID == "" || fact.UserID == "" || fact.InputHash == "" || fact.StartedAt.IsZero() || !fact.OfficialTariff.Valid() || !fact.OfficialTariff.MatchesWireModel(fact.ModelID) || !fact.ValidPointInvocationCapacity() || fact.MaximumPromptTokens > math.MaxInt64-fact.MaximumCompletionTokens {
		return fact, orgresource.ErrInvalidOwnerProof
	}
	if fact.ReserveBeforeSend {
		if _, err := fact.ReservedDispatchMicropoints(); err != nil {
			return fact, orgresource.ErrInvalidOwnerProof
		}
	}
	if fact.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
		if !fact.AllowsDirectModelSettlement() || fact.BillingMode != aicapability.ModelPlatformPoints ||
			fact.TextEstimate != (aicapability.TextEstimate{}) || fact.ProviderRejectionProof != nil {
			return fact, orgresource.ErrInvalidOwnerProof
		}
		return fact, nil
	}
	if _, _, err := modelPointReserveTerms(fact); err != nil {
		return fact, orgresource.ErrInvalidOwnerProof
	}
	return fact, nil
}

func modelPointReserveTerms(fact aicapability.InvocationRecord) (tokens, quantity int64, err error) {
	if fact.ReserveBeforeSend {
		q, err := fact.ReservedDispatchMicropoints()
		if err != nil || q <= 0 {
			return 0, 0, orgresource.ErrInvalidOwnerProof
		}
		return fact.MaximumPromptTokens + fact.MaximumCompletionTokens, q, nil
	}
	if fact.SettlementVersion != "" {
		return 0, 0, orgresource.ErrInvalidOwnerProof
	}
	if estimate := fact.TextEstimate; estimate != (aicapability.TextEstimate{}) {
		if fact.BillingMode != aicapability.ModelPlatformPoints || !estimate.Valid(fact.OfficialTariff) ||
			!estimate.AllowsInvocation(fact) ||
			estimate.Capacity.InputTokens != fact.MaximumPromptTokens || estimate.OutputLimit != fact.MaximumCompletionTokens ||
			fact.ProviderRejectionProof != nil && fact.ProviderRejectionProof.Version != aicapability.GRSaiPublicVisionRejectionProofV1 {
			return 0, 0, orgresource.ErrInvalidOwnerProof
		}
		return estimate.ReservedInput + estimate.OutputLimit, estimate.CustomerMicropoints, nil
	}
	quantity, err = fact.OfficialTariff.ReserveTextMicropoints(fact.MaximumPromptTokens, fact.MaximumCompletionTokens)
	return fact.MaximumPromptTokens + fact.MaximumCompletionTokens, quantity, err
}

func modelPointBusinessScope(fact aicapability.InvocationRecord) string {
	if fact.IsDirectStoreRouteDecision() && fact.InvocationID != "" {
		return "chat-plan:" + fact.InvocationID
	}
	switch fact.Operation {
	case aicapability.OperationCommerceGoalDecision:
		if fact.ValidCommerceGoalBinding() {
			return "commerce-goal:" + fact.AgentRunID
		}
	case aicapability.OperationProductImagePlanning:
		if fact.AgentRunID == "" && fact.BusinessTaskID != "" && fact.Capability == aicapability.CapabilityProductImageAnalysis {
			return fact.BusinessTaskID
		}
	case aicapability.OperationProductImageAnalysis:
		if fact.AgentRunID != "" && fact.Capability == aicapability.CapabilityProductImageAnalysis {
			return fact.AgentRunID
		}
	case aicapability.OperationOwnProductIntake:
		if fact.AgentRunID != "" && fact.Capability == aicapability.CapabilityProductEnrichText {
			return fact.AgentRunID
		}
	case aicapability.OperationProductAgentDecision, aicapability.OperationProductContentDecision, aicapability.OperationListingMaterialsDecision, aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision, aicapability.OperationShopDiagnosisDecision:
		if fact.AgentRunID != "" {
			return fact.AgentRunID
		}
	case aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchStoreRoute, aicapability.OperationAIWorkbenchChatIntent, aicapability.OperationAIWorkbenchSkillAuthoring, aicapability.OperationAIWorkbenchProjectPlan, aicapability.OperationAIWorkbenchChatImages:
		if fact.AgentRunID == "" && fact.BusinessTaskID == "" &&
			fact.Capability == aicapability.CapabilityAIWorkbenchChatPlanning && fact.InvocationID != "" {
			return "chat-plan:" + fact.InvocationID
		}
	}
	return ""
}
func (r *GormModelInvocationRepository) ReserveAIInvocationUsage(ctx context.Context, org, member, id string, maximumTokens int64, at time.Time) error {
	fact, err := r.readFact(ctx, org, id)
	if err != nil {
		return err
	}
	frozenTokens, quantity, err := modelPointReserveTerms(fact)
	if err != nil || fact.MemberID != member || maximumTokens != frozenTokens || !at.UTC().Truncate(time.Microsecond).Equal(fact.StartedAt.UTC().Truncate(time.Microsecond)) {
		return orgresource.ErrInvalidOwnerProof
	}
	if fact.ReserveBeforeSend && fact.Operation == aicapability.OperationCommerceGoalDecision {
		grant, err := r.originalCommerceGrant(ctx, fact)
		if err != nil {
			return err
		}
		if quantity > grant.MaxMicropoints {
			return orgresource.ErrInvalidOwnerProof
		}
	}
	if err := r.authorizer.AuthorizeModelInvocation(ctx, fact); err != nil {
		return err
	}
	fingerprint := modelPointFingerprint(fact)
	trial := fact.TextEstimate.AllocationVersion == aicapability.ProductImageTrialAllocationV1
	managedEstimate := fact.TextEstimate != (aicapability.TextEstimate{}) && !trial
	err = r.runner.run(ctx, func(tx *gorm.DB) error {
		op, err := lockFixedResourceOperation(tx, org, modelPointKey("reserve", id), "model_point_reserve", fingerprint)
		if err != nil {
			return err
		}
		if op.State == "succeeded" {
			_, _, err := readModelPointReservation(tx, fact, op, quantity)
			return err
		}
		if op.State != "processing" || fact.Outcome != aicapability.InvocationDispatched {
			return orgresource.ErrOwnerNotReservable
		}
		now := r.now().UTC()
		if managedEstimate {
			control, err := lockModelTextRisk(tx, fact.TextEstimate)
			if err != nil {
				return err
			}
			now, err = textRiskClock(tx, now)
			if err != nil {
				return err
			}
			if err := control.mayHold(tx, fact.TextEstimate, now); err != nil {
				return err
			}
		}
		month := orgresource.AIPointMonthStart(fact.StartedAt)
		if !month.Equal(orgresource.AIPointMonthStart(now)) {
			return orgresource.ErrMemberLimitVersionConflict
		}
		var limit memberAIPointLimitRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND member_id = ?", org, member).Take(&limit).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return orgresource.ErrMemberLimitUnavailable
		} else if err != nil {
			return err
		}
		counter, err := lockMemberMonth(tx, org, member, month)
		if err != nil {
			return err
		}
		if limit.MonthlyLimit < counter.Consumed || limit.MonthlyLimit-counter.Consumed < counter.Reserved || limit.MonthlyLimit-counter.Consumed-counter.Reserved < quantity {
			return orgresource.ErrMemberLimitExceeded
		}
		var bucket organizationResourceBucketRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND resource_type = ?", org, orgresource.ResourceAIPoint).Take(&bucket).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return orgresource.ErrInsufficientBalance
		} else if err != nil {
			return err
		}
		if trial {
			if !fact.TextEstimate.Capacity.CurrentAt(now) {
				return orgresource.ErrOwnerNotReservable
			}
			if err := validateProductImageTrialFunds(tx, bucket); err != nil {
				return err
			}
		}
		if bucket.Available < quantity {
			return orgresource.ErrInsufficientBalance
		}
		if bucket.Reserved > math.MaxInt64-quantity {
			return orgresource.ErrInvalidInput
		}
		receipt := modelPointReceipt{UnitVersion: fact.OfficialTariff.UnitVersion, ReservationID: uuid.NewString(), MemberID: member, Fingerprint: fingerprint, PriceVersion: fact.OfficialTariff.PriceVersion, Quantity: quantity, LimitVersion: limit.Version, Month: month}
		row := organizationResourceReservationRow{QuantityUnit: resourceQuantityUnit(string(orgresource.ResourceAIPoint)), OrganizationID: org, ReservationID: receipt.ReservationID, OperationID: op.OperationID, OwnerType: modelPointOwner, OwnerAttemptID: id, BusinessScope: modelPointBusinessScope(fact), ResourceType: string(orgresource.ResourceAIPoint), ReservationPurpose: modelPointOwner, Quantity: quantity, State: string(orgresource.ReservationReserved), RequestFingerprint: fingerprint, MemberID: member, MemberMonthStart: &month, MemberLimitVersion: limit.Version, PriceVersion: receipt.PriceVersion, NextCheckAt: &now, ChargeActorID: fact.UserID, CreatedAt: now}
		if err := tx.Omit("Events").Create(&row).Error; err != nil {
			return err
		}
		if managedEstimate {
			risk := newModelTextRiskHold(fact, row)
			if err := tx.Create(&risk).Error; err != nil {
				return err
			}
		}
		counter.Reserved += quantity
		if err := tx.Save(&counter).Error; err != nil {
			return err
		}
		bucket.Available -= quantity
		bucket.Reserved += quantity
		if err := updateConsumerBucket(tx, bucket, now); err != nil {
			return err
		}
		payload, _ := json.Marshal(receipt)
		if err := completeImageOperation(tx, op, string(payload), now); err != nil {
			return err
		}
		return writeModelPointEvent(tx, row, bucket, op.OperationID, "model_point_reserve", -quantity, quantity, 0, positiveCreditAllocation{}, string(payload), now)
	})
	switch {
	case errors.Is(err, orgresource.ErrMemberLimitExceeded):
		return aicapability.NewError(aicapability.ErrorMemberPointLimit, "reserve_model_points", err)
	case errors.Is(err, orgresource.ErrInsufficientBalance):
		return aicapability.NewError(aicapability.ErrorOrganizationPointBalance, "reserve_model_points", err)
	default:
		return err
	}
}

func readModelPointReservation(tx *gorm.DB, fact aicapability.InvocationRecord, reserve organizationResourceOperationRow, quantity int64) (modelPointReceipt, organizationResourceReservationRow, error) {
	var receipt modelPointReceipt
	var row organizationResourceReservationRow
	fingerprint := modelPointFingerprint(fact)
	if reserve.State != "succeeded" || reserve.OperationType != "model_point_reserve" || reserve.RequestFingerprint != fingerprint ||
		json.Unmarshal([]byte(reserve.ImmutableResult), &receipt) != nil {
		return receipt, row, orgresource.ErrInvalidOwnerProof
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND reservation_id = ?", fact.TenantID, receipt.ReservationID).Take(&row).Error; err != nil {
		return receipt, row, err
	}
	if !matchesModelPointReceipt(fact, fingerprint, quantity, receipt, row) {
		return receipt, row, orgresource.ErrInvalidOwnerProof
	}
	return receipt, row, nil
}

func matchesModelPointReceipt(fact aicapability.InvocationRecord, fingerprint string, quantity int64, receipt modelPointReceipt, row organizationResourceReservationRow) bool {
	month := orgresource.AIPointMonthStart(fact.StartedAt)
	if p := fact.ProviderRejectionProof; p != nil && (p.ReservationID != row.ReservationID || p.DispatchFingerprint != fingerprint || p.ReservedMicropoints != quantity || !p.MemberMonth.Equal(month)) {
		return false
	}
	return receipt.UnitVersion == fact.OfficialTariff.UnitVersion && row.QuantityUnit == receipt.UnitVersion && receipt.ReservationID != "" && receipt.MemberID == fact.MemberID && receipt.Fingerprint == fingerprint && receipt.PriceVersion == fact.OfficialTariff.PriceVersion && receipt.Quantity == quantity && receipt.LimitVersion > 0 && receipt.Month.Equal(month) && row.OrganizationID == fact.TenantID && row.OwnerType == modelPointOwner && row.OwnerAttemptID == fact.InvocationID && row.BusinessScope == modelPointBusinessScope(fact) && row.ResourceType == string(orgresource.ResourceAIPoint) && row.ReservationPurpose == modelPointOwner && row.Quantity == quantity && row.RequestFingerprint == fingerprint && row.MemberID == receipt.MemberID && row.MemberMonthStart != nil && row.MemberMonthStart.Equal(month) && row.MemberLimitVersion == receipt.LimitVersion && row.PriceVersion == receipt.PriceVersion && row.ChargeActorID == fact.UserID
}

func modelPointTerminal(fact aicapability.InvocationRecord) (int64, bool, error) {
	if fact.ErrorCode == aicapability.SkillAuthoringOpenAIParameterRejectedV1 || fact.ErrorCode == aicapability.ChatIntentOpenAIParameterRejectedV1 {
		if !fact.IsWorkbenchOpenAIParameterRejection() {
			return 0, false, orgresource.ErrInvalidOwnerProof
		}
		return 0, false, nil
	}
	if fact.ProviderRejectionProof != nil {
		if aicapability.ValidateProviderRejection(fact) != nil || fact.ProviderRejectionProof.DispatchFingerprint != modelPointFingerprint(fact) {
			return 0, false, orgresource.ErrInvalidOwnerProof
		}
		return 0, false, nil
	}
	if fact.FinishedAt.IsZero() || fact.FinishedAt.Before(fact.StartedAt) {
		return 0, false, orgresource.ErrOwnerNotTerminal
	}
	if fact.ReserveBeforeSend && fact.CommerceCountWithoutGeneration() {
		return 0, true, nil
	}
	if fact.Outcome == aicapability.InvocationFailed && fact.UsageKnown && fact.PromptTokens == 0 && fact.CompletionTokens == 0 && fact.TotalTokens == 0 && (fact.ErrorCode == "reservation_failed_before_dispatch" || fact.ErrorCode == "rejected_before_dispatch") {
		return 0, true, nil
	}
	if (fact.Outcome != aicapability.InvocationSucceeded && fact.Outcome != aicapability.InvocationUsageObservedFailed) || !fact.UsageKnown {
		return 0, false, orgresource.ErrOwnerNotTerminal
	}
	if fact.PromptTokens < 0 || fact.CompletionTokens < 0 || fact.TotalTokens <= 0 && !fact.HasBillableZeroUsage() ||
		int64(fact.TotalTokens) != int64(fact.PromptTokens)+int64(fact.CompletionTokens) {
		return 0, false, orgresource.ErrInvalidOwnerProof
	}
	if estimate := fact.TextEstimate; estimate != (aicapability.TextEstimate{}) {
		if estimate.UsageExceedsCapacity(int64(fact.PromptTokens), int64(fact.CompletionTokens)) !=
			(fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.ErrorCode == aicapability.TextEstimatedUsageExceededCode) {
			return 0, false, orgresource.ErrInvalidOwnerProof
		}
	} else if fact.SettlementVersion == "" && (int64(fact.PromptTokens) > fact.MaximumPromptTokens || int64(fact.CompletionTokens) > fact.MaximumCompletionTokens) {
		return 0, false, orgresource.ErrInvalidOwnerProof
	}
	if fact.BillableUsage == nil || fact.BillableUsage.Validate() != nil ||
		fact.BillableUsage.InputText+fact.BillableUsage.InputImage != int64(fact.PromptTokens) ||
		fact.BillableUsage.OutputText+fact.BillableUsage.OutputImage != int64(fact.CompletionTokens) {
		return 0, false, orgresource.ErrInvalidOwnerProof
	}
	points, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
	return points, false, err
}

// Use the invocation owner's connection only when both owners share a pool.
// The resource transaction retains its own isolation and retry policy.
func (r *GormModelInvocationRepository) forTerminal(ctx context.Context, org, id string) *GormModelInvocationRepository {
	owner, ok := r.owner.(interface {
		InvocationTerminalDB(context.Context, string, string, *gorm.DB) *gorm.DB
	})
	if !ok {
		return r
	}
	db := owner.InvocationTerminalDB(ctx, org, id, r.db)
	if db == r.db {
		return r
	}
	bound, runner := *r, *r.runner
	bound.db, runner.db, bound.runner = db, db, &runner
	return &bound
}

func (r *GormModelInvocationRepository) SettleAIInvocationUsage(ctx context.Context, org, member, id string, total int64, at time.Time) error {
	r = r.forTerminal(ctx, org, id)
	fact, err := r.readFact(ctx, org, id)
	if err != nil {
		return err
	}
	if fact.MemberID != member || total != int64(fact.TotalTokens) || !at.UTC().Truncate(time.Microsecond).Equal(fact.FinishedAt.UTC().Truncate(time.Microsecond)) {
		return orgresource.ErrInvalidOwnerProof
	}
	if fact.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
		return r.finalizeDirectModelUsage(ctx, fact)
	}
	return r.finalize(ctx, fact)
}
func (r *GormModelInvocationRepository) ReleaseAIInvocationUsage(ctx context.Context, org, id string) error {
	r = r.forTerminal(ctx, org, id)
	fact, err := r.readFact(ctx, org, id)
	if err != nil {
		return err
	}
	if fact.SettlementVersion != "" && !fact.ReserveBeforeSend {
		return orgresource.ErrInvalidOwnerProof
	}
	_, noDispatch, err := modelPointTerminal(fact)
	if err != nil {
		return err
	}
	if !noDispatch {
		return orgresource.ErrInvalidOwnerProof
	}
	return r.finalize(ctx, fact)
}
func (r *GormModelInvocationRepository) finalize(ctx context.Context, fact aicapability.InvocationRecord) error {
	managedEstimate := fact.TextEstimate != (aicapability.TextEstimate{}) &&
		fact.TextEstimate.AllocationVersion != aicapability.ProductImageTrialAllocationV1
	actual, noDispatch, err := modelPointTerminal(fact)
	if err != nil {
		if managedEstimate && errors.Is(err, aicapability.ErrOfficialModelPrice) {
			// The native usage fact is durable, but it has no representable
			// settlement amount. Keep both holds and stop new authorization.
			err = errors.Join(err, r.runner.run(ctx, func(tx *gorm.DB) error {
				control, lockErr := lockModelTextRisk(tx, fact.TextEstimate)
				if lockErr != nil {
					return lockErr
				}
				return tx.Model(&control).Update("tripped", true).Error
			}))
		}
		return err
	}
	_, quantity, err := modelPointReserveTerms(fact)
	if err != nil {
		return orgresource.ErrInvalidOwnerProof
	}
	fingerprint := modelPointFingerprint(fact)
	fact.StartedAt = fact.StartedAt.UTC().Truncate(time.Microsecond)
	fact.FinishedAt = fact.FinishedAt.UTC().Truncate(time.Microsecond)
	proof := modelPointFactHash(fact)
	var customerLimit *int64
	finalType := "model_point_finalize"
	if fact.ReserveBeforeSend && !noDispatch {
		finalType = directModelSettlementOperation
		proof, customerLimit, err = r.directDebitProof(ctx, fact, proof)
		if err != nil {
			return err
		}
	}
	org, id := fact.TenantID, fact.InvocationID
	var newlyTripped bool
	err = r.runner.run(ctx, func(tx *gorm.DB) error {
		newlyTripped = false
		reserve, err := lockFixedResourceOperation(tx, org, modelPointKey("reserve", id), "model_point_reserve", fingerprint)
		if err != nil {
			return err
		}
		final, err := lockFixedResourceOperation(tx, org, modelPointKey("finalize", id), finalType, proof)
		if err != nil {
			return err
		}
		if final.State == "succeeded" {
			if finalType == directModelSettlementOperation {
				_, err := verifiedDirectReceipt(tx, fact, final, actual, proof, customerLimit)
				return err
			}
			return nil
		}
		if final.State != "processing" {
			return orgresource.ErrIdempotencyKeyConflict
		}
		now := r.now().UTC()
		state := "released"
		if !noDispatch {
			state = "committed"
		}
		result := modelPointResult(fact, state, proof, actual, reserve.State == "succeeded")
		payload, _ := json.Marshal(result)
		if fact.ReserveBeforeSend && !noDispatch {
			// Keep the observed-usage receipt contract for all readers. An
			// overrun is never funded by a second withdrawal from the wallet.
			result.Points = min(quantity, actual)
			payload, _ = json.Marshal(directModelReceipt{Actual: actual, Charged: result.Points, Platform: actual - result.Points})
		}
		if reserve.State == "processing" {
			if !noDispatch {
				return orgresource.ErrInvalidOwnerProof
			}
			if err := tx.Model(&organizationResourceOperationRow{}).Where("organization_id = ? AND operation_id = ? AND state = ?", org, reserve.OperationID, "processing").Updates(map[string]any{"state": "failed", "failure_code": "model_not_dispatched", "completed_at": now}).Error; err != nil {
				return err
			}
		} else {
			var risk modelTextRiskControlRow
			if managedEstimate {
				risk, err = lockModelTextRisk(tx, fact.TextEstimate)
				if err != nil {
					return err
				}
				now, err = textRiskClock(tx, now)
				if err != nil {
					return err
				}
			}
			receipt, row, err := readModelPointReservation(tx, fact, reserve, quantity)
			if err != nil {
				return err
			}
			charged := result.Points
			if (row.State != string(orgresource.ReservationReserved) && row.State != string(orgresource.ReservationReconciliationRequired)) || charged > quantity {
				return orgresource.ErrInvalidOwnerProof
			}
			if managedEstimate {
				newlyTripped, err = closeModelTextRisk(tx, risk, fact, row, result.Estimate.PlatformMicropoints, now)
				if err != nil {
					return err
				}
			}
			counter, err := lockMemberMonth(tx, org, row.MemberID, receipt.Month)
			if err != nil {
				return err
			}
			var bucket organizationResourceBucketRow
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND resource_type = ?", org, orgresource.ResourceAIPoint).Take(&bucket).Error; err != nil {
				return err
			}
			if counter.Reserved < quantity || bucket.Reserved < quantity || counter.Consumed > math.MaxInt64-charged || bucket.Consumed > math.MaxInt64-charged {
				return orgresource.ErrInvalidOwnerProof
			}
			credit := positiveCreditAllocation{availableAfter: bucket.Available}
			if quantity > charged {
				credit, err = applyPositiveCredit(ctx, tx, org, string(orgresource.ResourceAIPoint), quantity-charged, bucket.Available, now)
				if err != nil {
					return err
				}
			}
			counter.Reserved -= quantity
			counter.Consumed += charged
			if err := tx.Save(&counter).Error; err != nil {
				return err
			}
			bucket.Reserved -= quantity
			bucket.Consumed += charged
			bucket.Available = credit.availableAfter
			if err := updateConsumerBucket(tx, bucket, now); err != nil {
				return err
			}
			if err := tx.Model(&organizationResourceReservationRow{}).Where("organization_id = ? AND reservation_id = ?", org, row.ReservationID).Updates(map[string]any{"state": state, "settlement_operation_id": final.OperationID, "settled_at": now, "next_check_at": nil, "charge_evidence_id": proof}).Error; err != nil {
				return err
			}
			if err := writeModelPointEvent(tx, row, bucket, final.OperationID, "model_point_"+state, credit.net, -quantity, charged, credit, string(payload), now); err != nil {
				return err
			}
		}
		return completeImageOperation(tx, final, string(payload), now)
	})
	if err == nil && newlyTripped {
		slog.WarnContext(ctx, "estimated model usage paused after settlement", "invocation", modelPointHash(id),
			"scope", fact.TextEstimate.Capacity.EstimatePolicy.Scope, "platformMicropoints", actual-min(actual, quantity),
			"verifiedExecutionLimitExceeded", fact.ErrorCode == aicapability.TextEstimatedUsageExceededCode)
	}
	return err
}
func writeModelPointEvent(tx *gorm.DB, row organizationResourceReservationRow, bucket organizationResourceBucketRow, op, reason string, available, reserved, consumed int64, credit positiveCreditAllocation, payload string, now time.Time) error {
	if err := tx.Create(&organizationResourceEventRow{QuantityUnit: resourceQuantityUnit(row.ResourceType), EventID: uuid.NewString(), OrganizationID: row.OrganizationID, OperationID: op, ReservationID: &row.ReservationID, ResourceType: row.ResourceType, Quantity: row.Quantity, AvailableDelta: available, ReservedDelta: reserved, ConsumedDelta: consumed, Reason: reason, SourceType: modelPointOwner, SourceIdentity: row.OwnerAttemptID, BalanceAfter: bucket.Available, AvailableAfter: bucket.Available, AllocatedAfter: bucket.Allocated, ReservedAfter: bucket.Reserved, ConsumedAfter: bucket.Consumed, GrossCredit: credit.gross, DebtRepaid: credit.debtRepaid, NetCredit: credit.net, CreatedAt: now}).Error; err != nil {
		return err
	}
	return tx.Create(&organizationResourceAuditLogRow{OrganizationID: row.OrganizationID, OperationID: op, Action: reason, ActorID: row.ChargeActorID, Payload: payload, CreatedAt: now}).Error
}

// RecoverDue reuses the existing recovery loop for legacy reservations and
// for terminals discovered by the original Invocation owner.
func (r *GormModelInvocationRepository) RecoverDue(ctx context.Context) (int, error) {
	reserved, reservedErr := r.recoverReservedModelPoints(ctx)
	direct, directErr := r.recoverDirectModelPoints(ctx)
	return reserved + direct, errors.Join(reservedErr, directErr)
}

// Only original model reservations are scanned; neither new reservations nor
// provider calls are made. Advance check time before reading any owner proof.
func (r *GormModelInvocationRepository) recoverReservedModelPoints(ctx context.Context) (int, error) {
	var rows []organizationResourceReservationRow
	err := r.runner.run(ctx, func(tx *gorm.DB) error {
		rows = nil
		now := r.now().UTC()
		next := now.Add(30 * time.Second)
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("owner_type = ? AND reservation_purpose = ? AND state IN ? AND next_check_at <= ?", modelPointOwner, modelPointOwner, []string{string(orgresource.ReservationReserved), string(orgresource.ReservationReconciliationRequired)}, now).Order("next_check_at, created_at, reservation_id").Limit(50).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if err := tx.Model(&organizationResourceReservationRow{}).Where("organization_id = ? AND reservation_id = ?", row.OrganizationID, row.ReservationID).Update("next_check_at", next).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	completed := 0
	var failures []error
	for _, row := range rows {
		fact, err := r.readFact(ctx, row.OrganizationID, row.OwnerAttemptID)
		// Known usage commits its existing due marker together with the
		// terminal fact. Let that queue acknowledge the one settlement.
		if err == nil && fact.ReserveBeforeSend && !fact.NotSent() {
			continue
		}
		if err == nil {
			err = r.finalize(ctx, fact)
		}
		if err == nil {
			completed++
		} else if !errors.Is(err, orgresource.ErrOwnerNotTerminal) {
			failures = append(failures, err)
		}
	}
	return completed, errors.Join(failures...)
}

var _ aicapability.InvocationUsageSettler = (*GormModelInvocationRepository)(nil)
var _ aicapability.InvocationUsageReservation = (*GormModelInvocationRepository)(nil)
