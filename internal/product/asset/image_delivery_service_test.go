package asset

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type deliveryTestMaterials struct {
	source SourceSelection
	raw    []byte
}

func (m *deliveryTestMaterials) ReadDeliverySource(context.Context, SourceSelectionRequest) (SourceSelection, error) {
	return m.source, nil
}
func (m *deliveryTestMaterials) AcquireDeliveryWrite(context.Context, SourceSelection, DeliverySelection) (func(), error) {
	return func() {}, nil
}
func (m *deliveryTestMaterials) VerifyDeliveryControl(context.Context, SourceSelection, DeliverySelection) error {
	return nil
}
func (m *deliveryTestMaterials) VerifyDeliveryWrite(context.Context, SourceSelection, DeliverySelection) error {
	return nil
}
func (m *deliveryTestMaterials) ReadDeliveryMaterial(context.Context, SourceSelection, DeliveryMaterial) ([]byte, error) {
	return m.raw, nil
}

type deliveryTestRepository struct{ record DeliveryRecord }

func (r *deliveryTestRepository) ReadDelivery(_ context.Context, tenant, id string) (DeliveryRecord, error) {
	if r.record.ActionID != id || r.record.TenantID != tenant {
		return DeliveryRecord{}, ErrDeliveryNotFound
	}
	return r.record, nil
}
func (r *deliveryTestRepository) BeginDelivery(_ context.Context, proposed DeliveryRecord) (DeliveryRecord, error) {
	if r.record.ActionID == "" {
		r.record = proposed
	}
	return r.record, nil
}
func (r *deliveryTestRepository) ChangeDeliveryState(_ context.Context, _ DeliveryRecord, to DeliveryState) (DeliveryRecord, error) {
	r.record.State = to
	return r.record, nil
}

type deliveryTestStorage struct {
	raw           []byte
	claim         bool
	failBeforePut bool
	published     int
	occupied      int
	refuseQuota   bool
}

func (s *deliveryTestStorage) ReadDeliveryArchive(context.Context, DeliveryRecord) ([]byte, error) {
	if s.raw == nil {
		return nil, ErrDeliveryObjectMissing
	}
	return append([]byte(nil), s.raw...), nil
}
func (s *deliveryTestStorage) ReserveDelivery(context.Context, DeliveryRecord) error {
	if s.refuseQuota {
		return ErrDeliveryQuota
	}
	return nil
}
func (s *deliveryTestStorage) PublishDelivery(_ context.Context, _ DeliveryRecord, raw []byte) error {
	s.claim = true
	if s.failBeforePut {
		return ErrDeliveryPending
	}
	if s.raw == nil {
		s.published++
		s.raw = append([]byte(nil), raw...)
	}
	return nil
}
func (s *deliveryTestStorage) ConfirmDeliveryStored(context.Context, DeliveryRecord) error {
	if s.occupied == 0 {
		s.occupied = len(s.raw)
	}
	return nil
}
func (s *deliveryTestStorage) CloseUnstartedDelivery(context.Context, DeliveryRecord) error {
	if s.claim {
		return ErrDeliveryAlreadyClaimed
	}
	return nil
}

func prepareDeliveryRequest(t *testing.T, app *ImageDeliveryService) DeliveryConfirm {
	t.Helper()
	input := DeliveryConfirm{
		ActionID: "00000000-0000-4000-8000-000000000001",
		Selection: DeliverySelection{
			Source: SourceSelectionRequest{ContextKind: "supply", ItemID: "source", OriginalPublicationID: "public",
				OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"},
			Slots: []DeliverySlot{
				{Material: DeliveryMaterial{SourceID: "source-photo"}, Edit: DeliveryEdit{Operation: DeliveryPad}},
				{Material: DeliveryMaterial{SourceID: "source-photo"}, Edit: DeliveryEdit{Operation: DeliveryCrop, Side: 1024}},
				{Material: DeliveryMaterial{SourceID: "source-photo"}, Edit: DeliveryEdit{Operation: DeliveryCrop, X: 40, Side: 1024}},
			},
		},
	}
	for slot := range input.Selection.Slots {
		p, err := app.Preview(t.Context(), input.Selection, slot)
		require.NoError(t, err)
		input.PreviewDigests = append(input.PreviewDigests, p.File.PreviewDigest)
	}
	return input
}

func TestImageDeliverySameKeyRecoversClaimAfterUncertainClose(t *testing.T) {
	storage := &deliveryTestStorage{failBeforePut: true}
	repo := &deliveryTestRepository{}
	materials := &deliveryTestMaterials{
		source: SourceSelection{TenantID: "org-a", ActorID: "actor", MemberID: "member", ProductKey: "product"},
		raw:    deliveryFixture(t, 1600, 1200),
	}
	app := &ImageDeliveryService{Materials: materials, Repository: repo, Storage: storage}
	input := prepareDeliveryRequest(t, app)
	_, err := app.Confirm(t.Context(), input)
	require.ErrorIs(t, err, ErrDeliveryPending)
	_, err = app.Close(t.Context(), input.Selection.Source, input.ActionID)
	require.ErrorIs(t, err, ErrDeliveryPending)
	require.Equal(t, 0, storage.occupied)

	storage.failBeforePut = false
	reopened := &ImageDeliveryService{Materials: materials, Repository: repo, Storage: storage}
	result, err := reopened.Confirm(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, DeliveryReady, result.State)
	require.Equal(t, input.ActionID, result.ActionID)
	replay, err := reopened.Confirm(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, result, replay)
	require.Equal(t, 1, storage.published)
	require.Equal(t, result.Manifest.Bytes, storage.occupied)

	raw, err := reopened.Download(t.Context(), input.Selection.Source, input.ActionID)
	require.NoError(t, err)
	require.Equal(t, result.Manifest.SHA256, deliveryHash(raw))
	for i, file := range result.Manifest.Files {
		require.Equal(t, input.PreviewDigests[i], file.PreviewDigest)
	}

	materials.source.MemberID = "other-member"
	_, err = reopened.Download(t.Context(), input.Selection.Source, input.ActionID)
	require.ErrorIs(t, err, ErrDeliveryNotFound)
	materials.source.MemberID, materials.source.TenantID = "member", "org-b"
	_, err = reopened.Download(t.Context(), input.Selection.Source, input.ActionID)
	require.ErrorIs(t, err, ErrDeliveryNotFound)
}
