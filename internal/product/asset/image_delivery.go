package asset

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

const ImageDeliveryObjectPrefix = "product-image-delivery/"

var (
	ErrDeliveryInput          = errors.New("invalid file delivery request")
	ErrDeliveryPreviewChanged = errors.New("file delivery preview changed")
	ErrDeliveryNotFound       = errors.New("file delivery not found")
	ErrDeliveryPending        = errors.New("file delivery outcome pending")
	ErrDeliveryAlreadyClaimed = errors.New("delivery write already claimed")
	ErrDeliveryObjectMissing  = errors.New("file delivery archive missing")
	ErrDeliveryQuota          = errors.New("file delivery exceeds remaining enterprise storage")
)

type DeliveryMaterial struct {
	SourceID         string          `json:"sourceId,omitempty"`
	ApprovalActionID string          `json:"approvalActionId,omitempty"`
	AssetID          string          `json:"assetId,omitempty"`
	Candidate        *ImageSetChoice `json:"candidate,omitempty"`
}

func (material DeliveryMaterial) valid() bool {
	id := func(s string) bool { return s != "" && len(s) <= 256 && s == strings.TrimSpace(s) }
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
}

func (selection DeliverySelection) valid() bool {
	if selection.Source.ContextKind != "supply" || selection.Source.TargetPlatform != "product" ||
		selection.Source.ItemID == "" || selection.Source.OriginalPublicationID == "" ||
		selection.Source.OriginalSnapshotVersion == 0 || selection.Source.EffectiveCatalogVersion == 0 || len(selection.Slots) != 3 {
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
	Spec     string          `json:"spec"`
	Renderer string          `json:"renderer"`
	Files    [3]DeliveryFile `json:"files"`
	Bytes    int             `json:"bytes"`
	SHA256   string          `json:"sha256"`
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
