package productagentruntime

import (
	"context"
	"errors"

	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	"gorm.io/gorm"
)

func PrepareProjectStops(ctx context.Context, db *gorm.DB) (Result, error) {
	return prepare(ctx, db, "project-stops", "product_agent_owner", func(tx *gorm.DB, result *Result) error {
		stop := projectStopContract()
		result.Tables, result.Roles = []string{stop.Name}, []string{"product_agent_runtime"}
		if err := verifyRole(tx, result.Roles[0]); err != nil {
			return err
		}
		if err := tx.Exec(`LOCK TABLE public.product_agent_runs IN SHARE MODE`).Error; err != nil {
			return err
		}
		var exists bool
		if err := tx.Raw("SELECT pg_catalog.to_regclass(?) IS NOT NULL", "public."+stop.Name).Scan(&exists).Error; err != nil {
			return err
		}
		grants := projectStopGrants()
		if !exists {
			if err := store.InstallProjectStops(tx); err != nil {
				return err
			}
			if err := applyGrants(tx, grants); err != nil {
				return err
			}
		}
		if err := verifyRelation(tx, stop); err != nil {
			return err
		}
		if err := verifyPrivateACL(tx, stop.Name); err != nil {
			return err
		}
		if ready, err := verifyGrants(tx, grants); err != nil || !ready {
			return errors.New("project stop grants differ")
		}
		result.Outcome = "ALREADY_READY"
		if !exists {
			result.Outcome = "CREATED"
		}
		return nil
	})
}
