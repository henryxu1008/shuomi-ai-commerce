package submission

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

const (
	ShopifyRepairKind     = "shopify_repair"
	ShopifyRepairAction   = "add_shopify_collection"
	ShopifyReleaseKind    = "shopify_release"
	ShopifyRequestKind    = "shopify_request"
	ShopifyActivateKind   = "shopify_activate"
	ShopifyChannelKind    = "shopify_channel"
	ShopifyActivateAction = "activate_shopify_product"
	ShopifyChannelAction  = "publish_shopify_channel"
)

type ShopifyRepairPayload struct {
	MessageID          string                         `json:"messageId"`
	CollectionID       string                         `json:"collectionId"`
	SourceID           string                         `json:"sourceId"`
	CompletionEvidence shopify.DeliverySourceEvidence `json:"completionEvidence,omitzero"`
}

func (p ShopifyRepairPayload) Valid() bool {
	return collection.ValidID(p.MessageID) && shopifyNumericGID(p.CollectionID, "Collection") && shopifyNumericGID(p.SourceID, "CollectionConditionsSource") &&
		(p.CompletionEvidence == (shopify.DeliverySourceEvidence{}) || p.CompletionEvidence.Valid())
}

type ShopifyChannelIntent struct {
	Repair              ShopifyRepairPayload    `json:"repair,omitzero"`
	Delivery            shopify.DeliveryProof   `json:"delivery,omitzero"`
	DraftReceiptID      string                  `json:"draftReceiptId"`
	DraftHash           string                  `json:"draftHash"`
	ProductID           string                  `json:"productId"`
	PublicationID       string                  `json:"publicationId"`
	ChannelID           string                  `json:"channelId"`
	PreviewHash         string                  `json:"previewHash"`
	ConfirmationUntil   time.Time               `json:"confirmationUntil"`
	ParentHash          string                  `json:"parentHash,omitempty"`
	ActivationReceiptID string                  `json:"activationReceiptId,omitempty"`
	RequestKey          string                  `json:"requestKey,omitempty"`
	Recovery            *ShopifyChannelRecovery `json:"recovery,omitempty"`
}

type ShopifyChannelRecovery struct {
	AttemptID  string `json:"attemptId"`
	OriginKey  string `json:"originKey"`
	OriginHash string `json:"originHash"`
	RequestKey string `json:"requestKey"`
}

type ShopifyChannelEvidence struct {
	Repair        ShopifyRepairPayload `json:"repair,omitzero"`
	RepairDigest  string               `json:"repairDigest,omitempty"`
	ProductID     string               `json:"productId"`
	PublicationID string               `json:"publicationId"`
	Active        bool                 `json:"active"`
	Published     bool                 `json:"published"`
	RecoveryFrom  string               `json:"recoveryFrom,omitempty"`
}

func shopifyNumericGID(value, kind string) bool {
	number, ok := strings.CutPrefix(value, "gid://shopify/"+kind+"/")
	if !ok || number == "" || number[0] < '1' || number[0] > '9' {
		return false
	}
	_, err := strconv.ParseUint(number, 10, 64)
	return err == nil
}

func ShopifyChannelConfirmationKey(org, shop, product, publication string) (string, error) {
	if !authidentity.IsBoundedIdentifier(org) || !collection.ValidID(shop) || !shopifyNumericGID(product, "Product") || !shopifyNumericGID(publication, "Publication") {
		return "", ErrExecutionInvalid
	}
	return "shopify-release-" + digestExecutionParts(org, shop, product, publication), nil
}

func ShopifyRepairTarget(org, shop, product string) (ExecutionTarget, error) {
	if !authidentity.IsBoundedIdentifier(org) || !collection.ValidID(shop) || !shopifyNumericGID(product, "Product") {
		return ExecutionTarget{}, ErrExecutionInvalid
	}
	return ExecutionTarget{Platform: "shopify", StoreID: shop, SubjectID: "shopify-repair-" + digestExecutionParts(org, shop, product)}, nil
}
func ShopifyChannelExecutionTarget(org, shop, product, publication, kind string) (ExecutionTarget, error) {
	key, err := ShopifyChannelConfirmationKey(org, shop, product, publication)
	if err != nil {
		return ExecutionTarget{}, err
	}
	target := ExecutionTarget{Platform: "shopify", StoreID: shop}
	switch kind {
	case ShopifyRepairKind:
		return ShopifyRepairTarget(org, shop, product)
	case ShopifyReleaseKind, ShopifyRequestKind:
		target.SubjectID = key
	case ShopifyActivateKind:
		target.SubjectID = "shopify-activate-" + digestExecutionParts(org, shop, product)
	case ShopifyChannelKind:
		target.SubjectID = "shopify-channel-" + digestExecutionParts(org, shop, product, publication)
	default:
		return ExecutionTarget{}, ErrExecutionInvalid
	}
	return target, nil
}

func ShopifyChannelActionForKind(kind string) string {
	switch kind {
	case ShopifyRepairKind:
		return ShopifyRepairAction
	case ShopifyActivateKind:
		return ShopifyActivateAction
	case ShopifyChannelKind:
		return ShopifyChannelAction
	default:
		return ""
	}
}

func ShopifyChannelPhaseKey(root, kind string) string {
	if kind == ShopifyRepairKind || ShopifyChannelActionForKind(kind) == "" {
		return ""
	}
	return kind + "-" + digestExecutionParts(root, kind)
}

func ShopifyChannelRecoveryKey(root, previous string) string {
	return "shopify-channel-recovery-" + digestExecutionParts(root, previous)
}

func CanRecoverShopifyChannel(attempt ExecutionAttempt) bool {
	if ValidatePersistedExecutionAttempt(attempt) != nil || attempt.Action != ShopifyChannelAction ||
		attempt.Status != ExecutionNotSent || attempt.Evidence == nil {
		return false
	}
	return attempt.Evidence.Reason == NoSendFactsChanged || attempt.Evidence.Reason == NoSendPreflightUnavailable
}

func ShopifyChannelPayload(value OfficialIntent) []byte {
	raw, _ := json.Marshal([]any{value.Kind, value.Owner, value.RecordID, value.RecordHash, value.Source, value.Binding, value.Target, value.ShopifyChannel})
	return raw
}

func shopifyChannelPayloadFingerprint(value OfficialIntent) string {
	action := ShopifyChannelActionForKind(value.Kind)
	if action == "" {
		action = ShopifyReleaseKind
	}
	return digestExecutionParts(value.Target.Platform, value.Target.StoreID, value.Target.SubjectID, action, string(ShopifyChannelPayload(value)))
}

func validateShopifyChannelIntent(v OfficialIntent) error {
	p := v.ShopifyChannel
	if p == nil || p.Delivery != (shopify.DeliveryProof{}) && !p.Delivery.Valid() || !v.Binding.ValidShopifyApplication() || !collection.ValidID(p.DraftReceiptID) ||
		!isExecutionDigest(p.DraftHash) || !isExecutionDigest(p.PreviewHash) || !shopifyNumericGID(p.ChannelID, "Channel") ||
		!p.ConfirmationUntil.After(v.CreatedAt) || p.ConfirmationUntil.After(v.CreatedAt.Add(5*time.Minute)) ||
		v.Amazon != nil || v.Shelf != nil || v.Image != nil || v.TikTok != nil || v.Walmart != nil ||
		v.TemuImage != nil || len(v.TemuImages) != 0 || v.TemuRenewalFrom != "" {
		return ErrExecutionEvidenceRequired
	}
	root, err := ShopifyChannelConfirmationKey(v.Owner.OrganizationID, v.Binding.Shopify.ShopKey, p.ProductID, p.PublicationID)
	if err != nil {
		return err
	}
	target, err := ShopifyChannelExecutionTarget(v.Owner.OrganizationID, v.Binding.Shopify.ShopKey, p.ProductID, p.PublicationID, v.Kind)
	if err != nil || v.Target != target || v.PayloadFingerprint != shopifyChannelPayloadFingerprint(v) {
		return ErrExecutionEvidenceRequired
	}
	if v.Kind == ShopifyRepairKind {
		if v.Key == target.SubjectID && p.Delivery.Version == 1 && p.Delivery.Valid() && p.Repair.Valid() && p.Recovery == nil && collection.ValidID(p.RequestKey) && p.ParentHash == "" && p.ActivationReceiptID == "" {
			return nil
		}
		return ErrExecutionEvidenceRequired
	}
	if p.Repair != (ShopifyRepairPayload{}) {
		return ErrExecutionEvidenceRequired
	}
	if recovery := p.Recovery; recovery != nil {
		if v.Kind != ShopifyChannelKind || !collection.ValidID(recovery.AttemptID) || !collection.ValidID(recovery.OriginKey) ||
			!isExecutionDigest(recovery.OriginHash) || !collection.ValidID(recovery.RequestKey) || p.RequestKey != "" ||
			v.Key != ShopifyChannelRecoveryKey(root, recovery.AttemptID) || !isExecutionDigest(p.ParentHash) ||
			!collection.ValidID(p.ActivationReceiptID) {
			return ErrExecutionEvidenceRequired
		}
		return nil
	}
	if v.Kind == ShopifyRequestKind {
		if collection.ValidID(p.RequestKey) && v.Key == ShopifyChannelRequestKey(p.RequestKey) &&
			isExecutionDigest(p.ParentHash) && p.ActivationReceiptID == "" {
			return nil
		}
		return ErrExecutionEvidenceRequired
	}
	if p.RequestKey != "" {
		return ErrExecutionEvidenceRequired
	}
	if v.Kind == ShopifyReleaseKind {
		if v.Key == root && p.ParentHash == "" && p.ActivationReceiptID == "" {
			return nil
		}
		return ErrExecutionEvidenceRequired
	}
	if v.Key != ShopifyChannelPhaseKey(root, v.Kind) || !isExecutionDigest(p.ParentHash) ||
		v.Kind == ShopifyActivateKind && p.ActivationReceiptID != "" || v.Kind == ShopifyChannelKind && !collection.ValidID(p.ActivationReceiptID) {
		return ErrExecutionEvidenceRequired
	}
	return nil
}

func PrepareShopifyChannelConfirmation(ctx context.Context, proof preparation.AuthorizedSource, saved record.TargetRecord, original OfficialReceipt, publicationID, channelID, previewHash string, until, now time.Time, delivery shopify.DeliveryProof) (OfficialIntentCommit, error) {
	owner, source, _, err := proof.Read(ctx)
	if err != nil || ValidateOfficialReceipt(original) != nil || original.Owner != owner || original.Shopify == nil || original.Shopify.Status != "DRAFT" ||
		source != saved.Source || original.RecordID != saved.ID || original.Binding != saved.Merchant ||
		original.ProductKey != source.Source.ProductKey || record.IsLocalTrial(saved) || !record.PublicationReady(saved) {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	target, err := ShopifyChannelExecutionTarget(owner.OrganizationID, saved.Merchant.Shopify.ShopKey, original.Shopify.ID, publicationID, ShopifyReleaseKind)
	if err != nil {
		return OfficialIntentCommit{}, err
	}
	body := OfficialIntent{Key: target.SubjectID, Owner: owner, Kind: ShopifyReleaseKind, RecordID: saved.ID, RecordHash: collection.Digest(saved),
		Source: source, Target: target, Binding: saved.Merchant, CreatedAt: now.UTC().Truncate(time.Microsecond), ShopifyChannel: &ShopifyChannelIntent{
			DraftReceiptID: original.ID, DraftHash: collection.Digest(original), ProductID: original.Shopify.ID, PublicationID: publicationID,
			Delivery: delivery, ChannelID: channelID, PreviewHash: previewHash, ConfirmationUntil: until.UTC().Truncate(time.Microsecond),
		}}
	return sealShopifyChannelIntent(proof, body)
}

func PrepareShopifyRepair(ctx context.Context, proof preparation.AuthorizedSource, saved record.TargetRecord, original OfficialReceipt, publicationID, channelID, previewHash string, until, now time.Time, delivery shopify.DeliveryProof, payload ShopifyRepairPayload, requestKey string) (OfficialIntentCommit, error) {
	root, err := PrepareShopifyChannelConfirmation(ctx, proof, saved, original, publicationID, channelID, previewHash, until, now, delivery)
	if err != nil {
		return OfficialIntentCommit{}, err
	}
	body, err := root.Read(ctx)
	if err != nil {
		return OfficialIntentCommit{}, err
	}
	target, err := ShopifyChannelExecutionTarget(body.Owner.OrganizationID, body.Binding.Shopify.ShopKey, body.ShopifyChannel.ProductID, publicationID, ShopifyRepairKind)
	if err != nil {
		return OfficialIntentCommit{}, err
	}
	body.Target, body.Key, body.Kind = target, target.SubjectID, ShopifyRepairKind
	body.ShopifyChannel.Repair, body.ShopifyChannel.RequestKey = payload, requestKey
	return sealShopifyChannelIntent(proof, body)
}

func PrepareShopifyChannelPhase(ctx context.Context, proof preparation.AuthorizedSource, root OfficialIntent, kind string, activation *OfficialReceipt) (OfficialIntentCommit, error) {
	owner, source, _, err := proof.Read(ctx)
	if err != nil || ValidateOfficialIntent(root) != nil || root.Kind != ShopifyReleaseKind || owner != root.Owner || source != root.Source {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	body := root
	p := *root.ShopifyChannel
	p.ParentHash = collection.Digest(root)
	switch kind {
	case ShopifyActivateKind:
		if activation != nil {
			return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
		}
	case ShopifyChannelKind:
		if activation == nil || !ShopifyActivationMatchesRoot(*activation, root) {
			return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
		}
		p.ActivationReceiptID = activation.ID
	default:
		return OfficialIntentCommit{}, ErrExecutionInvalid
	}
	body.Target, err = ShopifyChannelExecutionTarget(owner.OrganizationID, root.Binding.Shopify.ShopKey, p.ProductID, p.PublicationID, kind)
	if err != nil {
		return OfficialIntentCommit{}, err
	}
	body.Kind, body.Key, body.ShopifyChannel = kind, ShopifyChannelPhaseKey(root.Key, kind), &p
	return sealShopifyChannelIntent(proof, body)
}

func PrepareShopifyChannelRecovery(ctx context.Context, proof preparation.AuthorizedSource, root, alias OfficialIntent, previous ExecutionAttempt,
	activation OfficialReceipt, key, previewHash string, until, now time.Time, delivery shopify.DeliveryProof,
) (OfficialIntentCommit, error) {
	phase, err := PrepareShopifyChannelPhase(ctx, proof, root, ShopifyChannelKind, &activation)
	if err != nil || !ShopifyChannelRequestMatchesRoot(alias, root) || !CanRecoverShopifyChannel(previous) {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	body := phase.intent
	if previous.OrganizationID != body.Owner.OrganizationID || previous.IntentKey != body.Key ||
		previous.Target != body.Target || previous.PayloadFingerprint != body.PayloadFingerprint {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	body.Key = ShopifyChannelRecoveryKey(root.Key, previous.AttemptID)
	body.CreatedAt = now.UTC().Truncate(time.Microsecond)
	p := body.ShopifyChannel
	if !validRecoveryDelivery(p.Delivery, delivery) {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	p.Delivery = delivery
	p.PreviewHash, p.ConfirmationUntil = previewHash, until.UTC().Truncate(time.Microsecond)
	p.Recovery = &ShopifyChannelRecovery{AttemptID: previous.AttemptID, OriginKey: alias.ShopifyChannel.RequestKey,
		OriginHash: collection.Digest(alias), RequestKey: key}
	return sealShopifyChannelIntent(proof, body)
}

func sealShopifyChannelIntent(proof preparation.AuthorizedSource, body OfficialIntent) (OfficialIntentCommit, error) {
	body.PayloadFingerprint = shopifyChannelPayloadFingerprint(body)
	body.InputHash = OfficialIntentInputHash(body)
	if ValidateOfficialIntent(body) != nil {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	return OfficialIntentCommit{source: proof, intent: body, hash: collection.Digest(body)}, nil
}

func ShopifyActivationMatchesRoot(activation OfficialReceipt, root OfficialIntent) bool {
	return root.ShopifyChannel != nil && root.Kind == ShopifyReleaseKind && ValidateOfficialReceipt(activation) == nil &&
		activation.Owner == root.Owner && activation.Binding == root.Binding && activation.RecordID == root.RecordID &&
		activation.Kind == ShopifyActivateKind && activation.IntentKey == ShopifyChannelPhaseKey(root.Key, ShopifyActivateKind) &&
		activation.ShopifyChannel != nil && activation.ShopifyChannel.ProductID == root.ShopifyChannel.ProductID &&
		activation.ShopifyChannel.PublicationID == root.ShopifyChannel.PublicationID
}

func ShopifyChannelPhaseMatchesRoot(child, root OfficialIntent) bool {
	if ValidateOfficialIntent(root) != nil || root.Kind != ShopifyReleaseKind || ValidateOfficialIntent(child) != nil ||
		ShopifyChannelActionForKind(child.Kind) == "" || child.Owner != root.Owner || child.Binding != root.Binding ||
		child.RecordID != root.RecordID || child.RecordHash != root.RecordHash || child.Source != root.Source ||
		child.Key != ShopifyChannelPhaseKey(root.Key, child.Kind) || child.ShopifyChannel.ParentHash != collection.Digest(root) {
		return false
	}
	p := *child.ShopifyChannel
	p.ParentHash, p.ActivationReceiptID = "", ""
	return p == *root.ShopifyChannel
}

func ShopifyChannelRecoveryMatchesRoot(child, root, alias OfficialIntent) bool {
	if ValidateOfficialIntent(child) != nil || child.Kind != ShopifyChannelKind || child.ShopifyChannel.Recovery == nil ||
		!ShopifyChannelRequestMatchesRoot(alias, root) || child.Owner != root.Owner || child.Binding != root.Binding ||
		child.RecordID != root.RecordID || child.RecordHash != root.RecordHash || child.Source != root.Source {
		return false
	}
	p := *child.ShopifyChannel
	recovery := p.Recovery
	if recovery.OriginKey != alias.ShopifyChannel.RequestKey || recovery.OriginHash != collection.Digest(alias) ||
		p.ParentHash != collection.Digest(root) {
		return false
	}
	if !validRecoveryDelivery(root.ShopifyChannel.Delivery, p.Delivery) {
		return false
	}
	p.ParentHash, p.ActivationReceiptID, p.Recovery = "", "", nil
	p.PreviewHash, p.ConfirmationUntil = root.ShopifyChannel.PreviewHash, root.ShopifyChannel.ConfirmationUntil
	p.Delivery = root.ShopifyChannel.Delivery
	return p == *root.ShopifyChannel
}

func validRecoveryDelivery(original, next shopify.DeliveryProof) bool {
	// Previously saved successors retain their exact proof. A new proof
	// can only refresh the originally authorized destination.
	return original == next || original.Valid() && next.Valid() &&
		next.Version == shopify.DeliveryPublicationProofVersion && original.Destination() == next.Destination()
}

func ShopifyChannelRequestKey(key string) string {
	return "shopify-command-" + digestExecutionParts(key)
}

// ShopifyChannelRequestMatchesRoot verifies the separately confirmed preview
// and compares its frozen release with the canonical release for the draft.
func ShopifyChannelRequestMatchesRoot(request, root OfficialIntent) bool {
	if request.Kind != ShopifyRequestKind || root.Kind != ShopifyReleaseKind ||
		ValidateOfficialIntent(request) != nil || ValidateOfficialIntent(root) != nil ||
		request.Owner != root.Owner || request.Target != root.Target || request.Binding != root.Binding ||
		request.RecordID != root.RecordID || request.RecordHash != root.RecordHash || request.Source != root.Source {
		return false
	}
	preview := *request.ShopifyChannel
	parentHash := preview.ParentHash
	preview.ParentHash, preview.RequestKey = "", ""
	proposed := request
	proposed.Kind, proposed.Key, proposed.ShopifyChannel = ShopifyReleaseKind, root.Key, &preview
	if OfficialIntentInputHash(proposed) != parentHash {
		return false
	}
	// Two previews may have different expiry times and therefore different
	// hashes. Every other part of the original authorization remains fixed.
	preview.PreviewHash = root.ShopifyChannel.PreviewHash
	preview.ConfirmationUntil = root.ShopifyChannel.ConfirmationUntil
	return preview == *root.ShopifyChannel
}

func PrepareShopifyChannelRequest(ctx context.Context, proof preparation.AuthorizedSource, root OfficialIntent, key string) (OfficialIntentCommit, error) {
	owner, source, _, err := proof.Read(ctx)
	if err != nil || ValidateOfficialIntent(root) != nil || root.Kind != ShopifyReleaseKind ||
		owner != root.Owner || source != root.Source || !collection.ValidID(key) {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	body := root
	p := *root.ShopifyChannel
	p.ParentHash = root.InputHash
	p.RequestKey = key
	body.Kind, body.Key, body.ShopifyChannel = ShopifyRequestKind, ShopifyChannelRequestKey(key), &p
	return sealShopifyChannelIntent(proof, body)
}

// The immutable, normalized provider response is independent of the final receipt.
type ShopifyRepairResponse struct {
	Digest   string `json:"digest"`
	JobID    string `json:"jobId,omitempty"`
	Rejected bool   `json:"rejected,omitempty"`
}

func (r ShopifyRepairResponse) Valid() bool {
	id, job := strings.CutPrefix(r.JobID, "gid://shopify/Job/")
	if r.Rejected {
		return r.JobID == "" && isExecutionDigest(r.Digest)
	}
	return isExecutionDigest(r.Digest) && (r.JobID == "" || shopifyNumericGID(r.JobID, "Job") || job && collection.ValidID(id) && len(id) == 36)
}
