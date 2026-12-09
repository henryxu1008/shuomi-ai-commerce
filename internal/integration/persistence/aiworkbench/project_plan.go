package aiworkbenchpersistence

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	PlanReady       = "READY"
	PlanDispatching = "DISPATCHING"
	PlanComplete    = "COMPLETE"
	PlanNotSent     = "NOT_SENT"
	PlanInvalid     = "INVALID"
	PlanUnknown     = "UNKNOWN"
)

type ProjectPlanDraft struct {
	ID, OrganizationID, ActorID, ConversationID, MemberID string
	Requirement, InvocationID, InputHash, ProfileDigest   string
	MaximumPoints                                         int64
	State, Generated                                      string
	CreatedAt, ExpiresAt, Deadline                        time.Time
}

func (ProjectPlanDraft) TableName() string { return "ai_workbench.project_plan_drafts" }

func (s *Store) CanDraftProjectPlans(ctx context.Context) bool {
	if s == nil {
		return false
	}
	return s.db.WithContext(ctx).Model(&ProjectPlanDraft{}).Where("false").Find(&[]ProjectPlanDraft{}).Error == nil
}

func projectPlanQuery(db *gorm.DB, scope aiworkbench.Scope, conversation, member string) *gorm.DB {
	return db.Model(&ProjectPlanDraft{}).Where("organization_id=? AND actor_id=? AND conversation_id=? AND member_id=?",
		scope.OrganizationID, scope.ActorID, conversation, member)
}

func (s *Store) ProjectPlan(ctx context.Context, scope aiworkbench.Scope, conversation, member, id string) (ProjectPlanDraft, error) {
	var draft ProjectPlanDraft
	err := projectPlanQuery(s.db.WithContext(ctx), scope, conversation, member).Where("id=?", id).Take(&draft).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ProjectPlanDraft{}, aiworkbench.ErrNotFound
	}
	if err != nil {
		return ProjectPlanDraft{}, aiworkbench.ErrUnavailable
	}
	return draft, nil
}

func (s *Store) ProjectPlans(ctx context.Context, scope aiworkbench.Scope, conversation, member, after string) ([]ProjectPlanDraft, string, error) {
	// Three worst-case JSON-escaped requirements and generated drafts fit the response budget.
	const pageSize = 3
	query := projectPlanQuery(s.db.WithContext(ctx), scope, conversation, member)
	if after != "" {
		boundary, err := s.ProjectPlan(ctx, scope, conversation, member, after)
		if err != nil {
			return nil, "", err
		}
		query = query.Where("(created_at, id) < (?, ?)", boundary.CreatedAt, boundary.ID)
	}
	rows := []ProjectPlanDraft{}
	if err := query.Order("created_at DESC,id DESC").Limit(pageSize + 1).Find(&rows).Error; err != nil {
		return nil, "", aiworkbench.ErrUnavailable
	}
	next := ""
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		next = rows[len(rows)-1].ID
	}
	return rows, next, nil
}

func (s *Store) BeginProjectPlan(ctx context.Context, scope aiworkbench.Scope, draft ProjectPlanDraft) (ProjectPlanDraft, bool, error) {
	rawHash, hashErr := hex.DecodeString(draft.InputHash)
	rejectedBeforeQuote := draft.State == PlanNotSent && draft.MaximumPoints == 0 &&
		(draft.InputHash == "" || hashErr == nil && len(rawHash) == 32)
	if draft.OrganizationID != scope.OrganizationID || draft.ActorID != scope.ActorID ||
		draft.State != PlanReady && !rejectedBeforeQuote {
		return ProjectPlanDraft{}, false, aiworkbench.ErrInvalid
	}
	created := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conversation conversationRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"id=? AND organization_id=? AND owner_user_id=? AND lifecycle='ACTIVE' AND business_scope->>'kind'='general'",
			draft.ConversationID, scope.OrganizationID, scope.ActorID,
		).Take(&conversation).Error; err != nil {
			return err
		}
		insert := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&draft)
		if insert.Error != nil || insert.RowsAffected == 0 {
			return insert.Error
		}
		created = true
		if conversation.Title == "" && conversation.NextSequence == 1 {
			conversation.Title = initialTitle(draft.Requirement)
		}
		return tx.Model(&conversationRow{}).
			Where("id=? AND organization_id=? AND owner_user_id=?", draft.ConversationID, scope.OrganizationID, scope.ActorID).
			Updates(map[string]any{"title": conversation.Title, "updated_at": draft.CreatedAt}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ProjectPlanDraft{}, false, aiworkbench.ErrNotFound
	}
	if err != nil {
		return ProjectPlanDraft{}, false, aiworkbench.ErrUnavailable
	}
	row, err := s.ProjectPlan(ctx, scope, draft.ConversationID, draft.MemberID, draft.ID)
	if err == nil && row.Requirement != draft.Requirement {
		return ProjectPlanDraft{}, false, aiworkbench.ErrIdempotencyConflict
	}
	return row, created && err == nil, err
}

func (s *Store) ClaimProjectPlan(ctx context.Context, scope aiworkbench.Scope, draft ProjectPlanDraft) (bool, error) {
	result := projectPlanQuery(s.db.WithContext(ctx), scope, draft.ConversationID, draft.MemberID).
		Where("id=? AND state=? AND expires_at>clock_timestamp() AND deadline>clock_timestamp()", draft.ID, PlanReady).
		Update("state", PlanDispatching)
	if result.Error != nil {
		return false, aiworkbench.ErrUnavailable
	}
	return result.RowsAffected == 1, nil
}

func (s *Store) FinishProjectPlan(ctx context.Context, scope aiworkbench.Scope, draft ProjectPlanDraft, state, generated string) (ProjectPlanDraft, error) {
	switch state {
	case PlanComplete:
		if _, err := pc.ParsePlanDraft([]byte(generated)); err != nil {
			return ProjectPlanDraft{}, aiworkbench.ErrInvalid
		}
	case PlanNotSent, PlanInvalid, PlanUnknown:
		if generated != "" {
			return ProjectPlanDraft{}, aiworkbench.ErrInvalid
		}
	default:
		return ProjectPlanDraft{}, aiworkbench.ErrInvalid
	}
	db := projectPlanQuery(s.db.WithContext(ctx), scope, draft.ConversationID, draft.MemberID).Where("id=?", draft.ID)
	if state == PlanComplete {
		db = db.Where("state=? AND deadline + interval '30 seconds' > clock_timestamp()", PlanDispatching)
	} else {
		db = db.Where("state IN ?", []string{PlanReady, PlanDispatching})
	}
	if err := db.Updates(map[string]any{"state": state, "generated": generated}).Error; err != nil {
		return ProjectPlanDraft{}, aiworkbench.ErrUnavailable
	}
	return s.ProjectPlan(ctx, scope, draft.ConversationID, draft.MemberID, draft.ID)
}
