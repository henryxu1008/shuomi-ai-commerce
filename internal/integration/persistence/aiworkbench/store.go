package aiworkbenchpersistence

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	sigjson "sigs.k8s.io/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

//go:embed schema.sql project_steps.sql message_listing.sql own_intake.sql own_draft.sql
var schemaFiles embed.FS

const (
	createOperation  = "conversation_create"
	messageOperation = "chat_message_plan"
)

type Store struct {
	prepareGoalGap      func(context.Context, aiworkbench.Scope, string, string, string) error
	prepareProductGap   func(context.Context, aiworkbench.Scope, string, aiworkbench.TaskSelection) ([]ProductGapSource, error)
	db                  *gorm.DB
	isolatedListingCopy bool
}

type conversationRow struct {
	BusinessScope    *aiworkbench.BusinessScope `gorm:"serializer:json;type:jsonb"`
	ID               string
	OrganizationID   string
	OwnerUserID      string
	Title            string
	Favorite         bool
	Lifecycle        string
	MetadataRevision uint64
	NextSequence     uint64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (conversationRow) TableName() string { return "ai_workbench.conversations" }

type metadataAuditRow struct {
	ConversationID   string
	OrganizationID   string
	ActorID          string
	MetadataRevision uint64
	ChangeMask       int
	CreatedAt        time.Time
}

func (metadataAuditRow) TableName() string { return "ai_workbench.metadata_audit" }

type messageRow struct {
	ID               string
	OrganizationID   string
	OwnerUserID      string
	ConversationID   string
	Sequence         uint64
	AuthorKind       string
	Content          string
	Kind             string  `gorm:"column:message_kind;default:TEXT"`
	StoreQueryStatus *string `gorm:"column:store_query_status"`
	TurnKey          *string `gorm:"column:turn_key"`
	CreatedAt        time.Time
}

func (messageRow) TableName() string { return "ai_workbench.messages" }

type commandRow struct {
	FrozenScopeJSON     json.RawMessage `gorm:"column:frozen_scope;type:jsonb"`
	ScopeDigest         *string
	OrganizationID      string
	ActorID             string
	IdempotencyKey      string
	Operation           string
	RequestFingerprint  string
	ConversationID      string
	State               string
	UserMessageID       *string
	SourceSequence      *uint64
	PlannerInvocationID *string
	MemberID            *string
	PlannerInputHash    *string
	WorkScopeJSON       json.RawMessage `gorm:"column:work_scope;type:jsonb"`
	PlannerModelProfile json.RawMessage `gorm:"type:jsonb"`
	PlannerStartedAt    *time.Time
	PlannerDeadline     *time.Time
	RouteCommitDeadline *time.Time      `gorm:"column:route_commit_deadline"`
	RouteResult         *string         `gorm:"column:route_result"`
	TurnInput           json.RawMessage `gorm:"type:jsonb"`
	ToolState           *string
	ToolKey             *string
	AssistantMessageID  *string
	ProposalID          *string
	TerminalDigest      *string
	Mode                *string
	CreatedAt           time.Time
	CommittedAt         *time.Time
}

func (commandRow) TableName() string { return "ai_workbench.commands" }

type proposalRow struct {
	WorkbenchContextRef   *agent.WorkbenchContextRef       `gorm:"serializer:json;type:jsonb" json:",omitempty"`
	ContextKind           *string                          `json:",omitempty"`
	ContentSelection      *reviewproposal.ContentSelection `gorm:"serializer:json;type:jsonb" json:",omitempty"`
	ExecutionLimits       *agent.Limits                    `gorm:"serializer:json;type:jsonb" json:",omitempty"`
	ID                    string
	Digest                string
	OrganizationID        string
	OwnerUserID           string
	ConversationID        string
	SourceUserMessageID   string
	AssistantMessageID    string
	SourceSequence        uint64
	Kind                  string
	GoalSummary           string
	OperationID           string
	ProductKey            string
	CatalogVersion        string
	PublicationID         string
	TargetPlatform        string
	AgentID               string
	AgentVersion          string
	ObservedAgentRevision string
	// Absent historical metadata remains absent in its original digest.
	ObservedModeRevision       string `json:",omitempty"`
	ObservedActivationEpoch    string
	TemplateID                 string
	TemplateRevision           string
	KnowledgeBaseID            string
	KnowledgeRevisionSetDigest string
	ExecutionModelProfile      json.RawMessage `gorm:"type:jsonb"`
	CreatedAt                  time.Time
}

func (proposalRow) TableName() string { return "ai_workbench.execution_proposals" }

func InstallSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return aiworkbench.ErrUnavailable
	}
	sql, err := schemaFiles.ReadFile("schema.sql")
	if err != nil {
		return fmt.Errorf("%w: %v", aiworkbench.ErrUnavailable, err)
	}
	if err := db.Exec(string(sql)).Error; err != nil {
		return err
	}
	if err := installProjectStepTables(db); err != nil {
		return err
	}
	if err := installMessageListingTables(db); err != nil {
		return err
	}
	if err := installMessageListingGoalSelectionTable(db); err != nil {
		return err
	}
	if err := installOwnIntakeTable(db); err != nil {
		return err
	}
	if err := InstallOwnDrafts(db); err != nil {
		return err
	}
	return installImageTaskSchema(db)
}

func New(db *gorm.DB) (*Store, error) {
	if db == nil || db.Dialector.Name() != "postgres" {
		return nil, aiworkbench.ErrUnavailable
	}
	return &Store{db: db}, nil
}

// Startup checks an explicitly installed owner schema. A serving constructor
// never creates or migrates Workbench business tables.
func VerifySchema(ctx context.Context, db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" || ctx == nil {
		return aiworkbench.ErrUnavailable
	}
	var currentRole string
	if err := db.WithContext(ctx).Raw("SELECT current_user").Scan(&currentRole).Error; err != nil || !roleName.MatchString(currentRole) {
		return aiworkbench.ErrUnavailable
	}
	member, err := hasRoleMembership(db.WithContext(ctx), currentRole)
	if err != nil || member {
		return aiworkbench.ErrUnavailable
	}
	unsafe, err := hasCrossOwnerRelationPrivilege(db.WithContext(ctx), currentRole)
	if err != nil || unsafe {
		return aiworkbench.ErrUnavailable
	}
	if err := validateRuntimeRoleIdentity(db.WithContext(ctx), currentRole); err != nil {
		return aiworkbench.ErrUnavailable
	}
	for _, name := range []string{"conversations", "metadata_audit", "messages", "commands", "execution_proposals", "business_tasks", "task_action_receipts", "scheduled_plans", "scheduled_occurrences", "scheduled_plan_commands"} {
		var exists bool
		if err := db.WithContext(ctx).Raw("SELECT to_regclass(?) IS NOT NULL", "ai_workbench."+name).Scan(&exists).Error; err != nil || !exists {
			return aiworkbench.ErrUnavailable
		}
	}
	if err := validateBoundedWorkbenchPrivileges(db.WithContext(ctx), currentRole); err != nil {
		return aiworkbench.ErrUnavailable
	}
	for _, projection := range []struct{ table, columns string }{
		{"messages", "message_kind, store_query_status"},
		{"commands", "route_commit_deadline, route_result"},
		{"business_tasks", "source_kind, scheduled_occurrence_id"},
		{"scheduled_plans", "execution_spec, rule_start_at, registration_state, creation_fingerprint, budget_unit, deleted"},
		{"scheduled_occurrences", "reason, reconciliation_digest"},
		{"scheduled_plan_commands", "outcome"},
	} {
		rows, err := db.WithContext(ctx).Table("ai_workbench." + projection.table).Select(projection.columns).Limit(0).Rows()
		if err != nil {
			return aiworkbench.ErrUnavailable
		}
		_ = rows.Close()
	}
	if err := db.WithContext(ctx).Table("ai_workbench.execution_proposals").Select("observed_mode_revision, context_kind, content_selection, execution_limits").Limit(0).Find(&[]proposalRow{}).Error; err != nil {
		return aiworkbench.ErrUnavailable
	}
	expectedChecks := map[string]string{
		"ai_workbench_proposal_capability": `CHECK ((((kind = 'product.title.optimize'::text) AND (target_platform = ANY (ARRAY['shein'::text, 'temu'::text, 'amazon'::text])) AND (context_kind IS NULL) AND (content_selection IS NULL) AND (execution_limits IS NULL)) OR ((kind = 'product.content.localize'::text) AND (target_platform = 'product'::text) AND (context_kind IS NOT NULL) AND (context_kind = ANY (ARRAY['own_product'::text, 'acquisition'::text])) AND (content_selection IS NOT NULL) AND (jsonb_typeof(content_selection) = 'object'::text) AND (content_selection <> '{}'::jsonb) AND (execution_limits IS NOT NULL) AND (jsonb_typeof(execution_limits) = 'object'::text) AND (execution_limits <> '{}'::jsonb))))`,
		"ai_workbench_task_capability":     imageTaskCapabilityCheck,
	}
	var checks []struct{ Name, Definition string }
	if err := db.WithContext(ctx).Raw(`SELECT c.conname AS name,pg_get_constraintdef(c.oid) AS definition FROM pg_constraint c JOIN pg_namespace n ON n.oid=c.connamespace JOIN pg_class r ON r.oid=c.conrelid WHERE n.nspname='ai_workbench' AND c.contype='c' AND c.convalidated AND ((r.relname='execution_proposals' AND c.conname='ai_workbench_proposal_capability') OR (r.relname='business_tasks' AND c.conname='ai_workbench_task_capability'))`).Scan(&checks).Error; err != nil || len(checks) != 2 {
		return aiworkbench.ErrUnavailable
	}
	for _, check := range checks {
		if check.Name == "ai_workbench_task_capability" {
			if check.Definition == legacyTaskCapabilityCheck {
				continue
			}
			if installed, err := imageTaskSchemaInstalled(db.WithContext(ctx)); err != nil || !installed {
				return aiworkbench.ErrUnavailable
			}
		}
		if expectedChecks[check.Name] != check.Definition {
			return aiworkbench.ErrUnavailable
		}
	}

	if err := verifyScheduledDeletionSchema(ctx, db); err != nil {
		return err
	}
	if err := verifyBusinessScopeSchema(ctx, db); err != nil {
		return err
	}
	return nil
}

func validScope(scope aiworkbench.Scope) bool {
	return validName(scope.OrganizationID) && validName(scope.ActorID)
}
func validName(value string) bool {
	if value == "" || len(value) > 128 || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func validKey(key string) bool {
	parsed, err := uuid.Parse(key)
	return err == nil && parsed.String() == key
}
func digest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
func unavailable(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %v", aiworkbench.ErrUnavailable, err)
}
func missing(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return aiworkbench.ErrNotFound
	}
	return unavailable(err)
}
func conversation(row conversationRow) aiworkbench.Conversation {
	return aiworkbench.Conversation{
		BusinessScope: row.BusinessScope,
		ID:            row.ID,
		Scope:         aiworkbench.Scope{OrganizationID: row.OrganizationID, ActorID: row.OwnerUserID},
		Title:         row.Title, Favorite: row.Favorite, Archived: row.Lifecycle == "ARCHIVED",
		MetadataRevision: row.MetadataRevision, NextSequence: row.NextSequence,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
func command(row commandRow) aiworkbench.PlanningCommand {
	result := aiworkbench.PlanningCommand{
		Scope:          aiworkbench.Scope{OrganizationID: row.OrganizationID, ActorID: row.ActorID},
		IdempotencyKey: row.IdempotencyKey, Operation: row.Operation,
		ConversationID: row.ConversationID, RequestFingerprint: row.RequestFingerprint,
		State: aiworkbench.PlanningState(row.State), ModelProfile: append([]byte(nil), row.PlannerModelProfile...),
		StartedAt: time.Time{}, CommittedAt: row.CommittedAt,
	}
	if len(row.FrozenScopeJSON) != 0 {
		var f aiworkbench.FrozenScope
		violations, err := sigjson.UnmarshalStrict(row.FrozenScopeJSON, &f)
		if err != nil || len(violations) != 0 {
			f = aiworkbench.FrozenScope{}
		}
		result.FrozenScope = &f
	}
	if row.ScopeDigest != nil {
		result.ScopeDigest = *row.ScopeDigest
	}
	if row.UserMessageID != nil {
		result.UserMessageID = *row.UserMessageID
	}
	if row.SourceSequence != nil {
		result.SourceSequence = *row.SourceSequence
	}
	if row.PlannerInvocationID != nil {
		result.PlannerInvocationID = *row.PlannerInvocationID
	}
	if row.MemberID != nil {
		result.MemberID = *row.MemberID
	}
	if row.PlannerInputHash != nil {
		result.InputHash = *row.PlannerInputHash
	}
	if len(row.WorkScopeJSON) != 0 {
		_ = json.Unmarshal(row.WorkScopeJSON, &result.WorkScope)
	}
	if row.PlannerStartedAt != nil {
		result.StartedAt = *row.PlannerStartedAt
	}
	if row.PlannerDeadline != nil {
		result.Deadline = *row.PlannerDeadline
	}
	if row.AssistantMessageID != nil {
		result.AssistantMessageID = *row.AssistantMessageID
	}
	if row.ProposalID != nil {
		result.ProposalID = *row.ProposalID
	}
	if row.TerminalDigest != nil {
		result.TerminalDigest = *row.TerminalDigest
	}
	if row.Mode != nil {
		result.Mode = aiworkbench.PlanMode(*row.Mode)
	}
	return result
}

func proposal(row proposalRow) aiworkbench.ExecutionProposal {
	result := aiworkbench.ExecutionProposal{ID: row.ID, Digest: row.Digest,
		Scope:          aiworkbench.Scope{OrganizationID: row.OrganizationID, ActorID: row.OwnerUserID},
		ConversationID: row.ConversationID, SourceUserMessageID: row.SourceUserMessageID,
		AssistantMessageID: row.AssistantMessageID, SourceSequence: row.SourceSequence,
		Kind: row.Kind, GoalSummary: row.GoalSummary, OperationID: row.OperationID,
		ProductKey: row.ProductKey, CatalogVersion: row.CatalogVersion, PublicationID: row.PublicationID,
		TargetPlatform: row.TargetPlatform, AgentID: row.AgentID, AgentVersion: row.AgentVersion,
		ObservedAgentRevision: row.ObservedAgentRevision, ObservedActivationEpoch: row.ObservedActivationEpoch,
		ObservedModeRevision: row.ObservedModeRevision,
		TemplateID:           row.TemplateID, TemplateRevision: row.TemplateRevision,
		KnowledgeBaseID: row.KnowledgeBaseID, KnowledgeRevisionSetDigest: row.KnowledgeRevisionSetDigest,
		ExecutionModelProfile: append([]byte(nil), row.ExecutionModelProfile...), CreatedAt: row.CreatedAt.UTC()}
	if row.WorkbenchContextRef != nil {
		result.WorkbenchContextRef = *row.WorkbenchContextRef
	}
	if row.ContextKind != nil {
		result.ContextKind = *row.ContextKind
	}
	if row.ContentSelection != nil {
		result.ContentSelection = *row.ContentSelection
	}
	if row.ExecutionLimits != nil {
		result.ExecutionLimits = *row.ExecutionLimits
	}
	return result
}

func proposalDigest(row proposalRow) string {
	row.Digest = ""
	row.CreatedAt = row.CreatedAt.UTC().Truncate(time.Microsecond)
	var profile any
	if json.Unmarshal(row.ExecutionModelProfile, &profile) != nil {
		return ""
	}
	canonical, err := json.Marshal(profile)
	if err != nil {
		return ""
	}
	row.ExecutionModelProfile = canonical
	return digest(row)
}

func validProposal(p *aiworkbench.ExecutionProposal) bool {
	if p == nil {
		return false
	}
	if _, err := agentconfig.ParseModeRevision(p.ObservedModeRevision); err != nil {
		return false
	}
	if p == nil || !p.ValidCapability() || len(p.GoalSummary) == 0 || len(p.GoalSummary) > 512 ||
		!utf8.ValidString(p.GoalSummary) || !validName(p.OperationID) || !validName(p.ProductKey) ||
		!validName(p.CatalogVersion) || !validName(p.PublicationID) ||
		!validName(p.AgentID) || !validName(p.AgentVersion) || !validName(p.ObservedAgentRevision) ||
		!validName(p.ObservedActivationEpoch) ||
		(p.TemplateID == "") != (p.TemplateRevision == "") ||
		(p.KnowledgeBaseID == "") != (p.KnowledgeRevisionSetDigest == "") ||
		!json.Valid(p.ExecutionModelProfile) || len(p.ExecutionModelProfile) > 8192 {
		return false
	}
	for _, optional := range []string{p.TemplateID, p.TemplateRevision, p.KnowledgeBaseID, p.KnowledgeRevisionSetDigest} {
		if optional != "" && !validName(optional) {
			return false
		}
	}
	return true
}

func proposalMatchesSelection(p *aiworkbench.ExecutionProposal, raw json.RawMessage) bool {
	if p == nil || !json.Valid(raw) {
		return false
	}
	var selected aiworkbench.WorkScope
	if json.Unmarshal(raw, &selected) != nil {
		return false
	}
	selectionMatches := p.OperationID == selected.OperationID && p.TargetPlatform == selected.TargetPlatform && selected.TaskSelection == nil && p.Kind == aiworkbench.TitleTaskKind
	if selected.TaskSelection != nil {
		selectionMatches = p.Selection() != nil && *p.Selection() == *selected.TaskSelection && selected.OperationID == "" && selected.TargetPlatform == ""
	}
	return selectionMatches &&
		selected.RequestedSellingPointPosition == p.ContentSelection.SellingPointPosition &&
		(selected.RequestedSellingPointsCount == 0 || p.ContentSelection.SellingPointsCount == selected.RequestedSellingPointsCount) &&
		p.TemplateID == selected.TemplateID && p.TemplateRevision == selected.TemplateRevision &&
		p.KnowledgeBaseID == selected.KnowledgeBaseID
}

func (s *Store) GetProposal(ctx context.Context, scope aiworkbench.Scope, id string) (aiworkbench.ExecutionProposal, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(id) {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrInvalid
	}
	var row proposalRow
	if err := s.db.WithContext(ctx).Where("id = ? AND organization_id = ? AND owner_user_id = ?", id, scope.OrganizationID, scope.ActorID).
		Take(&row).Error; err != nil {
		return aiworkbench.ExecutionProposal{}, missing(err)
	}
	if !validDigest(row.Digest) || proposalDigest(row) != row.Digest {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrUnavailable
	}
	return proposal(row), nil
}
func (s *Store) lockKey(tx *gorm.DB, scope aiworkbench.Scope, key string) error {
	token := "ai-workbench-command:" + scope.OrganizationID + "\x1f" + scope.ActorID + "\x1f" + key
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", token).Error
}
func (s *Store) lookupCommand(tx *gorm.DB, scope aiworkbench.Scope, key string) (commandRow, bool, error) {
	var row commandRow
	err := tx.Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?", scope.OrganizationID, scope.ActorID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return commandRow{}, false, nil
	}
	if err != nil {
		return commandRow{}, false, err
	}
	return row, true, nil
}
func (s *Store) lookupConversation(tx *gorm.DB, scope aiworkbench.Scope, id string, lock bool) (conversationRow, error) {
	var row conversationRow
	query := tx.Where("id = ? AND organization_id = ? AND owner_user_id = ?", id, scope.OrganizationID, scope.ActorID)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.Take(&row).Error
	if err != nil {
		return conversationRow{}, missing(err)
	}
	return row, nil
}

func (s *Store) Create(ctx context.Context, scope aiworkbench.Scope, key string, input aiworkbench.CreateInput) (aiworkbench.Conversation, bool, error) {
	return s.CreateScoped(ctx, scope, key, input, nil, nil)
}

// CreateScoped takes already authorized facts or a preflight error. The exact
// durable receipt wins over either when the same key committed concurrently.
func (s *Store) CreateScoped(ctx context.Context, scope aiworkbench.Scope, key string, input aiworkbench.CreateInput, fixed *aiworkbench.BusinessScope, preflight error) (aiworkbench.Conversation, bool, error) {
	return s.createScoped(ctx, scope, key, input, fixed, preflight, nil)
}

func (s *Store) createScoped(ctx context.Context, scope aiworkbench.Scope, key string, input aiworkbench.CreateInput, fixed *aiworkbench.BusinessScope, preflight error, step *aiworkbench.ProjectStep) (aiworkbench.Conversation, bool, error) {
	if s == nil || s.db == nil {
		return aiworkbench.Conversation{}, false, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(key) {
		return aiworkbench.Conversation{}, false, aiworkbench.ErrInvalid
	}
	fingerprint := createFingerprint(input)
	if step != nil {
		fingerprint = digest(struct {
			Create string
			Step   aiworkbench.ProjectStep
		}{fingerprint, *step})
	}
	var result aiworkbench.Conversation
	var replay bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockKey(tx, scope, key); err != nil {
			return err
		}
		existing, found, err := s.lookupCommand(tx, scope, key)
		if err != nil {
			return err
		}
		if found {
			current, e := s.createdReceipt(tx, scope, existing, fingerprint)
			result, replay = current, true
			return e
		}
		if preflight != nil {
			return &aiworkbench.ConversationNotAcceptedError{Cause: preflight}
		}
		if input.Selection != nil && (fixed == nil || !fixed.Valid()) {
			return aiworkbench.ErrInvalid
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		row := conversationRow{ID: uuid.NewString(), OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID, BusinessScope: fixed,
			Favorite: input.Favorite, Lifecycle: "ACTIVE", MetadataRevision: 1, NextSequence: 1, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if step != nil {
			if err := tx.Exec(`INSERT INTO ai_workbench.project_step_conversations
				(conversation_id, organization_id, owner_user_id, project_id, round_id, step_id, member_id, version)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, row.ID, scope.OrganizationID, scope.ActorID,
				step.ProjectID, step.RoundID, step.StepID, step.MemberID, step.Version).Error; err != nil {
				return err
			}
		}
		receipt := commandRow{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, IdempotencyKey: key,
			Operation: createOperation, RequestFingerprint: fingerprint, ConversationID: row.ID,
			State: string(aiworkbench.PlanningComplete), CreatedAt: now, CommittedAt: &now}
		if input.MemberID != "" {
			receipt.MemberID = &input.MemberID
		}
		if err := tx.Create(&receipt).Error; err != nil {
			return err
		}
		result = conversation(row)
		return nil
	})
	if err != nil {
		if preflight != nil && errors.Is(err, preflight) || errors.Is(err, aiworkbench.ErrInvalid) || errors.Is(err, aiworkbench.ErrIdempotencyConflict) || errors.Is(err, aiworkbench.ErrNotFound) {
			return aiworkbench.Conversation{}, false, err
		}
		return aiworkbench.Conversation{}, false, unavailable(err)
	}
	return result, replay, nil
}

func createFingerprint(input aiworkbench.CreateInput) string {
	return digest(struct {
		Operation         string
		Favorite          bool
		Selection         *aiworkbench.ScopeSelection `json:",omitempty"`
		ScopeConfirmation string                      `json:",omitempty"`
		MemberID          string                      `json:",omitempty"`
	}{createOperation, input.Favorite, input.Selection, input.ScopeConfirmation, input.MemberID})
}

func (s *Store) Get(ctx context.Context, scope aiworkbench.Scope, id string) (aiworkbench.Conversation, error) {
	if s == nil || s.db == nil {
		return aiworkbench.Conversation{}, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(id) {
		return aiworkbench.Conversation{}, aiworkbench.ErrInvalid
	}
	row, err := s.lookupConversation(s.db.WithContext(ctx), scope, id, false)
	if err != nil {
		return aiworkbench.Conversation{}, err
	}
	return conversation(row), nil
}

func (s *Store) SetMetadata(ctx context.Context, scope aiworkbench.Scope, id string, expected uint64, change aiworkbench.MetadataChange) (aiworkbench.Conversation, error) {
	if s == nil || s.db == nil {
		return aiworkbench.Conversation{}, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(id) || expected == 0 || (change.Title == nil && change.Favorite == nil && change.Archived == nil) {
		return aiworkbench.Conversation{}, aiworkbench.ErrInvalid
	}
	if change.Title != nil && (len(*change.Title) > 256 || !utf8.ValidString(*change.Title)) {
		return aiworkbench.Conversation{}, aiworkbench.ErrInvalid
	}
	var result aiworkbench.Conversation
	changeMask := 0
	if change.Title != nil {
		changeMask |= 1
	}
	if change.Favorite != nil {
		changeMask |= 2
	}
	if change.Archived != nil {
		changeMask |= 4
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := s.lookupConversation(tx, scope, id, true)
		if err != nil {
			return err
		}
		if row.MetadataRevision != expected {
			return aiworkbench.ErrRevisionMismatch
		}
		if change.Title != nil {
			row.Title = *change.Title
		}
		if change.Favorite != nil {
			row.Favorite = *change.Favorite
		}
		if change.Archived != nil {
			if *change.Archived {
				row.Lifecycle = "ARCHIVED"
			} else {
				row.Lifecycle = "ACTIVE"
			}
		}
		row.MetadataRevision++
		row.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
		if err := tx.Model(&conversationRow{}).Where("id = ? AND organization_id = ? AND owner_user_id = ?", id, scope.OrganizationID, scope.ActorID).
			Updates(map[string]any{"title": row.Title, "favorite": row.Favorite, "lifecycle": row.Lifecycle,
				"metadata_revision": row.MetadataRevision, "updated_at": row.UpdatedAt}).Error; err != nil {
			return err
		}
		if err := tx.Create(&metadataAuditRow{ConversationID: id, OrganizationID: scope.OrganizationID,
			ActorID: scope.ActorID, MetadataRevision: row.MetadataRevision, ChangeMask: changeMask,
			CreatedAt: row.UpdatedAt}).Error; err != nil {
			return err
		}
		result = conversation(row)
		return nil
	})
	if err != nil {
		if errors.Is(err, aiworkbench.ErrNotFound) || errors.Is(err, aiworkbench.ErrRevisionMismatch) {
			return aiworkbench.Conversation{}, err
		}
		return aiworkbench.Conversation{}, unavailable(err)
	}
	return result, nil
}

func validMessage(input aiworkbench.MessageInput) bool {
	if len(input.Content) == 0 || len(input.Content) > 8192 || !utf8.ValidString(input.Content) {
		return false
	}
	if !input.ValidSelection() {
		return false
	}
	if raw, err := json.Marshal(input.WorkScope()); err != nil || len(raw) > 1024 {
		return false
	}
	if len(input.TemplateID) > 128 || len(input.TemplateRevision) > 128 || len(input.KnowledgeBaseID) > 128 {
		return false
	}
	return true
}
func initialTitle(content string) string {
	value := strings.TrimSpace(content)
	var title strings.Builder
	for _, r := range value {
		if title.Len()+utf8.RuneLen(r) > 120 {
			break
		}
		if r == '\n' || r == '\r' {
			break
		}
		title.WriteRune(r)
	}
	return title.String()
}

func (s *Store) historyPrefix(tx *gorm.DB, scope aiworkbench.Scope, conversationID string, from, through uint64, limit, maximumTextBytes int) ([]aiworkbench.Message, error) {
	var rows []struct {
		Message              messageRow `gorm:"embedded"`
		IntakeMessagesBefore uint64
	}
	// Account for confirmed intake positions without giving the model the card.
	// An unrelated missing message still leaves a hole in the projected sequence.
	if err := tx.Table("ai_workbench.messages AS message").
		Select(`message.*, (SELECT count(*) FROM ai_workbench.messages AS intake
			WHERE intake.organization_id = message.organization_id AND intake.owner_user_id = message.owner_user_id
				AND intake.conversation_id = message.conversation_id AND intake.sequence < message.sequence
				AND intake.message_kind = ?) AS intake_messages_before`, aiworkbench.OwnIntakeMessageKind).
		Where("message.organization_id = ? AND message.owner_user_id = ? AND message.conversation_id = ? AND message.sequence BETWEEN ? AND ? AND message.message_kind <> ?",
			scope.OrganizationID, scope.ActorID, conversationID, from, through, aiworkbench.OwnIntakeMessageKind).
		Order("message.sequence DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	// Bound the actual text sent to the planner. Keep the newest complete
	// messages, including the originating USER message, without truncation.
	selected := make([]aiworkbench.Message, 0, len(rows))
	contentBytes := 0
	for _, entry := range rows {
		row := entry.Message
		if contentBytes+len(row.Content) > maximumTextBytes {
			break
		}
		contentBytes += len(row.Content)
		selected = append(selected, aiworkbench.Message{ID: row.ID, ConversationID: row.ConversationID,
			Sequence: row.Sequence, Author: aiworkbench.MessageAuthor(row.AuthorKind), Content: row.Content, CreatedAt: row.CreatedAt.UTC(),
			IntakeMessagesBefore: entry.IntakeMessagesBefore})
	}
	for left, right := 0, len(selected)-1; left < right; left, right = left+1, right-1 {
		selected[left], selected[right] = selected[right], selected[left]
	}
	return selected, nil
}

func recentHistoryTail(history []aiworkbench.Message, start uint64, allowFirst bool) []aiworkbench.Message {
	index := slices.IndexFunc(history, func(message aiworkbench.Message) bool { return message.Sequence == start })
	if index < 0 || index == 0 && !allowFirst || len(history)-index < 3 {
		return nil
	}
	return history[index:]
}

// Only recorded command/message relations prove that adjacent messages form
// a turn. Concurrent submissions can interleave users and assistants.
func verifyRecentHistoryPairs(tx *gorm.DB, scope aiworkbench.Scope, conversationID string, history []aiworkbench.Message) (bool, error) {
	if len(history) < 3 || len(history)%2 == 0 || history[len(history)-1].Author != aiworkbench.AuthorUser {
		return false, nil
	}
	expected := make(map[string]string, len(history)/2)
	users := make([]string, 0, len(history)/2)
	for i := 0; i < len(history)-1; i += 2 {
		user, assistant := history[i], history[i+1]
		if user.Author != aiworkbench.AuthorUser || assistant.Author != aiworkbench.AuthorAssistant {
			return false, nil
		}
		expected[user.ID] = assistant.ID
		users = append(users, user.ID)
	}
	var pairs []commandRow
	if err := tx.Select("user_message_id", "assistant_message_id").
		Where("organization_id = ? AND actor_id = ? AND conversation_id = ? AND user_message_id IN ? AND state = ?",
			scope.OrganizationID, scope.ActorID, conversationID, users, string(aiworkbench.PlanningComplete)).Find(&pairs).Error; err != nil {
		return false, err
	}
	for _, pair := range pairs {
		if pair.UserMessageID == nil || pair.AssistantMessageID == nil || expected[*pair.UserMessageID] != *pair.AssistantMessageID {
			return false, nil
		}
		delete(expected, *pair.UserMessageID)
	}
	return len(expected) == 0, nil
}

func messageFingerprint(conversationID string, input aiworkbench.MessageInput) string {
	return digest(struct {
		Operation      string
		ConversationID string
		Input          aiworkbench.MessageInput
	}{messageOperation, conversationID, input})
}

// ReplayCommand reads a durable, scoped wire receipt before mutable Product,
// Knowledge, template or model route admission. It never creates a new turn.
func (s *Store) ReplayCommand(ctx context.Context, scope aiworkbench.Scope, conversationID, key string, input aiworkbench.MessageInput) (aiworkbench.PlanningCommand, bool, error) {
	if s == nil || s.db == nil {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(conversationID) || !validKey(key) || !validMessage(input) {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrInvalid
	}
	row, found, err := s.lookupCommand(s.db.WithContext(ctx), scope, key)
	if err != nil {
		return aiworkbench.PlanningCommand{}, false, unavailable(err)
	}
	if !found {
		return aiworkbench.PlanningCommand{}, false, nil
	}
	if row.Operation != messageOperation || row.ConversationID != conversationID || row.RequestFingerprint != messageFingerprint(conversationID, input) {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrIdempotencyConflict
	}
	result, err := checkedMessageCommand(row)
	return result, err == nil, err
}

func (s *Store) AppendUser(ctx context.Context, scope aiworkbench.Scope, conversationID, key string, input aiworkbench.MessageInput, prepare aiworkbench.PlanPreparer) (aiworkbench.PlanningCommand, bool, error) {
	return s.appendUser(ctx, scope, conversationID, key, input, prepare, nil)
}

func (s *Store) appendUser(ctx context.Context, scope aiworkbench.Scope, conversationID, key string, input aiworkbench.MessageInput, prepare aiworkbench.PlanPreparer, listing *listingCopyDraft) (aiworkbench.PlanningCommand, bool, error) {
	if s == nil || s.db == nil {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(conversationID) || !validKey(key) || !validMessage(input) || prepare == nil {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrInvalid
	}
	// The fingerprint is wire identity. A stored receipt is adopted before a
	// new mutable route/profile is consulted.
	fingerprint := messageFingerprint(conversationID, input)
	if listing != nil {
		if !s.isolatedListingCopy || !listing.valid() {
			return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrInvalid
		}
		fingerprint = listing.fingerprint(fingerprint)
	}
	var preparedGaps []ProductGapSource
	var gapErr error
	if input.CompleteMissing {
		if listing != nil {
			return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrInvalid
		}
		if original, replay, err := s.ReplayCommand(ctx, scope, conversationID, key, input); replay || err != nil {
			return original, replay, err
		}
		// No transaction, key or conversation lock is held across Product,
		// Run or Review reads. Recheck the original key below even on refusal:
		// another request may have completed while those owners were consulted.
		if input.ListingGoalMessageID != "" {
			if s.prepareGoalGap == nil {
				gapErr = aiworkbench.ErrUnavailable
			} else {
				gapErr = s.prepareGoalGap(ctx, scope, conversationID, input.ListingGoalMessageID, input.TaskSelection.Subject.ID)
			}
		}
		if gapErr == nil {
			if s.prepareProductGap == nil {
				gapErr = aiworkbench.ErrUnavailable
			} else {
				preparedGaps, gapErr = s.prepareProductGap(ctx, scope, conversationID, *input.TaskSelection)
			}
		}
	}
	var result aiworkbench.PlanningCommand
	var replay bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockKey(tx, scope, key); err != nil {
			return err
		}
		existing, found, err := s.lookupCommand(tx, scope, key)
		if err != nil {
			return err
		}
		if found {
			if existing.Operation != messageOperation || existing.ConversationID != conversationID || existing.RequestFingerprint != fingerprint {
				return aiworkbench.ErrIdempotencyConflict
			}
			result, err = checkedMessageCommand(existing)
			replay = err == nil
			return err
		}
		if gapErr != nil {
			return &aiworkbench.MessageNotAcceptedError{Cause: gapErr}
		}
		row, err := s.lookupConversation(tx, scope, conversationID, true)
		if err != nil {
			return err
		}
		if row.Lifecycle != "ACTIVE" {
			return aiworkbench.ErrConversationArchived
		}
		if input.CompleteMissing {
			if row.BusinessScope == nil || row.BusinessScope.Kind != "general" || row.BusinessScope.TrialQuoteOnly {
				return aiworkbench.ErrInvalid
			}
			if err := s.matchProductGapSources(tx, scope, conversationID, input.TaskSelection.Subject, preparedGaps); err != nil {
				return &aiworkbench.MessageNotAcceptedError{Cause: err}
			}
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		messageID := uuid.NewString()
		message := messageRow{ID: messageID, OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
			ConversationID: conversationID, Sequence: row.NextSequence, AuthorKind: string(aiworkbench.AuthorUser),
			Content: input.Content, CreatedAt: now}
		// The prefix is read after locking this Conversation. A concurrent append
		// cannot change which facts enter this command's immutable model input.
		var history []aiworkbench.Message
		var intakesBefore int64
		if input.PlainReply != "" {
			if row.BusinessScope == nil || row.BusinessScope.Kind != "general" || row.BusinessScope.TrialQuoteOnly {
				return aiworkbench.ErrInvalid
			}
		} else {
			limit, size := 49, 64<<10-len(message.Content)
			if listing == nil && input.OwnDescriptionSelection(row.BusinessScope) {
				// Read enough to verify the previous frozen input plus its
				// reply. The new model request is still limited to 50 / 64 KiB.
				limit, size = 50, (64<<10)+(16<<10)
			}
			history, err = s.historyPrefix(tx, scope, conversationID, 1, row.NextSequence-1, limit, size)
			if err != nil {
				return err
			}
			if err := tx.Model(&messageRow{}).
				Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ? AND sequence < ? AND message_kind = ?",
					scope.OrganizationID, scope.ActorID, conversationID, message.Sequence, aiworkbench.OwnIntakeMessageKind).
				Count(&intakesBefore).Error; err != nil {
				return err
			}
		}
		history = append(history, aiworkbench.Message{ID: message.ID, ConversationID: message.ConversationID,
			Sequence: message.Sequence, Author: aiworkbench.AuthorUser, Content: message.Content, CreatedAt: now,
			IntakeMessagesBefore: uint64(intakesBefore)})
		invocationID := digest(struct {
			OrganizationID string
			ActorID        string
			ConversationID string
			Key            string
			Fingerprint    string
		}{scope.OrganizationID, scope.ActorID, conversationID, key, fingerprint})
		ownTitle := listing == nil && input.PlannedOwnTitle(row.BusinessScope)
		var prepared aiworkbench.PreparedPlan
		if !ownTitle {
			prepared, err = prepare(history, invocationID)
		}
		ownDescription := err == nil && prepared.PrepareOwnDescription != nil
		if ownDescription {
			if listing != nil || !input.OwnDescriptionSelection(row.BusinessScope) {
				return aiworkbench.ErrUnavailable
			}
			prepare = prepared.PrepareOwnDescription
		}
		var fieldMember string
		if ownTitle || ownDescription {
			// Read the creation receipt inside the same transaction that owns
			// this conversation. Do not let a client supply the history start.
			var members []string
			err = tx.Model(&commandRow{}).Where("organization_id=? AND actor_id=? AND conversation_id=? AND operation=?",
				scope.OrganizationID, scope.ActorID, conversationID, createOperation).Limit(2).Pluck("member_id", &members).Error
			if err != nil || len(members) != 1 || !validName(members[0]) {
				return aiworkbench.ErrUnavailable
			}
			fieldMember = members[0]
			if ownDescription && prepared.MemberID != fieldMember {
				return aiworkbench.ErrUnavailable
			}
			history, err = fieldHistoryWindow(tx, scope, conversationID, fieldMember, input.TaskSelection, nil, history, false)
			if err != nil {
				return &aiworkbench.MessageNotAcceptedError{Cause: err}
			}
			prepared, err = prepare(history, invocationID)
		}
		if input.PlainReply != "" && err == nil {
			// The first local quote establishes the admitted member. No I/O in prepare.
			member := prepared.MemberID
			if !validName(member) || prepared.FrozenScope == nil || prepared.FrozenScope.MemberID != member || prepared.FrozenScope.Owner != scope {
				return aiworkbench.ErrInvalid
			}
			prior, readErr := priorPlainHistory(tx, scope, conversationID, member, 1, message.Sequence, prepared.ModelProfile, input.WorkScope())
			if readErr != nil {
				return readErr
			}
			if len(prior) > 0 {
				history = append(prior, history[0])
				prepared, err = prepare(history, invocationID)
			}
			if err == nil && (prepared.MemberID != member || prepared.DirectContent != nil || prepared.ProductTaskContext || prepared.Unavailable || !slices.ContainsFunc(history, func(m aiworkbench.Message) bool {
				return m.Author == aiworkbench.AuthorUser && m.Sequence == prepared.HistoryStartSequence
			})) {
				return aiworkbench.ErrInvalid
			}
		}
		if input.ListingGoalMessageID != "" && err == nil {
			if err := requireUnboundGoal(tx, scope, conversationID, input.ListingGoalMessageID, prepared.MemberID, input.TaskSelection.Subject.ID); err != nil {
				return &aiworkbench.MessageNotAcceptedError{Cause: err}
			}
		}
		start := prepared.HistoryStartSequence
		offered := errors.Is(err, aiworkbench.ErrProjectRecentHistoryAvailable)
		var productOffer *aiworkbench.RecentProductHistoryAvailable
		if (ownTitle || ownDescription) && err == nil && !prepared.Unavailable {
			f := prepared.FrozenScope
			if !prepared.ProductTaskContext || prepared.MemberID != fieldMember || f == nil || prepared.DirectContent != nil ||
				prepared.PrepareOwnDescription != nil {
				return aiworkbench.ErrUnavailable
			}
			selected := history
			if input.RecentProductHistory != nil {
				selected = recentHistoryTail(history, start, false)
			}
			if len(selected) == 0 || start != selected[0].Sequence {
				return aiworkbench.ErrUnavailable
			}
			if f.OwnFieldDigest(input.TaskSelection) != aiworkbench.TitleHistoryDigest(input.TaskSelection, selected) {
				return aiworkbench.ErrUnavailable
			}
		}
		if errors.As(err, &productOffer) || input.RecentProductHistory != nil {
			if err != nil && productOffer == nil {
				return &aiworkbench.MessageNotAcceptedError{Cause: err}
			}
			window := aiworkbench.ProductHistoryRange{Start: start, End: message.Sequence}
			if !prepared.ProductTaskContext || prepared.Unavailable || !window.Valid() ||
				productOffer != nil && (input.RecentProductHistory != nil || productOffer.Range != window) ||
				productOffer == nil && *input.RecentProductHistory != window {
				return &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProposalStale}
			}
			complete, pairErr := verifyRecentHistoryPairs(tx, scope, conversationID, recentHistoryTail(history, start, !ownDescription))
			if pairErr != nil {
				return pairErr
			}
			if !complete {
				return &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProjectRecentHistoryUnavailable}
			}
		} else if !ownTitle && !ownDescription && input.PlainReply == "" && (start != 0 || offered) {
			if start == 0 || offered == input.UseRecentProjectHistory || prepared.Unavailable || err != nil && !offered {
				return &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProjectRecentHistoryUnavailable}
			}
			complete, pairErr := verifyRecentHistoryPairs(tx, scope, conversationID, recentHistoryTail(history, start, false))
			if pairErr != nil {
				return pairErr
			}
			if !complete {
				return &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProjectRecentHistoryUnavailable}
			}
		}
		if err != nil {
			return &aiworkbench.MessageNotAcceptedError{Cause: err}
		}
		direct := prepared.DirectContent != nil
		nativeTitle := direct && input.NativeTitleRequest()
		nativeDescription := direct && !input.WantsDirectContent() && input.NativeDescriptionRequest()
		nativeDirect := nativeTitle || nativeDescription
		if direct != (input.WantsDirectContent() || nativeDirect) || direct && (prepared.FrozenScope == nil || !prepared.ProductTaskContext ||
			prepared.Unavailable || start != 0 || prepared.InputHash != "" ||
			len(prepared.ModelProfile) != 0 || !prepared.Deadline.IsZero()) {
			return aiworkbench.ErrInvalid
		}
		copyHistory := direct && listing == nil && (prepared.NativeSellingPoints || prepared.QuoteDirectCopy != nil)
		if copyHistory {
			p := prepared.DirectContent.Proposal
			if p == nil || p.Scope != scope || p.ConversationID != "" && p.ConversationID != conversationID ||
				row.BusinessScope == nil || !input.WorkScope().DirectCopySelection(*row.BusinessScope) {
				return aiworkbench.ErrInvalid
			}
			target := *p
			target.ConversationID = conversationID
			window, err := directHistory(tx, target, prepared.MemberID, history, false, prepared.NativeSellingPoints)
			if err != nil {
				return &aiworkbench.MessageNotAcceptedError{Cause: err}
			}
			if prepared.QuoteDirectCopy != nil {
				target.ExecutionModelProfile, err = prepared.QuoteDirectCopy(window)
				if err != nil {
					return &aiworkbench.MessageNotAcceptedError{Cause: err}
				}
				terminal := *prepared.DirectContent
				terminal.Proposal = &target
				prepared.DirectContent = &terminal
			}
			start = window[0].Sequence
			f := *prepared.FrozenScope
			f.DirectCopyHistoryV1 = input.WorkScope().DirectCopyDigest(window)
			prepared.FrozenScope = &f
		}
		if nativeTitle {
			if prepared.DirectContent.Proposal == nil ||
				prepared.DirectContent.Proposal.Scope != scope || prepared.DirectContent.Proposal.ConversationID != conversationID {
				return aiworkbench.ErrInvalid
			}
			window, err := directHistory(tx, *prepared.DirectContent.Proposal, prepared.MemberID, history, false, false)
			if err != nil {
				return &aiworkbench.MessageNotAcceptedError{Cause: err}
			}
			start = window[0].Sequence
			f := *prepared.FrozenScope
			f.TitleHistoryDigest = aiworkbench.TitleHistoryDigest(input.TaskSelection, window)
			prepared.FrozenScope = &f
		}
		var scopeHash *string
		var scopeJSON json.RawMessage
		if row.BusinessScope != nil {
			f := prepared.FrozenScope
			if f == nil || f.Validate() != nil || f.Owner != scope || f.ConversationID != row.ID ||
				f.Scope != *row.BusinessScope || f.MemberID != prepared.MemberID || !f.StoreChoice.Matches(input.StoreChoice) {
				return aiworkbench.ErrInvalid
			}
			scopeJSON, err = json.Marshal(f)
			if err != nil {
				return aiworkbench.ErrInvalid
			}
			value := f.Digest()
			scopeHash = &value
		} else if prepared.FrozenScope != nil {
			return aiworkbench.ErrInvalid
		}
		if !validName(prepared.MemberID) ||
			!direct && !prepared.Unavailable && (!validDigest(prepared.InputHash) || !json.Valid(prepared.ModelProfile) || prepared.Deadline.IsZero()) {
			return aiworkbench.ErrInvalid
		}
		if err := tx.Create(&message).Error; err != nil {
			return err
		}
		if row.NextSequence == 1 && row.Title == "" {
			row.Title = initialTitle(input.Content)
		}
		sourceSequence := row.NextSequence
		row.NextSequence++
		row.UpdatedAt = now

		profile := json.RawMessage(append([]byte(nil), prepared.ModelProfile...))
		selected := input.WorkScope()
		selected.HistoryStartSequence = start
		selected.ProductTaskContext = prepared.ProductTaskContext
		if nativeTitle {
			selected.DirectContentVersion = aiworkbench.DirectTitleVersion
		} else if direct {
			selected.DirectContentVersion = aiworkbench.DirectContentVersion
			if !copyHistory {
				selected.HistoryStartSequence = sourceSequence
			}
		}
		workScope, _ := json.Marshal(selected)
		state := string(aiworkbench.PlanningReadyToDispatch)
		var inputHash *string
		var startedAt, deadline *time.Time
		if prepared.Unavailable {
			state = string(aiworkbench.PlanningFailedBeforeDispatch)
			profile = nil
		} else if !direct {
			inputHash = &prepared.InputHash
			startedAt, deadline = &now, &prepared.Deadline
		}
		receipt := commandRow{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, IdempotencyKey: key,
			Operation: messageOperation, RequestFingerprint: fingerprint, ConversationID: conversationID,
			State: state, UserMessageID: &messageID, SourceSequence: &sourceSequence,
			PlannerInvocationID: &invocationID, MemberID: &prepared.MemberID, PlannerInputHash: inputHash,
			WorkScopeJSON: workScope, PlannerModelProfile: profile, FrozenScopeJSON: scopeJSON, ScopeDigest: scopeHash,
			PlannerStartedAt: startedAt, PlannerDeadline: deadline, CreatedAt: now}
		if direct {
			receipt.PlannerInvocationID = nil
			terminal := *prepared.DirectContent
			if terminal.Proposal == nil || terminal.Mode != aiworkbench.PlanReady || !terminal.Proposal.WorkbenchContextRef.Absent() {
				return aiworkbench.ErrInvalid
			}
			proposal := *terminal.Proposal
			proposal.WorkbenchContextRef = command(receipt).ScopeRef()
			if nativeTitle && !proposal.UsesNativeTitleExecution() ||
				nativeDescription && !proposal.UsesNativeDescriptionExecution() ||
				copyHistory && prepared.NativeSellingPoints != proposal.UsesNativeSellingPointsExecution() {
				return aiworkbench.ErrInvalid
			}
			if proposal.UsesNativeContentExecution() && (prepared.FrozenScope.Scope.Kind != "general" ||
				prepared.FrozenScope.Scope.TrialQuoteOnly ||
				prepared.FrozenScope.StoreChoice != nil && prepared.FrozenScope.StoreChoice.Kind != "none") {
				return aiworkbench.ErrInvalid
			}
			terminal.Proposal = &proposal
			if !validPlanTerminal(terminal) {
				return aiworkbench.ErrInvalid
			}
			terminalDigest := digest(terminal)
			if copyHistory {
				terminalDigest = ownFieldTerminalDigest(command(receipt), terminal)
				if !validDigest(terminalDigest) {
					return aiworkbench.ErrInvalid
				}
			}
			if err := writePlanReply(tx, &receipt, row.NextSequence, terminal, terminalDigest, now); err != nil {
				return err
			}
			if !isDirectContentReceipt(receipt) {
				return aiworkbench.ErrInvalid
			}
			row.NextSequence++
		}
		if err := tx.Model(&conversationRow{}).Where("id = ? AND organization_id = ? AND owner_user_id = ?", conversationID, scope.OrganizationID, scope.ActorID).
			Updates(map[string]any{"title": row.Title, "next_sequence": row.NextSequence, "updated_at": row.UpdatedAt}).Error; err != nil {
			return err
		}
		if err := tx.Create(&receipt).Error; err != nil {
			return err
		}
		if listing != nil {
			if err := saveListingCopyPlan(tx, receipt, *listing); err != nil {
				return err
			}
		}
		result = command(receipt)
		return nil
	})
	if err != nil {
		var rejected *aiworkbench.MessageNotAcceptedError
		if errors.As(err, &rejected) || errors.Is(err, aiworkbench.ErrInvalid) || errors.Is(err, aiworkbench.ErrNotFound) ||
			errors.Is(err, aiworkbench.ErrConversationArchived) || errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
			return aiworkbench.PlanningCommand{}, false, err
		}
		return aiworkbench.PlanningCommand{}, false, unavailable(err)
	}
	return result, replay, nil
}

// HistoryForCommand reconstructs only the immutable prefix used at T0. A
// later USER or ASSISTANT message cannot enter a replayed model request.
func (s *Store) HistoryForCommand(ctx context.Context, scope aiworkbench.Scope, key string) ([]aiworkbench.Message, aiworkbench.PlanningCommand, error) {
	command, err := s.GetCommand(ctx, scope, key)
	if err != nil {
		return nil, aiworkbench.PlanningCommand{}, err
	}
	if command.SourceSequence == 0 || command.UserMessageID == "" {
		return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
	}
	var history []aiworkbench.Message
	if command.WorkScope.PlainReply != "" {
		if !command.PlainReplyCommand() {
			return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
		}
		var user messageRow
		err = s.db.WithContext(ctx).Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ? AND id = ? AND sequence = ? AND author_kind = ? AND message_kind = ?", scope.OrganizationID, scope.ActorID, command.ConversationID, command.UserMessageID, command.SourceSequence, aiworkbench.AuthorUser, "TEXT").Take(&user).Error
		if err == nil && command.WorkScope.PlainReply == aiworkbench.PlainReplyVersion {
			history, err = priorPlainHistory(s.db.WithContext(ctx), scope, command.ConversationID, command.MemberID, command.WorkScope.HistoryStartSequence, command.SourceSequence, command.ModelProfile, command.WorkScope)
		}
		history = append(history, aiworkbench.Message{ID: user.ID, ConversationID: user.ConversationID, Sequence: user.Sequence, Author: aiworkbench.AuthorUser, Content: user.Content, CreatedAt: user.CreatedAt})
		if command.WorkScope.PlainReply == aiworkbench.PlainReplyVersion && history[0].Sequence != command.WorkScope.HistoryStartSequence {
			return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
		}
	} else if command.WorkScope.ProductTaskContext {
		history, err = s.productTaskHistory(ctx, command)
	} else {
		history, err = s.historyPrefix(s.db.WithContext(ctx), scope, command.ConversationID, 1, command.SourceSequence, 50, 64<<10)
	}
	if err != nil {
		return nil, aiworkbench.PlanningCommand{}, unavailable(err)
	}
	if command.FrozenScope.HasOwnFieldHistory() {
		if _, err := command.ProductTaskContext(history); err != nil {
			return nil, aiworkbench.PlanningCommand{}, err
		}
		if command.State == aiworkbench.PlanningComplete {
			var reply messageRow
			db := s.db.WithContext(ctx)
			err := db.Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND id=? AND author_kind=? AND message_kind=?",
				scope.OrganizationID, scope.ActorID, command.ConversationID, command.AssistantMessageID, aiworkbench.AuthorAssistant, "TEXT").Take(&reply).Error
			if err != nil {
				return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
			}
			m := aiworkbench.Message{ID: reply.ID, Author: aiworkbench.AuthorAssistant, Sequence: reply.Sequence, Content: reply.Content, CreatedAt: reply.CreatedAt}
			receipts, proposals, err := fieldHistoryReceipts(db, scope, command.ConversationID, []aiworkbench.Message{m})
			if err != nil || receipts[m.ID].IdempotencyKey != command.IdempotencyKey || !validOwnFieldReply(db, command, m, proposals) {
				return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
			}
		}
		if _, err := fieldHistoryWindow(s.db.WithContext(ctx), scope, command.ConversationID, command.MemberID, command.WorkScope.TaskSelection, nil, history, true); err != nil {
			return nil, aiworkbench.PlanningCommand{}, unavailable(err)
		}
	}
	if command.WorkScope.DirectContentVersion == aiworkbench.DirectTitleVersion || command.HasDirectCopyHistory() {
		p, err := s.GetProposal(ctx, scope, command.ProposalID)
		if err != nil || !command.MatchesDirectContentProposal(p) || !command.HasDirectCopyHistory() && !p.UsesNativeTitleExecution() {
			return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
		}
		var reply messageRow
		db := s.db.WithContext(ctx)
		if err := db.Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND id=? AND sequence=? AND author_kind=? AND message_kind=?",
			scope.OrganizationID, scope.ActorID, command.ConversationID, command.AssistantMessageID, command.SourceSequence+1, aiworkbench.AuthorAssistant, "TEXT").Take(&reply).Error; err != nil {
			return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
		}
		if command.HasDirectCopyHistory() && !validDirectCopyReply(command, p, aiworkbench.Message{ID: reply.ID, Author: aiworkbench.AuthorAssistant, Sequence: reply.Sequence, Content: reply.Content}) {
			return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
		}
		if _, err := directHistory(db, p, command.MemberID, history, true, p.UsesNativeSellingPointsExecution()); err != nil {
			return nil, aiworkbench.PlanningCommand{}, unavailable(err)
		}
		if _, err := command.ProductTaskContext(history); err != nil {
			return nil, aiworkbench.PlanningCommand{}, err
		}
	}
	if len(history) == 0 || history[len(history)-1].ID != command.UserMessageID ||
		history[len(history)-1].Sequence != command.SourceSequence ||
		history[len(history)-1].Author != aiworkbench.AuthorUser {
		return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
	}
	if start := command.WorkScope.HistoryStartSequence; start != 0 && command.WorkScope.PlainReply == "" && !command.WorkScope.ProductTaskContext {
		history = recentHistoryTail(history, start, false)
		if len(history) == 0 {
			return nil, aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
		}
	}
	return history, command, nil
}

func (s *Store) productTaskHistory(ctx context.Context, command aiworkbench.PlanningCommand) ([]aiworkbench.Message, error) {
	from := max(1, command.WorkScope.HistoryStartSequence)
	history, err := s.historyPrefix(s.db.WithContext(ctx), command.Scope, command.ConversationID, from, command.SourceSequence, 50, 64<<10)
	if err != nil {
		return nil, err
	}
	if len(history) == 0 {
		return nil, aiworkbench.ErrUnavailable
	}
	start := uint64(1)
	if command.WorkScope.HistoryStartSequence != 0 {
		if history[0].Sequence != from || history[0].HistorySequence() == 0 {
			return nil, aiworkbench.ErrUnavailable
		}
		start = history[0].HistorySequence()
	}
	for i, message := range history {
		if message.HistorySequence() != start+uint64(i) {
			return nil, aiworkbench.ErrUnavailable
		}
	}
	return history, nil
}

func (s *Store) CompletePlan(ctx context.Context, scope aiworkbench.Scope, key string, terminal aiworkbench.PlanTerminal) (aiworkbench.PlanningCommand, bool, error) {
	if s == nil || s.db == nil {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrUnavailable
	}
	if ctx == nil || !validScope(scope) || !validKey(key) || !validPlanTerminal(terminal) {
		return aiworkbench.PlanningCommand{}, false, aiworkbench.ErrInvalid
	}
	terminalDigest := digest(terminal)
	var result aiworkbench.PlanningCommand
	var replay bool
	// The provider may have completed after the HTTP request was canceled or
	// the conversation was archived. Persist that already-dispatched outcome
	// under a short cleanup deadline without granting any new dispatch.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	err := s.db.WithContext(writeCtx).Transaction(func(tx *gorm.DB) error {
		var receipt commandRow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?", scope.OrganizationID, scope.ActorID, key).
			Take(&receipt).Error
		if err != nil {
			return missing(err)
		}
		if receipt.Operation != messageOperation || receipt.PlannerInvocationID == nil || command(receipt).WorkScope.DirectContentVersion != "" {
			return aiworkbench.ErrIdempotencyConflict
		}
		if current := command(receipt); current.FrozenScope.HasOwnFieldHistory() {
			if !current.PlannedOwnField() {
				return aiworkbench.ErrUnavailable
			}
			terminalDigest = ownFieldTerminalDigest(current, terminal)
			if terminalDigest == "" {
				return aiworkbench.ErrInvalid
			}
		}
		if receipt.State == string(aiworkbench.PlanningComplete) {
			if receipt.TerminalDigest == nil || *receipt.TerminalDigest != terminalDigest {
				return aiworkbench.ErrIdempotencyConflict
			}
			result, replay = command(receipt), true
			return nil
		}
		if receipt.State != string(aiworkbench.PlanningReadyToDispatch) {
			return aiworkbench.ErrIdempotencyConflict
		}
		selection := command(receipt).WorkScope
		if terminal.DirectReplyBinding != "" && (terminal.CommerceGoalRef || terminal.DirectReplyBinding != command(receipt).DirectReplyBinding()) {
			return aiworkbench.ErrInvalid
		}
		if terminal.CommerceGoalRef {
			if profile, ok := aiworkbench.DecodeCommerceGoalProfile(command(receipt).ModelProfile); !ok || selection.PlainReply != aiworkbench.PlainReplyVersion || !profile.ValidReferenceContent(terminal.AssistantText) || terminal.RevisionHint != "" || terminal.ListingSuggested {
				return aiworkbench.ErrInvalid
			}
		}
		if terminal.RevisionHint != "" && (selection.PlainReply != aiworkbench.PlainReplyVersion || terminal.ListingSuggested || !slices.Contains(aiworkbench.PlainRevisionHints(), terminal.RevisionHint)) {
			return aiworkbench.ErrInvalid
		}
		if terminal.ListingSuggested && selection.PlainReply != aiworkbench.PlainReplyVersion || selection.PlainReply != "" && (!command(receipt).PlainReplyCommand() || terminal.Mode != aiworkbench.PlanClarify || terminal.Proposal != nil || terminal.GoalSummary != "") ||
			len(selection.ChatImages) != 0 && (terminal.Mode != aiworkbench.PlanClarify || terminal.Proposal != nil) ||
			selection.TextSkill != nil && terminal.Mode != aiworkbench.PlanClarify {
			return aiworkbench.ErrInvalid
		}
		row, err := s.lookupConversation(tx, scope, receipt.ConversationID, true)
		if err != nil {
			return err
		}
		// An in-flight command may terminalize after ARCHIVED. It gains no
		// permission to append another USER message or confirm a proposal.
		now := time.Now().UTC().Truncate(time.Microsecond)
		if err := writePlanReply(tx, &receipt, row.NextSequence, terminal, terminalDigest, now); err != nil {
			return err
		}
		row.NextSequence++
		row.UpdatedAt = now
		if err := tx.Model(&conversationRow{}).Where("id = ? AND organization_id = ? AND owner_user_id = ?", row.ID, scope.OrganizationID, scope.ActorID).
			Updates(map[string]any{"next_sequence": row.NextSequence, "updated_at": row.UpdatedAt}).Error; err != nil {
			return err
		}
		updates := map[string]any{"state": receipt.State, "assistant_message_id": *receipt.AssistantMessageID,
			"terminal_digest": *receipt.TerminalDigest, "mode": *receipt.Mode, "committed_at": *receipt.CommittedAt}
		if receipt.ProposalID != nil {
			updates["proposal_id"] = *receipt.ProposalID
		}
		if err := tx.Model(&commandRow{}).Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?", scope.OrganizationID, scope.ActorID, key).
			Updates(updates).Error; err != nil {
			return err
		}

		result = command(receipt)
		return nil
	})
	if err != nil {
		if errors.Is(err, aiworkbench.ErrNotFound) || errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
			return aiworkbench.PlanningCommand{}, false, err
		}
		return aiworkbench.PlanningCommand{}, false, unavailable(err)
	}
	return result, replay, nil
}

// ChatTextReply identifies an existing no-proposal result by its exact
// assistant message and member. Its content came from no product context.
func (s *Store) ChatTextReply(ctx context.Context, scope aiworkbench.Scope, conversation, assistant, member string) (skill uint64, plain, visible bool) {
	var row commandRow
	err := s.db.WithContext(ctx).Where("organization_id = ? AND actor_id = ? AND conversation_id = ? AND assistant_message_id = ? AND operation = ?", scope.OrganizationID, scope.ActorID, conversation, assistant, messageOperation).
		Where("jsonb_typeof(work_scope->'text_skill') = 'object' OR work_scope->>'plain_reply' IS NOT NULL").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, false, true
	}
	if err != nil || row.MemberID == nil || *row.MemberID != member || row.State != string(aiworkbench.PlanningComplete) || row.Mode == nil || *row.Mode != string(aiworkbench.PlanClarify) || row.ProposalID != nil {
		return 0, false, false
	}
	cmd := command(row)
	if cmd.WorkScope.PlainReply != "" {
		return 0, true, cmd.PlainReplyCommand()
	}
	if cmd.WorkScope.TextSkill == nil {
		return 0, false, false
	}
	return cmd.WorkScope.TextSkill.Version, false, true
}

// FinalizePlanning records a proven no-send or a bounded unresolved outcome.
// The caller must establish the corresponding AI invocation fact (or its
// authoritative absence) before choosing the state. This transaction never
// sends to a provider and never changes an already terminal command.
func (s *Store) FinalizePlanning(ctx context.Context, scope aiworkbench.Scope, key string, state aiworkbench.PlanningState) (aiworkbench.PlanningCommand, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(key) ||
		(state != aiworkbench.PlanningFailedBeforeDispatch && state != aiworkbench.PlanningInvalidOutput && state != aiworkbench.PlanningUnknown) {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrInvalid
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	var result aiworkbench.PlanningCommand
	err := s.db.WithContext(writeCtx).Transaction(func(tx *gorm.DB) error {
		var row commandRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?", scope.OrganizationID, scope.ActorID, key).
			Take(&row).Error; err != nil {
			return missing(err)
		}
		if row.Operation != messageOperation || row.PlannerInvocationID == nil || command(row).WorkScope.DirectContentVersion != "" {
			return aiworkbench.ErrIdempotencyConflict
		}
		if row.State == string(state) || row.State == string(aiworkbench.PlanningComplete) {
			result = command(row)
			return nil
		}
		if row.State != string(aiworkbench.PlanningReadyToDispatch) {
			return aiworkbench.ErrIdempotencyConflict
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		if err := tx.Model(&commandRow{}).Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?",
			scope.OrganizationID, scope.ActorID, key).
			Updates(map[string]any{"state": string(state), "committed_at": now}).Error; err != nil {
			return err
		}
		row.State, row.CommittedAt = string(state), &now
		result = command(row)
		return nil
	})
	if err != nil {
		if errors.Is(err, aiworkbench.ErrNotFound) || errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
			return aiworkbench.PlanningCommand{}, err
		}
		return aiworkbench.PlanningCommand{}, unavailable(err)
	}
	return result, nil
}

func (s *Store) GetCommand(ctx context.Context, scope aiworkbench.Scope, key string) (aiworkbench.PlanningCommand, error) {
	if s == nil || s.db == nil {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(key) {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrInvalid
	}
	row, found, err := s.lookupCommand(s.db.WithContext(ctx), scope, key)
	if err != nil {
		return aiworkbench.PlanningCommand{}, unavailable(err)
	}
	if !found || row.Operation != messageOperation {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrNotFound
	}
	return checkedMessageCommand(row)
}

func (s *Store) ListMessages(ctx context.Context, scope aiworkbench.Scope, conversationID string, limit int) ([]aiworkbench.Message, error) {
	if s == nil || s.db == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(conversationID) || limit < 1 || limit > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	if _, err := s.Get(ctx, scope, conversationID); err != nil {
		return nil, err
	}
	var rows []messageRow
	err := s.db.WithContext(ctx).Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ?", scope.OrganizationID, scope.ActorID, conversationID).
		Order("sequence ASC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, unavailable(err)
	}
	result := make([]aiworkbench.Message, 0, len(rows))
	for _, row := range rows {
		result = append(result, aiworkbench.Message{ID: row.ID, ConversationID: row.ConversationID,
			Sequence: row.Sequence, Author: aiworkbench.MessageAuthor(row.AuthorKind), Content: row.Content, CreatedAt: row.CreatedAt})
	}
	return result, nil
}
