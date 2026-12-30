package orgresourceadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
)

const imageDirectFinalize = "image_generation_actual_finalize"

// CheckGenerationDirectSpend checks current funding at the send boundary.
// An exact hold counts as funded even when it used the last available point.
func (r *GormImageGenerationRepository) CheckGenerationDirectSpend(ctx context.Context, intent imageagent.GenerationIntent) error {
	if !intent.UsesDirectSettlement() {
		return orgresource.ErrInvalidOwnerProof
	}
	now := r.now()
	if !orgresource.AIPointMonthStart(now).Equal(intent.MonthStart) {
		return orgresource.ErrMemberLimitVersionConflict
	}
	org := intent.Identity.TenantID
	var bucket organizationResourceBucketRow
	err := r.db.WithContext(ctx).Where("organization_id = ? AND resource_type = ?", org, orgresource.ResourceAIPoint).Take(&bucket).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return imageGenerationPointsDenial(orgresource.ErrInsufficientBalance)
	}
	if err != nil {
		return err
	}
	if !intent.ReserveBeforeSend && bucket.Available <= 0 {
		return imageGenerationPointsDenial(orgresource.ErrInsufficientBalance)
	}
	if err := validResourceQuantityUnit(string(orgresource.ResourceAIPoint), bucket.QuantityUnit); err != nil {
		return err
	}
	limits := &GormMemberLimitRepository{runner: r.runner, now: func() time.Time { return now }}
	limit, err := limits.ReadMonthlyLimit(ctx, org, intent.MemberID)
	if errors.Is(err, orgresource.ErrMemberLimitUnavailable) {
		return errors.Join(err, imageagent.ErrAutonomousImagePointsInsufficient)
	}
	if err != nil {
		return err
	}
	if limit.UnitVersion != orgresource.AIPointQuantityUnitV1 {
		return orgresource.ErrAIPointUnitVersion
	}
	if limit.Version != intent.LimitVersion {
		return orgresource.ErrMemberLimitVersionConflict
	}
	if intent.ReserveBeforeSend {
		fact, err := r.readFact(ctx, intent.Identity)
		if err != nil {
			return err
		}
		if fact.Intent != intent || fact.State != imageagent.GenerationPrepared || fact.Reservation.ReservationID == "" ||
			bucket.Available < 0 || bucket.Reserved < intent.Points || limit.Consumed < 0 || limit.Reserved < intent.Points ||
			limit.MonthlyLimit < limit.Consumed || limit.MonthlyLimit-limit.Consumed < limit.Reserved {
			return orgresource.ErrInvalidOwnerProof
		}
		var hold organizationResourceReservationRow
		if err := r.db.WithContext(ctx).Where("organization_id = ? AND reservation_id = ?", org, fact.Reservation.ReservationID).Take(&hold).Error; err != nil {
			return err
		}
		if !matchesImageReservation(fact, hold) || hold.State != string(orgresource.ReservationReserved) {
			return orgresource.ErrInvalidOwnerProof
		}
		return nil
	}
	if limit.Consumed < 0 || limit.Reserved < 0 || limit.MonthlyLimit <= limit.Consumed || limit.MonthlyLimit-limit.Consumed <= limit.Reserved {
		return imageGenerationPointsDenial(orgresource.ErrMemberLimitExceeded)
	}
	return nil
}

func (r *GormImageGenerationRepository) finalizeDirectImageGeneration(ctx context.Context, fact imageagent.GenerationFact, actual int64) (imageagent.GenerationSettlementReceipt, error) {
	intent := fact.Intent
	org := intent.Identity.TenantID
	proof := fact.TerminalProofDigest()
	var receipt imageagent.GenerationSettlementReceipt
	err := r.runner.run(ctx, func(tx *gorm.DB) error {
		op, err := lockFixedResourceOperation(tx, org, "image-finalize:"+fact.IntentID, imageDirectFinalize, proof)
		if err != nil {
			return err
		}
		switch op.State {
		case "succeeded":
			if err := json.Unmarshal([]byte(op.ImmutableResult), &receipt); err != nil {
				return err
			}
			canonical, err := json.Marshal(receipt)
			if err != nil || !bytes.Equal(canonical, []byte(op.ImmutableResult)) {
				return orgresource.ErrInvalidOwnerProof
			}
			_, err = fact.BindSettlement(receipt)
			return err
		case "processing":
		default:
			return orgresource.ErrIdempotencyKeyConflict
		}

		now := r.now().UTC()
		receipt = imageagent.GenerationSettlementReceipt{
			SettlementVersion: intent.SettlementVersion, UnitVersion: intent.Billing.OfficialTariff.UnitVersion,
			IntentID: fact.IntentID, Fingerprint: fact.Fingerprint, OperationID: op.OperationID,
			ProofDigest: proof, State: "no_charge",
		}
		if fact.State == imageagent.GenerationSucceeded {
			debit, err := applyDirectAIPointDebit(tx, directAIPointDebit{
				organization: org, member: intent.MemberID, source: "image_generation_v1",
				identity: fact.IntentID, operation: op.OperationID, reason: string(imageSettlementCommit),
				occurredAt: intent.MonthStart, actual: actual,
			}, now)
			if err != nil {
				return err
			}
			receipt.State, receipt.ActualMicropoints, receipt.Points = "committed", debit.Actual, debit.Charged
		}
		if _, err := fact.BindSettlement(receipt); err != nil {
			return err
		}
		payload, err := json.Marshal(receipt)
		if err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			MemberID     string                                 `json:"memberId"`
			RunID        string                                 `json:"runId"`
			PriceVersion string                                 `json:"priceVersion"`
			Receipt      imageagent.GenerationSettlementReceipt `json:"receipt"`
		}{intent.MemberID, intent.Identity.RunID, intent.PriceVersion, receipt})
		if err != nil {
			return err
		}
		if err := tx.Create(&organizationResourceAuditLogRow{
			OrganizationID: org, OperationID: op.OperationID, Action: imageDirectFinalize,
			ActorID: intent.Identity.OwnerUserID, ApprovalEvidenceID: proof, Payload: string(audit), CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		return completeImageOperation(tx, op, string(payload), now)
	})
	if err != nil {
		return imageagent.GenerationSettlementReceipt{}, err
	}
	return receipt, nil
}
