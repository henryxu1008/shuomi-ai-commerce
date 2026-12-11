package asset

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

const (
	ImageDeliverySupplySource     = "supply"
	ImageDeliveryCollectionSource = "own_product"
	ImageDeliveryObjectPrefix     = "product-image-delivery/"
	ImageDeliveryBatchSpec        = "product-image-square-png-batch-v2"
	ImageDeliveryBatchMaxFiles    = 12
	ImageDeliveryPayloadLimit     = 24 << 10
)

var (
	ErrDeliveryInput              = errors.New("invalid file delivery request")
	ErrDeliveryPointsInsufficient = errors.New("insufficient AI points for image delivery")
	ErrDeliveryPreviewChanged     = errors.New("file delivery preview changed")
	ErrDeliveryNotFound           = errors.New("file delivery not found")
	ErrDeliveryPending            = errors.New("file delivery outcome pending")
	ErrDeliveryAlreadyClaimed     = errors.New("delivery write already claimed")
	ErrDeliveryObjectMissing      = errors.New("file delivery archive missing")
	ErrDeliveryQuota              = errors.New("file delivery exceeds remaining enterprise storage")
	ErrDeliveryBatchDisabled      = errors.New("new multi-image deliveries are disabled")
)

type DeliveryMaterial struct {
	ExistingTaskID   string          `json:"existingTaskId,omitempty"`
	SourceID         string          `json:"sourceId,omitempty"`
	ApprovalActionID string          `json:"approvalActionId,omitempty"`
	AssetID          string          `json:"assetId,omitempty"`
	Candidate        *ImageSetChoice `json:"candidate,omitempty"`
}

func (material DeliveryMaterial) valid() bool {
	id := func(s string) bool { return s != "" && len(s) <= 256 && s == strings.TrimSpace(s) }
	if material.ExistingTaskID != "" {
		return validDeliveryID(material.ExistingTaskID) && material.SourceID == "" && material.AssetID == "" &&
			material.ApprovalActionID == "" && material.Candidate == nil
	}
	if material.Candidate != nil {
		c := material.Candidate
		return material.SourceID == "" && material.AssetID == "" && material.ApprovalActionID == "" &&
			c.Kind == "generated" && id(c.RunID) && id(c.SlotID) && id(c.AssetID) && c.PlanRevision > 0 &&
			c.Attempt > 0 && imageSetDigest(c.ResultDigest) && c.SourceID == "" && c.ApprovalActionID == "" &&
			c.ManualMedia == nil && c.GenericHead == nil && c.OfficialPlacement == nil && c.Presentation == (ImagePresentation{})
	}
	if material.SourceID != "" {
		return id(material.SourceID) && material.ApprovalActionID == "" && material.AssetID == ""
	}
	return id(material.ApprovalActionID) && id(material.AssetID)
}

type DeliverySlot struct {
	Material DeliveryMaterial `json:"material"`
	Edit     DeliveryEdit     `json:"edit"`
}

type DeliverySelection struct {
	Source SourceSelectionRequest `json:"source"`
	Slots  []DeliverySlot         `json:"slots"`
	Spec   string                 `json:"spec,omitempty"`
}

func (selection DeliverySelection) specification() string {
	if selection.Spec == "" {
		return ImageDeliverySpec
	}
	return selection.Spec
}

func ValidImageDeliverySource(kind string) bool {
	return kind == ImageDeliverySupplySource || kind == ImageDeliveryCollectionSource
}

func (selection DeliverySelection) valid() bool {
	if !ValidImageDeliverySource(selection.Source.ContextKind) || selection.Source.TargetPlatform != "product" ||
		selection.Source.ItemID == "" || selection.Source.OriginalPublicationID == "" ||
		selection.Source.OriginalSnapshotVersion == 0 || selection.Source.EffectiveCatalogVersion == 0 ||
		(selection.Spec != "" && selection.Spec != ImageDeliveryBatchSpec) ||
		!validDeliveryFileCount(selection.specification(), len(selection.Slots)) {
		return false
	}
	var run ImageSetResultBinding
	for _, slot := range selection.Slots {
		if !slot.Material.valid() || !slot.Edit.valid() {
			return false
		}
		if c := slot.Material.Candidate; c != nil {
			next := ImageSetResultBinding{RunID: c.RunID, PlanRevision: c.PlanRevision, ResultDigest: c.ResultDigest}
			if run.RunID != "" && run != next {
				return false
			}
			run = next
		}
	}
	return true
}

type DeliveryConfirm struct {
	Selection      DeliverySelection `json:"selection"`
	PreviewDigests []string          `json:"previewDigests"`
	ActionID       string            `json:"actionId"`
}

type DeliveryFile struct {
	InputSHA256   string `json:"inputSha256"`
	OutputSHA256  string `json:"outputSha256"`
	PreviewDigest string `json:"previewDigest"`
	Bytes         int    `json:"bytes"`
}

type DeliveryPreview struct {
	File DeliveryFile
	PNG  []byte
}

type DeliveryManifest struct {
	Spec     string         `json:"spec"`
	Renderer string         `json:"renderer"`
	Files    []DeliveryFile `json:"files"`
	Bytes    int            `json:"bytes"`
	SHA256   string         `json:"sha256"`
}

type DeliveryPayload struct {
	Selection DeliverySelection
	Manifest  DeliveryManifest
}

func (payload DeliveryPayload) Valid() bool {
	manifest := payload.Manifest
	if !payload.Selection.valid() || manifest.Spec != payload.Selection.specification() ||
		manifest.Renderer != deliveryRenderer || len(manifest.Files) != len(payload.Selection.Slots) ||
		manifest.Bytes < 1 || manifest.Bytes > ImageDeliveryArchiveLimitFor(manifest.Spec) || !imageSetDigest(manifest.SHA256) {
		return false
	}
	for _, file := range manifest.Files {
		if file.Bytes < 1 || file.Bytes > ImageDeliveryFileLimit || !imageSetDigest(file.InputSHA256) ||
			!imageSetDigest(file.OutputSHA256) || !imageSetDigest(file.PreviewDigest) {
			return false
		}
	}
	return true
}

func (selection DeliverySelection) batchFitsPayload() bool {
	digest := strings.Repeat("0", sha256.Size*2)
	manifest := DeliveryManifest{
		Spec: ImageDeliveryBatchSpec, Renderer: deliveryRenderer,
		Bytes: ImageDeliveryArchiveLimitFor(ImageDeliveryBatchSpec), SHA256: digest,
		Files: make([]DeliveryFile, len(selection.Slots)),
	}
	for i := range manifest.Files {
		manifest.Files[i] = DeliveryFile{InputSHA256: digest, OutputSHA256: digest, PreviewDigest: digest, Bytes: ImageDeliveryFileLimit}
	}
	data, err := json.Marshal(DeliveryPayload{Selection: selection, Manifest: manifest})
	return err == nil && len(data) <= ImageDeliveryPayloadLimit
}

type DeliveryState string

const (
	DeliveryPending       DeliveryState = "pending"
	DeliveryReady         DeliveryState = "ready"
	DeliveryQuotaRejected DeliveryState = "quota_rejected"
	DeliveryClosing       DeliveryState = "closing"
	DeliveryClosed        DeliveryState = "closed"
)

type DeliveryRecord struct {
	TenantID    string            `json:"-"`
	ActorID     string            `json:"-"`
	MemberID    string            `json:"-"`
	ProductKey  string            `json:"-"`
	ActionID    string            `json:"actionId"`
	RequestHash string            `json:"-"`
	Fingerprint string            `json:"-"`
	State       DeliveryState     `json:"state"`
	Selection   DeliverySelection `json:"-"`
	Manifest    DeliveryManifest  `json:"manifest"`
}

func (record DeliveryRecord) MatchesConfirmation(input DeliveryConfirm) bool {
	return record.ActionID == input.ActionID && record.RequestHash == deliveryDigest(input)
}

func (record DeliveryRecord) ObjectKey() string {
	return ImageDeliveryObjectPrefix + deliveryHash([]byte(record.TenantID)) + "/" + record.ActionID + "/" + record.Manifest.SHA256 + ".zip"
}

type DeliveryRepository interface {
	ReadDelivery(context.Context, string, string) (DeliveryRecord, error)
	BeginDelivery(context.Context, DeliveryRecord) (DeliveryRecord, error)
	ChangeDeliveryState(context.Context, DeliveryRecord, DeliveryState) (DeliveryRecord, error)
}

type DeliveryMaterials interface {
	ReadDeliverySource(context.Context, SourceSelectionRequest) (SourceSelection, error)
	AcquireDeliveryWrite(context.Context, SourceSelection, DeliverySelection) (func(), error)
	VerifyDeliveryControl(context.Context, SourceSelection, DeliverySelection) error
	VerifyDeliveryWrite(context.Context, SourceSelection, DeliverySelection) error
	ReadDeliveryMaterial(context.Context, SourceSelection, DeliveryMaterial) ([]byte, error)
}

type DeliveryStorage interface {
	ReadDeliveryArchive(context.Context, DeliveryRecord) ([]byte, error)
	ReserveDelivery(context.Context, DeliveryRecord) error
	PublishDelivery(context.Context, DeliveryRecord, []byte) error
	ConfirmDeliveryStored(context.Context, DeliveryRecord) error
	CloseUnstartedDelivery(context.Context, DeliveryRecord) error
}

func deliveryHash(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func deliveryDigest(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return deliveryHash(data)
}
