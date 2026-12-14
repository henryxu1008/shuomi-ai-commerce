package submission

import (
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func validateShopifyChannelReceipt(value OfficialReceipt) error {
	result := value.ShopifyChannel
	if result == nil || value.Target.Platform != "shopify" || !value.Binding.ValidShopifyApplication() ||
		!collection.ValidID(value.RecordID) || value.ProductKey == "" || value.Kind != ShopifyRepairKind && !result.Active ||
		value.Kind == ShopifyChannelKind && !result.Published || ShopifyChannelActionForKind(value.Kind) == "" ||
		value.Shopify != nil || value.Shelf != nil || value.Image != nil || value.TikTok != nil || value.Walmart != nil ||
		value.TemuImage != nil || value.TemuProduct != nil || value.Product.SPUName != "" || len(value.Product.SKCs) != 0 ||
		value.ResponseHash != collection.Digest(*result) {
		return ErrExecutionEvidenceRequired
	}
	target, err := ShopifyChannelExecutionTarget(value.Owner.OrganizationID, value.Binding.Shopify.ShopKey, result.ProductID, result.PublicationID, value.Kind)
	if err != nil || target != value.Target {
		return ErrExecutionEvidenceRequired
	}
	root, err := ShopifyChannelConfirmationKey(value.Owner.OrganizationID, value.Binding.Shopify.ShopKey, result.ProductID, result.PublicationID)
	if err != nil {
		return ErrExecutionEvidenceRequired
	}
	if value.Kind == ShopifyRepairKind {
		if value.IntentKey != target.SubjectID || result.Active || result.Published || !result.Repair.Valid() || !isExecutionDigest(result.RepairDigest) || result.RecoveryFrom != "" {
			return ErrExecutionEvidenceRequired
		}
		return nil
	}
	if result.Repair != (ShopifyRepairPayload{}) || result.RepairDigest != "" {
		return ErrExecutionEvidenceRequired
	}
	if result.RecoveryFrom != "" {
		if value.Kind != ShopifyChannelKind || !collection.ValidID(result.RecoveryFrom) ||
			value.IntentKey != ShopifyChannelRecoveryKey(root, result.RecoveryFrom) {
			return ErrExecutionEvidenceRequired
		}
	} else if value.IntentKey != ShopifyChannelPhaseKey(root, value.Kind) {
		return ErrExecutionEvidenceRequired
	}
	return nil
}

func ShopifyChannelReceiptMatchesIntent(receipt OfficialReceipt, intent OfficialIntent) bool {
	result, p := receipt.ShopifyChannel, intent.ShopifyChannel
	if result == nil || p == nil {
		return false
	}
	recoveryFrom := ""
	if p.Recovery != nil {
		recoveryFrom = p.Recovery.AttemptID
	}
	return result.Repair == p.Repair && result.RecoveryFrom == recoveryFrom && receipt.RecordID == intent.RecordID &&
		receipt.Kind == intent.Kind && receipt.ProductKey == intent.Source.Source.ProductKey &&
		result.ProductID == p.ProductID && result.PublicationID == p.PublicationID
}

func shopifyChannelReceipt(intent OfficialIntent, attempt ExecutionAttempt, result ShopifyChannelEvidence) (OfficialReceipt, error) {
	action := ShopifyChannelActionForKind(intent.Kind)
	if ValidateOfficialIntent(intent) != nil || action == "" || ValidatePersistedExecutionAttempt(attempt) != nil ||
		attempt.Action != action || attempt.OrganizationID != intent.Owner.OrganizationID || attempt.IntentKey != intent.Key ||
		attempt.Target != intent.Target || attempt.PayloadFingerprint != intent.PayloadFingerprint {
		return OfficialReceipt{}, ErrExecutionEvidenceRequired
	}
	if recovery := intent.ShopifyChannel.Recovery; recovery != nil {
		result.RecoveryFrom = recovery.AttemptID
	}
	body := OfficialReceipt{ID: attempt.AttemptID, Owner: intent.Owner, Kind: intent.Kind, RecordID: intent.RecordID, ProductKey: intent.Source.Source.ProductKey,
		Binding: intent.Binding, Target: intent.Target, IntentKey: intent.Key, PayloadFingerprint: intent.PayloadFingerprint,
		ShopifyChannel: &result, ResponseHash: collection.Digest(result), ObservedAt: time.Now().UTC().Truncate(time.Microsecond)}
	if ValidateOfficialReceipt(body) != nil || !ShopifyChannelReceiptMatchesIntent(body, intent) {
		return OfficialReceipt{}, ErrExecutionEvidenceRequired
	}
	return body, nil
}

func NewShopifyChannelCompletion(intent OfficialIntent, attempt ExecutionAttempt, claim ExecutionClaim, result ShopifyChannelEvidence) (OfficialCompletion, error) {
	if intent.Kind == ShopifyRepairKind {
		return OfficialCompletion{}, ErrExecutionEvidenceRequired
	}
	body, err := shopifyChannelReceipt(intent, attempt, result)
	if err != nil {
		return OfficialCompletion{}, err
	}
	if _, err := completionBase(intent.Owner, intent.Binding, attempt, claim, ShopifyChannelPayload(intent), ShopifyChannelActionForKind(intent.Kind)); err != nil {
		return OfficialCompletion{}, err
	}
	return sealOfficialCompletion(claim, body)
}

func NewShopifyChannelResolution(intent OfficialIntent, attempt ExecutionAttempt, result ShopifyChannelEvidence) (OfficialResolution, error) {
	if attempt.Status != ExecutionOutcomeUnknown {
		return OfficialResolution{}, ErrExecutionEvidenceRequired
	}
	body, err := shopifyChannelReceipt(intent, attempt, result)
	if err != nil {
		return OfficialResolution{}, err
	}
	data := OfficialResolutionData{Receipt: body, FenceEpoch: attempt.FenceEpoch, IntentHash: collection.Digest(intent), RecordHash: intent.RecordHash}
	return OfficialResolution{data: data, hash: collection.Digest(data), expiresAt: time.Now().Add(5 * time.Second)}, nil
}
