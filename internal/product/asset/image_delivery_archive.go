package asset

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

var ErrDeliveryArchive = errors.New("delivery archive does not match confirmed files")

var deliveryFilenames = [3]string{"01-main.png", "02-scene.png", "03-detail.png"}

func ImageDeliveryArchiveLimitFor(spec string) int {
	switch spec {
	case ImageDeliverySpec:
		return ImageDeliveryArchiveLimit
	case ImageDeliveryBatchSpec:
		return ImageDeliveryBatchMaxFiles*ImageDeliveryFileLimit + 64<<10
	default:
		return 0
	}
}

func validDeliveryFileCount(spec string, count int) bool {
	switch spec {
	case ImageDeliverySpec:
		return count == len(deliveryFilenames)
	case ImageDeliveryBatchSpec:
		return count >= 1 && count <= ImageDeliveryBatchMaxFiles
	default:
		return false
	}
}

func deliveryFilename(spec string, index int) string {
	if spec == ImageDeliverySpec {
		return deliveryFilenames[index]
	}
	return fmt.Sprintf("%02d.png", index+1)
}

func buildDeliveryArchive(spec string, previews []DeliveryPreview) ([]byte, DeliveryManifest, error) {
	if !validDeliveryFileCount(spec, len(previews)) {
		return nil, DeliveryManifest{}, ErrDeliveryArchive
	}
	manifest := DeliveryManifest{Spec: spec, Renderer: deliveryRenderer, Files: make([]DeliveryFile, len(previews))}
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for index, preview := range previews {
		if preview.File.Bytes != len(preview.PNG) || deliveryHash(preview.PNG) != preview.File.OutputSHA256 ||
			preview.File.Bytes > ImageDeliveryFileLimit || preview.File.Bytes < 1 {
			return nil, DeliveryManifest{}, ErrDeliveryArchive
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{
			Name: deliveryFilename(spec, index), Method: zip.Store, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC),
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
	if data.Len() > ImageDeliveryArchiveLimitFor(spec) {
		return nil, DeliveryManifest{}, ErrDeliverySize
	}
	raw := data.Bytes()
	manifest.Bytes, manifest.SHA256 = len(raw), deliveryHash(raw)
	return raw, manifest, nil
}

func (manifest DeliveryManifest) equal(other DeliveryManifest) bool {
	return manifest.Spec == other.Spec && manifest.Renderer == other.Renderer &&
		manifest.Bytes == other.Bytes && manifest.SHA256 == other.SHA256 && slices.Equal(manifest.Files, other.Files)
}

func (manifest DeliveryManifest) checkArchive(data []byte) error {
	if !validDeliveryFileCount(manifest.Spec, len(manifest.Files)) || len(data) != manifest.Bytes ||
		len(data) > ImageDeliveryArchiveLimitFor(manifest.Spec) || deliveryHash(data) != manifest.SHA256 {
		return ErrDeliveryArchive
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != len(manifest.Files) {
		return ErrDeliveryArchive
	}
	for index, entry := range archive.File {
		expected := manifest.Files[index]
		if entry.Name != deliveryFilename(manifest.Spec, index) || entry.Method != zip.Store || expected.Bytes < 1 ||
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
