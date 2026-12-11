package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

type confirmedOriginalTestMaterials struct {
	deliveryPlanningFixture
	raw []byte
}

func (*confirmedOriginalTestMaterials) AcquireDeliveryWrite(context.Context, asset.SourceSelection, asset.DeliverySelection) (func(), error) {
	return func() {}, nil
}

func (m *confirmedOriginalTestMaterials) ReadDeliveryMaterial(context.Context, asset.SourceSelection, asset.DeliveryMaterial) ([]byte, error) {
	return m.raw, nil
}

func TestConfirmedOriginalSelectionOnlyReusesReadyCurrentPreview(t *testing.T) {
	source := asset.SourceSelectionRequest{ContextKind: "supply", ItemID: "11111111-1111-4111-8111-111111111111",
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	selection := asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec,
		Slots: []asset.DeliverySlot{{Material: asset.DeliveryMaterial{SourceID: "front"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}}}}
	original := image.NewRGBA(image.Rect(0, 0, 16, 16))
	original.Set(0, 0, color.Black)
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, original))
	materials := &confirmedOriginalTestMaterials{deliveryPlanningFixture: deliveryPlanningFixture{source: source}, raw: raw.Bytes()}
	files := &asset.ImageDeliveryService{Materials: materials, BatchEnabled: true}
	shown, err := files.Preview(t.Context(), selection, 0)
	require.NoError(t, err)
	review := workstore.MixedImageReview{FileActionID: "22222222-2222-4222-8222-222222222222", Selection: selection, Files: []asset.DeliveryFile{shown.File}}
	request := asset.DeliveryConfirm{ActionID: review.FileActionID, Selection: selection, PreviewDigests: []string{shown.File.PreviewDigest}}
	encoded, err := json.Marshal(request)
	require.NoError(t, err)
	sha := sha256.Sum256(encoded)
	file := asset.DeliveryRecord{ActionID: request.ActionID, RequestHash: hex.EncodeToString(sha[:]), State: asset.DeliveryReady}
	intent := aiworkbench.ImageTaskIntent{Input: aiworkbench.ImageTaskInput{Source: source, Count: 1, Basis: asset.DeliveryReuseOriginals,
		Consent: &aiworkbench.AutonomousImageConsent{MaximumMicropoints: 20_000_000}}}
	ready, ok, err := confirmedOriginalSelection(t.Context(), files, intent, review, file)
	require.NoError(t, err)
	require.True(t, ok)
	require.Nil(t, ready.Autonomous)
	require.Equal(t, intent.Input, ready.Input)
	require.Equal(t, request.PreviewDigests, ready.ConfirmedPreviewDigests)

	pending := file
	pending.State = asset.DeliveryPending
	_, ok, err = confirmedOriginalSelection(t.Context(), files, intent, review, pending)
	require.NoError(t, err)
	require.False(t, ok)

	original.Set(0, 0, color.White)
	raw.Reset()
	require.NoError(t, png.Encode(&raw, original))
	materials.raw = raw.Bytes()
	_, ok, err = confirmedOriginalSelection(t.Context(), files, intent, review, file)
	require.NoError(t, err)
	require.False(t, ok)
}
