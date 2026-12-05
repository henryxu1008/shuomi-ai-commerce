package asset

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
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
	archive, manifest, err := buildDeliveryArchive(ImageDeliverySpec, prepared)
	require.NoError(t, err)
	replay, _, err := buildDeliveryArchive(ImageDeliverySpec, prepared)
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
	_, _, err = buildDeliveryArchive(ImageDeliverySpec, prepared)
	require.ErrorIs(t, err, ErrDeliveryArchive)
}

func TestImageDeliveryBatchArchiveAtFileSizeLimit(t *testing.T) {
	raw := deliveryFixture(t, 1024, 1024)
	// A valid PNG comment fills the per-file byte budget without changing pixels.
	comment := make([]byte, ImageDeliveryFileLimit-len(raw))
	binary.BigEndian.PutUint32(comment[:4], uint32(len(comment)-12))
	copy(comment[4:8], "tEXt")
	copy(comment[8:], "Comment\x00")
	for i := 16; i < len(comment)-4; i++ {
		comment[i] = 'x'
	}
	binary.BigEndian.PutUint32(comment[len(comment)-4:], crc32.ChecksumIEEE(comment[4:len(comment)-4]))
	const endChunkSize = 12
	png := bytes.Join([][]byte{raw[:len(raw)-endChunkSize], comment, raw[len(raw)-endChunkSize:]}, nil)
	require.Len(t, png, ImageDeliveryFileLimit)
	require.NoError(t, validateDeliveredPNG(png))

	previews := make([]DeliveryPreview, ImageDeliveryBatchMaxFiles)
	file := DeliveryFile{Bytes: len(png), OutputSHA256: deliveryHash(png)}
	for i := range previews {
		previews[i] = DeliveryPreview{File: file, PNG: png}
	}
	data, manifest, err := buildDeliveryArchive(ImageDeliveryBatchSpec, previews)
	require.NoError(t, err)
	require.Greater(t, len(data), ImageDeliveryArchiveLimit)
	require.LessOrEqual(t, len(data), ImageDeliveryArchiveLimitFor(ImageDeliveryBatchSpec))
	require.NoError(t, manifest.checkArchive(data))
	manifest.Files = manifest.Files[:len(manifest.Files)-1]
	require.ErrorIs(t, manifest.checkArchive(data), ErrDeliveryArchive)
}
