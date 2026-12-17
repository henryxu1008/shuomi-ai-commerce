package pod

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// SupplierPreviewReader is the read-only normalized template port. The existing
// SDS execute/send protocol stays the owner of SDS orders. A preview adapter
// never gets a Store handle, may not publish and cannot place a production order.
type SupplierPreviewReader interface {
	ReadOffer(context.Context, SupplierConnection, string) (SupplierOffer, error)
}
type SupplierConnection struct{ OrganizationID, Provider, AccountID, Revision string }
type RetailOption struct{ Color, Size string }
type SupplierPrintArea struct {
	Slot, ProviderID string
	Width, Height    int
}
type SupplierVariant struct {
	Option RetailOption
	ID     string
	Area   SupplierPrintArea
}
type SupplierOffer struct {
	Connection         SupplierConnection
	ProductID, Version string
	Variants           []SupplierVariant
}

// SupplierPreviewPlan is never a send permit. DraftLocked belongs to authorized
// application state, not to a value supplied by the browser.
type SupplierPreviewPlan struct {
	Owner              collection.Scope
	Previous           SupplierConnection
	Proposed           SupplierConnection
	Style, ArtworkHash string
	Requested          []RetailOption
	DraftLocked        bool
}
type SupplierChangePreview struct {
	State              string
	Requested, Missing []RetailOption
	Mapped             []SupplierVariant
	Hash               string
}

func PrepareSupplierChange(ctx context.Context, r SupplierPreviewReader, p SupplierPreviewPlan) (SupplierChangePreview, error) {
	if ctx == nil || r == nil || p.Owner.Validate() != nil || p.DraftLocked || p.Style == "" || len(p.Style) > 120 ||
		!hexDigest(p.ArtworkHash) || len(p.Requested) == 0 || len(p.Requested) > 30 || !validSupplier(p.Previous, p.Owner) ||
		!validSupplier(p.Proposed, p.Owner) || p.Proposed == p.Previous {
		return SupplierChangePreview{}, ErrConflict
	}
	out := SupplierChangePreview{State: "reconfirm", Requested: append([]RetailOption(nil), p.Requested...)}
	want := map[string]bool{}
	for _, raw := range p.Requested {
		key := optionKey(raw)
		if key == "" || want[key] {
			return SupplierChangePreview{}, ErrInvalid
		}
		want[key] = true
	}
	offer, e := r.ReadOffer(ctx, p.Proposed, p.Style)
	if e != nil {
		return SupplierChangePreview{}, e
	}
	if offer.Connection != p.Proposed || offer.ProductID == "" || offer.Version == "" || len(offer.Variants) == 0 || len(offer.Variants) > 512 {
		return SupplierChangePreview{}, ErrConflict
	}
	offered := map[string]SupplierVariant{}
	variantIDs := map[string]bool{}
	for _, v := range offer.Variants {
		key := optionKey(v.Option)
		if key == "" || v.ID == "" || len(v.ID) > 128 || variantIDs[v.ID] || offered[key].ID != "" ||
			v.Area.Slot != "front" || v.Area.ProviderID == "" || v.Area.Width < 1 || v.Area.Height < 1 ||
			v.Area.Width > 12000 || v.Area.Height > 12000 {
			return SupplierChangePreview{}, ErrConflict
		}
		offered[key] = v
		variantIDs[v.ID] = true
	}
	for _, requested := range p.Requested {
		if v, ok := offered[optionKey(requested)]; ok {
			out.Mapped = append(out.Mapped, v)
		} else {
			out.Missing = append(out.Missing, requested)
		}
	}
	if len(out.Missing) > 0 {
		out.State = "missing_variants"
		out.Mapped = nil
	}
	out.Hash = collection.Digest(struct {
		Request            SupplierPreviewPlan
		ProductID, Version string
		Output             SupplierChangePreview
	}{p, offer.ProductID, offer.Version, out})
	return out, nil
}

// ReconfirmSupplierChange checks a fresh offer; it changes no old plan, draft
// or provider order. A newer offer requires a new explicit confirmation.
func ReconfirmSupplierChange(ctx context.Context, r SupplierPreviewReader, p SupplierPreviewPlan, confirmedHash string) (SupplierChangePreview, error) {
	if !hexDigest(confirmedHash) {
		return SupplierChangePreview{}, ErrInvalid
	}
	now, e := PrepareSupplierChange(ctx, r, p)
	if e != nil {
		return SupplierChangePreview{}, e
	}
	if now.State != "reconfirm" || now.Hash != confirmedHash {
		return SupplierChangePreview{}, ErrConflict
	}
	now.State = "confirmed"
	return now, nil
}

func validSupplier(v SupplierConnection, scope collection.Scope) bool {
	return v.OrganizationID == scope.OrganizationID && validReviewText(v.Provider, 60) && validReviewText(v.AccountID, 128) && validReviewText(v.Revision, 128)
}

func optionKey(v RetailOption) string {
	if !validReviewText(v.Color, 60) || !validReviewText(v.Size, 40) {
		return ""
	}
	return strings.ToLower(v.Color) + "\x00" + strings.ToLower(v.Size)
}

type RetainedMockupRef struct {
	Owner                                                           collection.Scope
	Connection                                                      SupplierConnection
	PlanDigest, FinishedDigest, Slot, ArtifactID, SHA256, MediaType string
	Size                                                            int64
}
type RetainedMockupReader interface {
	ReadAuthorizedBytes(context.Context, RetainedMockupRef) ([]byte, error)
}

// ReadRetainedMockup never takes or refreshes a provider URL. An expired vendor
// link is irrelevant only after exact authorized original bytes were retained.
func ReadRetainedMockup(ctx context.Context, r RetainedMockupReader, owner collection.Scope, expected RetainedMockupRef) ([]byte, error) {
	if ctx == nil || r == nil || owner.Validate() != nil || expected.Owner != owner || !validSupplier(expected.Connection, owner) ||
		!hexDigest(expected.PlanDigest) || !hexDigest(expected.FinishedDigest) || expected.Slot != "front" || !collection.ValidID(expected.ArtifactID) ||
		!hexDigest(expected.SHA256) || expected.Size < 1 || expected.Size > MaxArtworkBytes ||
		expected.MediaType != "image/png" && expected.MediaType != "image/jpeg" {
		return nil, ErrInvalid
	}
	raw, e := r.ReadAuthorizedBytes(ctx, expected)
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) != expected.Size {
		return nil, ErrConflict
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != expected.SHA256 {
		return nil, ErrConflict
	}
	config, format, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || "image/"+format != expected.MediaType || config.Width < 1 || config.Height < 1 ||
		config.Width > 10000 || config.Height > 10000 || int64(config.Width)*int64(config.Height) > 40000000 {
		return nil, ErrConflict
	}
	pixels, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil || pixels.Bounds().Dx() != config.Width || pixels.Bounds().Dy() != config.Height {
		return nil, ErrConflict
	}
	return bytes.Clone(raw), nil
}

// SDSPinnedTemplate is the current SDS catalog/template read contract already
// resolved under the user's existing template item. Map the explicitly
// supported front layer, not the first layer of an arbitrary template.
type SDSPinnedTemplate struct {
	Connection  SupplierConnection
	Style       string
	Template    Template
	Manifests   map[string]TemplateManifest
	FrontLayers map[string]string
}

func (s SDSPinnedTemplate) ReadOffer(ctx context.Context, c SupplierConnection, style string) (SupplierOffer, error) {
	if ctx == nil || ctx.Err() != nil || s.Style != style || s.Connection != c || c.Provider != "sds" || s.Template.Validate() != nil ||
		len(s.Manifests) == 0 || len(s.Manifests) > 30 || len(s.FrontLayers) != len(s.Manifests) {
		return SupplierOffer{}, ErrConflict
	}
	out := SupplierOffer{Connection: c, ProductID: s.Template.ID, Version: collection.Digest(s)}
	for _, v := range s.Template.Variants {
		m, selected := s.Manifests[v.ID]
		if !selected {
			continue
		}
		if m.Validate() != nil || m.ParentID != s.Template.ID || m.VariantID != v.ID {
			return SupplierOffer{}, ErrConflict
		}
		front := s.FrontLayers[v.ID]
		if front == "" {
			return SupplierOffer{}, ErrConflict
		}
		found := false
		for _, layer := range m.Layers {
			if layer.ID == front {
				out.Variants = append(out.Variants, SupplierVariant{Option: RetailOption{Color: v.Color, Size: v.Size}, ID: v.ID, Area: SupplierPrintArea{Slot: "front", ProviderID: layer.ID, Width: layer.PrintWidth, Height: layer.PrintHeight}})
				found = true
				break
			}
		}
		if !found {
			return SupplierOffer{}, ErrConflict
		}
	}
	if len(out.Variants) != len(s.Manifests) {
		return SupplierOffer{}, ErrConflict
	}
	return out, nil
}
