package orgresourceadapter

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
)

const imageDirectFinalize = "image_generation_actual_finalize"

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
