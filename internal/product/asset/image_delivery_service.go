package asset

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

type ImageDeliveryService struct {
	Materials    DeliveryMaterials
	Repository   DeliveryRepository
	Storage      DeliveryStorage
	BatchEnabled bool
}

func (s *ImageDeliveryService) Preview(ctx context.Context, selection DeliverySelection, slot int) (DeliveryPreview, error) {
	if !selection.valid() || slot < 0 || slot >= len(selection.Slots) {
		return DeliveryPreview{}, ErrDeliveryInput
	}
	if selection.Spec == ImageDeliveryBatchSpec {
		if !s.BatchEnabled {
			return DeliveryPreview{}, ErrDeliveryBatchDisabled
		}
		if !selection.batchFitsPayload() {
			return DeliveryPreview{}, ErrDeliveryInput
		}
	}
	source, err := s.Materials.ReadDeliverySource(ctx, selection.Source)
	if err != nil {
		return DeliveryPreview{}, err
	}
	release, err := s.Materials.AcquireDeliveryWrite(ctx, source, selection)
	if err != nil {
		return DeliveryPreview{}, err
	}
	defer release()
	return s.render(ctx, source, selection, slot)
}

func (s *ImageDeliveryService) render(ctx context.Context, source SourceSelection, selection DeliverySelection, slot int) (DeliveryPreview, error) {
	if err := ctx.Err(); err != nil {
		return DeliveryPreview{}, err
	}
	choice := selection.Slots[slot]
	input, err := s.Materials.ReadDeliveryMaterial(ctx, source, choice.Material)
	if err != nil {
		return DeliveryPreview{}, err
	}
	data, err := RenderImageDelivery(input, choice.Edit)
	if err != nil {
		return DeliveryPreview{}, err
	}
	file := DeliveryFile{InputSHA256: deliveryHash(input), OutputSHA256: deliveryHash(data), Bytes: len(data)}
	file.PreviewDigest = deliveryDigest(struct {
		Spec, Renderer                       string
		Organization, Actor, Member, Product string
		Selection                            DeliverySelection
		Slot                                 int
		File                                 DeliveryFile
	}{selection.specification(), deliveryRenderer, source.TenantID, source.ActorID, source.MemberID, source.ProductKey, selection, slot, file})
	return DeliveryPreview{File: file, PNG: data}, nil
}

func (s *ImageDeliveryService) Confirm(ctx context.Context, input DeliveryConfirm) (DeliveryRecord, error) {
	if !validDeliveryID(input.ActionID) || !validDeliveryReview(input.Selection, input.PreviewDigests) {
		return DeliveryRecord{}, ErrDeliveryInput
	}
	source, err := s.Materials.ReadDeliverySource(ctx, input.Selection.Source)
	if err != nil {
		return DeliveryRecord{}, err
	}
	requestHash := deliveryDigest(input)
	record, err := s.Repository.ReadDelivery(ctx, source.TenantID, input.ActionID)
	if err == nil {
		if !deliveryMatchesSource(record, source) || record.RequestHash != requestHash {
			return DeliveryRecord{}, ErrApprovalConflict
		}
		if record.State != DeliveryPending && record.State != DeliveryClosing {
			return record, nil
		}
		return s.resume(ctx, record, source)
	}
	if !errors.Is(err, ErrDeliveryNotFound) {
		return DeliveryRecord{}, err
	}
	if input.Selection.Spec == ImageDeliveryBatchSpec {
		if !s.BatchEnabled {
			return DeliveryRecord{}, ErrDeliveryBatchDisabled
		}
		if !input.Selection.batchFitsPayload() {
			return DeliveryRecord{}, ErrDeliveryInput
		}
	}
	release, err := s.Materials.AcquireDeliveryWrite(ctx, source, input.Selection)
	if err != nil {
		return DeliveryRecord{}, err
	}
	defer release()
	data, manifest, err := s.prepare(ctx, input.Selection, source, input.PreviewDigests)
	if err != nil {
		return DeliveryRecord{}, err
	}
	return s.beginPreparedDelivery(ctx, source, input, data, manifest)
}

// ConfirmNewTaskReview checks the shown bytes before binding a new review. It
// then submits exactly those checked bytes to the existing file owner.
func (s *ImageDeliveryService) ConfirmNewTaskReview(ctx context.Context, selection DeliverySelection, digests []string,
	bind func(context.Context) (string, error)) (DeliveryRecord, error) {
	if selection.Spec != ImageDeliveryBatchSpec || !validDeliveryReview(selection, digests) || !selection.batchFitsPayload() || bind == nil {
		return DeliveryRecord{}, ErrDeliveryInput
	}
	if !s.BatchEnabled {
		return DeliveryRecord{}, ErrDeliveryBatchDisabled
	}
	source, err := s.Materials.ReadDeliverySource(ctx, selection.Source)
	if err != nil {
		return DeliveryRecord{}, err
	}
	release, err := s.Materials.AcquireDeliveryWrite(ctx, source, selection)
	if err != nil {
		return DeliveryRecord{}, err
	}
	defer release()
	data, manifest, err := s.prepare(ctx, selection, source, digests)
	if err != nil {
		return DeliveryRecord{}, err
	}
	key, err := bind(ctx)
	if err != nil {
		return DeliveryRecord{}, err
	}
	if !validDeliveryID(key) {
		return DeliveryRecord{}, ErrDeliveryInput
	}
	return s.beginPreparedDelivery(ctx, source, DeliveryConfirm{Selection: selection, PreviewDigests: digests, ActionID: key}, data, manifest)
}

func validDeliveryReview(selection DeliverySelection, digests []string) bool {
	if !selection.valid() || len(digests) != len(selection.Slots) {
		return false
	}
	for _, digest := range digests {
		if !imageSetDigest(digest) {
			return false
		}
	}
	return true
}

func (s *ImageDeliveryService) beginPreparedDelivery(ctx context.Context, source SourceSelection, input DeliveryConfirm,
	data []byte, manifest DeliveryManifest) (DeliveryRecord, error) {
	proposed := DeliveryRecord{
		TenantID: source.TenantID, ActorID: source.ActorID, MemberID: source.MemberID, ProductKey: source.ProductKey,
		ActionID: input.ActionID, RequestHash: deliveryDigest(input), State: DeliveryPending,
		Selection: input.Selection, Manifest: manifest,
	}
	proposed.Fingerprint = deliveryDigest(struct{ Actor, Member, Product, RequestHash, SHA256 string }{
		proposed.ActorID, proposed.MemberID, proposed.ProductKey, proposed.RequestHash, proposed.Manifest.SHA256,
	})
	record, err := s.Repository.BeginDelivery(ctx, proposed)
	if err != nil {
		return DeliveryRecord{}, err
	}
	if !deliveryMatchesSource(record, source) || record.Fingerprint != proposed.Fingerprint {
		return DeliveryRecord{}, ErrApprovalConflict
	}
	if record.State != DeliveryPending {
		return record, nil
	}
	return s.publish(ctx, record, data)
}

func (s *ImageDeliveryService) prepare(ctx context.Context, selection DeliverySelection, source SourceSelection, expected []string) ([]byte, DeliveryManifest, error) {
	previews := make([]DeliveryPreview, 0, len(selection.Slots))
	for i := range selection.Slots {
		preview, err := s.render(ctx, source, selection, i)
		if err != nil {
			return nil, DeliveryManifest{}, fmt.Errorf("image %d: %w", i+1, err)
		}
		if preview.File.PreviewDigest != expected[i] {
			return nil, DeliveryManifest{}, ErrDeliveryPreviewChanged
		}
		previews = append(previews, preview)
	}
	if err := ctx.Err(); err != nil {
		return nil, DeliveryManifest{}, err
	}
	return buildDeliveryArchive(selection.specification(), previews)
}

func (s *ImageDeliveryService) resume(ctx context.Context, record DeliveryRecord, source SourceSelection) (DeliveryRecord, error) {
	if err := s.Materials.VerifyDeliveryControl(ctx, source, record.Selection); err != nil {
		return DeliveryRecord{}, err
	}
	data, err := s.Storage.ReadDeliveryArchive(ctx, record)
	if err == nil {
		return s.complete(ctx, record, data)
	}
	if !errors.Is(err, ErrDeliveryObjectMissing) {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	if record.State == DeliveryClosing {
		record, err = s.resolveClose(ctx, record)
		if err != nil || record.State != DeliveryPending {
			return record, err
		}
	}
	release, err := s.Materials.AcquireDeliveryWrite(ctx, source, record.Selection)
	if err != nil {
		return DeliveryRecord{}, err
	}
	defer release()
	expected := make([]string, 0, len(record.Manifest.Files))
	for _, file := range record.Manifest.Files {
		expected = append(expected, file.PreviewDigest)
	}
	data, manifest, err := s.prepare(ctx, record.Selection, source, expected)
	if err != nil || !manifest.equal(record.Manifest) {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	return s.publish(ctx, record, data)
}

func (s *ImageDeliveryService) publish(ctx context.Context, record DeliveryRecord, data []byte) (DeliveryRecord, error) {
	if ctx.Err() != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	if err := record.Manifest.checkArchive(data); err != nil {
		return DeliveryRecord{}, err
	}
	if err := s.Storage.ReserveDelivery(ctx, record); errors.Is(err, ErrDeliveryQuota) {
		return s.Repository.ChangeDeliveryState(ctx, record, DeliveryQuotaRejected)
	} else if err != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	current, err := s.Repository.ReadDelivery(ctx, record.TenantID, record.ActionID)
	if err != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	if current.Fingerprint != record.Fingerprint || current.State != DeliveryPending {
		if current.Fingerprint == record.Fingerprint {
			return current, nil
		}
		return DeliveryRecord{}, ErrApprovalConflict
	}
	source, err := s.Materials.ReadDeliverySource(ctx, record.Selection.Source)
	if err != nil {
		return DeliveryRecord{}, err
	}
	if !deliveryMatchesSource(record, source) {
		return DeliveryRecord{}, ErrSourceApprovalForbidden
	}
	if err = s.Materials.VerifyDeliveryWrite(ctx, source, record.Selection); err != nil {
		return DeliveryRecord{}, err
	}
	if ctx.Err() != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	// The capacity claim arbitrates against closing after this point. An ambiguous
	// immutable PUT is verified by exact readback without generating new bytes.
	_ = s.Storage.PublishDelivery(ctx, record, data)
	stored, err := s.Storage.ReadDeliveryArchive(ctx, record)
	if err != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	return s.complete(ctx, record, stored)
}

func (s *ImageDeliveryService) complete(ctx context.Context, record DeliveryRecord, raw []byte) (DeliveryRecord, error) {
	if record.Manifest.checkArchive(raw) != nil || s.Storage.ConfirmDeliveryStored(ctx, record) != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	return s.Repository.ChangeDeliveryState(ctx, record, DeliveryReady)
}

func (s *ImageDeliveryService) Status(ctx context.Context, source SourceSelectionRequest, actionID string) (DeliveryRecord, error) {
	if !validDeliveryID(actionID) || !ValidImageDeliverySource(source.ContextKind) || source.TargetPlatform != "product" {
		return DeliveryRecord{}, ErrDeliveryInput
	}
	return s.find(ctx, source, actionID)
}

func (s *ImageDeliveryService) Close(ctx context.Context, source SourceSelectionRequest, actionID string) (DeliveryRecord, error) {
	record, err := s.find(ctx, source, actionID)
	if err != nil || record.State != DeliveryPending && record.State != DeliveryClosing {
		return record, err
	}
	identity := SourceSelection{TenantID: record.TenantID, ActorID: record.ActorID, MemberID: record.MemberID, ProductKey: record.ProductKey}
	if err := s.Materials.VerifyDeliveryControl(ctx, identity, record.Selection); err != nil {
		return DeliveryRecord{}, err
	}
	if record.State == DeliveryPending {
		record, err = s.Repository.ChangeDeliveryState(ctx, record, DeliveryClosing)
		if err != nil || record.State != DeliveryClosing {
			return record, err
		}
	}
	next, err := s.resolveClose(ctx, record)
	if err == nil && next.State == DeliveryPending {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	return next, err
}

func (s *ImageDeliveryService) resolveClose(ctx context.Context, record DeliveryRecord) (DeliveryRecord, error) {
	err := s.Storage.CloseUnstartedDelivery(ctx, record)
	if errors.Is(err, ErrDeliveryAlreadyClaimed) {
		return s.Repository.ChangeDeliveryState(ctx, record, DeliveryPending)
	}
	if err != nil {
		return DeliveryRecord{}, ErrDeliveryPending
	}
	return s.Repository.ChangeDeliveryState(ctx, record, DeliveryClosed)
}

func (s *ImageDeliveryService) Download(ctx context.Context, source SourceSelectionRequest, actionID string) ([]byte, string, error) {
	record, err := s.Status(ctx, source, actionID)
	if err != nil {
		return nil, "", err
	}
	if record.State != DeliveryReady {
		return nil, "", ErrDeliveryPending
	}
	data, err := s.Storage.ReadDeliveryArchive(ctx, record)
	if err != nil {
		return nil, "", err
	}
	if err = record.Manifest.checkArchive(data); err != nil {
		return nil, "", err
	}
	return data, record.Manifest.Spec, nil
}

func (s *ImageDeliveryService) find(ctx context.Context, requested SourceSelectionRequest, actionID string) (DeliveryRecord, error) {
	if !validDeliveryID(actionID) {
		return DeliveryRecord{}, ErrDeliveryInput
	}
	source, err := s.Materials.ReadDeliverySource(ctx, requested)
	if err != nil {
		return DeliveryRecord{}, err
	}
	record, err := s.Repository.ReadDelivery(ctx, source.TenantID, actionID)
	if err != nil {
		return DeliveryRecord{}, err
	}
	if record.Selection.Source != requested || !deliveryMatchesSource(record, source) {
		return DeliveryRecord{}, ErrDeliveryNotFound
	}
	return record, nil
}

func deliveryMatchesSource(record DeliveryRecord, source SourceSelection) bool {
	return record.TenantID == source.TenantID && record.ActorID == source.ActorID &&
		record.MemberID == source.MemberID && record.ProductKey == source.ProductKey
}

func validDeliveryID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}
