package asset

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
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
	afterPut      func()
	published     int
	occupied      int
	refuseQuota   bool
}

func (s *deliveryTestStorage) ReadDeliveryArchive(ctx context.Context, _ DeliveryRecord) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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
		if s.afterPut != nil {
			s.afterPut()
		}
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
	require.Equal(t, "4f4d537e4af60856f2b927c3b8bfb7d583f007d452cac42b49469b6ab9ca3389", repo.record.RequestHash)
	require.Equal(t, "34790b2a142b1540e1a8bc2493002c9292ffd17b0a69e0aebcb7e13adcf8f920", repo.record.Fingerprint)
	require.Equal(t, "98a38fa142ba9cab2d748010c28c76507806e09850d8bc684900e75f0de5d444", repo.record.Manifest.SHA256)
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

	raw, spec, err := reopened.Download(t.Context(), input.Selection.Source, input.ActionID)
	require.NoError(t, err)
	require.Equal(t, ImageDeliverySpec, spec)
	require.Equal(t, result.Manifest.SHA256, deliveryHash(raw))
	for i, file := range result.Manifest.Files {
		require.Equal(t, input.PreviewDigests[i], file.PreviewDigest)
	}

	materials.source.MemberID = "other-member"
	_, _, err = reopened.Download(t.Context(), input.Selection.Source, input.ActionID)
	require.ErrorIs(t, err, ErrDeliveryNotFound)
	materials.source.MemberID, materials.source.TenantID = "member", "org-b"
	_, _, err = reopened.Download(t.Context(), input.Selection.Source, input.ActionID)
	require.ErrorIs(t, err, ErrDeliveryNotFound)
}

func TestImageDeliveryBatchPreservesPreviewOrderAndReplaysSameKey(t *testing.T) {
	for _, count := range []int{1, 12} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			ctx := t.Context()
			repository := &deliveryTestRepository{}
			storage := &deliveryTestStorage{failBeforePut: count == 12}
			img := image.NewRGBA(image.Rect(0, 0, 1060, 1024))
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), A: 255})
				}
			}
			var original bytes.Buffer
			require.NoError(t, png.Encode(&original, img))
			materials := &deliveryTestMaterials{
				source: SourceSelection{TenantID: "org-a", ActorID: "actor", MemberID: "member", ProductKey: "product"},
				raw:    original.Bytes(),
			}
			app := &ImageDeliveryService{Materials: materials, Repository: repository, Storage: storage, BatchEnabled: true}
			reopened := &ImageDeliveryService{Materials: materials, Repository: repository, Storage: storage}
			selection := DeliverySelection{
				Spec: "product-image-square-png-batch-v2",
				Source: SourceSelectionRequest{ContextKind: "supply", ItemID: "source", OriginalPublicationID: "public",
					OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"},
			}
			for i := 0; i < count; i++ {
				selection.Slots = append(selection.Slots, DeliverySlot{
					Material: DeliveryMaterial{SourceID: "source-photo"},
					Edit:     DeliveryEdit{Operation: DeliveryCrop, X: i * 2, Side: 1024},
				})
			}
			input := DeliveryConfirm{Selection: selection, ActionID: "00000000-0000-4000-8000-000000000001"}
			var previews []DeliveryPreview
			for i := range selection.Slots {
				p, err := app.Preview(ctx, selection, i)
				require.NoError(t, err)
				input.PreviewDigests = append(input.PreviewDigests, p.File.PreviewDigest)
				previews = append(previews, p)
			}
			reordered := input
			reordered.Selection.Slots = append([]DeliverySlot(nil), selection.Slots...)
			if count > 1 {
				reordered.Selection.Slots[0], reordered.Selection.Slots[1] = reordered.Selection.Slots[1], reordered.Selection.Slots[0]
				_, err := app.Confirm(ctx, reordered)
				require.ErrorIs(t, err, ErrDeliveryPreviewChanged)
			}
			_, err := reopened.Confirm(ctx, input)
			require.ErrorIs(t, err, ErrDeliveryBatchDisabled)
			require.Empty(t, repository.record.ActionID)
			confirmCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			storage.afterPut = cancel
			_, err = app.Confirm(confirmCtx, input)
			require.ErrorIs(t, err, ErrDeliveryPending)
			if count == 1 {
				require.NotEmpty(t, storage.raw)
			} else {
				require.Empty(t, storage.raw)
			}
			require.Equal(t, DeliveryPending, repository.record.State)
			payload := DeliveryPayload{Selection: repository.record.Selection, Manifest: repository.record.Manifest}
			require.True(t, payload.Valid())
			rawPayload, err := json.Marshal(payload)
			require.NoError(t, err)
			require.LessOrEqual(t, len(rawPayload), ImageDeliveryPayloadLimit)
			var restored DeliveryPayload
			require.NoError(t, json.Unmarshal(rawPayload, &restored))
			require.True(t, restored.Valid())
			repository.record.Selection, repository.record.Manifest = restored.Selection, restored.Manifest
			storage.failBeforePut, storage.afterPut = false, nil
			// Pausing new batches still permits the already accepted batch to recover.
			result, err := reopened.Confirm(ctx, input)
			require.NoError(t, err)
			require.Equal(t, DeliveryReady, result.State)
			require.Equal(t, selection.Spec, result.Manifest.Spec)
			replay, err := reopened.Confirm(ctx, input)
			require.NoError(t, err)
			require.Equal(t, result, replay)
			require.Equal(t, 1, storage.published)
			require.Equal(t, result.Manifest.Bytes, storage.occupied)
			if count > 1 {
				_, err = reopened.Confirm(ctx, reordered)
				require.ErrorIs(t, err, ErrApprovalConflict)
			}
			raw, spec, err := reopened.Download(ctx, selection.Source, input.ActionID)
			require.NoError(t, err)
			require.Equal(t, selection.Spec, spec)
			archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
			require.NoError(t, err)
			require.Len(t, archive.File, count)
			for i, entry := range archive.File {
				require.Equal(t, fmt.Sprintf("%02d.png", i+1), entry.Name)
				require.Equal(t, previews[i].File, result.Manifest.Files[i])
				file, err := entry.Open()
				require.NoError(t, err)
				img, err := io.ReadAll(file)
				require.NoError(t, err)
				require.NoError(t, file.Close())
				require.Equal(t, previews[i].PNG, img)
			}
			_, err = reopened.Preview(ctx, selection, 0)
			require.ErrorIs(t, err, ErrDeliveryBatchDisabled)
			selection.Slots = nil
			_, err = app.Preview(ctx, selection, 0)
			require.ErrorIs(t, err, ErrDeliveryInput)
			selection.Slots = make([]DeliverySlot, 13)
			_, err = app.Preview(ctx, selection, 0)
			require.ErrorIs(t, err, ErrDeliveryInput)
		})
	}
}
