package einoruntime

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

// LocalGoalReadPlan is one bounded, caller-owned initial read continuation.
// It never authorizes external data, chooses an unrelated action, or resumes a
// terminal run. The exact root, page and optional final read must already be
// in the governed registry; the final read requires its own first intent.
type LocalGoalReadPlan struct {
	IntentTool, RootTool commercetool.ToolRef
	Marker               json.RawMessage
	Followup             func(agent.Observation) (*agent.ObservationInput, error)
	FinalIntentTool      commercetool.ToolRef
	FinalMarker          json.RawMessage
	FinalFollowup        func(agent.Observation) (*agent.ObservationInput, error)
}

func (p LocalGoalReadPlan) valid(config Config, tools map[commercetool.ToolRef]commercetool.Definition) bool {
	if p.IntentTool == p.RootTool || tools[p.IntentTool].Risk != commercetool.RiskRead || tools[p.RootTool].Risk != commercetool.RiskRead ||
		len(p.Marker) == 0 || len(p.Marker) > 256 || !json.Valid(p.Marker) || p.Followup == nil ||
		config.GoalAuthorizeObservations == nil || config.GoalModelOutput == nil || len(config.PreReadTools) != 0 {
		return false
	}
	if p.FinalIntentTool == (commercetool.ToolRef{}) {
		return len(p.FinalMarker) == 0 && p.FinalFollowup == nil
	}
	return p.FinalIntentTool != p.RootTool && p.FinalIntentTool != p.IntentTool && tools[p.FinalIntentTool].Risk == commercetool.RiskRead &&
		len(p.FinalMarker) > 0 && len(p.FinalMarker) <= 256 && json.Valid(p.FinalMarker) && !bytes.Equal(p.Marker, p.FinalMarker) && p.FinalFollowup != nil
}

// Preserve the accepted, exact first tool intent before substituting its
// original-root read. No private source data or model text is stored here.
func (e *execution) localGoalReadRoot(next *flowState) {
	p := e.runtime.config.LocalGoalRead
	s := &next.State
	if p == nil || s.Request.Binding.ContextKind != agent.MessageGoalContextKind || next.Action.Kind != "tool" ||
		next.Action.ObservationInput != nil ||
		s.Usage.ModelCalls != 1 || s.Usage.Steps != 1 || len(s.History) != 1 || s.PendingInvocationID != "" {
		return
	}
	var marker json.RawMessage
	switch next.Action.Tool {
	case p.IntentTool:
		marker = p.Marker
	case p.FinalIntentTool:
		if p.FinalIntentTool == (commercetool.ToolRef{}) {
			return
		}
		marker = p.FinalMarker
	default:
		return
	}
	o := s.History[0]
	call := agent.StepCallID(s.RunID, 1)
	if o.Step != 1 || o.CallID != call || o.InvocationID != call || o.Tool != (commercetool.ToolRef{}) ||
		o.NotDispatched || o.ObservedUsage == nil || !o.ObservedUsage.Known || !o.ObservedUsage.UsageOnly || len(o.Output) != 0 {
		return
	}
	s.History = clone(s.History)
	s.History[0].Output = append(json.RawMessage(nil), marker...)
	next.Action = agent.Action{Kind: "tool", Tool: p.RootTool}
}

// Only the verified local-only disposition can continue this exact initial
// read. Return the next fixed follow-up action to the original ADK tool scheduler;
// it supplies the original step ID, budget, predecessor and gateway audit.
// This check happens before model limits: a local read consumes no model call.
// A second model decision is never made for this marker.
func (e *execution) continueLocalGoalRead(ctx context.Context, s *flowState) bool {
	p := e.runtime.config.LocalGoalRead
	h := s.State.History
	if p == nil || s.State.Request.Binding.ContextKind != agent.MessageGoalContextKind || len(h) == 0 {
		return false
	}
	final := p.FinalIntentTool != (commercetool.ToolRef{}) && bytes.Equal(h[0].Output, p.FinalMarker)
	if !final && !bytes.Equal(h[0].Output, p.Marker) {
		return false
	}
	if len(h) < 2 || len(h) > 4 || len(h) == 4 && !final || h[1].Tool != p.RootTool ||
		len(h) >= 3 && h[2].Tool != p.IntentTool || len(h) == 4 && h[3].Tool != p.FinalIntentTool ||
		s.State.Phase != agent.Running || s.State.PendingInvocationID != "" ||
		s.State.Usage.ModelCalls != 1 || s.State.Usage.Steps != len(h) || h[0].Step != 1 ||
		h[0].InvocationID != agent.StepCallID(s.State.RunID, 1) || h[0].CallID != h[0].InvocationID ||
		h[0].ObservedUsage == nil || !h[0].ObservedUsage.Known || !h[0].ObservedUsage.UsageOnly || h[0].NotDispatched {
		s.stop(agent.StopTool)
		return true
	}
	if !e.guard(ctx, s) {
		return true
	}
	if e.runtime.config.GoalAuthorizeObservations(ctx, s.State.Request.Binding, clone(h)) != agent.ErrMessageGoalLocalOnly {
		s.stop(agent.StopUnauthorized)
		return true
	}
	if s.State.Usage.Steps < s.State.Request.Limits.Steps {
		var tool commercetool.ToolRef
		var followup func(agent.Observation) (*agent.ObservationInput, error)
		switch {
		case len(h) == 2:
			tool, followup = p.IntentTool, p.Followup
		case len(h) == 3 && final:
			tool, followup = p.FinalIntentTool, p.FinalFollowup
		}
		if followup != nil {
			input, err := followup(clone(h[len(h)-1]))
			if err != nil {
				s.stop(agent.StopTool)
				return true
			}
			if input != nil {
				s.Action = agent.Action{Kind: "tool", Tool: tool, ObservationInput: input}
				s.Next = "tool"
				return true
			}
		}
	}
	s.stop(agent.StopMessageGoalLocalOnly)
	return true
}
