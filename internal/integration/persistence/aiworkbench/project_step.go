package aiworkbenchpersistence

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

func installProjectStepTables(tx *gorm.DB) error {
	sql, err := schemaFiles.ReadFile("project_steps.sql")
	if err != nil {
		return err
	}
	return tx.Exec(string(sql)).Error
}

func InstallProjectSteps(ctx context.Context, db *gorm.DB, role string) error {
	if db == nil || db.Dialector.Name() != "postgres" || role != "ai_workbench_runtime" {
		return aiworkbench.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := verifyBusinessScopeSchema(ctx, tx); err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE ai_workbench.conversations IN SHARE MODE").Error; err != nil {
			return err
		}
		const conversations = "project_step_conversations"
		const seals = "project_step_proposal_seals"
		bound := tx.Migrator().HasTable("ai_workbench." + conversations)
		if bound != tx.Migrator().HasTable("ai_workbench."+seals) {
			return aiworkbench.ErrUnavailable
		}
		if !bound {
			if err := installProjectStepTables(tx); err != nil {
				return err
			}
			if err := tx.Exec("GRANT SELECT, INSERT ON ai_workbench.project_step_conversations, ai_workbench.project_step_proposal_seals TO ai_workbench_runtime").Error; err != nil {
				return err
			}
		}
		return validateWorkbenchPrivilegeBounds(tx, role, []string{conversations, seals}, nil)
	})
}

func (s *Store) ProjectStepsAvailable(ctx context.Context) bool {
	var available bool
	return s.db.WithContext(ctx).Raw(`SELECT to_regclass('ai_workbench.project_step_conversations') IS NOT NULL AND
		to_regclass('ai_workbench.project_step_proposal_seals') IS NOT NULL`).Scan(&available).Error == nil && available
}

func (s *Store) ProjectStepForConversation(ctx context.Context, owner aiworkbench.Scope, conversation string) (aiworkbench.ProjectStep, bool, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(owner) || !validKey(conversation) {
		return aiworkbench.ProjectStep{}, false, aiworkbench.ErrInvalid
	}
	return readProjectStep(s.db.WithContext(ctx), owner, conversation)
}

func (s *Store) CreateProjectStep(ctx context.Context, owner aiworkbench.Scope, key string, input aiworkbench.CreateInput, fixed aiworkbench.BusinessScope, step aiworkbench.ProjectStep) (aiworkbench.Conversation, bool, error) {
	if !validKey(step.ProjectID) || !validKey(step.RoundID) || !validKey(step.StepID) || !validName(step.MemberID) || step.Version == 0 ||
		input.MemberID != step.MemberID || input.Selection == nil || *input.Selection != (aiworkbench.ScopeSelection{Kind: "project", ProjectID: step.ProjectID}) ||
		!fixed.Valid() || fixed.Kind != "project" || fixed.ProjectID != step.ProjectID {
		return aiworkbench.Conversation{}, false, aiworkbench.ErrInvalid
	}
	return s.createScoped(ctx, owner, key, input, &fixed, nil, &step)
}

func readProjectStep(tx *gorm.DB, owner aiworkbench.Scope, conversation string) (aiworkbench.ProjectStep, bool, error) {
	var step aiworkbench.ProjectStep
	var available bool
	if err := tx.Raw("SELECT to_regclass('ai_workbench.project_step_conversations') IS NOT NULL").Scan(&available).Error; err != nil || !available {
		return step, false, err
	}
	query := tx.Table("ai_workbench.project_step_conversations").Select("project_id, round_id, step_id, member_id, version").
		Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ?", owner.OrganizationID, owner.ActorID, conversation).
		Scan(&step)
	return step, query.RowsAffected == 1, query.Error
}

func readProjectStepSeal(tx *gorm.DB, owner aiworkbench.Scope, proposal proposalRow) (string, error) {
	var key string
	err := tx.Table("ai_workbench.project_step_proposal_seals").Select("confirmation_key").
		Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ? AND proposal_id = ?",
			owner.OrganizationID, owner.ActorID, proposal.ConversationID, proposal.ID).Scan(&key).Error
	return key, err
}

// Called with the original Conversation row lock held, before inserting T1.
func authorizeProjectStepConfirmation(ctx context.Context, tx *gorm.DB, owner aiworkbench.Scope, conversation conversationRow, proposal proposalRow, key string) error {
	approval, supplied := aiworkbench.ProjectStepConfirmationFrom(ctx)
	var step aiworkbench.ProjectStep
	var managed bool
	if conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "project" {
		var err error
		step, managed, err = readProjectStep(tx, owner, conversation.ID)
		if err != nil {
			return err
		}
	}
	if !managed && !supplied {
		return nil
	}
	if !managed {
		return aiworkbench.ErrProjectStepApprovalRequired
	}
	sealedKey, err := readProjectStepSeal(tx, owner, proposal)
	if err != nil {
		return err
	}
	if sealedKey != "" {
		return aiworkbench.ErrProjectStepSealed
	}
	if !supplied || approval != (aiworkbench.ProjectStepConfirmation{
		Step: step, ConversationID: conversation.ID, ProposalID: proposal.ID, ProposalDigest: proposal.Digest, Key: key,
	}) {
		return aiworkbench.ErrProjectStepApprovalRequired
	}
	var validMember bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM ai_workbench.commands
		WHERE organization_id = ? AND actor_id = ? AND conversation_id = ? AND proposal_id = ? AND member_id = ?)`,
		owner.OrganizationID, owner.ActorID, conversation.ID, proposal.ID, step.MemberID).Scan(&validMember).Error; err != nil {
		return err
	}
	if !validMember {
		return aiworkbench.ErrProjectStepApprovalRequired
	}
	var dispatched bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM ai_workbench.business_tasks
		WHERE organization_id = ? AND owner_user_id = ? AND conversation_id = ?)`,
		owner.OrganizationID, owner.ActorID, conversation.ID).Scan(&dispatched).Error; err != nil {
		return err
	}
	if dispatched {
		return aiworkbench.ErrRevisionMismatch
	}
	return nil
}

// SealProjectStep serializes with first confirmation across every key. A Task
// that committed first is returned with its original identity for the Run owner.
func (s *Store) SealProjectStep(ctx context.Context, owner aiworkbench.Scope, approval aiworkbench.ProjectStepConfirmation) (aiworkbench.ProjectStepSeal, error) {
	return s.projectStepSeal(ctx, owner, approval, true)
}

func (s *Store) ReadProjectStepSeal(ctx context.Context, owner aiworkbench.Scope, approval aiworkbench.ProjectStepConfirmation) (aiworkbench.ProjectStepSeal, error) {
	return s.projectStepSeal(ctx, owner, approval, false)
}

func (s *Store) projectStepSeal(ctx context.Context, owner aiworkbench.Scope, approval aiworkbench.ProjectStepConfirmation, insert bool) (aiworkbench.ProjectStepSeal, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(owner) || !validKey(approval.ConversationID) ||
		!validKey(approval.ProposalID) || !validKey(approval.Key) || !validDigest(approval.ProposalDigest) {
		return aiworkbench.ProjectStepSeal{}, aiworkbench.ErrInvalid
	}
	var result aiworkbench.ProjectStepSeal
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := s.lookupConversation(tx, owner, approval.ConversationID, true); err != nil {
			return err
		}
		step, managed, err := readProjectStep(tx, owner, approval.ConversationID)
		if err != nil {
			return err
		}
		if !managed || step != approval.Step {
			return aiworkbench.ErrNotFound
		}
		var proposal proposalRow
		if err := tx.Where("id = ? AND organization_id = ? AND owner_user_id = ? AND conversation_id = ?",
			approval.ProposalID, owner.OrganizationID, owner.ActorID, approval.ConversationID).Take(&proposal).Error; err != nil {
			return missing(err)
		}
		if proposal.Digest != approval.ProposalDigest || proposal.Digest != proposalDigest(proposal) {
			return aiworkbench.ErrRevisionMismatch
		}
		task, exists, err := s.lookupProposalTask(tx, owner, approval.ConversationID, approval.ProposalID)
		if err != nil {
			return err
		}
		if exists {
			if task.ExecutionRequestKey != approval.Key || task.ProposalDigest != approval.ProposalDigest {
				return aiworkbench.ErrIdempotencyConflict
			}
			result.Task = &task
			return nil
		}
		key, err := readProjectStepSeal(tx, owner, proposal)
		if err != nil {
			return err
		}
		if key != "" && key != approval.Key {
			return aiworkbench.ErrIdempotencyConflict
		}
		if key == "" {
			if !insert {
				return aiworkbench.ErrNotFound
			}
			if err := tx.Exec(`INSERT INTO ai_workbench.project_step_proposal_seals
				(proposal_id, conversation_id, organization_id, owner_user_id, confirmation_key)
				VALUES (?, ?, ?, ?, ?)`, approval.ProposalID, approval.ConversationID,
				owner.OrganizationID, owner.ActorID, approval.Key).Error; err != nil {
				return err
			}
		}
		result.Sealed = true
		return nil
	})
	for _, known := range []error{aiworkbench.ErrNotFound, aiworkbench.ErrRevisionMismatch, aiworkbench.ErrIdempotencyConflict} {
		if errors.Is(err, known) {
			return aiworkbench.ProjectStepSeal{}, err
		}
	}
	if err != nil {
		return aiworkbench.ProjectStepSeal{}, unavailable(err)
	}
	return result, nil
}
