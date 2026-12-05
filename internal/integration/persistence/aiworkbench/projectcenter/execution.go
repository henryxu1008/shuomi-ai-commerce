package projectcenterpersistence

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"gorm.io/gorm"
)

//go:embed execution_rounds.sql
var executionSchema string

func InstallExecutionSchema(ctx context.Context, db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return pc.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := privileges(tx); err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE ai_workbench_projects.project_plans IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		hasOrigins := tx.Migrator().HasColumn(&planRow{}, "copied_from_project_id")
		if hasOrigins != tx.Migrator().HasTable("ai_workbench_projects.execution_rounds") {
			return pc.ErrUnavailable
		}
		if !hasOrigins {
			if err := tx.Exec(`ALTER TABLE ai_workbench_projects.project_plans
				ADD COLUMN copied_from_project_id uuid,
				ALTER COLUMN source_draft_id DROP NOT NULL, ALTER COLUMN conversation_id DROP NOT NULL,
				ADD CONSTRAINT project_plan_origin_check CHECK (
				    (source_draft_id IS NOT NULL AND conversation_id IS NOT NULL AND copied_from_project_id IS NULL) OR
				    (source_draft_id IS NULL AND conversation_id IS NULL AND copied_from_project_id IS NOT NULL)),
				ADD CONSTRAINT project_plan_copy_origin_fkey FOREIGN KEY (copied_from_project_id,organization_id,actor_id)
				    REFERENCES ai_workbench_projects.projects(id,organization_id,actor_id)`).Error; err != nil {
				return err
			}
			if err := tx.Exec(executionSchema).Error; err != nil {
				return err
			}
			if err := tx.Exec(`GRANT SELECT, INSERT ON ai_workbench_projects.execution_rounds TO ai_projects_runtime;
				GRANT UPDATE (state, stop_key, steps, needs_confirmation) ON ai_workbench_projects.execution_rounds TO ai_projects_runtime`).Error; err != nil {
				return err
			}
		}
		for _, constraint := range []string{"project_plan_origin_check", "project_plan_copy_origin_fkey"} {
			if !tx.Migrator().HasConstraint(&planRow{}, constraint) {
				return pc.ErrUnavailable
			}
		}
		return verifyExecutionPrivileges(tx)
	})
}

type executionRoundRow struct {
	ID, ProjectID, OrganizationID, ActorID, MemberID, State string
	PlanRevision                                            uint64
	NeedsConfirmation                                       bool
	StopKey                                                 *string
	StartedAt                                               time.Time
	Steps                                                   []pc.ExecutionStep `gorm:"serializer:json;type:jsonb"`
}

func (executionRoundRow) TableName() string { return "ai_workbench_projects.execution_rounds" }

func (s *Store) ExecutionAvailable(ctx context.Context) bool {
	db := s.db.WithContext(ctx)
	return db.Migrator().HasTable("ai_workbench_projects.execution_rounds") &&
		db.Migrator().HasColumn(&planRow{}, "copied_from_project_id") &&
		verifyExecutionPrivileges(db) == nil
}

func verifyExecutionPrivileges(db *gorm.DB) error {
	return tablePrivileges(db, []string{"execution_rounds"}, map[string][]string{"execution_rounds": {"state", "stop_key", "steps", "needs_confirmation"}})
}

func copyProject(tx *gorm.DB, source projectRow, now time.Time) (string, uint64, error) {
	copy := source
	copy.ID, copy.Archived, copy.Revision, copy.CreatedAt, copy.UpdatedAt = uuid.NewString(), false, 1, now, now
	if err := tx.Create(&copy).Error; err != nil {
		return "", 0, err
	}
	if err := tx.Exec(`INSERT INTO ai_workbench_projects.project_plans (project_id, organization_id, actor_id, copied_from_project_id, plan)
		SELECT ?, organization_id, actor_id, project_id, plan FROM ai_workbench_projects.project_plans
		WHERE project_id=? AND organization_id=? AND actor_id=?`, copy.ID, source.ID, source.OrganizationID, source.ActorID).Error; err != nil {
		return "", 0, err
	}
	return copy.ID, copy.Revision, nil
}

func currentRound(tx *gorm.DB, scope pc.Scope, id string) (pc.ExecutionRound, error) {
	return readRound(scoped(tx, scope).Where("project_id=?", id).Order("plan_revision DESC"))
}

func readRound(query *gorm.DB) (pc.ExecutionRound, error) {
	var row executionRoundRow
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return pc.ExecutionRound{}, nil
	}
	if err != nil || len(row.Steps) == 0 || len(row.Steps) > 10 {
		return pc.ExecutionRound{}, pc.ErrUnavailable
	}
	round := pc.ExecutionRound{ID: row.ID, State: row.State, MemberID: row.MemberID, PlanRevision: row.PlanRevision,
		StartedAt: row.StartedAt.UTC(), Steps: row.Steps, NeedsConfirmation: row.NeedsConfirmation}
	if row.StopKey != nil {
		round.StopKey = *row.StopKey
	}
	return round, nil
}

func (s *Store) CurrentRound(ctx context.Context, scope pc.Scope, id string) (pc.ExecutionRound, error) {
	return currentRound(s.db.WithContext(ctx), scope, id)
}

func (s *Store) Round(ctx context.Context, scope pc.Scope, projectID, roundID string) (pc.ExecutionRound, error) {
	return readRound(scoped(s.db.WithContext(ctx), scope).Where("project_id=? AND id=?", projectID, roundID))
}

func (s *Store) PriorRoundID(ctx context.Context, scope pc.Scope, projectID string, revision uint64) (string, error) {
	var id string
	err := scoped(s.db.WithContext(ctx).Model(&executionRoundRow{}), scope).Select("id").
		Where("project_id=? AND plan_revision < ?", projectID, revision).Order("plan_revision DESC").Limit(1).Scan(&id).Error
	return id, databaseError(err)
}

func markExecutionConditionsChanged(tx *gorm.DB, project projectRow) error {
	if !tx.Migrator().HasTable("ai_workbench_projects.execution_rounds") {
		return nil
	}
	scope := pc.Scope{OrganizationID: project.OrganizationID, ActorID: project.ActorID}
	round, err := currentRound(tx, scope, project.ID)
	if err != nil || round.State != pc.RoundActive && round.State != pc.RoundPaused {
		return err
	}
	return scoped(tx.Model(&executionRoundRow{}), scope).Where("id=? AND project_id=?", round.ID, project.ID).Update("needs_confirmation", true).Error
}

// changeExecutionRound runs under the same scoped project row lock as revision
// changes, task acceptance intents, and the original command receipt.
func changeExecutionRound(tx *gorm.DB, project projectRow, key string, change pc.ExecutionChange, seals []pc.StepIntent, now time.Time) error {
	scope := pc.Scope{OrganizationID: project.OrganizationID, ActorID: project.ActorID}
	current, err := currentRound(tx, scope, project.ID)
	if err != nil {
		return err
	}
	if change.Action == pc.ExecutionStart {
		if change.RoundID != current.ID || change.Round == nil || len(change.Round.Steps) == 0 || current.State == pc.RoundStopping || current.State == pc.RoundPaused {
			return pc.ErrExecutionOrder
		}
		return tx.Create(&executionRoundRow{ID: change.Round.ID, ProjectID: project.ID, OrganizationID: scope.OrganizationID,
			ActorID: scope.ActorID, MemberID: change.Round.MemberID, PlanRevision: project.Revision, State: pc.RoundActive,
			StartedAt: now, Steps: change.Round.Steps}).Error
	}
	updated, err := pc.ChangeRound(current, change, key, seals)
	if err != nil {
		return err
	}
	updates := map[string]any{"state": updated.State, "needs_confirmation": updated.NeedsConfirmation}
	if updated.StopKey != "" {
		updates["stop_key"] = updated.StopKey
	}
	if change.Action == pc.ExecutionRegister || change.Action == pc.ExecutionEdit || change.Action == pc.ExecutionReconfirm || change.Action == pc.ExecutionRetry {
		raw, err := json.Marshal(updated.Steps)
		if err != nil {
			return pc.ErrInvalid
		}
		updates["steps"] = string(raw)
	}
	return scoped(tx.Model(&executionRoundRow{}), scope).Where("id=? AND project_id=?", current.ID, project.ID).Updates(updates).Error
}
