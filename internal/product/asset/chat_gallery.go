package asset

import (
	"errors"
	"fmt"
	"slices"
)

const (
	galleryRendererSingleStroke = "shuomi-gallery-layout-en-v1"
	galleryRendererOutlined     = "shuomi-gallery-layout-en-v2-outlined-callouts"
	GalleryRendererVersion      = galleryRendererOutlined
	// GalleryStoryboardLayoutIdentity pins the geometry and roles of a
	// saved storyboard. A stroke-only renderer update does not re-plan it.
	GalleryStoryboardLayoutIdentity = galleryRendererSingleStroke
)
const GalleryArchiveLimit = 5*ImageDeliveryFileLimit + 64<<10

var (
	ErrGalleryInput           = errors.New("invalid product gallery submission")
	ErrGalleryIncomplete      = errors.New("not all required product gallery materials are verified")
	ErrGalleryChanged         = errors.New("product gallery source, preview or revision changed")
	ErrGalleryRendererChanged = fmt.Errorf("%w: previous renderer preview retired", ErrGalleryChanged)
	ErrGalleryNotFound        = errors.New("product gallery receipt not found")
	ErrGalleryPending         = errors.New("product gallery save outcome pending")
)

type GalleryRole string

const (
	GalleryMain    GalleryRole = "main"
	GalleryScene   GalleryRole = "scene"
	GalleryBenefit GalleryRole = "benefits"
	GalleryDetail  GalleryRole = "detail"
	GallerySpecs   GalleryRole = "specifications"
)

var galleryRoles = [...]GalleryRole{GalleryMain, GalleryScene, GalleryBenefit, GalleryDetail, GallerySpecs}

func GalleryRoles() []GalleryRole { return slices.Clone(galleryRoles[:]) }

type GalleryCopy struct {
	Title string           `json:"title"`
	Lines []GalleryCallout `json:"lines,omitempty"`
}
type GalleryCallout struct {
	Text string `json:"text"`
	X    int    `json:"x,omitempty"`
	Y    int    `json:"y,omitempty"`
}
type GalleryFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type GalleryFile struct {
	Slot   GalleryRole `json:"slot"`
	Digest string      `json:"sha256"`
	Bytes  int         `json:"bytes"`
}
type GalleryManifest struct {
	Digest  string        `json:"sha256"`
	Bytes   int           `json:"bytes"`
	Entries []GalleryFile `json:"entries"`
}
