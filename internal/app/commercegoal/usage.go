package commercegoal

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

// UsagePurpose projects a label for one original model call. A shared route,
// a proposed tool call or an audit of a refusal is not proof of a business read.
func UsagePurpose(run agent.Record, fact ai.InvocationRecord) string {
	s := run.State
	req, b := s.Request, s.Request.Binding
	if !fact.ValidCommerceGoalBinding() || s.RunID != fact.AgentRunID ||
		s.Scope.OrganizationID != fact.TenantID || s.Scope.ActorID != fact.UserID ||
		!b.Valid() || b.ContextKind != agent.MessageGoalContextKind || b.MessageGoal.MemberID != fact.MemberID ||
		req.Key != b.ContextID || req.RuntimeVersion != agent.RuntimeADKV2 ||
		req.PromptVersion != Request(req.Key, b, req.GoalSummary, req.Limits, ai.ModelProfile{OutputSchemaVersion: fact.PromptKey}).PromptVersion ||
		!fact.UsageKnown || fact.NotSent() {
		return ""
	}
	matched, read, tool := false, false, false
	step := 0
	for _, o := range s.History {
		if o.Step <= step || o.CallID != agent.StepCallID(s.RunID, o.Step) {
			return ""
		}
		step = o.Step
		if o.Tool != (commercetool.ToolRef{}) {
			tool = true
			read = read || goalread.RecordedRead(s.Scope, b, o)
			continue
		}
		if o.InvocationID != o.CallID {
			return ""
		}
		if o.InvocationID == fact.InvocationID {
			u := o.ObservedUsage
			matched = !o.NotDispatched && u != nil && u.Known && u.UsageOnly == (fact.BillingMode == ai.ModelUsageOnly) && u.Tokens == int64(fact.TotalTokens)
		}
	}
	if !matched {
		return ""
	}
	if read {
		return "commerce_goal"
	}
	if tool || fact.Outcome != ai.InvocationSucceeded {
		return ""
	}
	result, ok := goalresult.FromRecord(run)
	if !ok || len(result.Sources) != 0 {
		return ""
	}
	if result.Preparation != nil {
		if _, valid := ownCandidate(*result.Preparation, req.GoalSummary); valid && fact.PromptKey == ai.CommerceDecisionSchemaV2 {
			return "commerce_goal"
		}
		return ""
	}
	return "chat_reply"
}
