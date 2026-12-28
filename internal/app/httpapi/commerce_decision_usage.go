package httpapi

import (
	"context"
	"slices"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

type commerceUsageView struct {
	BillingMode        aicapability.ModelBillingMode `json:"billingMode"`
	MaxMicropoints     string                        `json:"maxMicropoints"`
	SettledMicropoints string                        `json:"settledMicropoints"`
	ModelCalls         int                           `json:"modelCalls"`
	State              string                        `json:"state"`
	InputCountState    string                        `json:"inputCountState,omitempty"`
}

func (a *aiWorkbenchApplication) projectCommerceGoalUsage(ctx context.Context, scope aiworkbench.Scope, chat, member string, messages []projectedWorkbenchMessage) {
	if a == nil || a.commerceGoals == nil || a.commerceGoals.models.readUsage == nil {
		return
	}
	users := map[string]aiworkbench.Message{}
	for _, m := range messages {
		if m.Author == aiworkbench.AuthorUser && (m.Kind == "" || m.Kind == "TEXT") {
			users[m.ID] = m.Message
		}
	}
	commands, err := a.store.CommerceUsageOrigins(ctx, scope, chat, member, users)
	if err != nil {
		return
	}
	for i := range messages {
		m := &messages[i]
		c, ok := commands[m.ID]
		if !ok {
			continue
		}
		p, _ := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile)
		project, ok := goalProject(c.FrozenScope, p)
		if !ok {
			continue
		}
		b, err := agent.NewMessageGoalBinding(chat, c.UserMessageID, member, project)
		if err != nil {
			continue
		}
		owner := agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
		run, found, err := a.commerceGoals.store.Lookup(ctx, owner, b, c.UserMessageID)
		if err != nil {
			continue
		}
		if !found {
			if c.State == aiworkbench.PlanningFailedBeforeDispatch {
				m.CommerceGoalUsage = &commerceUsageView{BillingMode: p.Model.BillingMode, MaxMicropoints: strconv.FormatInt(p.MaxMicropoints, 10), SettledMicropoints: "0", State: "not_sent"}
			}
			continue
		}
		if run.State.Scope != owner || run.State.Request.Key != m.ID || run.State.Request.Binding != b || run.State.Request.GoalSummary != m.Content || !agent.ValidID(run.State.RunID) {
			continue
		}
		u, err := a.commerceGoals.models.readUsage.ReadCommerceGoalUsage(ctx, scope.OrganizationID, scope.ActorID, member, run.State.RunID)
		if err != nil || u.Rounds < 0 || u.KnownRounds < 0 || u.PendingRounds < 0 || u.AwaitingSettlementRounds < 0 || u.AwaitingSettlementRounds > u.PendingRounds || u.KnownRounds+u.PendingRounds != u.Rounds || u.NotSentRounds < 0 || u.NotSentRounds > u.KnownRounds || u.CountWithoutGenerationRounds < 0 || u.CountWithoutGenerationRounds > u.NotSentRounds || u.CountWithoutGenerationRounds > 0 && !p.Model.UsesRemoteCommerceCount() || u.Rounds > p.Limits.ModelCalls || u.Rounds > 0 && u.BillingMode != p.Model.BillingMode || u.SettledMicropoints < 0 || u.SettledMicropoints > p.MaxMicropoints {
			continue
		}
		state := commerceUsageState(c.State, run.State, u)
		var countState string
		if u.CountWithoutGenerationRounds > 0 {
			countState = "sent"
		} else if p.Model.UsesRemoteCommerceCount() && (state == "unknown" || state == "pending") {
			countState = "unknown"
		}
		m.CommerceGoalUsage = &commerceUsageView{BillingMode: p.Model.BillingMode, MaxMicropoints: strconv.FormatInt(p.MaxMicropoints, 10), SettledMicropoints: strconv.FormatInt(u.SettledMicropoints, 10), ModelCalls: u.KnownRounds - u.NotSentRounds + u.AwaitingSettlementRounds, State: state, InputCountState: countState}
	}
}

// The bounded runner sets these reasons before calling the model or after an
// explicit zero-usage no-send. An absent ledger row alone is not proof.
func commerceTaskLimited(s agent.State) bool {
	if s.Phase != agent.Stopped || s.PendingInvocationID != "" {
		return false
	}
	switch s.StopReason {
	case agent.StopCost, agent.StopModelCalls, agent.StopSteps, agent.StopTokens:
	default:
		return false
	}
	for _, o := range s.History {
		if o.InvocationID != "" && (o.ObservedUsage == nil || !o.ObservedUsage.Known || o.NotDispatched && (o.ObservedUsage.Tokens != 0 || o.ObservedUsage.CostMicros != 0)) {
			return false
		}
	}
	return true
}

func commerceLimitMessage(s agent.State) string {
	if s.StopReason != agent.StopCost {
		return "本次任务已达到执行上限，已停止，不会继续调用模型。"
	}
	for _, o := range s.History {
		if o.InvocationID != "" && !o.NotDispatched && o.ObservedUsage != nil && o.ObservedUsage.Known {
			return "剩余可用额度不足，这一轮没有发送。此前的调用仍按实际用量结算。"
		}
	}
	return "可用额度不足，任务未启动模型，没有产生本任务的模型费用。"
}

// A declined later round may leave a verified no-dispatch ADK observation
// without making an Invocation claim. Do not label already-settled earlier
// rounds unknown or count an unresolved supplier attempt as a completed call.
func commerceUsageState(cmd aiworkbench.PlanningState, run agent.State, u aicapability.CommerceGoalUsage) string {
	if cmd == aiworkbench.PlanningReadyToDispatch {
		return "pending"
	}
	if u.AwaitingSettlementRounds > 0 && u.AwaitingSettlementRounds == u.PendingRounds {
		return "pending" // original trustworthy usage is present; only debit acknowledgement is outstanding
	}
	// Native settlement can finish after the adapter lost the reply. An exact
	// original-id receipt resolves the *bill*, never a missing business result.
	reconciled := cmd == aiworkbench.PlanningUnknown && run.PendingInvocationID != "" && slices.Contains(u.ConfirmedIDs, run.PendingInvocationID)
	if run.PendingInvocationID != "" && !reconciled || u.PendingRounds != 0 || (run.Phase != agent.Stopped && run.Phase != agent.HumanReviewRequired && run.Phase != agent.Interrupted) {
		return "unknown"
	}
	confirmed, declined := 0, 0
	matchedPending := false
	for _, o := range run.History {
		if o.InvocationID == "" {
			continue
		}
		if reconciled && o.InvocationID == run.PendingInvocationID {
			if matchedPending || o.NotDispatched {
				return "unknown"
			}
			matchedPending = true
			confirmed++
			continue
		}
		if o.ObservedUsage == nil || !o.ObservedUsage.Known {
			return "unknown"
		}
		if o.NotDispatched {
			if o.ObservedUsage.Tokens != 0 || o.ObservedUsage.CostMicros != 0 {
				return "unknown"
			}
			declined++
		} else {
			confirmed++
		}
	}
	if reconciled && !matchedPending || confirmed != u.KnownRounds-u.NotSentRounds || u.NotSentRounds > declined {
		return "unknown"
	}
	if confirmed > 0 {
		return "settled"
	}
	if u.SettledMicropoints == 0 && (declined > 0 || u.Rounds == 0 && run.Usage.ModelCalls == 0 && commerceTaskLimited(run)) {
		return "not_sent"
	}
	return "unknown"
}
