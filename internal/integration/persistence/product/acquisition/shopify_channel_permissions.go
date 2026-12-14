package acquisition

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"gorm.io/gorm"
)

const shopifyChannelReadGrant = "GRANT SELECT ON public.listing_shopify_frozen_generations,public.listing_shopify_restricted_sources TO source_acquisition_runtime"
const shopifyChannelDispatchGrant = "GRANT SELECT,INSERT,UPDATE(response_observed) ON public.listing_shopify_dispatches TO source_acquisition_runtime"

// VerifyShopifyChannelGrantBoundary rejects unexpected default, table and
// column grants. VerifyOwnerRuntimePermissions checks the effective serving
// permissions, including membership, and requires the complete allowed set.
func VerifyShopifyChannelGrantBoundary(ctx context.Context, tx *gorm.DB) error {
	var clean bool
	if err := tx.WithContext(ctx).Raw(`WITH guard AS (
		SELECT c.oid,c.relname,c.relowner,c.relacl FROM pg_class c
		WHERE c.oid IN (to_regclass('public.listing_shopify_frozen_generations'),
			to_regclass('public.listing_shopify_restricted_sources'),to_regclass('public.listing_shopify_dispatches'))
	)
	SELECT NOT EXISTS (
		SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a
		WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype='r'
		AND d.defaclnamespace IN (0, 'public'::regnamespace::oid) AND a.grantee<>d.defaclrole
	) AND NOT EXISTS (
		SELECT 1 FROM guard g CROSS JOIN LATERAL aclexplode(g.relacl) a WHERE a.grantee<>g.relowner
		AND (a.grantee<>?::regrole::oid OR a.is_grantable
			OR NOT (a.privilege_type='SELECT' OR (g.relname='listing_shopify_dispatches' AND a.privilege_type='INSERT')))
	) AND NOT EXISTS (
		SELECT 1 FROM guard g JOIN pg_attribute c ON c.attrelid=g.oid
		CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attnum>0 AND NOT c.attisdropped
		AND a.grantee<>g.relowner
		AND (a.grantee<>?::regrole::oid OR a.is_grantable OR g.relname<>'listing_shopify_dispatches'
			OR c.attname NOT IN ('response_observed','delivery_response_v1') OR a.privilege_type<>'UPDATE')
	)`, RuntimeRole, RuntimeRole).Scan(&clean).Error; err != nil || !clean {
		return sourcing.ErrAcquisitionUnavailable
	}
	return nil
}

// GrantShopifyChannelPermissions adds only the established protection grants in
// the Product owner's existing maintenance transaction.
func GrantShopifyChannelPermissions(ctx context.Context, tx *gorm.DB) error {
	for _, statement := range []string{shopifyChannelReadGrant, shopifyChannelDispatchGrant} {
		if err := tx.WithContext(ctx).Exec(statement).Error; err != nil {
			return sourcing.ErrAcquisitionUnavailable
		}
	}
	return nil
}
