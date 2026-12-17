package podapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
)

// SDSSupplierPreview resolves the selected front layers using the existing
// authorized SDS Template and Manifest read paths. It cannot dispatch a
// design/artwork render or write to Shopify. The caller supplies an explicit
// front mapping approved for a known base style.
func (s *Service) SDSSupplierPreview(ctx context.Context, expected collection.Scope, productID, itemID, style string, frontLayers map[string]string) (pod.SDSPinnedTemplate, error) {
	if s == nil || s.Templates == nil || s.Credentials == nil || s.Inputs.Collections == nil || len(frontLayers) == 0 || len(frontLayers) > 30 || !collection.ValidID(itemID) {
		return pod.SDSPinnedTemplate{}, pod.ErrInvalid
	}
	scope, err := s.scope(ctx, supplymarket.PermissionDesign)
	if err != nil || scope != expected {
		return pod.SDSPinnedTemplate{}, pod.ErrForbidden
	}
	b, err := s.binding(ctx)
	if err != nil {
		return pod.SDSPinnedTemplate{}, err
	}
	template, err := s.Template(ctx, productID)
	if err != nil {
		return pod.SDSPinnedTemplate{}, err
	}
	manifests := make(map[string]pod.TemplateManifest, len(frontLayers))
	frozenFront := make(map[string]string, len(frontLayers))
	for _, v := range template.Variants {
		layer, selected := frontLayers[v.ID]
		if !selected {
			continue
		}
		offer, err := s.Manifest(ctx, itemID, v.ID)
		if err != nil {
			return pod.SDSPinnedTemplate{}, err
		}
		if offer.Manifest.ParentID != template.ID || offer.Manifest.VariantID != v.ID {
			return pod.SDSPinnedTemplate{}, pod.ErrConflict
		}
		manifests[v.ID] = offer.Manifest
		frozenFront[v.ID] = layer
	}
	current, err := s.binding(ctx)
	if err != nil || current != b || len(manifests) != len(frontLayers) || s.guard(ctx, scope, supplymarket.PermissionDesign) != nil {
		return pod.SDSPinnedTemplate{}, pod.ErrConflict
	}
	return pod.SDSPinnedTemplate{Connection: pod.SupplierConnection{OrganizationID: scope.OrganizationID, Provider: "sds", AccountID: b.MerchantID, Revision: b.Revision}, Style: style, Template: template, Manifests: manifests, FrontLayers: frozenFront}, nil
}
