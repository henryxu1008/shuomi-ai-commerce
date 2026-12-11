package orgresourceadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const directModelSettlementOperation = "model_point_actual_finalize"

type directModelReceipt struct {
	Actual, Charged, Platform int64
}

func (r *GormModelInvocationRepository) finalizeDirectModelUsage(ctx context.Context, fact aicapability.InvocationRecord) error {
	actual, proof, err := directModelTerminal(fact)
	if err != nil {
		return err
	}
	return r.runner.run(ctx, func(tx *gorm.DB) error {
		op, err := lockFixedResourceOperation(tx, fact.TenantID, modelPointKey("finalize", fact.InvocationID), directModelSettlementOperation, proof)
		if err != nil {
			return err
		}
		switch op.State {
		case "succeeded":
			return verifyDirectModelReceipt(op, actual, proof)
		case "processing":
		default:
			return orgresource.ErrIdempotencyKeyConflict
		}

		var limit memberAIPointLimitRow
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND member_id = ?", fact.TenantID, fact.MemberID).Take(&limit).Error
		if err != nil {
			return err
		}
		counter, err := lockMemberMonth(tx, fact.TenantID, fact.MemberID, orgresource.AIPointMonthStart(fact.StartedAt))
		if err != nil {
			return err
		}
		var bucket organizationResourceBucketRow
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND resource_type = ?", fact.TenantID, orgresource.ResourceAIPoint).Take(&bucket).Error
		if err != nil {
			return err
		}
		room := max(int64(0), limit.MonthlyLimit-counter.Consumed)
		room = max(int64(0), room-counter.Reserved)
		charged := min(actual, bucket.Available, room)
		if charged < 0 || bucket.Consumed > math.MaxInt64-charged {
			return orgresource.ErrInvalidOwnerProof
		}
		now := r.now().UTC()
		if charged > 0 {
			counter.Consumed += charged
			if err := tx.Save(&counter).Error; err != nil {
				return err
			}
			bucket.Available -= charged
			bucket.Consumed += charged
			if err := updateConsumerBucket(tx, bucket, now); err != nil {
				return err
			}
			event := organizationResourceEventRow{
				QuantityUnit: resourceQuantityUnit(bucket.ResourceType), EventID: uuid.NewString(),
				OrganizationID: fact.TenantID, OperationID: op.OperationID, ResourceType: bucket.ResourceType,
				Quantity: charged, AvailableDelta: -charged, ConsumedDelta: charged, Reason: "model_point_committed",
				SourceType: modelPointOwner, SourceIdentity: fact.InvocationID, BalanceAfter: bucket.Available,
				AvailableAfter: bucket.Available, AllocatedAfter: bucket.Allocated, ReservedAfter: bucket.Reserved,
				ConsumedAfter: bucket.Consumed, CreatedAt: now,
			}
			if err := tx.Create(&event).Error; err != nil {
				return err
			}
		}
		payload, err := json.Marshal(directModelReceipt{Actual: actual, Charged: charged, Platform: actual - charged})
		if err != nil {
			return err
		}
		if err := tx.Create(&organizationResourceAuditLogRow{
			OrganizationID: fact.TenantID, OperationID: op.OperationID, Action: directModelSettlementOperation,
			ActorID: fact.UserID, Payload: string(payload), CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		return completeImageOperation(tx, op, string(payload), now)
	})
}

func directModelTerminal(fact aicapability.InvocationRecord) (int64, string, error) {
	if fact.SettlementVersion != aicapability.InvocationDirectSettlementV1 {
		return 0, "", orgresource.ErrInvalidOwnerProof
	}
	actual, noDispatch, err := modelPointTerminal(fact)
	if err != nil {
		return 0, "", err
	}
	if noDispatch {
		return 0, "", orgresource.ErrOwnerNotTerminal
	}
	fact.StartedAt = fact.StartedAt.UTC().Truncate(time.Microsecond)
	fact.FinishedAt = fact.FinishedAt.UTC().Truncate(time.Microsecond)
	return actual, modelPointFactHash(fact), nil
}

func verifyDirectModelReceipt(op organizationResourceOperationRow, actual int64, proof string) error {
	var receipt directModelReceipt
	if op.State != "succeeded" || op.OperationType != directModelSettlementOperation || op.CompletedAt == nil ||
		op.RequestFingerprint != proof || json.Unmarshal([]byte(op.ImmutableResult), &receipt) != nil ||
		receipt.Actual != actual || receipt.Charged < 0 || receipt.Charged > actual || receipt.Platform != actual-receipt.Charged {
		return orgresource.ErrInvalidOwnerProof
	}
	canonical, err := json.Marshal(receipt)
	if err != nil || !bytes.Equal(canonical, []byte(op.ImmutableResult)) {
		return orgresource.ErrInvalidOwnerProof
	}
	return nil
}

// ConfirmDirectModelSettlement verifies the original receipt for the
// internal invocation owner, independently of the user's current permissions.
func (r *GormModelInvocationRepository) ConfirmDirectModelSettlement(ctx context.Context, org, invocationID string) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	return r.confirmDirectModelSettlement(ctx, fact)
}

func (r *GormModelInvocationRepository) confirmDirectModelSettlement(ctx context.Context, fact aicapability.InvocationRecord) error {
	actual, proof, err := directModelTerminal(fact)
	if err != nil {
		return err
	}
	var op organizationResourceOperationRow
	if err := r.db.WithContext(ctx).Where("organization_id = ? AND operation_id = ?", fact.TenantID, modelPointKey("finalize", fact.InvocationID)).Take(&op).Error; err != nil {
		return err
	}
	return verifyDirectModelReceipt(op, actual, proof)
}

type directModelSettlementSource interface {
	ClaimDueModelSettlements(context.Context, time.Time) ([]aicapability.DueModelSettlement, error)
	AcknowledgeModelSettlement(context.Context, aicapability.DueModelSettlement) error
}

func (r *GormModelInvocationRepository) recoverDirectModelPoints(ctx context.Context) (int, error) {
	owner, ok := r.owner.(directModelSettlementSource)
	if !ok {
		return 0, nil
	}
	pending, err := owner.ClaimDueModelSettlements(ctx, r.now().UTC())
	if err != nil {
		return 0, err
	}
	var completed int
	var failures []error
	for _, item := range pending {
		fact, err := r.readFact(ctx, item.TenantID, item.InvocationID)
		if err == nil {
			err = r.finalizeDirectModelUsage(ctx, fact)
		}
		if err == nil {
			err = r.confirmDirectModelSettlement(ctx, fact)
		}
		if err == nil {
			err = owner.AcknowledgeModelSettlement(ctx, item)
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		completed++
	}
	return completed, errors.Join(failures...)
}
