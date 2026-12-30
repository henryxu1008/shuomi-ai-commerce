package productagentruntime

import (
	"context"
	"errors"

	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"gorm.io/gorm"
)

const (
	ReviewDraftsTarget      = "review-drafts"
	ReviewDraftsCheckTarget = "review-drafts-check"
)

func reviewDraftGrants() []tableGrant {
	return []tableGrant{{"product_review_runtime", "product_review_drafts", true, true, []string{"draft_version", "mutation_id", "payload"}}}
}

func reviewDraftContract() relationContract {
	return relationContract{Name: "product_review_drafts", Owner: "acquisition_owner",
		Columns: []columnContract{
			{"org", "text", "", true}, {"actor", "text", "", true}, {"member_id", "text", "", true}, {"proposal_id", "text", "", true},
			{"draft_version", "bigint", "", true}, {"mutation_id", "uuid", "", true}, {"payload", "bytea", "", true},
		},
		Indexes: []indexContract{{Name: "product_review_drafts_pkey", Columns: []string{"org", "actor", "member_id", "proposal_id"}, Unique: true, Primary: true, Constraint: "p"}},
		Checks: map[string]string{
			"product_review_drafts_draft_version_check": "CHECK ((draft_version > 0))",
			"product_review_drafts_payload_check":       "CHECK (((octet_length(payload) >= 1) AND (octet_length(payload) <= 262144)))",
		},
	}
}

// Only the original Product owner may grant access to this private relation.
// Also inspect direct column ACLs: a grant to PUBLIC or another runtime must
// not be hidden by product_review_runtime's legitimate table privileges.
func verifyDraftACL(tx *gorm.DB) error {
	var unexpected bool
	err := tx.Raw(`WITH draft AS (
 SELECT oid,relowner,relacl FROM pg_catalog.pg_class WHERE oid='public.product_review_drafts'::regclass
 ), grants AS (
 SELECT d.relowner,a.* FROM draft d CROSS JOIN LATERAL pg_catalog.aclexplode(d.relacl) a
 UNION ALL
 SELECT d.relowner,a.* FROM draft d JOIN pg_catalog.pg_attribute c ON c.attrelid=d.oid CROSS JOIN LATERAL pg_catalog.aclexplode(c.attacl) a
 )
 SELECT EXISTS(SELECT 1 FROM grants WHERE grantor<>relowner OR
 (grantee<>relowner AND (grantee<>'product_review_runtime'::regrole OR is_grantable)))`).Scan(&unexpected).Error
	if err != nil || unexpected {
		return errors.New("private review draft grants differ")
	}
	ready, err := verifyGrants(tx, reviewDraftGrants())
	if err != nil || !ready {
		return errors.New("private review draft privileges are incomplete")
	}
	return nil
}

// PrepareReviewDrafts never installs or regrants any original Review object.
// A complete existing draft table is verified without repair. The check path
// is also usable over an owner connection with default_transaction_read_only.
func PrepareReviewDrafts(ctx context.Context, db *gorm.DB, checkOnly bool) (Result, error) {
	target := ReviewDraftsTarget
	if checkOnly {
		target = ReviewDraftsCheckTarget
	}
	spec := reviewDraftContract()
	return prepare(ctx, db, target, spec.Owner, func(tx *gorm.DB, result *Result) error {
		result.Tables = []string{spec.Name}
		result.Roles = []string{"product_review_runtime"}
		if !checkOnly {
			if err := tx.Exec("SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended(current_database()||':review-drafts',0))").Error; err != nil {
				return err
			}
		}
		if err := verifyRole(tx, result.Roles[0]); err != nil {
			return err
		}
		original, err := reviewContracts(tx)
		if err != nil {
			return err
		}
		for _, table := range original {
			if err = verifyRelation(tx, table); err != nil {
				return err
			}
		}
		if ready, e := verifyGrants(tx, reviewGrants()); e != nil || !ready {
			return errors.New("requires the original Review grants")
		}
		var exists bool
		if err = tx.Raw("SELECT pg_catalog.to_regclass('public.product_review_drafts') IS NOT NULL").Scan(&exists).Error; err != nil {
			return err
		}
		result.Outcome = "ALREADY_READY"
		if !exists {
			if checkOnly {
				result.Outcome = "ABSENT"
				return nil
			}
			if err = reviewstore.InstallDraftSchema(tx); err != nil {
				return err
			}
			if err = applyObjectGrants(tx, reviewDraftGrants()); err != nil {
				return err
			}
			result.Outcome = "CREATED"
		}
		if err = verifyRelation(tx, spec); err != nil {
			return err
		}
		return verifyDraftACL(tx)
	})
}
