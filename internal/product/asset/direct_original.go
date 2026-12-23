package asset

import (
	"context"
	"errors"
	"time"
)

// AdoptMissingMainCommand is assembled by the listing owner after a human
// selects an original. It carries no image URL, tenant, actor or price.
type AdoptMissingMainCommand struct {
	ActionID     string                 `json:"action_id"`
	Selection    SourceSelectionRequest `json:"source"`
	OriginalID   string                 `json:"original_id"`
	ExpectedHead ImageInventoryHead     `json:"expected_head"`
	Managed      bool                   `json:"managed"`
}

func (c AdoptMissingMainCommand) valid() bool {
	r := c.Selection
	return validIdentityPart(c.ActionID) && validIdentityPart(c.OriginalID) && c.ExpectedHead.Valid() &&
		c.ActionID != c.ExpectedHead.ActionID && r.ContextKind == ImageDeliverySupplySource &&
		r.TargetPlatform == "product" && validIdentityPart(r.ItemID) && validIdentityPart(r.OriginalPublicationID) &&
		r.OriginalSnapshotVersion > 0 && r.EffectiveCatalogVersion >= r.OriginalSnapshotVersion &&
		(r.ApplyReceiptID == "" || validIdentityPart(r.ApplyReceiptID))
}

func validDirectOriginal(commit ApprovalCommit) bool {
	c := commit.MissingMain
	if c == nil || !c.valid() || c.ActionID != commit.ActionID || commit.ImageSet != nil || len(commit.Assets) == 0 || len(commit.Assets) > MaxApprovedImages ||
		commit.TargetPlatform != c.Selection.TargetPlatform || commit.SourceSnapshotVersion != c.Selection.EffectiveCatalogVersion {
		return false
	}
	main := commit.Assets[0]
	p := main.SourceApproval
	if main.Role != RoleMain || p == nil || main.GenerationEvidence != nil || p.OriginalPublicationID != c.Selection.OriginalPublicationID || p.OriginalSnapshotVersion != c.Selection.OriginalSnapshotVersion ||
		(p.ManualMedia != nil) != c.Managed || !c.Managed && main.SourceAssetID != c.OriginalID {
		return false
	}
	for _, a := range commit.Assets[1:] {
		if a.Role == RoleMain {
			return false
		}
	}
	return true
}

// Only the formal supply source selection is accepted. Its adapter predates
// multi-context image execution, and represents supply with an empty kind.
func (s *SourceApprovalService) directOriginalSource(ctx context.Context, c AdoptMissingMainCommand) (SourceSelection, SourceImage, error) {
	var source SourceSelection
	if ctx == nil || !c.valid() {
		return source, SourceImage{}, ErrInvalidApproval
	}
	request := c.Selection
	request.ContextKind = ""
	source, err := s.selections.ReadSourceSelection(ctx, request)
	if err != nil {
		return source, SourceImage{}, err
	}
	if source.ContextKind != "" || source.HistoricalSource || source.GeneratedArtwork || !source.OwnProduct ||
		!validIdentityPart(source.TenantID) || !validIdentityPart(source.ActorID) || !validIdentityPart(source.MemberID) || !validIdentityPart(source.ProductKey) {
		return source, SourceImage{}, ErrSourceApprovalForbidden
	}
	if source.ItemID != request.ItemID || source.TargetPlatform != request.TargetPlatform ||
		source.OriginalPublicationID != request.OriginalPublicationID || source.OriginalSnapshotVersion != request.OriginalSnapshotVersion ||
		source.ApplyReceiptID != request.ApplyReceiptID || source.EffectiveCatalogVersion != request.EffectiveCatalogVersion {
		return source, SourceImage{}, ErrApprovalConflict
	}
	var picked SourceImage
	for _, image := range source.Images {
		if image.ID != c.OriginalID {
			continue
		}
		if picked.ID != "" || image.ReferenceHash != ReferenceHash(image.ID, image.URL) {
			return source, SourceImage{}, ErrRepositoryStateInvalid
		}
		picked = image
	}
	if picked.ID == "" {
		return source, SourceImage{}, ErrApprovalConflict
	}
	return source, picked, nil
}

// ReadMissingMainAdoption only looks up this immutable approval key. Neither
// a main in the current inventory nor an absent receipt is a successful replay.
func (s *SourceApprovalService) ReadMissingMainAdoption(ctx context.Context, c AdoptMissingMainCommand) (ApprovalReceipt, error) {
	source, pick, err := s.directOriginalSource(ctx, c)
	if err != nil {
		return ApprovalReceipt{}, err
	}
	return s.directOriginalReceipt(ctx, c, source, pick)
}
func (s *SourceApprovalService) directOriginalReceipt(ctx context.Context, c AdoptMissingMainCommand, source SourceSelection, pick SourceImage) (ApprovalReceipt, error) {
	exact, err := s.approvals.ReadApprovalCommit(ctx, source.TenantID, c.ActionID)
	if err != nil {
		return ApprovalReceipt{}, err
	}
	if !validDirectOriginal(exact) || *exact.MissingMain != c || exact.TenantID != source.TenantID || exact.ProductKey != source.ProductKey {
		return ApprovalReceipt{}, ErrApprovalConflict
	}
	main := exact.Assets[0]
	if main.SourceApproval.ActorID != source.ActorID || main.SourceApproval.MemberID != source.MemberID || main.URL != pick.URL {
		return ApprovalReceipt{}, ErrApprovalConflict
	}
	receipt := ApprovalReceipt{ActionID: c.ActionID, AssetIDs: make([]string, len(exact.Assets))}
	for i, a := range exact.Assets {
		receipt.AssetIDs[i] = a.ID
	}
	return receipt, nil
}

func (s *SourceApprovalService) AdoptMissingMain(ctx context.Context, c AdoptMissingMainCommand) (ApprovalReceipt, error) {
	if ctx == nil {
		return ApprovalReceipt{}, ErrInvalidApproval
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	source, pick, err := s.directOriginalSource(ctx, c)
	if err != nil {
		return ApprovalReceipt{}, err
	}
	if receipt, e := s.directOriginalReceipt(ctx, c, source, pick); !errors.Is(e, ErrApprovedAssetsNotReady) {
		return receipt, e
	}
	inventories, ok := s.repository.(ImageSetInventoryReader)
	writer, guarded := s.repository.(GuardedSourceApprovalRepository)
	if !ok || !guarded || s.requireCurrentOriginal == nil {
		return ApprovalReceipt{}, ErrRepositoryUnavailable
	}
	scope := InventoryScope{TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: source.TargetPlatform, SourceSnapshotVersion: source.EffectiveCatalogVersion}
	inv, err := inventories.ReadImageSetInventory(ctx, scope)
	if err != nil {
		return ApprovalReceipt{}, err
	}
	if inv.Scope != scope || inv.Head != c.ExpectedHead || len(inv.Assets) >= MaxApprovedImages {
		// A concurrent call can already have committed this exact immutable action.
		if receipt, e := s.directOriginalReceipt(ctx, c, source, pick); !errors.Is(e, ErrApprovedAssetsNotReady) {
			return receipt, e
		}
		return ApprovalReceipt{}, ErrApprovalConflict
	}
	main := ApprovedAsset{ID: "source-" + approvalDigest([]string{source.TenantID, c.ActionID, c.OriginalID, string(RoleMain)}), URL: pick.URL, Role: RoleMain, Width: pick.Width, Height: pick.Height, SourceAssetID: pick.ID,
		Presentation: &ImagePresentation{Group: "carousel", Order: 1}, SourceApproval: &SourceApprovalProvenance{ActorID: source.ActorID, MemberID: source.MemberID, OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion, ReferenceHash: pick.ReferenceHash}}
	if c.Managed {
		if s.uploadedOriginal == nil {
			return ApprovalReceipt{}, ErrSourceApprovalForbidden
		}
		original, e := s.uploadedOriginal(ctx, source.ActorID, pick.URL)
		if e != nil {
			return ApprovalReceipt{}, e
		}
		if !original.Media.Valid() || original.Width <= 0 || original.Height <= 0 {
			return ApprovalReceipt{}, ErrInvalidApproval
		}
		main.SourceAssetID = "source-media-" + original.Media.Hash
		main.Width, main.Height = original.Width, original.Height
		main.SourceApproval.ManualMedia = &original.Media
		main.SourceApproval.ReferenceHash = ReferenceHash(main.SourceAssetID, main.URL)
	}
	assets := []ApprovedAsset{main}
	for _, old := range cloneApprovedAssets(inv.Assets) {
		if old.Role == RoleMain || inv.ApprovalActionID == "" || old.SourceApproval != nil && (old.SourceAssetID == main.SourceAssetID || old.URL == main.URL) {
			return ApprovalReceipt{}, ErrApprovalConflict
		}
		if old.SourceApproval == nil && old.SelectionReceipt == nil {
			old.SelectionReceipt = &SelectionReceipt{ActionID: inv.ApprovalActionID, AssetID: old.ID}
		}
		old.ID = "retained-" + approvalDigest([]string{source.TenantID, c.ActionID, inv.ApprovalActionID, old.ID})
		if p := old.Presentation; p != nil && p.Group == "carousel" && p.VariantID == "" && p.Color == "" {
			if p.Order < 1 || p.Order >= MaxApprovedImages {
				return ApprovalReceipt{}, ErrApprovalConflict
			}
			p.Order++
		}
		assets = append(assets, old)
	}
	commit := ApprovalCommit{MissingMain: &c, TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: source.TargetPlatform, ActionID: c.ActionID, SourceSnapshotVersion: source.EffectiveCatalogVersion, Assets: assets}
	current := c.Selection
	current.ContextKind = ""
	return writer.CommitSourceApproval(ctx, commit, func(ctx context.Context) error { return s.requireCurrentOriginal(ctx, current) })
}
