package httpapi

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestCommerceGoalLateDebitOnlySettlesOriginalBill(t *testing.T) {
	s := agent.State{Phase: agent.Stopped, PendingInvocationID: "original", History: []agent.Observation{{InvocationID: "original"}}}
	u := aicapability.CommerceGoalUsage{Rounds: 1, KnownRounds: 1, ConfirmedIDs: []string{"another"}}
	if got := commerceUsageState(aiworkbench.PlanningUnknown, s, u); got != "unknown" {
		t.Fatalf("foreign receipt: %s", got)
	}
	u.ConfirmedIDs[0] = "original"
	if got := commerceUsageState(aiworkbench.PlanningUnknown, s, u); got != "settled" {
		t.Fatalf("confirmed original bill: %s", got)
	}
	s.History = nil
	if got := commerceUsageState(aiworkbench.PlanningUnknown, s, u); got != "unknown" {
		t.Fatalf("unmatched original: %s", got)
	}
}

func TestCommerceGoalClarificationRequiresKnownOriginalCall(t *testing.T) {
	p := CommerceGoalProfile{Model: aicapability.ModelProfile{ClientName: "test"}}
	run := "chat-run"
	call := agent.StepCallID(run, 1)
	s := agent.State{Phase: agent.Interrupted, RunID: run, Unresolved: []string{"Which market?"}, History: []agent.Observation{{Step: 1, CallID: call, InvocationID: call, ObservedUsage: &agent.ObservedUsage{Known: true}}}}
	if question, ok := commerceGoalQuestion(p, s); !ok || question != s.Unresolved[0] {
		t.Fatalf("question %q, ok %v", question, ok)
	}
	s.History[0].InvocationID = "different"
	if _, ok := commerceGoalQuestion(p, s); ok {
		t.Fatal("foreign invocation")
	}
	s.History[0].InvocationID = call
	s.History[0].ObservedUsage = nil
	if _, ok := commerceGoalQuestion(p, s); ok {
		t.Fatal("unconfirmed invocation")
	}
}

func TestCommerceGoalBalanceRefusalKeepsEarlierUsage(t *testing.T) {
	declined := agent.Observation{InvocationID: "second", NotDispatched: true, ObservedUsage: &agent.ObservedUsage{Known: true}}
	s := agent.State{Phase: agent.Stopped, StopReason: agent.StopCost, History: []agent.Observation{declined}}
	if !commerceTaskLimited(s) || !strings.Contains(commerceLimitMessage(s), "没有产生本任务的模型费用") {
		t.Fatal("unstarted charge not distinguished")
	}
	s.History = append([]agent.Observation{{InvocationID: "first", ObservedUsage: &agent.ObservedUsage{Known: true, Tokens: 94}}}, s.History...)
	if !commerceTaskLimited(s) || !strings.Contains(commerceLimitMessage(s), "此前的调用仍按实际用量结算") {
		t.Fatal("earlier call lost")
	}
	s.History[0].ObservedUsage = nil
	if commerceTaskLimited(s) {
		t.Fatal("a prior unknown invocation must not be classified as a definite budget refusal")
	}
}

func TestCommerceGoalCapBeforeFirstInvocationIsDefiniteNoSend(t *testing.T) {
	s := agent.State{Phase: agent.Stopped, StopReason: agent.StopCost}
	if got := commerceUsageState(aiworkbench.PlanningComplete, s, aicapability.CommerceGoalUsage{}); !commerceTaskLimited(s) || got != "not_sent" {
		t.Fatalf("pre-quote refusal got %s", got)
	}
	s.PendingInvocationID = "unresolved-invocation"
	if commerceTaskLimited(s) || commerceUsageState(aiworkbench.PlanningComplete, s, aicapability.CommerceGoalUsage{}) != "unknown" {
		t.Fatal("a prior uncertain call cannot be declared unsent")
	}
}

func TestCommerceGoalUsageOnlyProjectsProvedDispatch(t *testing.T) {
	actual := agent.Observation{InvocationID: "call1", ObservedUsage: &agent.ObservedUsage{Known: true, Tokens: 2}}
	declined := agent.Observation{InvocationID: "call2", NotDispatched: true, ObservedUsage: &agent.ObservedUsage{Known: true}}
	for _, tc := range []struct {
		name string
		os   []agent.Observation
		u    aicapability.CommerceGoalUsage
		want string
	}{
		{"settled_then_unclaimed_rejection", []agent.Observation{actual, declined}, aicapability.CommerceGoalUsage{Rounds: 1, KnownRounds: 1, SettledMicropoints: 4}, "settled"},
		{"settled_then_claimed_rejection", []agent.Observation{actual, declined}, aicapability.CommerceGoalUsage{Rounds: 2, KnownRounds: 2, NotSentRounds: 1, SettledMicropoints: 4}, "settled"},
		{"only_definite_no_send", []agent.Observation{declined}, aicapability.CommerceGoalUsage{}, "not_sent"},
		{"missing_claim_not_proof", nil, aicapability.CommerceGoalUsage{}, "unknown"},
		{"lost_ack", []agent.Observation{actual, {InvocationID: "unknown"}}, aicapability.CommerceGoalUsage{Rounds: 2, KnownRounds: 1, PendingRounds: 1, SettledMicropoints: 4}, "unknown"},
		{"ledger_not_yet_settled", []agent.Observation{actual}, aicapability.CommerceGoalUsage{Rounds: 1, PendingRounds: 1, AwaitingSettlementRounds: 1}, "pending"},
		{"payer_unknown", []agent.Observation{actual}, aicapability.CommerceGoalUsage{Rounds: 1, PendingRounds: 1}, "unknown"},
		{"mismatched_view", []agent.Observation{actual}, aicapability.CommerceGoalUsage{}, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := commerceUsageState(aiworkbench.PlanningComplete, agent.State{Phase: agent.Stopped, History: tc.os}, tc.u); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}
