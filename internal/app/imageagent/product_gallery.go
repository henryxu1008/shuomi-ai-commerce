package imageagentapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

// ReadProductImageSelection is a display projection, never a material/byte authority.
// The asset owner supplies the entire immutable choice, not a download manifest
// or a list rebuilt from the product's current photos.
func ReadProductImageSelection(ctx context.Context, approvals asset.ApprovalCommitReader, source asset.SourceSelection, actionID string, catalog imageagent.AssetCatalog) ([]asset.ApprovedAsset, error) {
	commit, err := readProductSelectionReceipt(ctx, approvals, source, actionID)
	if err != nil {
		return nil, err
	}
	if commit.ImageSet != nil {
		return commit.Assets, nil
	}
	if !publicOriginalAdoption(commit, source, catalog) {
		return nil, asset.ErrSourceApprovalForbidden
	}
	return commit.Assets, nil
}

func publicOriginalAdoption(commit asset.ApprovalCommit, source asset.SourceSelection, catalog imageagent.AssetCatalog) bool {
	if !source.OwnProduct || source.GeneratedArtwork || source.HistoricalSource ||
		source.ContextKind != asset.ImageDeliveryCollectionSource || commit.MissingMain == nil ||
		commit.MissingMain.Managed || asset.ValidateApprovalCommit(commit) != nil {
		return false
	}
	// Only originals already visible to this member can be echoed as URLs.
	// Managed originals use the protected preview route instead.
	visible := make(map[string]string, len(catalog.Assets))
	for _, a := range catalog.Assets {
		if a.Type == imageagent.AuthorizedAssetSource && a.ManagedProductOriginalDigest() == "" && a.DisplayURL != "" && a.DisplayURL == a.URL {
			visible[a.ID] = a.DisplayURL
		}
	}
	urls := make(map[string]bool, len(commit.Assets))
	for i, a := range commit.Assets {
		if a.Role == asset.RoleDesign || a.OfficialPlacement != nil || urls[a.URL] {
			return false
		}
		urls[a.URL] = true
		if i == 0 && (a.Presentation == nil || a.Presentation.Order != 1) {
			return false
		}
		if p := a.SourceApproval; p != nil {
			if a.GenerationEvidence != nil || p.ManualMedia != nil || p.ActorID != source.ActorID || p.MemberID != source.MemberID ||
				p.OriginalPublicationID != source.OriginalPublicationID || p.OriginalSnapshotVersion != source.OriginalSnapshotVersion ||
				visible[a.SourceAssetID] != a.URL {
				return false
			}
		} else if a.SelectionReceipt == nil {
			return false // A retained non-original must have an approved owner.
		}
		if public, err := imageagent.ValidateSafeImageURL(a.URL); err != nil || public != a.URL {
			return false
		}
	}
	return true
}
