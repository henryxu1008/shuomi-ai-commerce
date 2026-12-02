package asset

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImageDeliveryArchiveRetainsExactPreviewBytes(t *testing.T) {
	direct := deliveryFixture(t, 1024, 1024)
	source := deliveryFixture(t, 1600, 1200)
	prepared := make([]DeliveryPreview, 3)
	for slot, edit := range []DeliveryEdit{
		{Operation: DeliveryPad}, {Operation: DeliveryDirect}, {Operation: DeliveryCrop, X: 400, Y: 10, Side: 1100},
	} {
		raw := source
		if edit.Operation == DeliveryDirect {
			raw = direct
		}
		data, err := RenderImageDelivery(raw, edit)
		require.NoError(t, err)
		prepared[slot] = DeliveryPreview{PNG: data, File: DeliveryFile{OutputSHA256: deliveryHash(data), Bytes: len(data)}}
	}
	archive, manifest, err := buildDeliveryArchive(prepared)
	require.NoError(t, err)
	replay, _, err := buildDeliveryArchive(prepared)
	require.NoError(t, err)
	require.Equal(t, archive, replay)
	require.Equal(t, deliveryHash(archive), manifest.SHA256)
	require.NoError(t, manifest.checkArchive(archive))

	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	require.NoError(t, err)
	require.Len(t, reader.File, 3)
	for index, entry := range reader.File {
		require.Equal(t, []string{"01-main.png", "02-scene.png", "03-detail.png"}[index], entry.Name)
		file, err := entry.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(file)
		require.NoError(t, err)
		require.NoError(t, file.Close())
		require.Equal(t, prepared[index].PNG, data)
	}
	archive[32] ^= 1
	require.ErrorIs(t, manifest.checkArchive(archive), ErrDeliveryArchive)
	prepared[1].PNG = prepared[0].PNG
	_, _, err = buildDeliveryArchive(prepared)
	require.ErrorIs(t, err, ErrDeliveryArchive)
}
