package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

type taskRow struct {
	ID                       string
	OrganizationID           string
	OwnerUserID              string
	SourceKind               string `gorm:"default:CHAT_PROPOSAL"`
	ScheduledOccurrenceID    *string
	ConversationID           string `gorm:"default:null"`
	SourceMessageID          string `gorm:"default:null"`
	ProposalID               string `gorm:"default:null"`
	ProposalDigest           string `gorm:"default:null"`
	ConfirmationFingerprint  string
	Kind                     string
	Title                    string
	GoalSummary              string
	OperationID              string
	ProductKey               string
	TargetPlatform           string
	AgentID                  string
	AgentVersion             string
	ExecutionRequestKey      string
	ConfigurationSnapshotRef json.RawMessage `gorm:"type:jsonb"`
	ContextSnapshotRef       json.RawMessage `gorm:"type:jsonb"`
	ExecutionRequestDigest   string
	ExecutionRequest         json.RawMessage `gorm:"type:jsonb"`
	CreatedAt                time.Time
}

func (taskRow) TableName() string { return "ai_workbench.business_tasks" }

func canonicalRequest(raw []byte) ([]byte, agent.Request, error) {
	var request agent.Request
	if json.Unmarshal(raw, &request) != nil {
		return nil, agent.Request{}, aiworkbench.ErrUnavailable
	}
	canonical, err := json.Marshal(request)
	if err != nil {
		return nil, agent.Request{}, aiworkbench.ErrUnavailable
	}
	return canonical, request, nil
}

func task(row taskRow) (aiworkbench.BusinessTask, error) {
	return decodeTask(row, false)
}

func recordedTask(row taskRow) (aiworkbench.BusinessTask, error) {
	return decodeTask(row, true)
}

func decodeTask(row taskRow, readingRecordedTask bool) (aiworkbench.BusinessTask, error) {
	if row.SourceKind == imageTaskSourceKind {
		return decodeImageTask(row)
	}
	occurrence := ""
	if row.ScheduledOccurrenceID != nil {
		occurrence = *row.ScheduledOccurrenceID
	}
	if row.SourceKind == "SCHEDULE_OCCURRENCE" {
		if !validKey(occurrence) || row.ConversationID != "" || row.SourceMessageID != "" || row.ProposalID != "" {
			return aiworkbench.BusinessTask{}, aiworkbench.ErrUnavailable
		}
	} else if row.SourceKind != "CHAT_PROPOSAL" || occurrence != "" || !validKey(row.ConversationID) || !validKey(row.SourceMessageID) || !validKey(row.ProposalID) {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrUnavailable
	}
	var config agent.ConfigurationSnapshotRef
	var contextRef agent.ContextSnapshotRef
	requestJSON, request, err := canonicalRequest(row.ExecutionRequest)
	if row.SourceKind == "SCHEDULE_OCCURRENCE" && (request.ScheduledSource.OccurrenceID != occurrence || !request.ScheduledSource.Valid()) || row.SourceKind == "CHAT_PROPOSAL" && !request.ScheduledSource.Absent() {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrUnavailable
	}
	if err != nil || json.Unmarshal(row.ConfigurationSnapshotRef, &config) != nil ||
		json.Unmarshal(row.ContextSnapshotRef, &contextRef) != nil ||
		!config.ValidOrAbsent() || config.Absent() || !contextRef.ValidOrAbsent() ||
		!validDigest(row.ExecutionRequestDigest) || digest(json.RawMessage(requestJSON)) != row.ExecutionRequestDigest ||
		request.ConfigurationSnapshotRef != config || request.ContextSnapshotRef != contextRef ||
		request.GoalSummary != row.GoalSummary || !request.WorkbenchContextRef.ValidOrAbsent() || !taskRequestMatchesRow(row, request, readingRecordedTask) {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrUnavailable
	}
	return aiworkbench.BusinessTask{ID: row.ID, ScheduledOccurrenceID: occurrence, WorkbenchContextRef: request.WorkbenchContextRef,
		Scope:          aiworkbench.Scope{OrganizationID: row.OrganizationID, ActorID: row.OwnerUserID},
		ConversationID: row.ConversationID, SourceMessageID: row.SourceMessageID,
		ProposalID: row.ProposalID, ProposalDigest: row.ProposalDigest,
		ConfirmationFingerprint: row.ConfirmationFingerprint, Kind: row.Kind,
		Title: row.Title, GoalSummary: row.GoalSummary, OperationID: row.OperationID,
		ProductKey: row.ProductKey, TargetPlatform: row.TargetPlatform,
		AgentID: row.AgentID, AgentVersion: row.AgentVersion, ExecutionRequestKey: row.ExecutionRequestKey,
		ConfigurationSnapshotRef: config, ContextSnapshotRef: contextRef,
		ExecutionRequestDigest: row.ExecutionRequestDigest,
		ExecutionRequest:       requestJSON, CreatedAt: row.CreatedAt.UTC()}, nil
}

func confirmFingerprint(conversationID, proposalID, key string) string {
	return digest(struct{ ConversationID, ProposalID, Key string }{conversationID, proposalID, key})
}

func (s *Store) lockTaskKey(tx *gorm.DB, scope aiworkbench.Scope, key string) error {
	token := "ai-workbench-task:" + scope.OrganizationID + "\x1f" + scope.ActorID + "\x1f" + key
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", token).Error
}

func (s *Store) lookupTaskKey(tx *gorm.DB, scope aiworkbench.Scope, key, fingerprint string) (aiworkbench.BusinessTask, bool, error) {
	var row taskRow
	err := tx.Where("organization_id = ? AND owner_user_id = ? AND execution_request_key = ?",
		scope.OrganizationID, scope.ActorID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return aiworkbench.BusinessTask{}, false, nil
	}
	if err != nil {
		return aiworkbench.BusinessTask{}, false, err
	}
	if row.ConfirmationFingerprint != fingerprint {
		return aiworkbench.BusinessTask{}, true, aiworkbench.ErrIdempotencyConflict
	}
	result, err := task(row)
	return result, true, err
}

func validatePreparedTask(p aiworkbench.PreparedTask, proposal proposalRow, key string) (json.RawMessage, agent.Request, error) {
	if !validDigest(p.ProposalDigest) || p.ProposalDigest != proposal.Digest ||
		!p.ConfigurationSnapshotRef.ValidOrAbsent() || p.ConfigurationSnapshotRef.Absent() ||
		!p.ContextSnapshotRef.ValidOrAbsent() || !json.Valid(p.ExecutionRequest) || len(p.ExecutionRequest) > 8192 {
		return nil, agent.Request{}, aiworkbench.ErrInvalid
	}
	canonical, request, err := canonicalRequest(p.ExecutionRequest)
	if err != nil ||
		!request.ScheduledSource.Absent() ||
		!proposalDomainMatchesRequest(proposal, request) || request.WorkbenchContextRef != proposalValueRef(proposal) || request.Key != key || !request.Binding.Valid() || !request.ValidExecutionLimits() ||
		request.GoalSummary != proposal.GoalSummary || !agent.ValidGoalSummary(request.GoalSummary) ||
		request.ConfigurationSnapshotRef != p.ConfigurationSnapshotRef ||
		request.ContextSnapshotRef != p.ContextSnapshotRef ||
		request.Binding.ContextID != proposal.OperationID ||
		request.Binding.ProductKey != proposal.ProductKey ||
		request.Binding.CatalogVersion != proposal.CatalogVersion ||
		request.Binding.PublicationID != proposal.PublicationID ||
		request.Binding.TargetPlatform != proposal.TargetPlatform ||
		!validName(request.PolicyVersion) || !validName(request.PromptVersion) {
		return nil, agent.Request{}, aiworkbench.ErrInvalid
	}
	if len(canonical) > 8192 {
		return nil, agent.Request{}, aiworkbench.ErrInvalid
	}
	return canonical, request, nil
}

// Confirm is the Workbench-local T1 transaction. Its scoped key lock and
// Conversation row lock order it with same-key confirms and later USER append
// or archive. No external owner call occurs under these locks.
func (s *Store) Confirm(ctx context.Context, scope aiworkbench.Scope, conversationID, proposalID, key string, prepared aiworkbench.PreparedTask) (aiworkbench.BusinessTask, bool, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(conversationID) || !validKey(proposalID) || !validKey(key) {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	fingerprint := confirmFingerprint(conversationID, proposalID, key)
	var result aiworkbench.BusinessTask
	var replay bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockTaskKey(tx, scope, key); err != nil {
			return err
		}
		current, found, err := s.lookupTaskKey(tx, scope, key, fingerprint)
		if err != nil {
			return err
		}
		if found {
			result, replay = current, true
			return nil
		}
		conversation, err := s.lookupConversation(tx, scope, conversationID, true)
		if err != nil {
			return err
		}
		if conversation.Lifecycle != "ACTIVE" {
			return aiworkbench.ErrConversationArchived
		}
		// The existing Conversation lock serializes different confirmation
		// keys for the same proposal. A new key is not a new execution intent.
		if _, found, err := s.lookupProposalTask(tx, scope, conversationID, proposalID); err != nil {
			return err
		} else if found {
			return aiworkbench.ErrRevisionMismatch
		}
		var proposalRecord proposalRow
		if err := tx.Where("id = ? AND organization_id = ? AND owner_user_id = ? AND conversation_id = ?",
			proposalID, scope.OrganizationID, scope.ActorID, conversationID).Take(&proposalRecord).Error; err != nil {
			return missing(err)
		}
		if proposalDigest(proposalRecord) != proposalRecord.Digest || !validDigest(proposalRecord.Digest) ||
			proposalRecord.Digest != prepared.ProposalDigest {
			return aiworkbench.ErrRevisionMismatch
		}
		if err := authorizeProjectStepConfirmation(ctx, tx, scope, conversation, proposalRecord, key); err != nil {
			return err
		}
		sourceCurrent, err := isCurrentProposalSource(tx, scope, proposalRecord)
		if err != nil {
			return err
		}
		if !sourceCurrent {
			return aiworkbench.ErrRevisionMismatch
		}
		canonical, request, err := validatePreparedTask(prepared, proposalRecord, key)
		if err != nil {
			return err
		}
		if proposalRecord.WorkbenchContextRef != nil {
			original, found, err := s.lookupCommand(tx, scope, proposalRecord.WorkbenchContextRef.CommandKey)
			if err != nil {
				return err
			}
			command, err := checkedMessageCommand(original)
			if !found || err != nil || command.ScopeRef() != *proposalRecord.WorkbenchContextRef {
				return aiworkbench.ErrProposalStale
			}
			if request.RuntimeVersion.UsesNativeContentADK() &&
				(command.FrozenScope == nil || command.FrozenScope.Scope.Kind != "general" || command.FrozenScope.Scope.TrialQuoteOnly ||
					command.FrozenScope.StoreChoice != nil && command.FrozenScope.StoreChoice.Kind != "none") {
				return aiworkbench.ErrProposalStale
			}
			direct := command.DirectContentAccepted()
			listingCopy := false
			if s.isolatedListingCopy {
				listingCopy, err = listingCopyConfirmation(tx, scope, proposalRecord, key)
				if err != nil {
					return err
				}
			}
			directBudget := aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion)
			if listingCopy {
				if !direct || !request.RuntimeVersion.UsesNativeContentADK() || !request.ManualReviewOnly || directBudget {
					return aiworkbench.ErrProposalStale
				}
			} else if direct && !directBudget && !request.RuntimeVersion.UsesNativeContentADK() || !direct && directBudget ||
				direct && (!command.MatchesDirectContentProposal(proposal(proposalRecord)) || !request.ManualReviewOnly) {
				return aiworkbench.ErrProposalStale
			}
		}
		configJSON, _ := json.Marshal(prepared.ConfigurationSnapshotRef)
		contextJSON, _ := json.Marshal(prepared.ContextSnapshotRef)
		now := time.Now().UTC().Truncate(time.Microsecond)
		row := taskRow{ID: uuid.NewString(), OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
			ConversationID: conversationID, SourceMessageID: proposalRecord.SourceUserMessageID,
			ProposalID: proposalID, ProposalDigest: proposalRecord.Digest, ConfirmationFingerprint: fingerprint,
			Kind: proposalRecord.Kind, Title: initialTitle(proposalRecord.GoalSummary), GoalSummary: proposalRecord.GoalSummary,
			OperationID: proposalRecord.OperationID, ProductKey: proposalRecord.ProductKey, TargetPlatform: proposalRecord.TargetPlatform,
			AgentID: proposalRecord.AgentID, AgentVersion: proposalRecord.AgentVersion, ExecutionRequestKey: key,
			ConfigurationSnapshotRef: configJSON, ContextSnapshotRef: contextJSON,
			ExecutionRequestDigest: digest(json.RawMessage(canonical)), ExecutionRequest: canonical, CreatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		result, err = task(row)
		return err
	})
	if err != nil {
		for _, known := range []error{aiworkbench.ErrInvalid, aiworkbench.ErrNotFound, aiworkbench.ErrIdempotencyConflict,
			aiworkbench.ErrConversationArchived, aiworkbench.ErrRevisionMismatch, aiworkbench.ErrProposalStale, aiworkbench.ErrProjectStepApprovalRequired,
			aiworkbench.ErrProjectStepSealed} {
			if errors.Is(err, known) {
				return aiworkbench.BusinessTask{}, false, err
			}
		}
		return aiworkbench.BusinessTask{}, false, unavailable(err)
	}
	return result, replay, nil
}

func (s *Store) GetTask(ctx context.Context, scope aiworkbench.Scope, id string) (aiworkbench.BusinessTask, error) {
	return s.taskByID(ctx, scope, id, "", task)
}

// ReadTask includes historical tasks that can be viewed under the same scope.
func (s *Store) ReadTask(ctx context.Context, scope aiworkbench.Scope, id string) (aiworkbench.BusinessTask, error) {
	return s.taskByID(ctx, scope, id, "", recordedTask)
}

func (s *Store) ReadImageTask(ctx context.Context, scope aiworkbench.Scope, id string) (aiworkbench.BusinessTask, error) {
	return s.taskByID(ctx, scope, id, aiworkbench.ImageTaskKind, recordedTask)
}

func (s *Store) taskByID(ctx context.Context, scope aiworkbench.Scope, id, kind string, decode func(taskRow) (aiworkbench.BusinessTask, error)) (aiworkbench.BusinessTask, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(id) {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrInvalid
	}
	var row taskRow
	q := s.db.WithContext(ctx).Where("id = ? AND organization_id = ? AND owner_user_id = ?", id, scope.OrganizationID, scope.ActorID)
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if err := q.Take(&row).Error; err != nil {
		return aiworkbench.BusinessTask{}, missing(err)
	}
	return decode(row)
}

func (s *Store) lookupProposalTask(db *gorm.DB, scope aiworkbench.Scope, conversationID, proposalID string) (aiworkbench.BusinessTask, bool, error) {
	var rows []taskRow
	if err := db.Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ? AND proposal_id = ?",
		scope.OrganizationID, scope.ActorID, conversationID, proposalID).Limit(2).Find(&rows).Error; err != nil {
		return aiworkbench.BusinessTask{}, false, unavailable(err)
	}
	if len(rows) == 0 {
		return aiworkbench.BusinessTask{}, false, nil
	}
	if len(rows) != 1 {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrUnavailable
	}
	result, err := task(rows[0])
	return result, true, err
}

// LookupProposalTask reads an existing T1 fact without a browser operation key
// or current execution preflight. It never starts or recreates a task.
func (s *Store) LookupProposalTask(ctx context.Context, scope aiworkbench.Scope, conversationID, proposalID string) (aiworkbench.BusinessTask, bool, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(conversationID) || !validKey(proposalID) {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	return s.lookupProposalTask(s.db.WithContext(ctx), scope, conversationID, proposalID)
}

// LookupTask is the receipt-first read for a confirm replay. The key is
// scoped to the original organization and actor before any mutable Product,
// AgentConfig, Knowledge or provider preflight is consulted.
func (s *Store) LookupTask(ctx context.Context, scope aiworkbench.Scope, conversationID, proposalID, key string) (aiworkbench.BusinessTask, bool, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) ||
		!validKey(conversationID) || !validKey(proposalID) || !validKey(key) {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	result, found, err := s.lookupTaskKey(s.db.WithContext(ctx), scope, key, confirmFingerprint(conversationID, proposalID, key))
	if err != nil {
		if errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
			return aiworkbench.BusinessTask{}, false, err
		}
		return aiworkbench.BusinessTask{}, false, unavailable(err)
	}
	if !found {
		if _, confirmed, lookupErr := s.LookupProposalTask(ctx, scope, conversationID, proposalID); lookupErr != nil {
			return aiworkbench.BusinessTask{}, false, lookupErr
		} else if confirmed {
			conversation, err := s.lookupConversation(s.db.WithContext(ctx), scope, conversationID, false)
			if err != nil {
				return aiworkbench.BusinessTask{}, false, err
			}
			// T1 may have committed between the key and proposal reads. Only
			// reject after checking the exact fingerprint under T1's key lock.
			rejection := aiworkbench.ErrRevisionMismatch
			if conversation.Lifecycle != "ACTIVE" {
				rejection = aiworkbench.ErrConversationArchived
			}
			return s.ReplayOrFail(ctx, scope, conversationID, proposalID, key, rejection)
		}
	}
	return result, found, nil
}

// ReplayOrFail serializes an external-owner preflight rejection with a
// competing T1. Only authoritative absence under the same scoped key lock
// permits the original preflight error to be returned.
func (s *Store) ReplayOrFail(ctx context.Context, scope aiworkbench.Scope, conversationID, proposalID, key string, preflightErr error) (aiworkbench.BusinessTask, bool, error) {
	if s == nil || s.db == nil || ctx == nil || preflightErr == nil || !validScope(scope) ||
		!validKey(conversationID) || !validKey(proposalID) || !validKey(key) {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	fingerprint := confirmFingerprint(conversationID, proposalID, key)
	var result aiworkbench.BusinessTask
	var found bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockTaskKey(tx, scope, key); err != nil {
			return err
		}
		var lookupErr error
		result, found, lookupErr = s.lookupTaskKey(tx, scope, key, fingerprint)
		var points *aiworkbench.ContentPointsInsufficientError
		if lookupErr != nil || found || !errors.As(preflightErr, &points) {
			return lookupErr
		}
		conversation, err := s.lookupConversation(tx, scope, conversationID, true)
		if err != nil {
			return err
		}
		_, alreadyConfirmed, err := s.lookupProposalTask(tx, scope, conversationID, proposalID)
		if err != nil {
			return err
		}
		if alreadyConfirmed || conversation.Lifecycle != "ACTIVE" {
			return aiworkbench.ErrProposalStale
		}
		var proposal proposalRow
		if err := tx.Where("id = ? AND organization_id = ? AND owner_user_id = ? AND conversation_id = ?",
			proposalID, scope.OrganizationID, scope.ActorID, conversationID).Take(&proposal).Error; err != nil {
			return missing(err)
		}
		current, err := isCurrentProposalSource(tx, scope, proposal)
		if err != nil {
			return err
		}
		if !current {
			return aiworkbench.ErrProposalStale
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, aiworkbench.ErrIdempotencyConflict) || errors.Is(err, aiworkbench.ErrProposalStale) {
			return aiworkbench.BusinessTask{}, false, err
		}
		return aiworkbench.BusinessTask{}, false, unavailable(err)
	}
	if found {
		return result, true, nil
	}
	return aiworkbench.BusinessTask{}, false, preflightErr
}

func isCurrentProposalSource(tx *gorm.DB, scope aiworkbench.Scope, proposal proposalRow) (bool, error) {
	var latest messageRow
	if err := tx.Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ? AND author_kind = ? AND message_kind <> ?",
		scope.OrganizationID, scope.ActorID, proposal.ConversationID, string(aiworkbench.AuthorUser), aiworkbench.OwnIntakeMessageKind).
		Order("sequence DESC").Take(&latest).Error; err != nil {
		return false, missing(err)
	}
	return latest.ID == proposal.SourceUserMessageID && latest.Sequence == proposal.SourceSequence, nil
}

func proposalDomainMatchesRequest(row proposalRow, r agent.Request) bool {
	p := proposal(row)
	return p.MatchesRequest(r)
}

func taskRequestMatchesRow(row taskRow, r agent.Request, readingRecordedTask bool) bool {
	if !r.Binding.Valid() || !r.ValidContentSelection() || r.Key != row.ExecutionRequestKey || r.Binding.ContextID != row.OperationID || r.Binding.ProductKey != row.ProductKey || r.Binding.TargetPlatform != row.TargetPlatform {
		return false
	}
	p := aiworkbench.ExecutionProposal{Kind: row.Kind, ConversationID: row.ConversationID, WorkbenchContextRef: r.WorkbenchContextRef, OperationID: row.OperationID, ProductKey: row.ProductKey, CatalogVersion: r.Binding.CatalogVersion, PublicationID: r.Binding.PublicationID, TargetPlatform: row.TargetPlatform, AgentID: row.AgentID, AgentVersion: row.AgentVersion}
	if row.Kind == aiworkbench.ContentTaskKind {
		p.ContextKind = r.Binding.ContextKind
		p.ContentSelection = r.ContentSelection
		p.ExecutionLimits = r.Limits
	}
	return p.MatchesTaskRequest(r, readingRecordedTask)
}
