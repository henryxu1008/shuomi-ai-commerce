// Package einoruntime adapts the bounded Agent contract to Eino ADK.
package einoruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

type Config struct {
	// GoalModelOutput removes server-only resource proofs from the model's
	// view; they remain intact in the owning run for resolution and rereads.
	GoalAuthorizeObservations func(context.Context, agent.Binding, []agent.Observation) error
	LocalGoalRead             *LocalGoalReadPlan
	GoalModelRefs             func(agent.Observation) ([]string, error)
	GoalModelOutput           func(agent.Observation) (json.RawMessage, error)
	ADKSourceTool             commercetool.ToolRef
	BlockDynamicADKTools      func(agent.Request) bool
	Script                    agent.ScriptGateway
	SingleCallReadOnly        bool
	StopOnInvalidCandidate    func(agent.Request) bool
	PreReadTools              []commercetool.ToolRef
	Definition                commercetool.AgentDefinition
	Tools                     []commercetool.Definition
	Model                     agent.GovernedModel
	NativeTitleContext        func(context.Context, agent.ModelInput) (any, error)
	NativeContent             func(context.Context, agent.ModelInput, NativeContentRound) (*schema.Message, error)
	NativeContentSkills       map[string]NativeContentSkill
	Gateway                   agent.ToolGateway
	Validator                 agent.Validator
	DomainProposalKind        string
	DomainValidator           agent.DomainValidator
	Authorizer                agent.Authorizer
	Store                     agent.Store
}
type Runtime struct {
	config Config
	tools  map[commercetool.ToolRef]commercetool.Definition
}

func New(config Config) (*Runtime, error) {
	var validator any = config.Validator
	if config.DomainProposalKind == "" {
		if !nilPort(config.DomainValidator) {
			return nil, agent.ErrInvalid
		}
	} else {
		if !agent.ValidID(config.DomainProposalKind) || !nilPort(config.Validator) {
			return nil, agent.ErrInvalid
		}
		validator = config.DomainValidator
	}
	if nilPort(config.Model) && config.NativeContent == nil {
		return nil, agent.ErrUnavailable
	}
	for _, port := range []any{validator, config.Authorizer, config.Store} {
		if nilPort(port) {
			return nil, agent.ErrUnavailable
		}
	}
	if err := (commercetool.AgentRef{ID: config.Definition.ID, Version: config.Definition.Version}).Validate(); err != nil {
		return nil, agent.ErrInvalid
	}
	refs := make(map[commercetool.ToolRef]bool)
	for _, ref := range config.Definition.AllowedTools {
		if ref.Validate() != nil || refs[ref] {
			return nil, agent.ErrInvalid
		}
		refs[ref] = true
	}
	toolFree := config.SingleCallReadOnly && config.DomainProposalKind != "" && len(refs) == 0
	if len(refs) != len(config.Tools) || (!toolFree && (len(refs) == 0 || nilPort(config.Gateway))) {
		return nil, agent.ErrInvalid
	}
	tools := make(map[commercetool.ToolRef]commercetool.Definition)
	for _, def := range config.Tools {
		// AI-backed propose tools require a metered gateway (#134); the current
		// adapter cannot infer usage from AIInvocationID. Fail before execution.
		if !refs[def.Ref] || tools[def.Ref].Ref.ID != "" ||
			(def.Risk != commercetool.RiskRead && def.Risk != commercetool.RiskCompute) ||
			def.Usage.Owner != commercetool.UsageOwnerUnmetered || def.SideEffects.Mode != commercetool.SideEffectNone || def.Timeout.Duration <= 0 {
			return nil, agent.ErrInvalid
		}
		tools[def.Ref] = def
	}
	if len(config.PreReadTools) > 2 || config.SingleCallReadOnly && !toolFree && len(config.PreReadTools) == 0 {
		return nil, agent.ErrInvalid
	}
	seen := map[commercetool.ToolRef]bool{}
	for _, ref := range config.PreReadTools {
		if def, ok := tools[ref]; !ok || def.Risk != commercetool.RiskRead || seen[ref] {
			return nil, agent.ErrInvalid
		}
		seen[ref] = true
	}
	if config.ADKSourceTool != (commercetool.ToolRef{}) {
		source, ok := tools[config.ADKSourceTool]
		if !ok || source.Risk != commercetool.RiskRead || config.SingleCallReadOnly || config.DomainProposalKind != "" ||
			len(config.PreReadTools) != 1 || seen[config.ADKSourceTool] {
			return nil, agent.ErrInvalid
		}
	}
	if len(config.NativeContentSkills) != 0 {
		if config.NativeContent == nil || len(config.PreReadTools) != 1 || config.DomainProposalKind != "" || config.SingleCallReadOnly {
			return nil, agent.ErrInvalid
		}
		skills := make(map[string]NativeContentSkill, len(config.NativeContentSkills))
		for version, skill := range config.NativeContentSkills {
			if !agent.ValidID(version) || !skill.valid() ||
				skill.UseSourceTool && config.ADKSourceTool == (commercetool.ToolRef{}) {
				return nil, agent.ErrInvalid
			}
			skill.OutputSchema = append(json.RawMessage(nil), skill.OutputSchema...)
			skills[version] = skill
		}
		config.NativeContentSkills = skills
	}
	if config.LocalGoalRead != nil {
		if !config.LocalGoalRead.valid(config, tools) {
			return nil, agent.ErrInvalid
		}
		plan := *config.LocalGoalRead
		plan.Marker = append(json.RawMessage(nil), plan.Marker...)
		plan.FinalMarker = append(json.RawMessage(nil), plan.FinalMarker...)
		config.LocalGoalRead = &plan
	}
	config.Definition.AllowedTools = append([]commercetool.ToolRef(nil), config.Definition.AllowedTools...)
	config.PreReadTools = append([]commercetool.ToolRef(nil), config.PreReadTools...)
	return &Runtime{config: config, tools: tools}, nil
}

func nilPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Chan, reflect.Interface, reflect.Slice:
		return v.IsNil()
	}
	return false
}

func (r *Runtime) Start(ctx context.Context, request agent.Request) (agent.Record, error) {
	record, _, err := r.StartWithClaimAttempt(ctx, request)
	return record, err
}
func (r *Runtime) Resume(ctx context.Context, request agent.Request, revision uint64, feedback string) (agent.Record, error) {
	record, _, err := r.ResumeWithClaimAttempt(ctx, request, revision, feedback)
	return record, err
}

// ClaimAttempt is true from the point Store.Claim is called, including an
// ambiguous Claim error. It never infers a safe retry from a failed lookup.
func (r *Runtime) StartWithClaimAttempt(ctx context.Context, request agent.Request) (agent.Record, bool, error) {
	return r.runWithClaimAttempt(ctx, request, 0, "", false)
}

// StartFresh stops at an existing receipt instead of treating it as a new execution.
func (r *Runtime) StartFresh(ctx context.Context, request agent.Request) (agent.Record, error) {
	record, _, err := r.runWithClaimAttempt(ctx, request, 0, "", true)
	return record, err
}
func (r *Runtime) ResumeWithClaimAttempt(ctx context.Context, request agent.Request, revision uint64, feedback string) (agent.Record, bool, error) {
	if revision == 0 || len(feedback) > 8<<10 || !utf8.ValidString(feedback) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	return r.runWithClaimAttempt(ctx, request, revision, feedback, false)
}

func (r *Runtime) runWithClaimAttempt(ctx context.Context, request agent.Request, expected uint64, feedback string, freshOnly bool) (agent.Record, bool, error) {
	if r == nil {
		return agent.Record{}, false, agent.ErrInvalid
	}
	if request.RuntimeVersion != agent.RuntimeADKNativeTitleV1 && request.RuntimeVersion != agent.RuntimeADKNativeContentV1 && nilPort(r.config.Model) {
		return agent.Record{}, false, agent.ErrUnavailable
	}
	var nativeSkill *NativeContentSkill
	switch request.RuntimeVersion {
	case agent.RuntimeADKNativeTitleV1:
		if r.config.NativeContent == nil || r.config.ADKSourceTool == (commercetool.ToolRef{}) || len(r.config.PreReadTools) != 1 ||
			r.config.DomainProposalKind != "" || request.ScriptSelected() ||
			!request.ManualReviewOnly || request.Binding.ContextKind != "acquisition" || request.Binding.TargetPlatform != "product" ||
			!request.ContentSelection.TitleOnly() || request.ContentSelection.TargetLanguage != "en-US" ||
			!request.ScheduledSource.Absent() || !request.SkillVersionRef.Absent() ||
			!request.ContextSnapshotRef.Absent() || request.BudgetVersion != "" || request.EstimatedTextApproval != "" {
			return agent.Record{}, false, agent.ErrInvalid
		}
		skill := legacyTitleSkill(r.config.NativeTitleContext)
		nativeSkill = &skill
	case agent.RuntimeADKNativeContentV1:
		skill, ok := r.config.NativeContentSkills[request.PromptVersion]
		if !ok || !request.ManualReviewOnly || request.ScriptSelected() ||
			!request.ScheduledSource.Absent() || !request.SkillVersionRef.Absent() || !request.ContextSnapshotRef.Absent() ||
			request.BudgetVersion != "" || request.EstimatedTextApproval != "" {
			return agent.Record{}, false, agent.ErrInvalid
		}
		nativeSkill = &skill
	case agent.RuntimeADKV2:
	case agent.RuntimeADKFixedReadV1, agent.RuntimeADKFixedReadV2:
		if !r.config.SingleCallReadOnly || len(r.config.PreReadTools) != 2 {
			return agent.Record{}, false, agent.ErrInvalid
		}
	case agent.RuntimeADKV1:
		if r.config.ADKSourceTool == (commercetool.ToolRef{}) || request.ScriptSelected() ||
			request.Limits.ModelCalls > 8 || request.Limits.Steps > 16 {
			return agent.Record{}, false, agent.ErrInvalid
		}
	default:
		return agent.Record{}, false, agent.ErrInvalid
	}
	validGoal := agent.ValidGoalSummary(request.GoalSummary)
	if request.Binding.ContextKind == agent.MessageGoalContextKind {
		validGoal = agent.ValidMessageGoalText(request.GoalSummary)
		if r.config.GoalModelOutput == nil || r.config.GoalAuthorizeObservations == nil || request.RuntimeVersion != agent.RuntimeADKV2 || request.Key != request.Binding.ContextID || request.GoalSummary == "" || request.ScriptSelected() || !request.ScheduledSource.Absent() {
			return agent.Record{}, false, agent.ErrInvalid
		}
		for _, tool := range r.tools {
			if tool.Risk != commercetool.RiskRead {
				return agent.Record{}, false, agent.ErrInvalid
			}
		}
	}
	if r.config.SingleCallReadOnly && (expected != 0 || request.Limits.ModelCalls != 1) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	if !request.ContextSnapshotRef.ValidOrAbsent() || !request.ConfigurationSnapshotRef.ValidOrAbsent() || !request.SkillVersionRef.ValidOrAbsent() {
		return agent.Record{}, false, agent.ErrInvalid
	}
	if !request.ValidScript() || request.ScriptSelected() && (nilPort(r.config.Script) || expected != 0) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	if ctx == nil || r == nil || !request.Binding.Valid() || !request.ValidContentSelection() || !agent.ValidID(request.Key) || !agent.ValidID(request.PolicyVersion) || !agent.ValidID(request.PromptVersion) || !validGoal || !request.ValidExecutionLimits() || request.Limits.Steps > (1<<29) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	var skillDigest string
	if request.RuntimeVersion == agent.RuntimeADKNativeContentV1 {
		if !nativeSkill.Allows(request) {
			return agent.Record{}, false, agent.ErrInvalid
		}
		frozen := struct {
			SystemPrompt string
			OutputSchema json.RawMessage
			PreReadTool  commercetool.ToolRef
			SourceTool   commercetool.ToolRef
		}{
			SystemPrompt: nativeSkill.SystemPrompt,
			OutputSchema: nativeSkill.OutputSchema,
			PreReadTool:  r.config.PreReadTools[0],
		}
		if nativeSkill.UseSourceTool {
			frozen.SourceTool = r.config.ADKSourceTool
		}
		var err error
		skillDigest, err = digest(frozen)
		if err != nil {
			return agent.Record{}, false, agent.ErrInvalid
		}
	}
	scope, err := r.config.Authorizer.Authorize(ctx, request.Binding)
	if err != nil || !agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	fingerprint, err := digest(struct {
		Scope       agent.Scope
		Request     agent.Request
		Definition  commercetool.AgentDefinition
		SkillDigest string `json:",omitempty"`
	}{scope, request, r.config.Definition, skillDigest})
	if err != nil {
		return agent.Record{}, false, agent.ErrInvalid
	}
	now := time.Now().UTC()
	initial := agent.Record{State: agent.State{RunID: uuid.NewString(), Scope: scope, Request: request, Fingerprint: fingerprint, Phase: agent.Running, StartedAt: now, Deadline: now.Add(request.Limits.Runtime)}}
	initial.State.HumanReviewRequired = true
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		initial.State.TraceID = span.TraceID().String()
	}
	record, acquired, err := r.config.Store.Claim(ctx, initial, expected)
	if err != nil {
		return agent.Record{}, true, err
	}
	if record.State.Fingerprint != fingerprint || record.State.Scope != scope || record.State.Request != request || !agent.ValidID(record.State.RunID) || record.State.Revision == 0 {
		return agent.Record{}, true, agent.ErrConflict
	}
	if !acquired {
		if freshOnly {
			return record, true, agent.ErrConflict
		}
		return record, true, nil
	}
	if record.State.Phase != agent.Running || expected > 0 && len(record.Checkpoint) == 0 || len(record.Checkpoint) > agent.MaxStateBytes {
		return agent.Record{}, true, agent.ErrConflict
	}
	ctx, cancel := context.WithDeadline(ctx, record.State.Deadline)
	defer cancel()
	checkpoint := &checkpointBuffer{key: record.State.RunID, data: append([]byte(nil), record.Checkpoint...)}
	next := "model"
	if expected != 0 {
		// Retain the existing size accounting for the shared step payload.
		next = "resume"
	}
	flow := &execution{runtime: r, record: record, last: &flowState{State: record.State, Next: next}, checkpoint: checkpoint, feedback: feedback, nativeSkill: nativeSkill}
	if runErr := flow.runADK(ctx, expected != 0); runErr != nil && flow.last.State.Phase != agent.Stopped {
		flow.last.stop(agent.StopDependency)
		if checkpoint.tooLarge {
			flow.last.stop(agent.StopTooLarge)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			flow.last.stop(agent.StopRuntime)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			flow.last.stop(agent.StopCancelled)
		}
		if flow.last.State.PendingInvocationID != "" {
			flow.last.stop(agent.StopModelUnknown)
		}
	}
	final := agent.Record{State: flow.last.State}
	final.State.Revision = record.State.Revision
	if final.State.Phase == agent.Interrupted {
		final.Checkpoint = checkpoint.data
	}
	// The SDK blob can be larger than the state it encodes. Reject an oversized
	// checkpoint without discarding call evidence or exposing a resumable run.
	if !fits(final, agent.MaxStateBytes) && len(final.Checkpoint) > 0 {
		flow.last.stop(agent.StopTooLarge)
		final = agent.Record{State: flow.last.State}
	}
	if !fits(final, agent.MaxStateBytes) {
		return agent.Record{}, true, fmt.Errorf("%w: invalid or oversized final state", agent.ErrInvalid)
	}
	// Persist the computed outcome even when execution was canceled. This single
	// synchronous CAS has its own short deadline; an unconfirmed write still fails.
	commitCtx, commitCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer commitCancel()
	committed, err := r.config.Store.Commit(commitCtx, final, record.State.Revision)
	return committed, true, err
}

func digest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type flowState struct {
	State  agent.State
	Action agent.Action
	// Next remains in the serialized payload for existing ADK checkpoints.
	Next string
}

// Eino's reflection codec cannot round-trip nested RawMessage tool outputs.
// Use the standard JSON codec for this concrete payload while retaining Eino's
// checkpoint envelope and the existing Store size/CAS constraints.
type flowStateJSON flowState

func (s flowState) MarshalJSON() ([]byte, error) { return json.Marshal(flowStateJSON(s)) }
func (s *flowState) UnmarshalJSON(raw []byte) error {
	return json.Unmarshal(raw, (*flowStateJSON)(s))
}

func init() { schema.RegisterName[*flowState]("task_processor_product_agent_flow_v1") }
func (s *flowState) stop(reason agent.StopReason) {
	s.State.Phase = agent.Stopped
	s.State.StopReason = reason
	s.Next = compose.END
}

type execution struct {
	nativeSkill *NativeContentSkill
	runtime     *Runtime
	record      agent.Record
	last        *flowState
	checkpoint  *checkpointBuffer
	feedback    string
}

func (e *execution) guard(ctx context.Context, s *flowState) bool {
	// Restored framework state must match the freshly claimed run envelope.
	if s.State.Fingerprint != e.record.State.Fingerprint || s.State.Request != e.record.State.Request || s.State.Scope != e.record.State.Scope || s.State.RunID != e.record.State.RunID || !s.State.Deadline.Equal(e.record.State.Deadline) {
		s.stop(agent.StopUnauthorized)
		return false
	}
	s.State.Revision = e.record.State.Revision
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			s.stop(agent.StopCancelled)
		} else {
			s.stop(agent.StopRuntime)
		}
		return false
	}
	scope, err := e.runtime.config.Authorizer.Authorize(ctx, s.State.Request.Binding)
	if err != nil || scope != s.State.Scope {
		s.stop(agent.StopUnauthorized)
		return false
	}
	if err := ctx.Err(); err != nil {
		s.stop(agent.StopRuntime)
		return false
	}
	return true
}

func (e *execution) resume(_ context.Context, s *flowState) {
	next := *s
	next.State.Phase = agent.Running
	next.State.UserFeedback = e.feedback
	next.Action = agent.Action{}
	next.Next = "model"
	s.accept(next, "feedback", "", []byte(e.feedback))
}

type checkpointBuffer struct {
	key      string
	data     []byte
	saved    bool
	tooLarge bool
}

func (b *checkpointBuffer) Get(_ context.Context, key string) ([]byte, bool, error) {
	if key != b.key {
		return nil, false, agent.ErrConflict
	}
	return append([]byte(nil), b.data...), len(b.data) > 0, nil
}
func (b *checkpointBuffer) Set(ctx context.Context, key string, data []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if key != b.key {
		return agent.ErrInvalid
	}
	if len(data) > agent.MaxStateBytes {
		b.tooLarge = true
		return agent.ErrInvalid
	}
	b.data = append([]byte(nil), data...)
	b.saved = true
	return nil
}

func callID(s *flowState) string {
	return agent.StepCallID(s.State.RunID, s.State.Usage.Steps)
}
