package imageagentapp

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

const deliveryCapacityOwner = "product_asset_image_delivery"
const deliveryContentType = "application/zip"

type DeliveryStorage struct {
	Objects interface {
		ReadObject(context.Context, string, int64) ([]byte, s3.ObjectInspection, error)
		PutImmutable(context.Context, s3.ImmutableObjectPut) error
	}
	Capacity  storagecapacity.WriteAdmissionRecorder
	Namespace string
}

func (s DeliveryStorage) intent(record asset.DeliveryRecord) storagecapacity.WriteIntent {
	return storagecapacity.WriteIntent{OrganizationID: record.TenantID, Owner: deliveryCapacityOwner,
		OperationID: record.ActionID, Fingerprint: record.Fingerprint, MaxBytes: int64(record.Manifest.Bytes), MaxObjects: 1}
}

func (s DeliveryStorage) ReadDeliveryArchive(ctx context.Context, record asset.DeliveryRecord) ([]byte, error) {
	size := record.Manifest.Bytes
	if size < 1 || size > asset.ImageDeliveryArchiveLimitFor(record.Manifest.Spec) {
		return nil, asset.ErrDeliveryArchive
	}
	data, info, err := s.Objects.ReadObject(ctx, record.ObjectKey(), int64(size))
	if err != nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	if !info.Exists {
		return nil, asset.ErrDeliveryObjectMissing
	}
	if info.ContentLength != int64(record.Manifest.Bytes) || info.ContentType != deliveryContentType {
		return nil, asset.ErrDeliveryArchive
	}
	return data, nil
}

func (s DeliveryStorage) ReserveDelivery(ctx context.Context, record asset.DeliveryRecord) error {
	_, err := s.Capacity.ReserveWriteWithLimitReceipt(ctx, s.intent(record))
	if errors.Is(err, storagecapacity.ErrExceeded) {
		return asset.ErrDeliveryQuota
	}
	return err
}

func (s DeliveryStorage) reservation(ctx context.Context, record asset.DeliveryRecord) (storagecapacity.Reservation, error) {
	reservation, err := s.Capacity.FindWrite(ctx, record.TenantID, deliveryCapacityOwner, record.ActionID)
	if err == nil && reservation.Intent != s.intent(record) {
		return storagecapacity.Reservation{}, storagecapacity.ErrConflict
	}
	return reservation, err
}

func (s DeliveryStorage) PublishDelivery(ctx context.Context, record asset.DeliveryRecord, data []byte) error {
	reservation, err := s.reservation(ctx, record)
	if err != nil {
		return err
	}
	object := storagecapacity.Object{Namespace: s.Namespace, Key: record.ObjectKey(),
		SHA256: record.Manifest.SHA256, SizeBytes: int64(record.Manifest.Bytes), Category: "product_media"}
	if err = s.Capacity.BindObjects(ctx, record.TenantID, reservation.ID, []storagecapacity.Object{object}); err != nil {
		return err
	}
	_, err = s.ReadDeliveryArchive(ctx, record)
	if err == nil || !errors.Is(err, asset.ErrDeliveryObjectMissing) {
		return err
	}
	// Closed means bytes were already counted. A missing object then needs
	// recovery of that exact object by the storage owner.
	if reservation.State == "CLOSED" {
		return asset.ErrDeliveryObjectMissing
	}
	if err = s.Capacity.ClaimDispatch(ctx, record.TenantID, reservation.ID); err != nil {
		return err
	}
	return s.Objects.PutImmutable(ctx, s3.ImmutableObjectPut{Key: object.Key, ContentType: deliveryContentType,
		SizeBytes: object.SizeBytes, SHA256: object.SHA256, Data: data})
}

func (s DeliveryStorage) ConfirmDeliveryStored(ctx context.Context, record asset.DeliveryRecord) error {
	reservation, err := s.reservation(ctx, record)
	if err != nil {
		return err
	}
	if err = s.Capacity.ConfirmStored(ctx, record.TenantID, reservation.ID, s.Namespace, record.ObjectKey(),
		record.Manifest.SHA256, int64(record.Manifest.Bytes)); err != nil {
		return err
	}
	return s.Capacity.CloseWrite(ctx, record.TenantID, reservation.ID, storagecapacity.CloseProof{
		Owner: deliveryCapacityOwner, OperationID: record.ActionID, Fingerprint: record.Fingerprint,
		TerminalReceipt: "product-image-delivery:" + record.ActionID,
	})
}

func (s DeliveryStorage) CloseUnstartedDelivery(ctx context.Context, record asset.DeliveryRecord) error {
	reservation, err := s.reservation(ctx, record)
	if errors.Is(err, storagecapacity.ErrNotFound) {
		reject := s.Capacity.RejectBeforeWrite(ctx, s.intent(record))
		if errors.Is(reject, storagecapacity.ErrRejected) || errors.Is(reject, storagecapacity.ErrExceeded) {
			return nil
		}
		if !errors.Is(reject, storagecapacity.ErrUnknown) {
			return asset.ErrDeliveryPending
		}
		reservation, err = s.reservation(ctx, record)
	}
	if err != nil {
		return err
	}
	err = s.Capacity.AbortUnstarted(ctx, record.TenantID, reservation.ID)
	if !errors.Is(err, storagecapacity.ErrUnknown) {
		return err
	}
	reservation, err = s.reservation(ctx, record)
	if err == nil && (reservation.State == "DISPATCHED" || reservation.State == "CLOSED") {
		return asset.ErrDeliveryAlreadyClaimed
	}
	return asset.ErrDeliveryPending
}
