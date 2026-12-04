package projectcenterpersistence

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"gorm.io/gorm"
)

type planRow struct {
	ProjectID, OrganizationID, ActorID, SourceDraftID, ConversationID string
	Plan                                                              string
}

func (planRow) TableName() string { return "ai_workbench_projects.project_plans" }

// PlansAvailable gates the increment without disabling older installations
// that have the base Project Center schema and serving privileges.
func (s *Store) PlansAvailable(ctx context.Context) bool {
	const query = `SELECT COALESCE(
		has_table_privilege(current_user, tab, 'SELECT') AND
		has_table_privilege(current_user, tab, 'INSERT') AND
		NOT has_table_privilege(current_user, tab, 'DELETE,TRUNCATE,REFERENCES,TRIGGER') AND
		NOT has_any_column_privilege(current_user, tab, 'UPDATE'), false)
		FROM (SELECT to_regclass('ai_workbench_projects.project_plans') AS tab) AS schema`
	var granted bool
	if err := s.db.WithContext(ctx).Raw(query).Scan(&granted).Error; err != nil || !granted {
		return false
	}
	return s.db.WithContext(ctx).Model(&planRow{}).
		Select("project_id, organization_id, actor_id, source_draft_id, conversation_id, plan").
		Where("false").Find(&[]planRow{}).Error == nil
}

func storeConfirmedPlan(tx *gorm.DB, project projectRow, plan pc.PlanCreation) error {
	if err := pc.ValidatePlan(plan.Plan); err != nil {
		return err
	}
	raw, err := json.Marshal(plan.Plan)
	if err != nil {
		return err
	}
	row := planRow{
		ProjectID: project.ID, OrganizationID: project.OrganizationID, ActorID: project.ActorID,
		SourceDraftID: plan.DraftID, ConversationID: plan.ConversationID, Plan: string(raw),
	}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	refs := make([]referenceRow, 0, len(plan.References)+1)
	add := func(kind, id string) {
		refs = append(refs, referenceRow{
			SlotID: uuid.NewString(), ProjectID: project.ID, OrganizationID: project.OrganizationID,
			ActorID: project.ActorID, Kind: kind, TargetID: id, Active: true,
		})
	}
	add("CONVERSATION", plan.ConversationID)
	for _, ref := range plan.References {
		add(ref.Kind, ref.TargetID)
	}
	return tx.Create(&refs).Error
}

func (s *Store) PlanForProject(ctx context.Context, scope pc.Scope, id string) (*pc.Plan, error) {
	var row planRow
	err := scoped(s.db.WithContext(ctx), scope).Select("plan").Where("project_id=?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, databaseError(err)
	}
	var plan pc.Plan
	if json.Unmarshal([]byte(row.Plan), &plan) != nil || pc.ValidatePlan(plan) != nil {
		return nil, pc.ErrUnavailable
	}
	return &plan, nil
}

func (s *Store) PlannedProjects(ctx context.Context, scope pc.Scope, ids []string) (map[string]bool, error) {
	found := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	var matches []string
	if err := scoped(s.db.WithContext(ctx).Model(&planRow{}), scope).
		Where("project_id IN ?", ids).Pluck("project_id", &matches).Error; err != nil {
		return nil, databaseError(err)
	}
	for _, id := range matches {
		found[id] = true
	}
	return found, nil
}

func (s *Store) PlanReceipt(ctx context.Context, scope pc.Scope, conversationID, draftID string) (pc.Receipt, error) {
	var row planRow
	err := scoped(s.db.WithContext(ctx), scope).Select("project_id").
		Where("conversation_id=? AND source_draft_id=?", conversationID, draftID).Take(&row).Error
	if err != nil {
		return pc.Receipt{}, databaseError(err)
	}
	return pc.Receipt{ID: row.ProjectID, Revision: 1, Replayed: true}, nil
}
