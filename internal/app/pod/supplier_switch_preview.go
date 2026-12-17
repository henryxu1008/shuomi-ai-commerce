package podapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
)

// SupplierPreviewEvidence is loaded by the application from the original design
// and draft state. Neither this record nor the approved layer pins are HTTP DTOs.
type SupplierPreviewEvidence struct {
	Plan         pod.SupplierPreviewPlan
	Mockup       pod.RetainedMockupRef
	SDSProductID string
}
type SupplierPreviewEvidenceReader interface {
	ReadSupplierPreviewEvidence(context.Context, collection.Scope, string) (SupplierPreviewEvidence, error)
}
type ApprovedSDSLayerPins struct {
	Connection                       pod.SupplierConnection
	Style, ProductID, TemplateItemID string
	FrontLayers                      map[string]string
}
type ApprovedSDSLayerPinReader interface {
	ReadApprovedSDSLayerPins(context.Context, collection.Scope, pod.SupplierConnection, string) (ApprovedSDSLayerPins, error)
}
type SupplierPreviewDependencies struct {
	Evidence SupplierPreviewEvidenceReader
	Mockups  pod.RetainedMockupReader
	SDSPins  ApprovedSDSLayerPinReader
	Other    map[string]pod.SupplierPreviewReader
}
type SupplierSwitchPreview struct {
	service   *Service
	evidence  SupplierPreviewEvidenceReader
	mockups   pod.RetainedMockupReader
	pins      ApprovedSDSLayerPinReader
	providers map[string]pod.SupplierPreviewReader
}

func NewSupplierSwitchPreview(s *Service, d SupplierPreviewDependencies) (*SupplierSwitchPreview, error) {
	if s == nil || d.Evidence == nil || d.Mockups == nil || d.SDSPins == nil {
		return nil, pod.ErrUnavailable
	}
	readers := make(map[string]pod.SupplierPreviewReader, len(d.Other)+1)
	for name, r := range d.Other {
		if name == "" || name == "sds" || r == nil {
			return nil, pod.ErrInvalid
		}
		readers[name] = r
	}
	return &SupplierSwitchPreview{service: s, evidence: d.Evidence, mockups: d.Mockups, pins: d.SDSPins, providers: readers}, nil
}

// Preview can only read and propose. No provider order or Shopify dependency
// enters this port, and original saved designs are never rewritten.
func (p *SupplierSwitchPreview) Preview(ctx context.Context, id string) (pod.SupplierChangePreview, error) {
	return p.evaluate(ctx, id, "")
}
func (p *SupplierSwitchPreview) Confirm(ctx context.Context, id, hash string) (pod.SupplierChangePreview, error) {
	if hash == "" {
		return pod.SupplierChangePreview{}, pod.ErrInvalid
	}
	return p.evaluate(ctx, id, hash)
}
func (p *SupplierSwitchPreview) evaluate(ctx context.Context, id, expected string) (pod.SupplierChangePreview, error) {
	if p == nil || !collection.ValidID(id) {
		return pod.SupplierChangePreview{}, pod.ErrInvalid
	}
	owner, err := p.service.scope(ctx, supplymarket.PermissionDesign)
	if err != nil {
		return pod.SupplierChangePreview{}, err
	}
	ev, err := p.evidence.ReadSupplierPreviewEvidence(ctx, owner, id)
	if err != nil {
		return pod.SupplierChangePreview{}, err
	}
	plan := ev.Plan
	if plan.Owner != owner || plan.DraftLocked || ev.Mockup.Connection != plan.Previous {
		return pod.SupplierChangePreview{}, pod.ErrConflict
	}
	if _, err = pod.ReadRetainedMockup(ctx, p.mockups, owner, ev.Mockup); err != nil {
		return pod.SupplierChangePreview{}, err
	}
	reader := p.providers[plan.Proposed.Provider]
	if plan.Proposed.Provider == "sds" {
		reader = sdsComposition{p: p, owner: owner, productID: ev.SDSProductID}
	}
	out, err := pod.PrepareSupplierChange(ctx, reader, plan)
	if err != nil {
		return pod.SupplierChangePreview{}, err
	}
	if p.service.guard(ctx, owner, supplymarket.PermissionDesign) != nil {
		return pod.SupplierChangePreview{}, pod.ErrForbidden
	}
	current, err := p.evidence.ReadSupplierPreviewEvidence(ctx, owner, id)
	if err != nil || collection.Digest(current) != collection.Digest(ev) {
		return pod.SupplierChangePreview{}, pod.ErrConflict
	}
	out.Hash = collection.Digest(struct{ ID, Evidence, Preview string }{id, collection.Digest(ev), out.Hash})
	if expected != "" {
		if out.Hash != expected || out.State != "reconfirm" {
			return pod.SupplierChangePreview{}, pod.ErrConflict
		}
		out.State = "confirmed"
	}
	return out, nil
}

type sdsComposition struct {
	p         *SupplierSwitchPreview
	owner     collection.Scope
	productID string
}

func (c sdsComposition) ReadOffer(ctx context.Context, con pod.SupplierConnection, style string) (pod.SupplierOffer, error) {
	pin, err := c.p.pins.ReadApprovedSDSLayerPins(ctx, c.owner, con, style)
	if err != nil {
		return pod.SupplierOffer{}, err
	}
	if pin.Connection != con || pin.Style != style || c.productID == "" || pin.ProductID != c.productID {
		return pod.SupplierOffer{}, pod.ErrConflict
	}
	pinned, err := c.p.service.SDSSupplierPreview(ctx, c.owner, pin.ProductID, pin.TemplateItemID, style, pin.FrontLayers)
	if err != nil {
		return pod.SupplierOffer{}, err
	}
	again, err := c.p.pins.ReadApprovedSDSLayerPins(ctx, c.owner, con, style)
	if err != nil || collection.Digest(again) != collection.Digest(pin) {
		return pod.SupplierOffer{}, pod.ErrConflict
	}
	if pinned.Template.ID != pin.ProductID || pinned.Connection != con {
		return pod.SupplierOffer{}, pod.ErrConflict
	}
	return pinned.ReadOffer(ctx, con, style)
}
