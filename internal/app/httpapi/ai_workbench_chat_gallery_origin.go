package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func galleryPurposeForRole(role asset.GalleryRole) string {
	switch role {
	case asset.GalleryMain:
		return "product_identity"
	case asset.GalleryScene:
		return "usage_scene"
	case asset.GalleryBenefit:
		return "key_benefits"
	case asset.GalleryDetail:
		return "detail_closeup"
	default:
		return ""
	}
}

func matchesGalleryOrigin(input asset.GalleryInput, verified *asset.GalleryInput) bool {
	return input.Candidate != nil && verified != nil && verified.Candidate != nil &&
		input.OriginalID == verified.OriginalID && input.SHA256 == verified.SHA256 &&
		*input.Candidate == *verified.Candidate
}

func (g chatGalleryProofs) VerifyGalleryOriginCandidate(ctx context.Context, src asset.GallerySource, role asset.GalleryRole, input asset.GalleryInput) bool {
	purpose := galleryPurposeForRole(role)
	if purpose == "" || input.Candidate == nil || input.Candidate.SlotID != purpose ||
		src.ContextKind != asset.ImageDeliverySupplySource || g.runs == nil || g.supply == nil ||
		g.materials.Sources == nil || g.materials.Candidates == nil {
		return false
	}
	fact, err := g.readChatSource(ctx, src.Scope, false)
	if err != nil {
		return false
	}
	current := fact.proof.Item
	if current == nil || current.ID != src.ItemID || current.Source.Kind != "own" ||
		current.Source.ProductKey != src.ProductKey || current.Source.PublicationID != src.PublicationID ||
		current.Source.Version != src.Version {
		return false
	}
	scene := g.workbench.savedSceneAdvice(fact.ctx, fact.owner, current.Source)
	if scene == nil || scene.Gallery == nil {
		return false
	}
	original, err := boundChatGalleryTransfer(fact.ctx, g.supply, scene.TransferKey, *current)
	if err != nil || original.ID != src.ContextID {
		return false
	}
	// Read this source with its existing read authority. VerifyDeliveryControl
	// and RunAdmission are deliberately not involved in provenance readback.
	selection, err := g.materials.ReadDeliverySource(fact.ctx, galleryDeliverySource(src))
	if err != nil || selection.HistoricalSource || selection.TenantID != src.Scope.TenantID ||
		selection.ActorID != src.Scope.ActorID || selection.MemberID != src.Scope.MemberID ||
		selection.ContextKind != src.ContextKind || selection.ItemID != src.ContextID ||
		selection.ProductKey != src.ProductKey || selection.OriginalPublicationID != src.PublicationID ||
		selection.OriginalSnapshotVersion != src.Version || selection.EffectiveCatalogVersion != src.Version ||
		selection.TargetPlatform != "product" || selection.ApplyReceiptID != "" {
		return false
	}
	fromOriginal, err := g.readBoundGalleryCandidates(fact.ctx, src.Scope, scene, selection, purpose, nil)
	if err != nil || !matchesGalleryOrigin(input, fromOriginal[purpose]) {
		return false
	}
	last, err := g.collection.ReadItem(fact.ctx, src.ItemID)
	return err == nil && last.Item.ArchivedAt == nil && last.Item.ID == src.ItemID &&
		last.Item.Source.Kind == "own" && last.Item.Source.PublicationID == src.PublicationID &&
		last.Item.Source.Version == src.Version && last.Item.Source.ProductKey == src.ProductKey
}

var _ asset.GalleryCandidateOriginReader = chatGalleryProofs{}
