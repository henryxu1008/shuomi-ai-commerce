package assetpersistence

import (
	"errors"
	"reflect"

	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"gorm.io/gorm"
)

// The caller holds the existing global selection lock. All versions of this
// product/platform advance their heads using that same lock.
func (r *repository) checkContentImageReuse(tx *gorm.DB, commit productasset.ApprovalCommit) error {
	checked := *r
	checked.db = tx
	scope := productasset.InventoryScope{TenantID: commit.TenantID, ProductKey: commit.ProductKey,
		TargetPlatform: commit.TargetPlatform, SourceSnapshotVersion: commit.SourceSnapshotVersion}
	ctx := tx.Statement.Context
	if _, err := checked.approvedInventoryAction(ctx, scope); !errors.Is(err, productasset.ErrApprovedAssetsNotReady) {
		if err != nil {
			return err
		}
		return productasset.ErrApprovalConflict
	}
	proof := commit.ImageSet.ContentImageReuse
	scope.SourceSnapshotVersion = proof.OldVersion
	action, err := checked.approvedInventoryAction(ctx, scope)
	if err != nil {
		return err
	}
	if action != proof.OldActionID {
		return productasset.ErrApprovalConflict
	}
	prior, err := checked.readApprovedInventory(ctx, scope, action)
	if err != nil {
		return err
	}
	for _, image := range prior.Assets {
		if image.ID != proof.OldAssetID {
			continue
		}
		reused := commit.Assets[0]
		reused.ID = image.ID
		reused.SelectionReceipt = image.SelectionReceipt
		if reflect.DeepEqual(reused, image) {
			return nil
		}
	}
	return productasset.ErrApprovalConflict
}
