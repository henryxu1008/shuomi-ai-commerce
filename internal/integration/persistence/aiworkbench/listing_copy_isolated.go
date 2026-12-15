package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

const listingCopyVersion = "listing-copy-isolated-v1"

var listingCopyFields = [3]string{"title", "selling_points", "description"}

type listingCopyDraft struct {
	SellingPointsCount int
	Items              [3]listingCopyItem
}

type listingCopyItem struct {
	// A reference is an exact, already authorized original result supplied by the
	// isolated caller. The plan has no authority to use or adopt that result.
	Reference string
	Proposal  *aiworkbench.ExecutionProposal
}

func (d listingCopyDraft) valid() bool {
	// The isolated own-product slice reuses an already adopted title. The
	// acquisition-title sender is qualified for a different product scope.
	if d.Items[0].Proposal != nil || d.SellingPointsCount < 0 ||
		(d.Items[1].Proposal != nil && d.SellingPointsCount == 0) {
		return false
	}
	var generates bool
	for _, item := range d.Items {
		if item.Proposal == nil {
			if !agent.ValidID(item.Reference) {
				return false
			}
			continue
		}
		if item.Reference != "" {
			return false
		}
		generates = true
	}
	return generates
}

func (d listingCopyDraft) fingerprint(original string) string {
	return digest(struct {
		Version    string
		Original   string
		References [3]string
		Count      int
	}{listingCopyVersion, original, [3]string{d.Items[0].Reference, d.Items[1].Reference, d.Items[2].Reference}, d.SellingPointsCount})
}

type listingCopyField struct {
	Name, Reference, ProposalID, ProposalDigest, ExecutionKey string
}

type listingCopyPlanRow struct {
	OrganizationID     string
	ActorID            string
	ConversationID     string
	CommandKey         string
	Version            string
	Subject            aiworkbench.Subject `gorm:"serializer:json;type:jsonb"`
	Language           string
	SellingPointsCount int
	Fields             [3]listingCopyField `gorm:"serializer:json;type:jsonb"`
}

func (listingCopyPlanRow) TableName() string { return "ai_workbench.isolated_listing_copy_plans" }

type listingCopyClaimRow struct {
	OrganizationID string
	ActorID        string
	CommandKey     string
	Position       int
	ActionKey      string
	Continuation   bool
	IsClaim        bool
}

func (listingCopyClaimRow) TableName() string { return "ai_workbench.isolated_listing_copy_claims" }

func saveListingCopyPlan(tx *gorm.DB, receipt commandRow, draft listingCopyDraft) error {
	parent := command(receipt)
	if !parent.DirectContentAccepted() || parent.FrozenScope.Scope.Kind != "general" || parent.FrozenScope.Scope.TrialQuoteOnly ||
		parent.FrozenScope.StoreChoice != nil && parent.FrozenScope.StoreChoice.Kind != "none" {
		return aiworkbench.ErrInvalid
	}
	selection := parent.WorkScope.TaskSelection
	if selection.Subject.Kind != "own_product" {
		return aiworkbench.ErrInvalid
	}
	var anchor proposalRow
	if err := tx.Where("id = ?", parent.ProposalID).Take(&anchor).Error; err != nil {
		return err
	}
	if !parent.MatchesDirectContentProposal(proposal(anchor)) {
		return aiworkbench.ErrProposalStale
	}
	plan := listingCopyPlanRow{OrganizationID: receipt.OrganizationID, ActorID: receipt.ActorID,
		ConversationID: receipt.ConversationID, CommandKey: receipt.IdempotencyKey, Version: listingCopyVersion,
		Subject: selection.Subject, Language: selection.Parameters.TargetLanguage, SellingPointsCount: draft.SellingPointsCount}
	first := true
	for index, item := range draft.Items {
		field := listingCopyField{Name: listingCopyFields[index], Reference: item.Reference}
		if item.Proposal != nil {
			p := *item.Proposal
			p.ConversationID = parent.ConversationID
			p.WorkbenchContextRef = parent.ScopeRef()
			if !validListingCopyProposal(p, anchor, index, plan) {
				return aiworkbench.ErrInvalid
			}
			row := anchor
			if first {
				if p.ContentSelection != *anchor.ContentSelection {
					return aiworkbench.ErrInvalid
				}
				first = false
			} else {
				var err error
				row, err = insertReplyProposal(tx, receipt, parent.AssistantMessageID, uuid.NewString(), p, *receipt.CommittedAt)
				if err != nil {
					return err
				}
			}
			field.ProposalID, field.ProposalDigest, field.ExecutionKey = row.ID, row.Digest, uuid.NewString()
		}
		plan.Fields[index] = field
	}
	return tx.Create(&plan).Error
}

func validListingCopyProposal(p aiworkbench.ExecutionProposal, anchor proposalRow, index int, plan listingCopyPlanRow) bool {
	if !validProposal(&p) || p.Scope != (aiworkbench.Scope{OrganizationID: plan.OrganizationID, ActorID: plan.ActorID}) ||
		p.ContextKind != plan.Subject.Kind || p.OperationID != plan.Subject.ID || p.ProductKey != anchor.ProductKey ||
		p.CatalogVersion != plan.Subject.CatalogVersion || p.PublicationID != plan.Subject.PublicationID ||
		p.ContentSelection.TargetLanguage != plan.Language || p.TemplateID != "" || p.KnowledgeBaseID != "" ||
		p.Kind != aiworkbench.ContentTaskKind || !p.UsesNativeContentExecution() {
		return false
	}
	switch listingCopyFields[index] {
	case "selling_points":
		return p.ContentSelection.SellingPointsOnly() && p.ContentSelection.SellingPointsCount == plan.SellingPointsCount
	case "description":
		return p.ContentSelection.DescriptionOnly()
	}
	return false
}

func readListingCopyPlan(tx *gorm.DB, scope aiworkbench.Scope, conversationID, commandKey string) (listingCopyPlanRow, error) {
	var plan listingCopyPlanRow
	if err := tx.Where("organization_id=? AND actor_id=? AND conversation_id=? AND command_key=?",
		scope.OrganizationID, scope.ActorID, conversationID, commandKey).Take(&plan).Error; err != nil {
		return plan, err
	}
	if plan.Version != listingCopyVersion {
		return plan, aiworkbench.ErrUnavailable
	}
	return plan, nil
}

// The only caller in this slice is an isolated fixture. It supplies read-only
// authorization and Run readers. The existing confirmation service owns T1
// and the simulated execution owner supplies T2.
type listingCopyReaders struct {
	Authorize func(context.Context, aiworkbench.ExecutionProposal) error
	Run       func(context.Context, agent.Scope, agent.Binding, string) (agent.Record, bool, error)
}

type listingCopyClaim struct {
	Field     listingCopyField
	Task      *aiworkbench.BusinessTask
	MayCreate bool
}

func (s *Store) claimListingCopy(ctx context.Context, scope aiworkbench.Scope, conversationID, commandKey, member, actionKey string,
	continuePlan bool, reader listingCopyReaders,
) (listingCopyClaim, error) {
	if s == nil || !s.isolatedListingCopy || ctx == nil || reader.Authorize == nil || reader.Run == nil ||
		!validScope(scope) || !validKey(conversationID) || !validKey(commandKey) || !validKey(actionKey) {
		return listingCopyClaim{}, aiworkbench.ErrUnavailable
	}
	var result listingCopyClaim
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockKey(tx, scope, commandKey); err != nil {
			return err
		}
		plan, err := readListingCopyPlan(tx, scope, conversationID, commandKey)
		if err != nil {
			return missing(err)
		}
		row, found, err := s.lookupCommand(tx, scope, commandKey)
		if err != nil {
			return err
		}
		parent, err := checkedMessageCommand(row)
		if err != nil || !found || parent.ConversationID != conversationID || parent.MemberID != member {
			return aiworkbench.ErrNotFound
		}

		var saved listingCopyClaimRow
		err = tx.Where("organization_id=? AND actor_id=? AND action_key=?",
			scope.OrganizationID, scope.ActorID, actionKey).Take(&saved).Error
		if err == nil {
			if saved.CommandKey != commandKey || saved.Continuation != continuePlan {
				return aiworkbench.ErrIdempotencyConflict
			}
			if saved.Position < 0 || saved.Position >= len(plan.Fields) {
				return aiworkbench.ErrUnavailable
			}
			result, err = s.readListingCopyClaim(tx, plan, saved.Position)
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		recordAction := func(position int, isClaim bool) error {
			return tx.Create(&listingCopyClaimRow{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID,
				CommandKey: commandKey, Position: position, ActionKey: actionKey,
				Continuation: continuePlan, IsClaim: isClaim}).Error
		}
		var claims []listingCopyClaimRow
		if err := tx.Where("organization_id=? AND actor_id=? AND command_key=? AND is_claim",
			scope.OrganizationID, scope.ActorID, commandKey).Order("position").Find(&claims).Error; err != nil {
			return err
		}
		for _, claim := range claims {
			if claim.Position < 0 || claim.Position >= len(plan.Fields) {
				return aiworkbench.ErrUnavailable
			}
		}
		if !continuePlan && len(claims) > 0 {
			first := claims[0].Position
			result, err = s.readListingCopyClaim(tx, plan, first)
			if err != nil {
				return err
			}
			return recordAction(first, false)
		}

		start := 0
		if continuePlan {
			if len(claims) == 0 {
				return aiworkbench.ErrProposalStale
			}
			last := claims[len(claims)-1].Position
			result, err = s.readListingCopyClaim(tx, plan, last)
			if err != nil {
				return err
			}
			if result.Task == nil {
				// The original field already owns a durable claim. An explicit
				// retry may use its original execution key to cross T1.
				if err := s.authorizeListingCopyField(ctx, tx, plan, last, reader); err != nil {
					return err
				}
				result.MayCreate = true
				return recordAction(last, false)
			}
			complete, err := listingCopyTaskComplete(ctx, *result.Task, reader)
			if err != nil {
				return err
			}
			if !complete {
				return recordAction(last, false)
			}
			start = last + 1
		}
		for index := start; index < len(plan.Fields); index++ {
			field := plan.Fields[index]
			if field.Reference != "" {
				continue
			}
			if err := s.authorizeListingCopyField(ctx, tx, plan, index, reader); err != nil {
				return err
			}
			if err := recordAction(index, true); err != nil {
				return err
			}
			result = listingCopyClaim{Field: field, MayCreate: true}
			return nil
		}
		if len(claims) > 0 {
			return recordAction(claims[len(claims)-1].Position, false)
		}
		return nil
	})
	return result, err
}

func readListingCopyProposal(tx *gorm.DB, plan listingCopyPlanRow, field listingCopyField) (proposalRow, error) {
	var row proposalRow
	err := tx.Where("id=? AND organization_id=? AND owner_user_id=? AND conversation_id=?",
		field.ProposalID, plan.OrganizationID, plan.ActorID, plan.ConversationID).Take(&row).Error
	if err != nil {
		return row, missing(err)
	}
	if row.Digest != field.ProposalDigest || proposalDigest(row) != row.Digest || row.WorkbenchContextRef == nil ||
		row.WorkbenchContextRef.CommandKey != plan.CommandKey {
		return row, aiworkbench.ErrUnavailable
	}
	return row, nil
}

func (s *Store) authorizeListingCopyField(ctx context.Context, tx *gorm.DB, plan listingCopyPlanRow, index int, reader listingCopyReaders) error {
	field := plan.Fields[index]
	row, err := readListingCopyProposal(tx, plan, field)
	if err != nil {
		return err
	}
	scope := aiworkbench.Scope{OrganizationID: plan.OrganizationID, ActorID: plan.ActorID}
	conversation, err := s.lookupConversation(tx, scope, plan.ConversationID, true)
	if err != nil {
		return err
	}
	if conversation.Lifecycle != "ACTIVE" {
		return aiworkbench.ErrConversationArchived
	}
	current, err := isCurrentProposalSource(tx, scope, row)
	if err != nil {
		return err
	}
	if !current {
		return aiworkbench.ErrRevisionMismatch
	}
	return reader.Authorize(ctx, proposal(row))
}

func (s *Store) readListingCopyClaim(tx *gorm.DB, plan listingCopyPlanRow, index int) (listingCopyClaim, error) {
	field := plan.Fields[index]
	result := listingCopyClaim{Field: field}
	scope := aiworkbench.Scope{OrganizationID: plan.OrganizationID, ActorID: plan.ActorID}
	p, err := readListingCopyProposal(tx, plan, field)
	if err != nil {
		return result, err
	}
	task, found, err := s.lookupTaskKey(tx, scope, field.ExecutionKey, confirmFingerprint(plan.ConversationID, field.ProposalID, field.ExecutionKey))
	if err != nil || !found {
		return result, err
	}
	// The original T1 receipt remains the association authority even if the
	// caller stopped immediately after creation.
	if task.Scope != scope || task.ConversationID != p.ConversationID || task.ProposalID != p.ID ||
		task.ProposalDigest != p.Digest || task.SourceMessageID != p.SourceUserMessageID {
		return result, aiworkbench.ErrProposalStale
	}
	if _, _, err := validatePreparedTask(aiworkbench.PreparedTask{ProposalDigest: task.ProposalDigest,
		ConfigurationSnapshotRef: task.ConfigurationSnapshotRef, ContextSnapshotRef: task.ContextSnapshotRef,
		ExecutionRequest: task.ExecutionRequest}, p, field.ExecutionKey); err != nil {
		return result, err
	}
	result.Task = &task
	return result, nil
}

func listingCopyTaskComplete(ctx context.Context, task aiworkbench.BusinessTask, reader listingCopyReaders) (bool, error) {
	var request agent.Request
	if json.Unmarshal(task.ExecutionRequest, &request) != nil {
		return false, aiworkbench.ErrUnavailable
	}
	scope := agent.Scope{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID}
	run, found, err := reader.Run(ctx, scope, request.Binding, request.Key)
	if err != nil || !found {
		return false, err
	}
	if run.State.Scope != scope || run.State.Request != request || !agent.ValidID(run.State.RunID) {
		return false, aiworkbench.ErrUnavailable
	}
	// Only continue once the original field has a reviewable result. A phase
	// label alone does not establish a valid candidate for the selected field.
	if run.State.Phase != agent.HumanReviewRequired || run.State.PendingInvocationID != "" {
		return false, nil
	}
	projection, err := aiworkbench.ProjectTask(task, &run, "", time.Now())
	return projection.CanReview, err
}

// ClaimedListingCopyProposal resolves the frozen field from the original
// execution key. A nil result means there is no isolated plan. Once a plan
// exists, a mismatched or unclaimed field is an error, including the anchor.
func (s *Store) ClaimedListingCopyProposal(ctx context.Context, scope aiworkbench.Scope, ref agent.WorkbenchContextRef,
	proposalID, proposalDigest, key string,
) (*aiworkbench.ExecutionProposal, error) {
	if !s.isolatedListingCopy || ref.Absent() {
		return nil, nil
	}
	if ctx == nil || !validScope(scope) || !ref.Valid() || !validKey(proposalID) || !validDigest(proposalDigest) || !validKey(key) {
		return nil, aiworkbench.ErrProposalStale
	}
	row, err := readListingCopyConfirmation(s.db.WithContext(ctx), scope, ref, proposalID, proposalDigest, key)
	if err != nil || row.ID == "" {
		return nil, err
	}
	field := proposal(row)
	return &field, nil
}

func listingCopyConfirmation(tx *gorm.DB, scope aiworkbench.Scope, p proposalRow, key string) (bool, error) {
	row, err := readListingCopyConfirmation(tx, scope, *p.WorkbenchContextRef, p.ID, p.Digest, key)
	return row.ID != "", err
}

func readListingCopyConfirmation(tx *gorm.DB, scope aiworkbench.Scope, ref agent.WorkbenchContextRef,
	proposalID, digest, key string,
) (proposalRow, error) {
	plan, err := readListingCopyPlan(tx, scope, ref.ConversationID, ref.CommandKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return proposalRow{}, nil
	}
	if err != nil {
		return proposalRow{}, err
	}
	for index, field := range plan.Fields {
		if field.ProposalID != proposalID {
			continue
		}
		if field.ProposalDigest != digest || field.ExecutionKey != key {
			return proposalRow{}, aiworkbench.ErrProposalStale
		}
		var claim listingCopyClaimRow
		if err := tx.Where("organization_id=? AND actor_id=? AND command_key=? AND position=? AND is_claim",
			scope.OrganizationID, scope.ActorID, plan.CommandKey, index).Take(&claim).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return proposalRow{}, aiworkbench.ErrProposalStale
			}
			return proposalRow{}, err
		}
		row, err := readListingCopyProposal(tx, plan, field)
		if err != nil {
			return proposalRow{}, err
		}
		if *row.WorkbenchContextRef != ref {
			return proposalRow{}, aiworkbench.ErrProposalStale
		}
		return row, nil
	}
	return proposalRow{}, aiworkbench.ErrProposalStale
}
