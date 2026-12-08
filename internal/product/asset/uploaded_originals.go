package asset

import (
	"context"
	"errors"
)

// UploadedOriginal describes only the bytes independently verified by the
// configured source-media owner for a saved product image.
type UploadedOriginal struct {
	Media         ManualImageReference
	Width, Height int
}

type UploadedOriginalReader func(ctx context.Context, uploader, savedURL string) (UploadedOriginal, error)

func (s *SourceApprovalService) WithUploadedOriginals(read UploadedOriginalReader, current func(context.Context, SourceSelectionRequest) error) {
	s.uploadedOriginal = read
	s.requireCurrentOriginal = current
}

func (s *SourceApprovalService) approveUploadedOriginals(ctx context.Context, input SourceApprovalCommand, selection SourceSelection, commit, previous ApprovalCommit, existing bool, images map[string]SourceImage) (ApprovalReceipt, error) {
	if s.uploadedOriginal == nil || s.requireCurrentOriginal == nil || !selection.OwnProduct || selection.GeneratedArtwork ||
		input.Selection.ContextKind != "" || selection.TargetPlatform != "product" || len(input.Approved) != 0 {
		return ApprovalReceipt{}, ErrSourceApprovalForbidden
	}
	reader, canRead := s.repository.(ImageSetInventoryReader)
	writer, canWrite := s.repository.(GuardedSourceApprovalRepository)
	if !canRead || !canWrite {
		return ApprovalReceipt{}, ErrRepositoryUnavailable
	}
	input.Approved = nil
	digest := approvalDigest([]any{input, selection.TenantID, selection.ActorID, selection.MemberID})
	if existing {
		return uploadedOriginalReceipt(previous, input.Selection, digest)
	}

	inventory, err := reader.ReadImageSetInventory(ctx, InventoryScope{
		TenantID: selection.TenantID, ProductKey: selection.ProductKey, TargetPlatform: selection.TargetPlatform,
		SourceSnapshotVersion: selection.EffectiveCatalogVersion,
	})
	if err != nil {
		return ApprovalReceipt{}, err
	}
	if inventory.ApprovalActionID != "" {
		// The competing approval won this version. Check again for the exact
		// receipt in case it committed after the first lookup.
		saved, err := s.approvals.ReadApprovalCommit(ctx, selection.TenantID, input.ActionID)
		if errors.Is(err, ErrApprovedAssetsNotReady) && inventory.ApprovalActionID != input.ActionID {
			return ApprovalReceipt{}, ErrUploadedOriginalsChanged
		}
		if err != nil {
			return ApprovalReceipt{}, err
		}
		return uploadedOriginalReceipt(saved, input.Selection, digest)
	}
	// A known newer version is definitive only under the action's unique
	// receipt insert, which waits for any in-flight commit of the original key.
	if err := s.requireCurrentOriginal(ctx, input.Selection); err != nil && !errors.Is(err, ErrUploadedOriginalsChanged) {
		return ApprovalReceipt{}, err
	}
	chosen := make(map[string]bool, len(input.Images))
	for index, choice := range input.Images {
		image, found := images[choice.ID]
		if !found || chosen[choice.ID] || (choice.Role != RoleMain && choice.Role != RoleGallery) {
			return ApprovalReceipt{}, ErrInvalidApproval
		}
		chosen[choice.ID] = true
		original, err := s.uploadedOriginal(ctx, selection.ActorID, image.URL)
		if err != nil {
			return ApprovalReceipt{}, err
		}
		sourceID := "source-media-" + original.Media.Hash
		commit.Assets = append(commit.Assets, ApprovedAsset{
			ID:   "source-" + approvalDigest([]string{selection.TenantID, input.ActionID, image.ID, string(choice.Role)}),
			Role: choice.Role, URL: image.URL, SourceAssetID: sourceID, Width: original.Width, Height: original.Height,
			SourceApproval: &SourceApprovalProvenance{
				ManualMedia: &original.Media, OriginalPublicationID: selection.OriginalPublicationID,
				OriginalSnapshotVersion: selection.OriginalSnapshotVersion, ActorID: selection.ActorID, MemberID: selection.MemberID,
				ReferenceHash: ReferenceHash(sourceID, image.URL),
			},
			Presentation: &ImagePresentation{Group: "carousel", Order: index + 1},
		})
	}
	commit.ImageSet = &ImageSetSelection{Schema: ImageSetSelectionSchema, Source: input.Selection, ExpectedHead: inventory.Head, RequestDigest: digest}
	commit.ImageSet.Digest = ImageSetSelectionDigest(commit)
	receipt, err := writer.CommitSourceApproval(ctx, commit, func(ctx context.Context) error {
		return s.requireCurrentOriginal(ctx, input.Selection)
	})
	if errors.Is(err, ErrApprovalConflict) {
		// The same key can commit in another request with a different CAS base.
		saved, lookupErr := s.approvals.ReadApprovalCommit(ctx, selection.TenantID, input.ActionID)
		if lookupErr == nil {
			return uploadedOriginalReceipt(saved, input.Selection, digest)
		}
	}
	return receipt, err
}

func uploadedOriginalReceipt(commit ApprovalCommit, selection SourceSelectionRequest, digest string) (ApprovalReceipt, error) {
	if commit.ImageSet == nil || commit.ImageSet.RequestDigest != digest || commit.ImageSet.Source != selection {
		return ApprovalReceipt{}, ErrApprovalConflict
	}
	receipt := ApprovalReceipt{ActionID: commit.ActionID, AssetIDs: make([]string, 0, len(commit.Assets))}
	for _, image := range commit.Assets {
		receipt.AssetIDs = append(receipt.AssetIDs, image.ID)
	}
	return receipt, nil
}
