// Package agent defines bounded inference contracts. It owns neither Product
// facts, provider execution nor durable business workflows. There is no default
// runtime, HTTP registration, credential or persistence implementation here.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

const MaxStateBytes = 2 << 20
const MaxModelOutputBytes = 64 << 10

var ErrConflict = errors.New("agent run conflict")
var ErrProjectExecutionStopped = errors.New("project execution stopped")
var ErrInvalid = errors.New("invalid agent request")
var ErrUnavailable = errors.New("agent dependency unavailable")
var ErrManualReviewRequired = errors.New("manual review execution mode required")

type StopReason string

const (
	StopSteps                      StopReason = "budget_steps"
	StopModelCalls                 StopReason = "budget_model_calls"
	StopTokens                     StopReason = "budget_tokens"
	StopCost                       StopReason = "budget_cost"
	StopRuntime                    StopReason = "budget_runtime"
	StopUsageUnknown               StopReason = "usage_unknown"
	StopTaskUsageExceeded          StopReason = "task_usage_exceeded"
	StopRepairLimit                StopReason = "repair_limit"
	StopCancelled                  StopReason = "cancelled"
	StopUnauthorized               StopReason = "unauthorized"
	StopMessageGoalLocalOnly       StopReason = "message_goal_local_only"
	StopInvalidOutput              StopReason = "invalid_model_output"
	StopTool                       StopReason = "tool_error"
	StopAudit                      StopReason = "audit_unavailable"
	StopDescriptionInputLimit      StopReason = "description_input_limit"
	StopContentInputLimit          StopReason = "content_input_limit"
	StopDescriptionEvidenceMissing StopReason = "description_evidence_missing"
	StopDependency                 StopReason = "dependency_unavailable"
	StopModelUnknown               StopReason = "model_outcome_unknown"
	StopExecutionOutcomeUnknown    StopReason = "execution_outcome_unknown"
	StopTooLarge                   StopReason = "state_too_large"
)

type Phase string

const (
	Running             Phase = "running"
	Interrupted         Phase = "interrupted"
	HumanReviewRequired Phase = "human_review_required"
	Stopped             Phase = "stopped"
)

type Binding struct {
	MessageGoal                                               MessageGoalRef `json:",omitzero"`
	ContextKind, ContextID                                    string
	ProductKey, CatalogVersion, PublicationID, TargetPlatform string
	Selection                                                 [MaxSelectionProducts]SelectionProductRef `json:",omitzero"`
	StoreDiagnosis                                            StoreDiagnosisRef                         `json:",omitzero"`
	ResearchSelection                                         ResearchSelectionRef                      `json:",omitzero"`
	CandidateRules                                            CandidateRulesRef                         `json:",omitzero"`
	OwnProductIntake                                          OwnProductIntakeRef                       `json:",omitzero"`
}

func (b Binding) Valid() bool {
	if b.ContextKind == MessageGoalContextKind {
		return b.validMessageGoal()
	}
	if b.MessageGoal != (MessageGoalRef{}) {
		return false
	}
	if b.ContextKind == OwnProductIntakeContextKind {
		return b.validOwnProductIntake()
	}
	if b.OwnProductIntake != (OwnProductIntakeRef{}) {
		return false
	}
	if b.ContextKind != CandidateRulesContextKind && b.CandidateRules != (CandidateRulesRef{}) || b.ContextKind != ResearchSelectionContextKind && b.ResearchSelection != (ResearchSelectionRef{}) {
		return false
	}
	if b.ContextKind == CandidateRulesContextKind {
		return b.validCandidateRules()
	}
	if b.ContextKind == ResearchSelectionContextKind {
		return b.validResearchSelection()
	}

	if b.ContextKind == StoreDiagnosisContextKind {
		return b.validStoreDiagnosis()
	}
	if b.StoreDiagnosis != (StoreDiagnosisRef{}) {
		return false
	}
	if b.ContextKind == SelectionContextKind {
		return b.validSelection()
	}
	if b.Selection != ([MaxSelectionProducts]SelectionProductRef{}) {
		return false
	}
	for _, s := range []string{b.ContextKind, b.ContextID, b.ProductKey, b.PublicationID, b.TargetPlatform} {
		if !ValidID(s) {
			return false
		}
	}
	v, err := strconv.ParseUint(b.CatalogVersion, 10, 63)
	return err == nil && v > 0 && strconv.FormatUint(v, 10) == b.CatalogVersion
}

func ValidID(s string) bool {
	return s != "" && len(s) <= 128 && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Scope comes from the current authorizer, never model or browser payload.
type Scope struct{ OrganizationID, ActorID string }

// RuntimeVersion is frozen with the execution request. An absent version
// always selects the original runtime, including for tasks without a run.
type RuntimeVersion string

const (
	RuntimeADKV1              RuntimeVersion = "eino-adk-v1"
	RuntimeADKV2              RuntimeVersion = "eino-adk-v2"
	RuntimeADKNativeTitleV1   RuntimeVersion = "eino-adk-native-title-v1"
	RuntimeADKNativeContentV1 RuntimeVersion = "eino-adk-native-content-v1"
	RuntimeADKFixedReadV1     RuntimeVersion = "eino-adk-fixed-read-v1"
	RuntimeADKFixedReadV2     RuntimeVersion = "eino-adk-fixed-read-v2"
)

// UsesNativeContentADK includes the original durable title runtime.
func (v RuntimeVersion) UsesNativeContentADK() bool {
	return v == RuntimeADKNativeContentV1 || v == RuntimeADKNativeTitleV1
}

// UsesFixedReadADK selects the shared fixed pre-read, single-decision runtime.
func (v RuntimeVersion) UsesFixedReadADK() bool {
	return v == RuntimeADKFixedReadV1 || v == RuntimeADKFixedReadV2
}

type Request struct {
	BudgetVersion                string                          `json:",omitempty"`
	EstimatedTextApproval        string                          `json:",omitempty"`
	RuntimeVersion               RuntimeVersion                  `json:",omitzero"`
	ScriptDescriptor             ScriptDescriptor                `json:",omitzero"`
	ScheduledSource              ScheduledSourceRef              `json:",omitzero"`
	WorkbenchContextRef          WorkbenchContextRef             `json:",omitzero"`
	ManualReviewOnly             bool                            `json:",omitempty"`
	SkillVersionRef              SkillVersionRef                 `json:",omitzero"`
	ContentSelection             reviewproposal.ContentSelection `json:",omitzero"`
	ModeSnapshotRef              ModeSnapshotRef                 `json:",omitzero"`
	ConfigurationSnapshotRef     ConfigurationSnapshotRef        `json:",omitzero"`
	ContextSnapshotRef           ContextSnapshotRef              `json:",omitzero"`
	Key                          string
	Binding                      Binding
	GoalSummary                  string
	PolicyVersion, PromptVersion string
	Limits                       Limits
}

func (r Request) ValidContentSelection() bool {
	if !r.ScheduledSource.Absent() && (!r.ScheduledSource.Valid() || !r.ManualReviewOnly || r.ScheduledSource.OccurrenceID != r.Key) {
		return false
	}
	if r.ManualReviewOnly && r.PolicyVersion != reviewproposal.ContentPolicyVersion {
		return false
	}
	if r.PolicyVersion == reviewproposal.ContentPolicyVersion {
		return r.ContentSelection.Valid()
	}
	return r.ContentSelection.Absent()
}

// The caller can narrow automation, never replace the frozen permission mode.
func (r Request) AllowsManualReviewMode(mode ExecutionMode) bool {
	return !r.ManualReviewOnly || r.ValidContentSelection() && (mode == ModeDefault || mode == ModeReadOnly && r.ScheduledSource.Valid())
}

// Direct Product Agent requests have no Chat goal. Confirmed Chat requests
// carry one bounded, immutable objective as data for the title model.
func ValidGoalSummary(value string) bool {
	return len(value) <= 512 && utf8.ValidString(value) && strings.TrimSpace(value) == value
}

// Authorizer freshly resolves current identity/grants AND validates the exact
// owner-qualified binding. A cached principal alone cannot satisfy this port.
type Authorizer interface {
	Authorize(context.Context, Binding) (Scope, error)
}

type Quote struct {
	UsageOnly           bool `json:",omitempty"`
	EstimatedSettlement bool `json:",omitempty"`
	Tokens, CostMicros  int64
	Currency            string
	Known               bool
	// Frozen read-only point ceiling used by the adapter for this quote.
	BudgetMicropoints int64 `json:",omitempty"`
	// Reference binds trusted route, scope, input and pricing; the runtime
	// carries it unchanged. It contains no credentials or prompt content.
	Reference string
}
type ObservedUsage struct {
	UsageOnly          bool `json:",omitempty"`
	Tokens, CostMicros int64
	Currency           string
	Known              bool
}
type Action struct {
	ObservationInput *ObservationInput `json:",omitempty"`
	// Untrusted model IDs; the governed adapter validates and removes these
	// before handing validated ContextCitationRefs to the runtime.
	ContextCitationIDs []string `json:",omitempty"`
	// Kind is tool, propose or interrupt. No arbitrary next-node name is accepted.
	Kind      string
	Tool      commercetool.ToolRef
	Candidate reviewproposal.Candidate
	// DomainProposal is a bounded suggestion for the consumer selected by the
	// trusted runtime configuration. It is mutually exclusive with Candidate.
	DomainProposal *DomainProposal `json:",omitempty"`
	Unresolved     []string
	Confidence     []FieldConfidence
}

// DomainProposal transports domain-owned suggestions, never durable business
// facts. Only the configured domain validator interprets the strict payload.
type DomainProposal struct {
	Kind    string
	Payload json.RawMessage
}

// FieldConfidence is model-reported, never an approval or truth score. Missing
// confidence remains Known=false; domain quality is not substituted for it.
type FieldConfidence struct {
	Field string
	Value float64
	Known bool
}
type ModelResult struct {
	ContextCitationRefs []ContextCitationRef `json:",omitempty"`
	Action              Action
	InvocationID        string
	Usage               ObservedUsage
}

// ErrDescriptionInputLimit is returned during quotation before any model
// invocation or reservation when complete short-description evidence exceeds the bound.
var ErrDescriptionInputLimit = errors.New("short description input exceeds its budget")

var ErrContentInputLimit = errors.New("product content input exceeds its budget")

var ErrContentQuoteLimit = errors.New("product content quote exceeds its run budget")

// ErrModelNotDispatched is returned only by the governed adapter after it has
// confirmed no provider send and resolved any reservation owned by this call.
// The matching result must carry known zero usage. Unconfirmed claims or
// terminal writes/releases must not return this error.
var ErrModelNotDispatched = errors.New("model was not dispatched; reservation resolved")

// ErrTaskBudgetExceeded identifies the original task or payer's refusal to
// reserve this round. It alone is not proof that a supplier was never called.
var ErrTaskBudgetExceeded = errors.New("insufficient task or payer budget for model round")

// ErrTaskUsageExceeded is allowed only from a qualified task adapter that has
// recorded trustworthy actual usage. No action from that round may execute.
var ErrTaskUsageExceeded = errors.New("known model usage exceeded qualified round bounds")

// ErrModelInvalidOutput means the invocation has a durable terminal record and
// known observed usage, but its model content cannot be admitted as an Action.
// The matching result must carry the exact invocation ID and observed usage.
var ErrModelInvalidOutput = errors.New("model returned invalid output with observed usage")

// ErrModelDescriptionEvidenceMissing carries a settled short-description
// result that identified missing evidence. The run stops and cannot resume.
var ErrModelDescriptionEvidenceMissing = errors.New("model found insufficient evidence for short description")

// GoalTool is a public choice, not the owner's request schema. A model can
// request a tool using the original binding or local references; the gateway
// constructs the private domain arguments. No permission is conveyed here.
type GoalTool struct {
	Ref         commercetool.ToolRef `json:"ref"`
	Description string               `json:"description"`
}

type ModelInput struct {
	GoalObservationRefs                        map[string][]string             `json:"goalObservationRefs,omitempty"`
	GoalTools                                  []GoalTool                      `json:"goalTools,omitempty"`
	WorkbenchContextRef                        WorkbenchContextRef             `json:",omitzero"`
	SkillVersionRef                            SkillVersionRef                 `json:",omitzero"`
	ContentSelection                           reviewproposal.ContentSelection `json:",omitzero"`
	ModeSnapshotRef                            ModeSnapshotRef                 `json:",omitzero"`
	ConfigurationSnapshotRef                   ConfigurationSnapshotRef        `json:",omitzero"`
	ContextSnapshotRef                         ContextSnapshotRef              `json:",omitzero"`
	Binding                                    Binding
	GoalSummary                                string
	PolicyVersion, PromptVersion, InvocationID string
	History                                    []Observation
	Validation                                 *Validation
	UpperBound                                 Quote
	UsageBeforeDecision                        Usage `json:"-"`
	UserFeedback                               string
	AgentRunID, AgentID, AgentVersion, TraceID string
}

// ModelInput projects the same complete state for execution and pre-claim input
// validation. The caller owns isolation/cloning and all authorization.
func (s State) ModelInput(definition commercetool.AgentDefinition) ModelInput {
	return ModelInput{
		WorkbenchContextRef:      s.Request.WorkbenchContextRef,
		SkillVersionRef:          s.Request.SkillVersionRef,
		ContentSelection:         s.Request.ContentSelection,
		ModeSnapshotRef:          s.Request.ModeSnapshotRef,
		ConfigurationSnapshotRef: s.Request.ConfigurationSnapshotRef,
		ContextSnapshotRef:       s.Request.ContextSnapshotRef, Binding: s.Request.Binding,
		GoalSummary:   s.Request.GoalSummary,
		PolicyVersion: s.Request.PolicyVersion, PromptVersion: s.Request.PromptVersion,
		History: s.History, Validation: s.Validation, UserFeedback: s.UserFeedback, UsageBeforeDecision: s.Usage,
		AgentRunID: s.RunID, AgentID: definition.ID, AgentVersion: definition.Version, TraceID: s.TraceID,
	}
}

// GovernedModel must enforce its quote, honor the deadline and never silently
// retry/fail over. The real text implementation is a separate #130 dependency.
// It returns authoritative invocation/usage facts, not model-authored counters.
type GovernedModel interface {
	Quote(context.Context, ModelInput) (Quote, error)
	Decide(context.Context, ModelInput) (ModelResult, error)
}

type ToolGateway interface {
	Invoke(context.Context, commercetool.ToolRef, commercetool.CallMetadata, Binding) (commercetool.Result, error)
}

type Validation struct {
	Valid                        bool
	CandidateHash, PolicyVersion string
	Unresolved                   []string
}

// Validator uses current domain rules, without invoking a model or saving facts.
// The runtime supplies exact binding and a cloned durable observation history,
// and hashes the candidate itself. Validators must bind cited evidence to
// successful tool observations actually disclosed to the model.
type Validator interface {
	Validate(context.Context, Request, reviewproposal.Candidate, []Observation) (Validation, error)
}

// DomainValidator is the alternative to Product validation for an explicitly
// registered consumer. The runtime computes the complete proposal hash.
type DomainValidator interface {
	ValidateDomain(context.Context, Request, DomainProposal, []Observation) (Validation, error)
}

func StepCallID(runID string, step int) string { return runID + ":step:" + strconv.Itoa(step) }

type Observation struct {
	ObservationInput     *ObservationInput `json:",omitempty"`
	Step                 int
	Tool                 commercetool.ToolRef
	CallID, InvocationID string
	Output               json.RawMessage `json:",omitempty"`
	AuditStatus          commercetool.AuditStatus
	ObservedUsage        *ObservedUsage
	NotDispatched        bool   `json:",omitempty"`
	ProviderToolCallID   string `json:",omitempty"`
}

// RejectedPayload identifies content that was not admitted to the run. Earlier
// evidence is retained; the payload itself is never silently truncated.
type RejectedPayload struct {
	Kind, CallID, Reason, SHA256 string
	Bytes                        int
}
type State struct {
	ScriptReceipt         *ScriptReceipt       `json:",omitempty"`
	ScriptOriginalTitle   string               `json:",omitempty"`
	ContextCitationRefs   []ContextCitationRef `json:",omitempty"`
	RunID                 string
	Scope                 Scope
	Request               Request
	Fingerprint           string
	Revision              uint64
	Phase                 Phase
	StartedAt, Deadline   time.Time
	Usage                 Usage
	Repairs               int
	History               []Observation
	Candidate             reviewproposal.Candidate
	DomainProposal        *DomainProposal `json:",omitempty"`
	Validation            *Validation
	Unresolved            []string
	StopReason            StopReason
	HumanReviewRequired   bool
	Confidence            []FieldConfidence
	UserFeedback, TraceID string
	PendingInvocationID   string
	RejectedPayload       *RejectedPayload
}
type Record struct {
	State      State
	Checkpoint []byte
}

// Store is a single run/control/checkpoint authority. Claim must atomically
// enforce (scope, context kind/ID, key) uniqueness and fingerprint equality.
// expected=0 starts a run (an existing match is read-only); expected>0 may claim
// exactly that INTERRUPTED revision while its original deadline is live. It
// increments Revision and sets Running.
// Commit atomically CAS-writes state AND opaque checkpoint at claimed Revision.
// Failed/ambiguous writes must not grant execution; Running has no automatic
// recovery/retry here. Only an admitted durable adapter can enable HTTP/workers.
// No in-memory production implementation is provided by this package.
type Store interface {
	Claim(context.Context, Record, uint64) (record Record, acquired bool, err error)
	Commit(context.Context, Record, uint64) (Record, error)
}
