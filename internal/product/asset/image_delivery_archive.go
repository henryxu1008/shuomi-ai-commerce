package asset

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"time"
)

var ErrDeliveryArchive = errors.New("delivery archive does not match confirmed files")

var deliveryFilenames = [3]string{"01-main.png", "02-scene.png", "03-detail.png"}

func buildDeliveryArchive(previews []DeliveryPreview) ([]byte, DeliveryManifest, error) {
	var manifest DeliveryManifest
	if len(previews) != len(deliveryFilenames) {
		return nil, manifest, ErrDeliveryArchive
	}
	manifest.Spec = ImageDeliverySpec
	manifest.Renderer = deliveryRenderer
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for index, preview := range previews {
		if preview.File.Bytes != len(preview.PNG) || deliveryHash(preview.PNG) != preview.File.OutputSHA256 ||
			preview.File.Bytes > ImageDeliveryFileLimit || preview.File.Bytes < 1 {
			return nil, DeliveryManifest{}, ErrDeliveryArchive
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{
			Name: deliveryFilenames[index], Method: zip.Store, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			return nil, DeliveryManifest{}, err
		}
		if _, err := entry.Write(preview.PNG); err != nil {
			return nil, DeliveryManifest{}, err
		}
		manifest.Files[index] = preview.File
	}
	if err := archive.Close(); err != nil {
		return nil, DeliveryManifest{}, err
	}
	if data.Len() > ImageDeliveryArchiveLimit {
		return nil, DeliveryManifest{}, ErrDeliverySize
	}
	raw := data.Bytes()
	manifest.Bytes, manifest.SHA256 = len(raw), deliveryHash(raw)
	return raw, manifest, nil
}

func (manifest DeliveryManifest) checkArchive(data []byte) error {
	if manifest.Spec != ImageDeliverySpec || len(data) != manifest.Bytes ||
		len(data) > ImageDeliveryArchiveLimit || deliveryHash(data) != manifest.SHA256 {
		return ErrDeliveryArchive
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != len(deliveryFilenames) {
		return ErrDeliveryArchive
	}
	for index, entry := range archive.File {
		expected := manifest.Files[index]
		if entry.Name != deliveryFilenames[index] || entry.Method != zip.Store || expected.Bytes < 1 ||
			expected.Bytes > ImageDeliveryFileLimit || entry.UncompressedSize64 != uint64(expected.Bytes) {
			return ErrDeliveryArchive
		}
		reader, err := entry.Open()
		if err != nil {
			return ErrDeliveryArchive
		}
		file, err := io.ReadAll(io.LimitReader(reader, int64(expected.Bytes)+1))
		closeErr := reader.Close()
		if err != nil || closeErr != nil || len(file) != expected.Bytes ||
			deliveryHash(file) != expected.OutputSHA256 || validateDeliveredPNG(file) != nil {
			return ErrDeliveryArchive
		}
	}
	return nil
}
