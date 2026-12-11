package orgresourceadapter

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
)

// The caller holds the AI point bucket lock. Credit issuance uses that same
// lock, so the grant-source check is consistent with the balance being used.
func validateProductImageTrialFunds(tx *gorm.DB, bucket organizationResourceBucketRow) error {
	var claims []organizationResourceSourceClaimRow
	if err := tx.Where("organization_id = ? AND resource_type = ?", bucket.OrganizationID, orgresource.ResourceAIPoint).
		Limit(2).Find(&claims).Error; err != nil {
		return err
	}
	limit := orgresource.TrialAIGrantMicropoints
	if len(claims) != 1 || claims[0].SourceType != orgresource.SourceLocalAITrial ||
		bucket.Available < 0 || bucket.Reserved < 0 || bucket.Consumed < 0 ||
		bucket.Available > limit || bucket.Reserved > limit-bucket.Available ||
		bucket.Consumed != limit-bucket.Available-bucket.Reserved {
		return orgresource.ErrOwnerNotReservable
	}
	var grant organizationResourceOperationRow
	if err := tx.Where("organization_id = ? AND operation_id = ?", bucket.OrganizationID, claims[0].OperationID).
		Take(&grant).Error; err != nil {
		return err
	}
	if grant.OperationType != orgresource.OperationGrantLocalAITrial || grant.State != "succeeded" ||
		grant.RequestFingerprint != claims[0].RequestFingerprint {
		return orgresource.ErrOwnerNotReservable
	}
	return nil
}
