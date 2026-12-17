package asset

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"slices"
	"time"
)

func GalleryFilename(role GalleryRole) string {
	index := slices.Index(galleryRoles[:], role)
	if index < 0 {
		return ""
	}
	return fmt.Sprintf("%02d-%s.png", index+1, role)
}
func validGallerySelection(roles []GalleryRole) bool {
	if len(roles) < 1 || len(roles) > len(galleryRoles) {
		return false
	}
	last := -1
	for _, role := range roles {
		index := slices.Index(galleryRoles[:], role)
		if index <= last {
			return false
		}
		last = index
	}
	return true
}
func (m GalleryManifest) valid() bool {
	roles := make([]GalleryRole, len(m.Entries))
	for i, e := range m.Entries {
		if e.Bytes < 1 || e.Bytes > ImageDeliveryFileLimit || !imageSetDigest(e.Digest) {
			return false
		}
		roles[i] = e.Slot
	}
	return m.Bytes > 0 && m.Bytes <= GalleryArchiveLimit && imageSetDigest(m.Digest) && validGallerySelection(roles)
}
func buildGalleryArchive(roles []GalleryRole, files [][]byte) ([]byte, GalleryManifest, error) {
	if !validGallerySelection(roles) || len(roles) != len(files) {
		return nil, GalleryManifest{}, ErrGalleryInput
	}
	var data bytes.Buffer
	out := zip.NewWriter(&data)
	manifest := GalleryManifest{Entries: make([]GalleryFile, len(roles))}
	for i, r := range roles {
		raw := files[i]
		if err := validateDeliveredPNG(raw); err != nil {
			return nil, GalleryManifest{}, err
		}
		entry, err := out.CreateHeader(&zip.FileHeader{Name: GalleryFilename(r), Method: zip.Store, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, GalleryManifest{}, err
		}
		if _, err = entry.Write(raw); err != nil {
			return nil, GalleryManifest{}, err
		}
		manifest.Entries[i] = GalleryFile{Slot: r, Digest: deliveryHash(raw), Bytes: len(raw)}
	}
	if err := out.Close(); err != nil {
		return nil, GalleryManifest{}, err
	}
	manifest.Bytes, manifest.Digest = data.Len(), deliveryHash(data.Bytes())
	if !manifest.valid() {
		return nil, GalleryManifest{}, ErrDeliveryArchive
	}
	return data.Bytes(), manifest, nil
}
func readGalleryArchive(manifest GalleryManifest, raw []byte) ([][]byte, error) {
	if !manifest.valid() || len(raw) != manifest.Bytes || deliveryHash(raw) != manifest.Digest {
		return nil, ErrDeliveryArchive
	}
	p, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(p.File) != len(manifest.Entries) {
		return nil, ErrDeliveryArchive
	}
	data := make([][]byte, len(manifest.Entries))
	for i, f := range manifest.Entries {
		file := p.File[i]
		if file.Name != GalleryFilename(f.Slot) || file.Method != zip.Store || file.UncompressedSize64 != uint64(f.Bytes) {
			return nil, ErrDeliveryArchive
		}
		entry, err := file.Open()
		if err != nil {
			return nil, ErrDeliveryArchive
		}
		b, err := io.ReadAll(io.LimitReader(entry, int64(f.Bytes)+1))
		closeErr := entry.Close()
		if err != nil || closeErr != nil || len(b) != f.Bytes || deliveryHash(b) != f.Digest || validateDeliveredPNG(b) != nil {
			return nil, ErrDeliveryArchive
		}
		data[i] = b
	}
	return data, nil
}
