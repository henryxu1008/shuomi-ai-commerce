package commercegoal

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

func ownCandidate(p goalresult.Preparation, notes string) (intake.Candidate, bool) {
	if p.Operation != (commercetool.ToolRef{ID: intake.ChatCreateOperation, Version: intake.ChatCreateVersion}) {
		return intake.Candidate{}, false
	}
	c, err := intake.ReadTextPreparation(p.Args, notes)
	return c, err == nil
}

// OwnPreparation projects the same immutable single-call result from the
// native v2 run. No business operation is authorized by this proof alone.
func OwnPreparation(profile aiworkbench.CommerceGoalProfile, run agent.Record) (intake.Candidate, bool) {
	s := run.State
	policy := "commerce-goal-v1"
	if profile.Model.LongCommerceReplies() {
		policy = goalresult.LongReplyPolicy
	}
	if !profile.TextOnly || !profile.Model.CountedCommerceAction() || profile.Model.OutputSchemaVersion != ai.CommerceDecisionSchemaV2 || s.Request.PromptVersion != "commerce-chat-v2" || s.Request.PolicyVersion != policy || s.Repairs != 0 || s.Usage.ModelCalls != 1 || s.Usage.Steps != 2 /* model and local validation */ || len(s.History) != 1 || len(s.Unresolved) != 0 || s.RejectedPayload != nil {
		return intake.Candidate{}, false
	}
	o := s.History[0]
	if o.Step != 1 || o.Tool != (commercetool.ToolRef{}) || o.CallID != agent.StepCallID(s.RunID, 1) || o.InvocationID != o.CallID || o.NotDispatched || o.AuditStatus != "" || o.ObservationInput != nil || o.ProviderToolCallID != "" || len(o.Output) != 0 || o.ObservedUsage == nil || !o.ObservedUsage.Known || o.ObservedUsage.UsageOnly != (profile.Model.BillingMode == ai.ModelUsageOnly) || o.ObservedUsage.Tokens <= 0 || o.ObservedUsage.Tokens != s.Usage.Tokens || o.ObservedUsage.CostMicros != s.Usage.CostMicros ||
		o.ObservedUsage.UsageOnly && (s.Usage.CostMicros != 0 || o.ObservedUsage.Currency != "") ||
		!o.ObservedUsage.UsageOnly && (s.Usage.CostMicros <= 0 || s.Usage.CostMicros > profile.Limits.CostMicros || o.ObservedUsage.Currency != profile.Model.Currency) {
		return intake.Candidate{}, false
	}
	r, ok := goalresult.FromRecord(run)
	if !ok || r.Preparation == nil {
		return intake.Candidate{}, false
	}
	return ownCandidate(*r.Preparation, s.Request.GoalSummary)
}
