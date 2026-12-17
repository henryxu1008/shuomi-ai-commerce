package submissionpersistence

import (
	"context"
	"crypto/subtle"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func shopifyGuardError(err error) error {
	switch {
	case errors.Is(err, shopifyguard.ErrFrozen):
		return submission.ErrExecutionNotFound
	case errors.Is(err, shopifyguard.ErrRestricted):
		return submission.ErrExecutionTargetClaimed
	case err != nil:
		return submission.ErrExecutionUnavailable
	default:
		return nil
	}
}

func requireShopifyGuard(ctx context.Context, tx *gorm.DB, attempt submission.ExecutionAttempt, create bool) error {
	if attempt.Target.Platform != "shopify" {
		return nil
	}
	intent, err := readOfficialAttemptIntent(ctx, tx, attempt)
	if err != nil {
		return err
	}
	source := ""
	if create {
		source = intent.Source.Source.ProductKey
		if intent.Source.Source.Kind == "sds_finished" || collection.IsPODShopifyDraftProductKey(source) {
			// No POD Shopify send without a transaction-verified no-prior-effect
			// contract. Do not affect read-only access to existing evidence.
			return submission.ErrExecutionEvidenceRequired
		}
	}
	binding := intent.Binding
	return shopifyGuardError(shopifyguard.Check(tx, attempt.OrganizationID, binding.Shopify.ShopKey, binding.ConnectionRevision, source))
}

func visibleShopifyAttempt(ctx context.Context, db *gorm.DB, attempt submission.ExecutionAttempt) error {
	if attempt.Target.Platform != "shopify" {
		return nil
	}
	intent, err := readOfficialAttemptIntent(ctx, db, attempt)
	if err != nil {
		return err
	}
	binding := intent.Binding
	return shopifyGuardError(shopifyguard.Visible(db.WithContext(ctx), attempt.OrganizationID, binding.Shopify.ShopKey, binding.ConnectionRevision))
}

// VerifyShopifySend rechecks the original persisted claim and its protected
// target before the one-shot local preparation releases its send permit.
func (r *Repository) VerifyShopifySend(ctx context.Context, claim submission.ExecutionClaim) error {
	if r == nil || !r.immutableOfficialEffects || r.transactionFinalizer {
		return submission.ErrExecutionUnavailable
	}
	_, err := r.write(ctx, func(tx *gorm.DB) (mutation, error) {
		original, found, err := r.findByID(ctx, tx, claim.Scope.OrganizationID, claim.AttemptID, false)
		if err != nil {
			return mutation{}, err
		}
		if !found || original.Target.Platform != "shopify" {
			return mutation{}, submission.ErrExecutionClaimRejected
		}
		if err := requireShopifyGuard(ctx, tx, original, true); err != nil {
			return mutation{}, err
		}
		attempt, _, hash, err := r.lockCurrentAttempt(ctx, tx, claim.Scope.OrganizationID, claim.AttemptID)
		if err != nil {
			return mutation{}, err
		}
		if attempt.FenceEpoch != claim.FenceEpoch || attempt.ClaimOwnerID != claim.OwnerID ||
			subtle.ConstantTimeCompare([]byte(hash), []byte(submission.ExecutionClaimTokenHash(claim.Token))) != 1 ||
			attempt.Status != submission.ExecutionClaimed || !r.now().Before(attempt.LeaseExpiresAt) {
			return mutation{}, submission.ErrExecutionClaimRejected
		}
		if err := r.requireShopifyEffect(ctx, tx, attempt); err != nil {
			return mutation{}, err
		}
		intent, err := readOfficialAttemptIntent(ctx, tx, attempt)
		if err != nil {
			return mutation{}, err
		}
		err = shopifyguard.AdmitDispatch(tx, shopifyguard.Dispatch{Organization: attempt.OrganizationID, ShopKey: intent.Binding.Shopify.ShopKey,
			Generation: intent.Binding.ConnectionRevision, AttemptID: attempt.AttemptID, Epoch: attempt.FenceEpoch})
		if errors.Is(err, shopifyguard.ErrConflict) {
			return mutation{}, submission.ErrExecutionClaimRejected
		}
		if err != nil {
			return mutation{}, submission.ErrExecutionUnavailable
		}
		return mutation{attempt: attempt}, nil
	})
	return err
}

func (r *Repository) requireShopifyEffect(ctx context.Context, tx *gorm.DB, attempt submission.ExecutionAttempt) error {
	intent, saved, err := readCurrentOfficialEffect(ctx, tx, attempt)
	if err != nil {
		return err
	}
	if attempt.Target.Platform == "shopify" && intent.ShopifyChannel != nil {
		enabled, err := shopifyguard.ProjectionEnabled(tx)
		if err != nil || !enabled {
			return submission.ErrExecutionUnavailable
		}
		return r.requireShopifyChannelPhase(ctx, tx, intent, attempt)
	}
	if attempt.Target.Platform != "shopify" || attempt.Action != submission.ShopifyDraftAction {
		return submission.ErrExecutionEvidenceRequired
	}
	if saved.Shopify == nil {
		return submission.ErrExecutionEvidenceRequired
	}
	if initial := saved.Shopify.InitialInventory; initial != nil {
		enabled, e := shopifyguard.ProjectionEnabled(tx)
		if e != nil || !enabled || intent.InitialInventoryHash != initial.Hash() {
			return submission.ErrExecutionEvidenceRequired
		}
	} else if intent.InitialInventoryHash != "" {
		return submission.ErrExecutionEvidenceRequired
	}
	_, raw, err := submission.ShopifyDraftPayload(saved)
	if err != nil || !submission.ShopifyPayloadMatchesIntent(intent, raw) {
		return submission.ErrExecutionEvidenceRequired
	}
	return nil
}
func (r *Repository) requireShopifyChannelPhase(ctx context.Context, tx *gorm.DB, intent submission.OfficialIntent, attempt submission.ExecutionAttempt) error {
	p := intent.ShopifyChannel
	if p == nil || submission.ShopifyChannelActionForKind(intent.Kind) != attempt.Action ||
		!r.now().Before(p.ConfirmationUntil) {
		return submission.ErrExecutionEvidenceRequired
	}
	original, err := r.readOfficialPrecedingReceipt(ctx, tx, attempt.OrganizationID, p.DraftReceiptID, "shopify", p.DraftHash)
	if err != nil || original.Owner != intent.Owner || original.Binding != intent.Binding || original.RecordID != intent.RecordID ||
		original.ProductKey != intent.Source.Source.ProductKey || original.Shopify == nil ||
		original.Shopify.ID != p.ProductID || original.Shopify.Status != "DRAFT" {
		return submission.ErrExecutionEvidenceRequired
	}
	if intent.Kind == submission.ShopifyRepairKind {
		return nil
	}
	rootKey, err := submission.ShopifyChannelConfirmationKey(attempt.OrganizationID, intent.Binding.Shopify.ShopKey, p.ProductID, p.PublicationID)
	if err != nil {
		return err
	}
	root, err := readPersistedOfficialIntent(ctx, tx, attempt.OrganizationID, rootKey)
	if err != nil {
		return submission.ErrExecutionEvidenceRequired
	}
	if p.Recovery != nil {
		if err := r.requireShopifyChannelRecovery(ctx, tx, intent, root, attempt); err != nil {
			return err
		}
	} else if !submission.ShopifyChannelPhaseMatchesRoot(intent, root) {
		return submission.ErrExecutionEvidenceRequired
	}
	if intent.Kind == submission.ShopifyChannelKind {
		activation, err := r.readOfficialPrecedingReceipt(ctx, tx, attempt.OrganizationID, p.ActivationReceiptID, "shopify", "")
		if err != nil || !submission.ShopifyActivationMatchesRoot(activation, root) {
			return submission.ErrExecutionEvidenceRequired
		}
	}
	return nil
}

func (r *Repository) requireShopifyChannelRecovery(ctx context.Context, tx *gorm.DB, intent, root submission.OfficialIntent, attempt submission.ExecutionAttempt) error {
	recovery := intent.ShopifyChannel.Recovery
	alias, err := readPersistedOfficialIntent(ctx, tx, attempt.OrganizationID, submission.ShopifyChannelRequestKey(recovery.OriginKey))
	if err != nil || !submission.ShopifyChannelRecoveryMatchesRoot(intent, root, alias) {
		return submission.ErrExecutionEvidenceRequired
	}
	phaseKey := submission.ShopifyChannelPhaseKey(root.Key, submission.ShopifyChannelKind)
	prior, found, err := r.findByIntent(ctx, tx, attempt.OrganizationID, phaseKey, false)
	if err != nil || !found || prior.AttemptID != recovery.AttemptID || prior.Target != attempt.Target ||
		!submission.CanRecoverShopifyChannel(prior) {
		return submission.ErrExecutionEvidenceRequired
	}
	phase, err := readPersistedOfficialIntent(ctx, tx, attempt.OrganizationID, phaseKey)
	if err != nil || !submission.ShopifyChannelPhaseMatchesRoot(phase, root) ||
		phase.ShopifyChannel.ActivationReceiptID != intent.ShopifyChannel.ActivationReceiptID ||
		prior.PayloadFingerprint != phase.PayloadFingerprint {
		return submission.ErrExecutionEvidenceRequired
	}
	hasDispatch, err := shopifyguard.HasDispatch(tx, shopifyguard.Dispatch{Organization: prior.OrganizationID,
		ShopKey: phase.Binding.Shopify.ShopKey, Generation: phase.Binding.ConnectionRevision, AttemptID: prior.AttemptID, Epoch: prior.FenceEpoch})
	if err != nil || hasDispatch {
		return submission.ErrExecutionEvidenceRequired
	}
	return nil
}
