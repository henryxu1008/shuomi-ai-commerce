// Package aiworkbench owns private Chat conversations, planning receipts and
// the business intent handed to the existing Product Agent owner.
package aiworkbench

import (
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

var (
	ErrInvalid                 = errors.New("invalid workbench request")
	ErrNotFound                = errors.New("workbench item not found")
	ErrUnavailable             = errors.New("workbench unavailable")
	ErrIdempotencyConflict     = errors.New("workbench idempotency conflict")
	ErrConversationArchived    = errors.New("conversation archived")
	ErrRevisionMismatch        = errors.New("conversation revision mismatch")
	ErrProposalStale           = errors.New("workbench proposal stale")
	ErrTextSkillUnavailable    = errors.New("workbench text skill unavailable")
	ErrTextSkillInputLimit     = errors.New("workbench text skill input exceeds current model limit")
	ErrTaskOutcomeUnknown      = errors.New("workbench task action outcome unknown")
	ErrScheduleCommandRejected = errors.New("scheduled command durably rejected")
)

type Scope struct {
	OrganizationID string
	ActorID        string
}

// ContentPointsInsufficientError is a confirmation rejection before task creation.
type ContentPointsInsufficientError struct {
	RequiredMicropoints int64
}

func (*ContentPointsInsufficientError) Error() string {
	return "insufficient AI points for the first product content decision"
}

type Conversation struct {
	BusinessScope    *BusinessScope `json:"businessScope,omitempty"`
	ID               string
	Scope            Scope
	Title            string
	Favorite         bool
	Archived         bool
	MetadataRevision uint64
	NextSequence     uint64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type CreateInput struct {
	MemberID          string
	Selection         *ScopeSelection
	ScopeConfirmation string
	Favorite          bool
}

type MetadataChange struct {
	Title    *string
	Favorite *bool
	Archived *bool
}

type MessageAuthor string

const (
	AuthorUser              MessageAuthor = "USER"
	AuthorAssistant         MessageAuthor = "ASSISTANT"
	OwnIntakeMessageKind                  = "OWN_PRODUCT_INTAKE"
	OwnIntakeMessageContent               = "添加自有商品"
)

type Message struct {
	ID               string
	ConversationID   string
	Sequence         uint64
	Author           MessageAuthor
	Content          string
	Kind             string `json:"kind,omitempty"`
	StoreQueryStatus string `json:"storeQueryStatus,omitempty"`
	TurnKey          string `json:"turnKey,omitempty"`
	TextSkillVersion uint64 `json:"textSkillVersion,omitempty"`
	ImageCount       int    `json:"imageCount,omitempty"`
	CreatedAt        time.Time

	// IntakeMessagesBefore is populated only by the model-history reader.
	IntakeMessagesBefore uint64 `json:"-"`
}

// HistorySequence counts business messages while retaining the original message Sequence.
func (m Message) HistorySequence() uint64 {
	if m.IntakeMessagesBefore >= m.Sequence {
		return 0
	}
	return m.Sequence - m.IntakeMessagesBefore
}

const (
	OriginalPlainReplyVersion = "chat-plain-reply-v1"
	PlainReplyVersion         = "chat-plain-reply-v2"
	PlainReplyPairs           = aicapability.PlainReplyHistoryLimit
)

type MessageInput struct {
	CommerceGoalApproval          string `json:"commerceGoalApproval,omitempty"`
	CommerceGoalRouteRevision     string `json:"commerceGoalRouteRevision,omitempty"`
	ListingGoalMessageID          string `json:"listingGoalMessageId,omitempty"`
	CompleteMissing               bool   `json:",omitempty"`
	PlainReply                    string `json:",omitempty"`
	BudgetVersion                 string `json:",omitempty"`
	PrepareProductContent         bool   `json:",omitempty"`
	RevisionTaskID                string `json:",omitempty"`
	RequestedSellingPointPosition *int   `json:",omitempty"`
	RequestedSellingPointsCount   *int   `json:",omitempty"`

	RecentProductHistory    *ProductHistoryRange `json:",omitempty"`
	UseRecentProjectHistory bool                 `json:",omitempty"`
	ShortDescriptionPilot   bool                 `json:",omitempty"`
	ChatImages              []ChatImage          `json:",omitempty"`
	TextSkill               *TextSkillSelection  `json:",omitempty"`
	TaskSelection           *TaskSelection       `json:",omitempty"`
	StoreChoice             *StoreChoiceInput    `json:",omitempty"`
	Content                 string
	OperationID             string
	TargetPlatform          string
	TemplateID              string
	TemplateRevision        string
	KnowledgeBaseID         string
}

// WorkScope is the exact server-authorized selection frozen with a planning
// command. It contains no mutable provider or model-selected execution facts.
type WorkScope struct {
	CommerceGoalApproval          string              `json:"commerce_goal_approval,omitempty"`
	CommerceGoalRouteRevision     string              `json:"commerce_goal_route_revision,omitempty"`
	ListingGoalMessageID          string              `json:"listing_goal_message_id,omitempty"`
	PlainReply                    string              `json:"plain_reply,omitempty"`
	DirectContentVersion          string              `json:"direct_content_version,omitempty"`
	RevisionTaskID                string              `json:"revision_task_id,omitempty"`
	RequestedSellingPointPosition int                 `json:"requested_selling_point_position,omitempty"`
	RequestedSellingPointsCount   int                 `json:"requested_selling_points_count,omitempty"`
	ProductTaskContext            bool                `json:"product_task_context,omitempty"`
	HistoryStartSequence          uint64              `json:"history_start_sequence,omitempty"`
	ShortDescriptionPilot         bool                `json:"short_description_pilot,omitempty"`
	ChatImages                    []ChatImage         `json:"chat_images,omitempty"`
	TextSkill                     *TextSkillSelection `json:"text_skill,omitempty"`
	OperationID                   string              `json:"operation_id,omitempty"`
	TargetPlatform                string              `json:"target_platform,omitempty"`
	TaskSelection                 *TaskSelection      `json:"task_selection,omitempty"`
	TemplateID                    string              `json:"template_id,omitempty"`
	TemplateRevision              string              `json:"template_revision,omitempty"`
	KnowledgeBaseID               string              `json:"knowledge_base_id,omitempty"`
	StoreChoice                   *StoreChoiceInput   `json:"store_choice,omitempty"`
}

type TextSkillSelection struct {
	ID      string `json:"id"`
	Version uint64 `json:"version"`
	Digest  string `json:"digest"`
}

type StoreChoiceInput struct {
	Kind              string `json:"kind"`
	StoreID           string `json:"storeId,omitempty"`
	ScopeConfirmation string `json:"scopeConfirmation,omitempty"`
	ConnectionVersion uint64 `json:"connectionVersion,omitempty"`
}

func (c *StoreChoiceInput) Valid() bool {
	if c == nil {
		return true
	}
	if c.Kind == "none" {
		return c.StoreID == "" && c.ScopeConfirmation == "" && c.ConnectionVersion == 0
	}
	return c.Kind == "store" && scopeIdentifier.MatchString(c.StoreID) && len(c.ScopeConfirmation) == 64 && c.ConnectionVersion > 0
}

func (m MessageInput) WorkScope() WorkScope {
	var count, position int
	if m.RequestedSellingPointPosition != nil {
		position = *m.RequestedSellingPointPosition
	}
	if m.RequestedSellingPointsCount != nil {
		count = *m.RequestedSellingPointsCount
	}
	return WorkScope{CommerceGoalApproval: m.CommerceGoalApproval, CommerceGoalRouteRevision: m.CommerceGoalRouteRevision, ListingGoalMessageID: m.ListingGoalMessageID, PlainReply: m.PlainReply, RequestedSellingPointsCount: count, RevisionTaskID: m.RevisionTaskID, RequestedSellingPointPosition: position, ShortDescriptionPilot: m.ShortDescriptionPilot, TextSkill: m.TextSkill, ChatImages: m.ChatImages, OperationID: m.OperationID, TargetPlatform: m.TargetPlatform,
		TaskSelection: m.TaskSelection,
		TemplateID:    m.TemplateID, TemplateRevision: m.TemplateRevision, KnowledgeBaseID: m.KnowledgeBaseID, StoreChoice: m.StoreChoice}
}

type PreparedPlan struct {
	// Only the admitted planning route can request this second, pure step.
	// Direct descriptions never need the conversation's previous turns.
	PrepareOwnDescription PlanPreparer

	// Pure final quote using the selected direct copy history. Product
	// evidence and remaining budget have already been read before the lock.
	QuoteDirectCopy     func([]Message) ([]byte, error)
	NativeSellingPoints bool

	DirectContent        *PlanTerminal
	ProductTaskContext   bool
	HistoryStartSequence uint64
	FrozenScope          *FrozenScope
	MemberID             string
	InputHash            string
	ModelProfile         []byte
	Deadline             time.Time
	Unavailable          bool
}

// PlanPreparer is a pure calculation over the exact sequence prefix selected
// under the Conversation row lock. It must not perform external owner I/O.
type PlanPreparer func(history []Message, invocationID string) (PreparedPlan, error)

type PlanningState string

const (
	PlanningReadyToDispatch      PlanningState = "READY_TO_DISPATCH"
	PlanningComplete             PlanningState = "COMPLETE"
	PlanningFailedBeforeDispatch PlanningState = "FAILED_BEFORE_DISPATCH"
	PlanningInvalidOutput        PlanningState = "PLANNER_INVALID_OUTPUT"
	PlanningUnknown              PlanningState = "PLANNER_UNKNOWN"
)

type PlanMode string

const (
	PlanClarify PlanMode = "CLARIFY"
	PlanReady   PlanMode = "READY"
)

type PlanningCommand struct {
	FrozenScope         *FrozenScope
	ScopeDigest         string
	Scope               Scope
	IdempotencyKey      string
	Operation           string
	ConversationID      string
	RequestFingerprint  string
	UserMessageID       string
	SourceSequence      uint64
	PlannerInvocationID string
	MemberID            string
	InputHash           string
	WorkScope           WorkScope
	ModelProfile        []byte
	StartedAt           time.Time
	Deadline            time.Time
	State               PlanningState
	AssistantMessageID  string
	ProposalID          string
	TerminalDigest      string
	Mode                PlanMode
	CommittedAt         *time.Time
}

// PlainRevisionHints is the complete, bounded set of non-executing
// suggestions that can be recovered from an ordinary terminal digest.
func PlainRevisionHints() []string {
	return []string{"title", "description", "sellingPoints", "clarify", "point-1", "point-2", "point-3", "point-4", "point-5", "point-6", "point-7", "point-8", "point-9", "point-10", "continue", "previous", "previous-title", "previous-description", "previous-sellingPoints", "previous-point-1", "previous-point-2", "previous-point-3", "previous-point-4", "previous-point-5", "previous-point-6", "previous-point-7", "previous-point-8", "previous-point-9", "previous-point-10"}
}

type PlanTerminal struct {
	// Set only by the completing shared Chat run, never by the model or client.
	DirectReplyBinding string `json:",omitempty"`
	CommerceGoalRef    bool   `json:",omitempty"`
	RevisionHint       string `json:",omitempty"`
	ListingSuggested   bool   `json:",omitempty"`
	AssistantText      string
	Mode               PlanMode
	GoalSummary        string
	Proposal           *ExecutionProposal
}

// ExecutionProposal is immutable business intent for one Product title
// suggestion. The planning model supplies only GoalSummary; all remaining
// facts come from freshly authorized Product, AgentConfig and Knowledge owners.
type ExecutionProposal struct {
	WorkbenchContextRef        agent.WorkbenchContextRef `json:",omitzero"`
	ContextKind                string
	ContentSelection           reviewproposal.ContentSelection
	ExecutionLimits            agent.Limits
	ID                         string
	Digest                     string
	Scope                      Scope
	ConversationID             string
	SourceUserMessageID        string
	AssistantMessageID         string
	SourceSequence             uint64
	Kind                       string
	GoalSummary                string
	OperationID                string
	ProductKey                 string
	CatalogVersion             string
	PublicationID              string
	TargetPlatform             string
	AgentID                    string
	AgentVersion               string
	ObservedAgentRevision      string
	ObservedModeRevision       string
	ObservedActivationEpoch    string
	TemplateID                 string
	TemplateRevision           string
	KnowledgeBaseID            string
	KnowledgeRevisionSetDigest string
	ExecutionModelProfile      []byte
	CreatedAt                  time.Time
}

// BusinessTask is the durable confirmed intent and exact Agent handoff. Its
// visible state is projected from Agent and Review owners, not stored here.
type BusinessTask struct {
	ScheduledOccurrenceID    string
	WorkbenchContextRef      agent.WorkbenchContextRef
	ID                       string
	Scope                    Scope
	ConversationID           string
	SourceMessageID          string
	ProposalID               string
	ProposalDigest           string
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
	ConfigurationSnapshotRef agent.ConfigurationSnapshotRef
	ContextSnapshotRef       agent.ContextSnapshotRef
	ExecutionRequestDigest   string
	ExecutionRequest         []byte
	CreatedAt                time.Time
}

type PreparedTask struct {
	ProposalDigest           string
	ConfigurationSnapshotRef agent.ConfigurationSnapshotRef
	ContextSnapshotRef       agent.ContextSnapshotRef
	ExecutionRequest         []byte
}

type TaskActionKind string

const (
	TaskActionStart  TaskActionKind = "start"
	TaskActionResume TaskActionKind = "resume"
	TaskActionReview TaskActionKind = "review"
)

type TaskActionState string

const (
	TaskActionClaimed  TaskActionState = "CLAIMED"
	TaskActionComplete TaskActionState = "COMPLETE"
	TaskActionFailed   TaskActionState = "FAILED"
	TaskActionUnknown  TaskActionState = "UNKNOWN"
)

type TaskActionInput struct {
	TaskID, Key string
	Action      TaskActionKind
	Revision    uint64
	Feedback    string
}

type TaskActionReceipt struct {
	Scope       Scope
	TaskID, Key string
	Action      TaskActionKind
	Revision    uint64
	Fingerprint string
	State       TaskActionState
	ErrorCode   string
	CreatedAt   time.Time
	FinishedAt  *time.Time
}
