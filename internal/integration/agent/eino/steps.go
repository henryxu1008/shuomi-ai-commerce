package einoruntime

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/cloudwego/eino/compose"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

// Fixed observations use the existing Gateway, limits, audit and History.
// They do not ask a model to pick a Tool or create a second execution owner.
// A successful read asks the caller to check for another missing observation.
func (e *execution) preRead(ctx context.Context, s *flowState) bool {
	for _, observation := range s.State.History {
		if observation.InvocationID != "" {
			s.stop(agent.StopModelUnknown)
			return false
		}
	}
	for _, ref := range e.runtime.config.PreReadTools {
		found := false
		for _, observation := range s.State.History {
			if observation.Tool != ref {
				continue
			}
			if found || !agent.ValidID(observation.CallID) || observation.AuditStatus != commercetool.AuditStatusRecorded || !json.Valid(observation.Output) {
				s.stop(agent.StopAudit)
				return false
			}
			found = true
		}
		if !found {
			s.Action = agent.Action{Kind: "tool", Tool: ref}
			e.tool(ctx, s)
			if s.State.Phase == agent.Running {
				s.Next = "pre_read"
				return true
			}
			return false
		}
	}
	s.Next = "model"
	return false
}

func (e *execution) currentGoalSources(ctx context.Context, s *flowState) bool {
	if s.State.Request.Binding.ContextKind != agent.MessageGoalContextKind {
		return true
	}
	// Do not turn a previous successful read into continuing permission to
	// disclose it. Recheck the private owner proof, not its public projection.
	for _, obs := range s.State.History {
		if obs.Tool != (commercetool.ToolRef{}) {
			if err := e.runtime.config.GoalAuthorizeObservations(ctx, s.State.Request.Binding, clone(s.State.History)); err != nil {
				if err == agent.ErrMessageGoalLocalOnly && s.State.PendingInvocationID == "" && ctx.Err() == nil {
					s.stop(agent.StopMessageGoalLocalOnly)
				} else {
					s.stop(agent.StopUnauthorized)
				}
				return false
			}
			break
		}
	}
	return true
}

func (e *execution) model(ctx context.Context, s *flowState) {
	if e.continueLocalGoalRead(ctx, s) {
		return
	}
	limits := s.State.Request.Limits
	if s.State.Usage.Steps >= limits.Steps {
		s.stop(agent.StopSteps)
		return
	}
	if s.State.Usage.ModelCalls >= limits.ModelCalls {
		s.stop(agent.StopModelCalls)
		return
	}
	if !e.currentGoalSources(ctx, s) {
		return
	}
	in := s.State.ModelInput(e.runtime.config.Definition)
	if s.State.Request.Binding.ContextKind == agent.MessageGoalContextKind {
		// Do not let a formatter or the model rewrite the durable owner proof.
		in = cloneModelInput(in)
		// Expose the actual version-pinned menu to the quote and decision, not
		// the internal Commerce Tool schema/owner pins or a fixed workflow.
		for _, ref := range e.runtime.config.Definition.AllowedTools {
			if slices.Contains(e.runtime.config.PreReadTools, ref) {
				continue
			}
			in.GoalTools = append(in.GoalTools, agent.GoalTool{Ref: ref, Description: e.runtime.tools[ref].Description})
		}
		for i, obs := range in.History {
			if obs.Tool == (commercetool.ToolRef{}) {
				continue
			}
			out, err := e.runtime.config.GoalModelOutput(obs)
			if err != nil || !json.Valid(out) || len(out) > agent.MaxModelOutputBytes {
				s.stop(agent.StopTool)
				return
			}
			if refs := e.runtime.config.GoalModelRefs; refs != nil {
				handles, err := refs(obs)
				if err != nil || len(handles) > agent.MaxObservationRefs+1 || obs.CallID != agent.StepCallID(in.AgentRunID, obs.Step) || obs.AuditStatus != commercetool.AuditStatusRecorded {
					s.stop(agent.StopTool)
					return
				}
				seen := map[string]bool{}
				for _, r := range handles {
					if seen[r] || r != "next" && !agent.ValidLocalRef(r) {
						s.stop(agent.StopTool)
						return
					}
					seen[r] = true
				}
				if in.GoalObservationRefs == nil {
					in.GoalObservationRefs = map[string][]string{}
				}
				if _, dup := in.GoalObservationRefs[obs.CallID]; dup {
					s.stop(agent.StopTool)
					return
				}
				in.GoalObservationRefs[obs.CallID] = slices.Clone(handles)
			}
			in.History[i].Output = out
		}
	}
	quote, err := e.runtime.config.Model.Quote(ctx, cloneModelInput(in))
	if errors.Is(err, agent.ErrDescriptionInputLimit) {
		s.stop(agent.StopDescriptionInputLimit)
		return
	}
	if errors.Is(err, agent.ErrContentInputLimit) {
		s.stop(agent.StopContentInputLimit)
		return
	}
	if errors.Is(err, agent.ErrContentQuoteLimit) {
		s.stop(agent.StopCost)
		return
	}
	if err != nil {
		s.stop(agent.StopDependency)
		return
	}
	if !e.guard(ctx, s) || !e.currentGoalSources(ctx, s) {
		return
	}
	if stop := s.State.Usage.Reserve(limits, quote); stop != "" {
		s.stop(stop)
		return
	}
	if binding := s.State.Request.Binding; binding.ContextKind == agent.MessageGoalContextKind {
		// Snapshot *before* appending the pending model invocation. New calls,
		// validation and final transport handoff all inspect the original
		// owner observations, not the public model projection.
		records := clone(s.State.History)
		ctx = agent.WithMessageGoalDisclosure(ctx, func(fresh context.Context) error {
			return e.runtime.config.GoalAuthorizeObservations(fresh, binding, clone(records))
		})
	}
	in.UpperBound = quote
	in.InvocationID = callID(s)
	// Record dispatch identity before invoking the port, including on error.
	s.State.History = append(s.State.History, agent.Observation{Step: s.State.Usage.Steps, CallID: in.InvocationID, InvocationID: in.InvocationID})
	s.State.PendingInvocationID = in.InvocationID
	result, err := e.runtime.config.Model.Decide(ctx, cloneModelInput(in))
	overrun := in.Binding.ContextKind == agent.MessageGoalContextKind && errors.Is(err, agent.ErrTaskUsageExceeded) && result.Usage.Known
	observedInvalid := errors.Is(err, agent.ErrModelInvalidOutput) && result.Usage.Known
	evidenceMissing := errors.Is(err, agent.ErrModelDescriptionEvidenceMissing) && result.Usage.Known
	if errors.Is(err, agent.ErrModelNotDispatched) && result.InvocationID == in.InvocationID &&
		result.Usage.Known && result.Usage.Tokens == 0 && result.Usage.CostMicros == 0 && result.Usage.Currency == quote.Currency {
		// Only an authoritative no-send AND resolved-reservation result can undo
		// this call's pre-reservation. Previous observations and budgets remain.
		if stop := s.State.Usage.Settle(quote, result.Usage); stop != "" {
			s.stop(stop)
			return
		}
		s.State.History[len(s.State.History)-1].ObservedUsage = &result.Usage
		s.State.History[len(s.State.History)-1].NotDispatched = true
		s.State.PendingInvocationID = ""
		if errors.Is(err, agent.ErrTaskBudgetExceeded) {
			s.stop(agent.StopCost)
			return
		}
		s.stop(agent.StopDependency)
		return
	}
	if err != nil && !observedInvalid && !evidenceMissing && !overrun || result.InvocationID != in.InvocationID {
		s.stop(agent.StopModelUnknown)
		return
	}
	s.State.PendingInvocationID = ""
	usageRaw, _ := json.Marshal(result.Usage)
	if len(usageRaw) > maxCallMetadataBytes {
		s.rejectPayload("model_usage", in.InvocationID, usageRaw, "metadata_limit")
		s.stop(agent.StopUsageUnknown)
		return
	}
	s.State.History[len(s.State.History)-1].ObservedUsage = &result.Usage
	if overrun {
		s.stop(s.State.Usage.RecordTaskOverrun(quote, result.Usage))
		return
	}
	if stop := s.State.Usage.Settle(quote, result.Usage); stop != "" {
		s.stop(stop)
		return
	}
	if !e.guard(ctx, s) || !e.currentGoalSources(ctx, s) {
		return
	}
	if observedInvalid || evidenceMissing {
		// Retain bounded validation or missing-evidence details in the original run.
		if raw, marshalErr := json.Marshal(result.Action.Unresolved); marshalErr == nil && len(raw) <= maxCallMetadataBytes {
			s.State.Unresolved = clone(result.Action.Unresolved)
		}
		if evidenceMissing {
			s.stop(agent.StopDescriptionEvidenceMissing)
		} else {
			s.stop(agent.StopInvalidOutput)
		}
		return
	}
	if e.runtime.config.SingleCallReadOnly && result.Action.Kind != "propose" {
		s.stop(agent.StopInvalidOutput)
		return
	}
	raw, err := json.Marshal(result.Action)
	if !agent.ValidContextCitations(s.State.Request.ContextSnapshotRef, result.ContextCitationRefs) || len(result.Action.ContextCitationIDs) != 0 || result.Action.Kind != "propose" && len(result.ContextCitationRefs) != 0 {
		s.stop(agent.StopInvalidOutput)
		return
	}
	if err != nil || len(raw) > agent.MaxModelOutputBytes {
		s.stop(agent.StopInvalidOutput)
		return
	}
	if result.Action.DomainProposal != nil && result.Action.Kind != "propose" {
		s.stop(agent.StopInvalidOutput)
		return
	}
	if input := result.Action.ObservationInput; input != nil {
		if result.Action.Kind != "tool" || s.State.Request.RuntimeVersion != agent.RuntimeADKV2 || s.State.Request.Binding.ContextKind != agent.MessageGoalContextKind || !input.ValidRefs(true, false) {
			s.stop(agent.StopInvalidOutput)
			return
		}
	}
	next := *s
	next.Action = clone(result.Action)
	next.State.Unresolved = append([]string(nil), result.Action.Unresolved...)
	switch result.Action.Kind {
	case "tool":
		if result.Action.Tool.ID == "skill.script.compute" || slices.Contains(e.runtime.config.PreReadTools, result.Action.Tool) {
			s.stop(agent.StopTool)
			return
		}
		next.Next = "tool"
		e.localGoalReadRoot(&next)
	case "propose":
		next.State.ContextCitationRefs = clone(result.ContextCitationRefs)
		confidence, ok := e.proposalConfidence(result.Action)
		if !ok {
			s.stop(agent.StopInvalidOutput)
			return
		}
		next.State.Candidate = clone(result.Action.Candidate)
		next.State.DomainProposal = clone(result.Action.DomainProposal)
		next.State.Confidence = confidence
		next.State.Validation = nil
		next.Next = "validate"
		if next.State.Request.ScriptSelected() {
			next.Next = "script"
		}
	case "interrupt":
		if s.State.Request.ScriptSelected() {
			s.stop(agent.StopInvalidOutput)
			return
		}
		next.Next = "resume"
	default:
		s.stop(agent.StopInvalidOutput)
		return
	}
	s.accept(next, "model", in.InvocationID, raw)
}

func (e *execution) tool(ctx context.Context, s *flowState) {
	def, exists := e.runtime.tools[s.Action.Tool]
	if !exists {
		s.stop(agent.StopTool)
		return
	}
	if stop := s.State.Usage.Step(s.State.Request.Limits); stop != "" {
		s.stop(stop)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, def.Timeout.Duration)
	defer cancel()
	meta := commercetool.CallMetadata{CallID: callID(s), AgentID: e.runtime.config.Definition.ID, AgentVersion: e.runtime.config.Definition.Version, AgentRunID: s.State.RunID, BusinessTaskID: s.State.Request.Binding.ContextID, TraceID: s.State.TraceID}
	// The SDK arguments are only a reference to one prior audited tool call.
	// Never accept a model-supplied Binding or pass the whole run to the owner.
	var previous agent.Observation
	var referenced agent.ObservationToolGateway
	input := s.Action.ObservationInput
	if input != nil {
		var ok bool
		referenced, ok = e.runtime.config.Gateway.(agent.ObservationToolGateway)
		if !ok || def.Risk != commercetool.RiskRead {
			s.stop(agent.StopTool)
			return
		}
		previous, ok = input.Previous(s.State.RunID, s.State.History)
		if !ok {
			s.stop(agent.StopTool)
			return
		}
	}
	s.State.History = append(s.State.History, agent.Observation{Step: s.State.Usage.Steps, Tool: def.Ref, CallID: meta.CallID, ObservationInput: input})
	var result commercetool.Result
	var err error
	if referenced != nil {
		result, err = referenced.InvokeObserved(ctx, def.Ref, meta, s.State.Request.Binding, clone(previous), clone(*input))
	} else {
		result, err = e.runtime.config.Gateway.Invoke(ctx, def.Ref, meta, s.State.Request.Binding)
	}
	observation := &s.State.History[len(s.State.History)-1]
	metadata, _ := json.Marshal(struct{ InvocationID, AuditStatus string }{result.AIInvocationID, string(result.AuditStatus)})
	if len(metadata) > maxCallMetadataBytes {
		s.rejectPayload("tool_metadata", meta.CallID, metadata, "metadata_limit")
		s.stop(agent.StopTool)
		return
	}
	observation.InvocationID, observation.AuditStatus = result.AIInvocationID, result.AuditStatus
	// Keep malformed RawMessage out of state, even when the source error is an
	// audit failure. Encoding failure must not replace the original stop reason.
	if !json.Valid(result.Output) {
		s.rejectPayload("tool", meta.CallID, result.Output, "invalid_json")
	} else {
		observation.Output = append(json.RawMessage(nil), result.Output...)
		if !fits(s, agent.MaxStateBytes-stateHeadroom) {
			observation.Output = nil
			s.rejectPayload("tool", meta.CallID, result.Output, "state_limit")
		}
	}
	if result.AuditStatus != commercetool.AuditStatusRecorded {
		s.stop(agent.StopAudit)
		return
	}
	if err != nil || ctx.Err() != nil || result.AIInvocationID != "" || !json.Valid(result.Output) {
		s.stop(agent.StopTool)
		return
	}
	if s.State.RejectedPayload != nil {
		s.stop(agent.StopTooLarge)
		return
	}
	s.Action = agent.Action{}
	s.Next = "model"
}

func (e *execution) validate(ctx context.Context, s *flowState) {
	if stop := s.State.Usage.Step(s.State.Request.Limits); stop != "" {
		s.stop(stop)
		return
	}
	var hash string
	var result agent.Validation
	var err error
	if e.runtime.config.DomainProposalKind == "" {
		hash, err = digest(s.State.Candidate)
	} else {
		hash, err = digest(s.State.DomainProposal)
	}
	if err != nil {
		s.stop(agent.StopInvalidOutput)
		return
	}
	if e.runtime.config.DomainProposalKind == "" {
		result, err = e.runtime.config.Validator.Validate(ctx, s.State.Request, clone(s.State.Candidate), clone(s.State.History))
	} else {
		result, err = e.runtime.config.DomainValidator.ValidateDomain(ctx, s.State.Request, clone(*s.State.DomainProposal), clone(s.State.History))
	}
	if err != nil {
		s.stop(agent.StopDependency)
		return
	}
	if !e.guard(ctx, s) {
		return
	}
	if result.PolicyVersion != s.State.Request.PolicyVersion {
		s.stop(agent.StopInvalidOutput)
		return
	}
	result.CandidateHash = hash
	raw, err := json.Marshal(result)
	if err != nil {
		s.stop(agent.StopInvalidOutput)
		return
	}
	next := *s
	next.State.Validation = &result
	if !s.accept(next, "validation", callID(s), raw) {
		return
	}
	result = clone(result)
	s.State.Validation = &result
	stopWithoutRepair := e.runtime.config.StopOnInvalidCandidate
	if !result.Valid && (e.nativeSkill != nil || e.runtime.config.SingleCallReadOnly || stopWithoutRepair != nil && stopWithoutRepair(s.State.Request)) {
		s.stop(agent.StopInvalidOutput)
		return
	}
	if result.Valid || s.State.Repairs >= 2 {
		s.State.Phase = agent.HumanReviewRequired
		s.Next = compose.END
		if !result.Valid {
			s.State.StopReason = agent.StopRepairLimit
		}
		return
	}
	if s.State.Request.ScriptSelected() {
		s.stop(agent.StopInvalidOutput)
		return
	}
	s.State.Repairs++
	s.Action = agent.Action{}
	s.Next = "model"
}

func cloneModelInput(input agent.ModelInput) agent.ModelInput {
	copied := clone(input)
	// The quote uses runtime usage without exposing it in the model prompt.
	copied.UsageBeforeDecision = input.UsageBeforeDecision
	return copied
}

// All values passed here have already been bounded and JSON-validated. Copies
// keep caller-owned slices from rewriting earlier evidence or validation.
func clone[T any](value T) T {
	raw, err := json.Marshal(value)
	if err != nil {
		panic("invalid internal agent value")
	}
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		panic("invalid internal agent copy")
	}
	return result
}

func fieldConfidence(action agent.Action) ([]agent.FieldConfidence, bool) {
	provided := make(map[string]agent.FieldConfidence)
	for _, c := range action.Confidence {
		if _, duplicate := provided[c.Field]; duplicate || !agent.ValidID(c.Field) || math.IsNaN(c.Value) || math.IsInf(c.Value, 0) || c.Value < 0 || c.Value > 1 || !c.Known && c.Value != 0 {
			return nil, false
		}
		provided[c.Field] = c
	}
	result := make([]agent.FieldConfidence, 0, len(action.Candidate.Changes))
	for _, change := range action.Candidate.Changes {
		c, exists := provided[change.Field]
		if !exists {
			c = agent.FieldConfidence{Field: change.Field}
		}
		result = append(result, c)
		delete(provided, change.Field)
	}
	return result, len(provided) == 0
}

func (e *execution) proposalConfidence(action agent.Action) ([]agent.FieldConfidence, bool) {
	if e.runtime.config.DomainProposalKind == "" {
		if action.DomainProposal != nil {
			return nil, false
		}
		return fieldConfidence(action)
	}
	proposal := action.DomainProposal
	if proposal == nil || proposal.Kind != e.runtime.config.DomainProposalKind ||
		len(action.Candidate.Changes) != 0 || len(action.Candidate.Warnings) != 0 || len(action.Candidate.Rejections) != 0 ||
		len(action.Confidence) != 0 || !json.Valid(proposal.Payload) {
		return nil, false
	}
	return nil, true
}
