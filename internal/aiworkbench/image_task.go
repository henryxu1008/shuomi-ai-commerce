package aiworkbench

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	strictjson "sigs.k8s.io/json"
)

const ImageTaskKind = "product.image.delivery"
const ImageTaskIntentVersion = "workbench-image-reuse-v1"
const ConfirmedImageReuseIntentVersion = "workbench-image-confirmed-reuse-v1"
const limitImageTaskIntentBytes = 8192

// ImageTaskInput is the exact scope the user supplied for an existing-image
// delivery. Its fingerprint is independent of the service's selected photos.
type ImageTaskInput struct {
	Consent *AutonomousImageConsent      `json:"consent,omitempty"`
	Source  asset.SourceSelectionRequest `json:"source"`
	Basis   asset.DeliveryReuseSource    `json:"basis"`
	Count   int                          `json:"count"`
}

// ImageTaskIntent holds the immutable result of planning within ImageTaskInput.
// The original Product Asset service owns the actual file confirmation.
type ImageTaskIntent struct {
	// Digests of exactly the previously reviewed originals, in order. The
	// current review still has to confirm the same rendered bytes.
	ConfirmedPreviewDigests []string                      `json:"confirmedPreviewDigests,omitempty"`
	Autonomous              *AutonomousImageExecution     `json:"autonomous,omitempty"`
	Version                 string                        `json:"version"`
	Key                     string                        `json:"key"`
	MemberID                string                        `json:"memberId"`
	ProductKey              string                        `json:"productKey"`
	Input                   ImageTaskInput                `json:"input"`
	Style                   *imageagent.ProductImageStyle `json:"style,omitempty"`
	Plan                    asset.DeliveryReusePlan       `json:"plan"`
}

func DecodeImageTaskIntent(raw []byte) (ImageTaskIntent, []byte, error) {
	var intent ImageTaskIntent
	if len(raw) == 0 || len(raw) > limitImageTaskIntentBytes || !utf8.Valid(raw) {
		return intent, nil, ErrInvalid
	}
	strict, err := strictjson.UnmarshalStrict(raw, &intent, strictjson.DisallowDuplicateFields, strictjson.DisallowUnknownFields)
	if err != nil || len(strict) != 0 || !intent.valid() {
		return ImageTaskIntent{}, nil, ErrInvalid
	}
	canonical, err := json.Marshal(intent)
	if err != nil || len(canonical) > limitImageTaskIntentBytes ||
		intent.Autonomous != nil && len(canonical) > 7500 {
		return ImageTaskIntent{}, nil, ErrInvalid
	}
	return intent, canonical, nil
}

func (intent ImageTaskIntent) valid() bool {
	if !imageTaskID(intent.Key) || !agent.ValidID(intent.MemberID) || !agent.ValidID(intent.ProductKey) ||
		!intent.Input.Valid() || (intent.Style != nil && !intent.Style.Valid()) || !intent.Plan.ValidFor(intent.Input.Basis, intent.Input.Count) {
		return false
	}
	if intent.Version == ConfirmedImageReuseIntentVersion {
		if intent.Input.Consent == nil || intent.Input.Consent.SingleFill || intent.Autonomous != nil ||
			len(intent.Plan.Slots) != intent.Input.Count || len(intent.ConfirmedPreviewDigests) != intent.Input.Count {
			return false
		}
		for _, digest := range intent.ConfirmedPreviewDigests {
			if !agentconfig.ImageDigest(digest) {
				return false
			}
		}
		return true
	}
	if len(intent.ConfirmedPreviewDigests) != 0 {
		return false
	}
	if intent.Version == AutonomousImageTaskIntentVersion || intent.Version == PurposeBoundImageTaskIntentVersion {
		return intent.Input.Consent != nil && intent.Autonomous != nil &&
			(intent.Version != PurposeBoundImageTaskIntentVersion || intent.Autonomous.UsesDirectSettlement() &&
				intent.Input.Source.ContextKind == asset.ImageDeliveryCollectionSource) &&
			(!intent.Input.Consent.SingleFill || intent.Autonomous.UsesDirectSettlement()) &&
			(intent.Input.Consent.UseAvailablePoints && (intent.Autonomous.AvailablePointCeiling > 0 || intent.Autonomous.UsesDirectSettlement()) ||
				!intent.Input.Consent.UseAvailablePoints && intent.Autonomous.AvailablePointCeiling == 0 && !intent.Autonomous.UsesDirectSettlement()) &&
			intent.Autonomous.valid(intent.Input.Count) && len(intent.Plan.Slots) == 0 &&
			intent.Input.Consent.ReusePriorPlanning == (intent.Autonomous.PriorPlanningTaskID != "") &&
			(intent.Autonomous.PriorPlanningTaskID == "" || intent.Key == imageagent.ProductImagePlanningContinuationKey(intent.Autonomous.PriorPlanningTaskID)) &&
			(intent.Autonomous.ExpectedPlanningOutputVersion() == imageagent.ProductImageObservationPlanVersion ||
				intent.Autonomous.Goals[0].Flexible() == (intent.Style == nil))
	}
	return intent.Version == ImageTaskIntentVersion && intent.Input.Consent == nil && intent.Autonomous == nil
}

func (i ImageTaskInput) Valid() bool {
	s := i.Source
	return (i.Consent == nil || i.Consent.Valid() && i.Basis == asset.DeliveryReuseOriginals) &&
		(i.Basis == asset.DeliveryReuseOriginals || i.Basis == asset.DeliveryReuseApproved) &&
		i.Count >= 1 && i.Count <= asset.ImageDeliveryBatchMaxFiles && asset.ValidImageDeliverySource(s.ContextKind) &&
		s.TargetPlatform == "product" && imageTaskID(s.ItemID) && s.OriginalPublicationID != "" &&
		len(s.OriginalPublicationID) <= 128 && strings.TrimSpace(s.OriginalPublicationID) == s.OriginalPublicationID &&
		s.OriginalSnapshotVersion > 0 && ((s.ApplyReceiptID == "" && s.EffectiveCatalogVersion == s.OriginalSnapshotVersion) ||
		(imageTaskID(s.ApplyReceiptID) && s.EffectiveCatalogVersion > s.OriginalSnapshotVersion))
}

func imageTaskID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}
