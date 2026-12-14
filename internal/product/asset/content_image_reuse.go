package asset

import (
	"context"
	"errors"
	"reflect"
)

type ContentImageReuseProof struct {
	OldVersion          uint64 `json:"old_version"`
	OldActionID         string `json:"old_action_id"`
	OldAssetID          string `json:"old_asset_id"`
	TargetPublicationID string `json:"target_publication_id"`
	LineageDigest       string `json:"lineage_digest"`
}

func (p ContentImageReuseProof) valid(commit ApprovalCommit) bool {
	selection := commit.ImageSet
	if p.OldVersion < selection.Source.OriginalSnapshotVersion || p.OldVersion >= selection.Source.EffectiveCatalogVersion ||
		!validIdentityPart(p.OldActionID) || !validIdentityPart(p.OldAssetID) || !validIdentityPart(p.TargetPublicationID) ||
		!imageSetDigest(p.LineageDigest) || selection.ExpectedHead.ActionID == "" || selection.Source.ApplyReceiptID == "" ||
		selection.Source.ContextKind != "supply" || selection.PolicyAdoption != nil || commit.TargetPlatform != "product" ||
		len(commit.Assets) != 1 || len(selection.Results) != 0 {
		return false
	}
	image := commit.Assets[0]
	return reusableMainImage(image) && image.SelectionReceipt != nil &&
		*image.SelectionReceipt == (SelectionReceipt{ActionID: p.OldActionID, AssetID: p.OldAssetID})
}

func reusableMainImage(image ApprovedAsset) bool {
	proof := image.GenerationEvidence
	return image.Role == RoleMain && image.SourceApproval == nil && image.OfficialPlacement == nil &&
		image.Presentation != nil && *image.Presentation == (ImagePresentation{Group: "carousel", Order: 1}) &&
		proof != nil && imageSetDigest(proof.ArtifactHash) && imageSetDigest(proof.IntentID) && imageSetDigest(proof.Fingerprint) &&
		(imageSetDigest(proof.SettlementProofDigest) && proof.ProviderUsageProofDigest == "" ||
			imageSetDigest(proof.ProviderUsageProofDigest) && proof.SettlementProofDigest == "")
}

type ContentImageReuseSource struct {
	Target        SourceSelectionRequest
	PriorVersion  uint64
	PublicationID string
	LineageDigest string
}

type ContentMainImagePreview struct {
	URL    string `json:"url"`
	Digest string `json:"digest"`
}

type ContentImageReuseAccess struct {
	// Authorize verifies the exact source for this member, also on receipt reads.
	Authorize func(context.Context, SourceSelection) error
	// Current resolves the catalog head and its validated content-only lineage.
	Current      func(context.Context) (ContentImageReuseSource, error)
	VerifyObject func(context.Context, SourceSelection, ApprovedAsset) error
}

func (s *ImageSetService) contentImageReuseScope(ctx context.Context, target SourceSelectionRequest, access ContentImageReuseAccess) (SourceSelection, error) {
	if s == nil || access.Authorize == nil || access.Current == nil || access.VerifyObject == nil {
		return SourceSelection{}, ErrRepositoryUnavailable
	}
	selected, err := s.sources.ReadSourceSelection(ctx, target)
	if err != nil {
		return SourceSelection{}, err
	}
	if !selected.OwnProduct || selected.GeneratedArtwork || target.ContextKind != "supply" || target.TargetPlatform != "product" ||
		target.ApplyReceiptID == "" || selected.EffectiveCatalogVersion != target.EffectiveCatalogVersion ||
		selected.ItemID != target.ItemID || selected.OriginalPublicationID != target.OriginalPublicationID ||
		selected.OriginalSnapshotVersion != target.OriginalSnapshotVersion || selected.ApplyReceiptID != target.ApplyReceiptID {
		return SourceSelection{}, ErrSourceApprovalForbidden
	}
	if err := access.Authorize(ctx, selected); err != nil {
		return SourceSelection{}, err
	}
	return selected, nil
}

type contentMainCandidate struct {
	image  ApprovedAsset
	proof  ContentImageReuseProof
	head   ImageInventoryHead
	digest string
}

func (s *ImageSetService) contentMainCandidate(ctx context.Context, target SourceSelectionRequest, selected SourceSelection, access ContentImageReuseAccess) (contentMainCandidate, error) {
	var out contentMainCandidate
	lineage, err := access.Current(ctx)
	if err != nil {
		return out, err
	}
	if lineage.Target != target || lineage.PriorVersion < target.OriginalSnapshotVersion ||
		lineage.PriorVersion >= target.EffectiveCatalogVersion || !imageSetDigest(lineage.LineageDigest) {
		return out, ErrApprovalConflict
	}
	scope := InventoryScope{TenantID: selected.TenantID, ProductKey: selected.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: target.EffectiveCatalogVersion}
	newer, err := s.inventories.ReadImageSetInventory(ctx, scope)
	if err != nil {
		return out, err
	}
	if newer.ApprovalActionID != "" || len(newer.Assets) != 0 {
		return out, ErrApprovalConflict
	}
	scope.SourceSnapshotVersion = lineage.PriorVersion
	prior, err := s.inventories.ReadImageSetInventory(ctx, scope)
	if err != nil {
		return out, err
	}
	if prior.ApprovalActionID == "" {
		return out, ErrApprovedAssetsNotReady
	}
	if newer.Head != prior.Head || prior.Head.ActionID == "" {
		return out, ErrApprovalConflict
	}
	receipt, err := s.approvals.ReadApprovalCommit(ctx, selected.TenantID, prior.ApprovalActionID)
	if err != nil {
		return out, err
	}
	if receipt.ActionID != prior.ApprovalActionID || receipt.TenantID != scope.TenantID || receipt.ProductKey != scope.ProductKey ||
		receipt.TargetPlatform != scope.TargetPlatform || receipt.SourceSnapshotVersion != scope.SourceSnapshotVersion ||
		receipt.ImageSet == nil || receipt.ImageSet.Source.ItemID != target.ItemID || receipt.ImageSet.Source.ContextKind != target.ContextKind ||
		receipt.ImageSet.Source.OriginalPublicationID != target.OriginalPublicationID || receipt.ImageSet.Source.OriginalSnapshotVersion != target.OriginalSnapshotVersion {
		return out, ErrApprovalConflict
	}
	for _, image := range prior.Assets {
		if reusableMainImage(image) {
			if out.image.ID != "" {
				return contentMainCandidate{}, ErrApprovalConflict
			}
			out.image = image
		}
	}
	if out.image.ID == "" {
		return out, ErrApprovedAssetsNotReady
	}
	for _, image := range receipt.Assets {
		if image.ID != out.image.ID || !reflect.DeepEqual(image, out.image) {
			continue
		}
		out.proof = ContentImageReuseProof{OldVersion: lineage.PriorVersion, OldActionID: prior.ApprovalActionID, OldAssetID: image.ID,
			TargetPublicationID: lineage.PublicationID, LineageDigest: lineage.LineageDigest}
		out.head = prior.Head
		out.digest = approvalDigest([]any{selected.TenantID, selected.ProductKey, target, out.proof, out.head, image})
		return out, nil
	}
	return out, ErrApprovalConflict
}

func (s *ImageSetService) PreviewContentMainImage(ctx context.Context, target SourceSelectionRequest, access ContentImageReuseAccess) (ContentMainImagePreview, error) {
	selected, err := s.contentImageReuseScope(ctx, target, access)
	if err != nil {
		return ContentMainImagePreview{}, err
	}
	candidate, err := s.contentMainCandidate(ctx, target, selected, access)
	if err != nil {
		return ContentMainImagePreview{}, err
	}
	return ContentMainImagePreview{URL: candidate.image.URL, Digest: candidate.digest}, nil
}

func (s *ImageSetService) ConfirmContentMainImage(ctx context.Context, action, previewDigest string, target SourceSelectionRequest, access ContentImageReuseAccess) (ApprovalReceipt, error) {
	if !validIdentityPart(action) || !imageSetDigest(previewDigest) {
		return ApprovalReceipt{}, ErrInvalidApproval
	}
	selected, err := s.contentImageReuseScope(ctx, target, access)
	if err != nil {
		return ApprovalReceipt{}, err
	}
	request := approvalDigest([]any{selected.TenantID, selected.ActorID, selected.MemberID, target, previewDigest})
	readReceipt := func() (ApprovalReceipt, error) {
		previous, err := s.approvals.ReadApprovalCommit(ctx, selected.TenantID, action)
		if err != nil {
			return ApprovalReceipt{}, err
		}
		if previous.TenantID != selected.TenantID || previous.ActionID != action || previous.ProductKey != selected.ProductKey || previous.ImageSet == nil ||
			previous.ImageSet.ContentImageReuse == nil || previous.ImageSet.Source != target || previous.ImageSet.RequestDigest != request || len(previous.Assets) != 1 {
			return ApprovalReceipt{}, ErrApprovalConflict
		}
		return ApprovalReceipt{ActionID: action, AssetIDs: []string{previous.Assets[0].ID}}, nil
	}
	if prior, err := readReceipt(); !errors.Is(err, ErrApprovedAssetsNotReady) {
		return prior, err
	}
	candidate, err := s.contentMainCandidate(ctx, target, selected, access)
	if errors.Is(err, ErrApprovalConflict) || errors.Is(err, ErrApprovedAssetsNotReady) {
		if prior, err := readReceipt(); !errors.Is(err, ErrApprovedAssetsNotReady) {
			return prior, err
		}
	}
	if err != nil {
		return ApprovalReceipt{}, err
	}
	if candidate.digest != previewDigest {
		return ApprovalReceipt{}, ErrApprovalConflict
	}
	writer, ok := s.repository.(GuardedSourceApprovalRepository)
	if !ok {
		return ApprovalReceipt{}, ErrRepositoryUnavailable
	}
	if err := access.VerifyObject(ctx, selected, candidate.image); err != nil {
		return ApprovalReceipt{}, err
	}
	image := cloneApprovedAssets([]ApprovedAsset{candidate.image})[0]
	image.ID = "selected-" + approvalDigest([]string{selected.TenantID, action, candidate.proof.OldActionID, candidate.proof.OldAssetID})
	image.SelectionReceipt = &SelectionReceipt{ActionID: candidate.proof.OldActionID, AssetID: candidate.proof.OldAssetID}
	commit := ApprovalCommit{TenantID: selected.TenantID, ProductKey: selected.ProductKey, TargetPlatform: target.TargetPlatform,
		SourceSnapshotVersion: target.EffectiveCatalogVersion, ActionID: action, Assets: []ApprovedAsset{image},
		ImageSet: &ImageSetSelection{Schema: ImageSetSelectionSchema, Source: target, ExpectedHead: candidate.head, RequestDigest: request, ContentImageReuse: &candidate.proof}}
	commit.ImageSet.Digest = ImageSetSelectionDigest(commit)
	saved, err := writer.CommitSourceApproval(ctx, commit, func(ctx context.Context) error {
		if err := access.Authorize(ctx, selected); err != nil {
			return err
		}
		current, err := access.Current(ctx)
		if err != nil {
			return err
		}
		if current.Target != target || current.PriorVersion != candidate.proof.OldVersion ||
			current.PublicationID != candidate.proof.TargetPublicationID || current.LineageDigest != candidate.proof.LineageDigest {
			return ErrApprovalConflict
		}
		return nil
	})
	if errors.Is(err, ErrApprovalConflict) {
		if prior, lookupErr := readReceipt(); !errors.Is(lookupErr, ErrApprovedAssetsNotReady) {
			return prior, lookupErr
		}
	}
	return saved, err
}
