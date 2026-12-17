package imageagentapp

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

const deliveryCapacityOwner = "product_asset_image_delivery"
const chatGalleryCapacityOwner = "product_asset_chat_gallery"
const deliveryContentType = "application/zip"

type DeliveryStorage struct {
	Objects interface {
		ReadObject(context.Context, string, int64) ([]byte, s3.ObjectInspection, error)
		PutImmutable(context.Context, s3.ImmutableObjectPut) error
	}
	Capacity  storagecapacity.WriteAdmissionRecorder
	Namespace string
}

type privateImageArchive struct {
	key, organization, owner, action, fingerprint, digest, receipt string
	size, maximum                                                  int
}

func deliveryArchiveSpec(record asset.DeliveryRecord) privateImageArchive {
	return privateImageArchive{key: record.ObjectKey(), organization: record.TenantID, owner: deliveryCapacityOwner, action: record.ActionID,
		fingerprint: record.Fingerprint, digest: record.Manifest.SHA256, receipt: "product-image-delivery:" + record.ActionID,
		size: record.Manifest.Bytes, maximum: asset.ImageDeliveryArchiveLimitFor(record.Manifest.Spec)}
}

func galleryArchiveSpec(record asset.GalleryRecord) privateImageArchive {
	return privateImageArchive{key: record.ObjectKey(), organization: record.Source.Scope.TenantID, owner: chatGalleryCapacityOwner,
		action: record.ActionID, fingerprint: record.Fingerprint, digest: record.Manifest.Digest, receipt: "product-chat-gallery:" + record.ActionID,
		size: record.Manifest.Bytes, maximum: asset.GalleryArchiveLimit}
}

func (a privateImageArchive) intent() storagecapacity.WriteIntent {
	return storagecapacity.WriteIntent{OrganizationID: a.organization, Owner: a.owner, OperationID: a.action, Fingerprint: a.fingerprint, MaxBytes: int64(a.size), MaxObjects: 1}
}

func (s DeliveryStorage) ReadDeliveryArchive(ctx context.Context, record asset.DeliveryRecord) ([]byte, error) {
	return s.readArchive(ctx, deliveryArchiveSpec(record))
}
func (s DeliveryStorage) ReadGalleryArchive(ctx context.Context, record asset.GalleryRecord) ([]byte, error) {
	if !record.Valid() {
		return nil, asset.ErrGalleryInput
	}
	return s.readArchive(ctx, galleryArchiveSpec(record))
}

func (s DeliveryStorage) readArchive(ctx context.Context, a privateImageArchive) ([]byte, error) {
	if a.size < 1 || a.size > a.maximum {
		return nil, asset.ErrDeliveryArchive
	}
	data, info, err := s.Objects.ReadObject(ctx, a.key, int64(a.size))
	if err != nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	if !info.Exists {
		return nil, asset.ErrDeliveryObjectMissing
	}
	if info.ContentLength != int64(a.size) || info.ContentType != deliveryContentType {
		return nil, asset.ErrDeliveryArchive
	}
	return data, nil
}
func (s DeliveryStorage) ReserveDelivery(ctx context.Context, record asset.DeliveryRecord) error {
	return s.reserveArchive(ctx, deliveryArchiveSpec(record))
}
func (s DeliveryStorage) ReserveGalleryArchive(ctx context.Context, record asset.GalleryRecord) error {
	if !record.Valid() || record.State != asset.GalleryPending || !record.Claimed {
		return asset.ErrGalleryInput
	}
	return s.reserveArchive(ctx, galleryArchiveSpec(record))
}
func (s DeliveryStorage) CloseUnstartedGalleryArchive(ctx context.Context, record asset.GalleryRecord) error {
	if !record.Valid() || record.State != asset.GalleryPending || !record.Claimed {
		return asset.ErrGalleryInput
	}
	return s.closeUnstartedArchive(ctx, galleryArchiveSpec(record))
}
func (s DeliveryStorage) reserveArchive(ctx context.Context, a privateImageArchive) error {
	_, err := s.Capacity.ReserveWriteWithLimitReceipt(ctx, a.intent())
	if errors.Is(err, storagecapacity.ErrExceeded) {
		return asset.ErrDeliveryQuota
	}
	return err
}

func (s DeliveryStorage) reservation(ctx context.Context, a privateImageArchive) (storagecapacity.Reservation, error) {
	found, err := s.Capacity.FindWrite(ctx, a.organization, a.owner, a.action)
	if err == nil && found.Intent != a.intent() {
		return storagecapacity.Reservation{}, storagecapacity.ErrConflict
	}
	return found, err
}
func (s DeliveryStorage) PublishDelivery(ctx context.Context, record asset.DeliveryRecord, data []byte) error {
	return s.publishArchive(ctx, deliveryArchiveSpec(record), data)
}
func (s DeliveryStorage) PublishGalleryArchive(ctx context.Context, record asset.GalleryRecord, data []byte) error {
	if !record.Valid() || record.State != asset.GalleryPending || !record.Claimed {
		return asset.ErrGalleryInput
	}
	return s.publishArchive(ctx, galleryArchiveSpec(record), data)
}

func (s DeliveryStorage) publishArchive(ctx context.Context, a privateImageArchive, data []byte) error {
	reservation, err := s.reservation(ctx, a)
	if err != nil {
		return err
	}
	object := storagecapacity.Object{Namespace: s.Namespace, Key: a.key, SHA256: a.digest, SizeBytes: int64(a.size), Category: "product_media"}
	if err = s.Capacity.BindObjects(ctx, a.organization, reservation.ID, []storagecapacity.Object{object}); err != nil {
		return err
	}
	_, err = s.readArchive(ctx, a)
	if err == nil || !errors.Is(err, asset.ErrDeliveryObjectMissing) {
		return err
	}
	if reservation.State == "CLOSED" {
		return asset.ErrDeliveryObjectMissing
	}
	if err = s.Capacity.ClaimDispatch(ctx, a.organization, reservation.ID); err != nil {
		return err
	}
	return s.Objects.PutImmutable(ctx, s3.ImmutableObjectPut{Key: object.Key, ContentType: deliveryContentType, SizeBytes: object.SizeBytes, SHA256: object.SHA256, Data: data})
}
func (s DeliveryStorage) ConfirmDeliveryStored(ctx context.Context, record asset.DeliveryRecord) error {
	return s.confirmArchive(ctx, deliveryArchiveSpec(record))
}
func (s DeliveryStorage) ConfirmGalleryArchive(ctx context.Context, record asset.GalleryRecord) error {
	if !record.Valid() || record.State != asset.GalleryPending || !record.Claimed {
		return asset.ErrGalleryInput
	}
	return s.confirmArchive(ctx, galleryArchiveSpec(record))
}
func (s DeliveryStorage) confirmArchive(ctx context.Context, a privateImageArchive) error {
	reservation, err := s.reservation(ctx, a)
	if err != nil {
		return err
	}
	if err = s.Capacity.ConfirmStored(ctx, a.organization, reservation.ID, s.Namespace, a.key, a.digest, int64(a.size)); err != nil {
		return err
	}
	return s.Capacity.CloseWrite(ctx, a.organization, reservation.ID, storagecapacity.CloseProof{Owner: a.owner, OperationID: a.action, Fingerprint: a.fingerprint, TerminalReceipt: a.receipt})
}

func (s DeliveryStorage) CloseUnstartedDelivery(ctx context.Context, record asset.DeliveryRecord) error {
	return s.closeUnstartedArchive(ctx, deliveryArchiveSpec(record))
}
func (s DeliveryStorage) closeUnstartedArchive(ctx context.Context, a privateImageArchive) error {
	reservation, err := s.reservation(ctx, a)
	if errors.Is(err, storagecapacity.ErrNotFound) {
		reject := s.Capacity.RejectBeforeWrite(ctx, a.intent())
		if errors.Is(reject, storagecapacity.ErrRejected) || errors.Is(reject, storagecapacity.ErrExceeded) {
			return nil
		}
		if !errors.Is(reject, storagecapacity.ErrUnknown) {
			return asset.ErrDeliveryPending
		}
		reservation, err = s.reservation(ctx, a)
	}
	if err != nil {
		return err
	}
	err = s.Capacity.AbortUnstarted(ctx, a.organization, reservation.ID)
	if !errors.Is(err, storagecapacity.ErrUnknown) {
		return err
	}
	reservation, err = s.reservation(ctx, a)
	if err == nil && (reservation.State == "DISPATCHED" || reservation.State == "CLOSED") {
		return asset.ErrDeliveryAlreadyClaimed
	}
	return asset.ErrDeliveryPending
}
