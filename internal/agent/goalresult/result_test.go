package goalresult

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
)

func TestReadDependentAnswerRequiresActualAuditedSource(t *testing.T) {
	ref := commercetool.ToolRef{ID: "test.discovery", Version: "v1.0.0"}
	obs := agent.Observation{Step: 2, CallID: agent.StepCallID("run", 2), Tool: ref, Output: json.RawMessage(`{"items":["x"]}`), AuditStatus: commercetool.AuditStatusRecorded}
	bind, e := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, e)
	req := agent.Request{Binding: bind, Key: bind.ContextID, PolicyVersion: "test"}
	v := Validator{LocalRefs: func(agent.Observation) ([]string, error) { return []string{"s1"}, nil }}
	check := func(payload string, h []agent.Observation) bool {
		o, e := v.ValidateDomain(context.Background(), req, agent.DomainProposal{Kind: Kind, Payload: json.RawMessage(payload)}, h)
		require.NoError(t, e)
		return o.Valid
	}
	require.True(t, check(`{"text":"What would you like to compare?"}`, nil))
	require.False(t, check(`{"text":"An unsupported conclusion"}`, []agent.Observation{obs}))
	require.True(t, check(`{"text":"Check the saved material","sources":[{"callId":"run:step:2","refs":["s1"]}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Wrong source","sources":[{"callId":"run:step:2","refs":["s2"]}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Wrong call","sources":[{"callId":"another:step:2","refs":["s1"]}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Unattributed","sources":[{"callId":"run:step:2"}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Test","text":"Not the same"}`, nil))
	require.False(t, check(`{"text":"Use a source","listingSuggested":true,"sources":[{"callId":"run:step:2","refs":["s1"]}]}`, []agent.Observation{obs}))
}

func TestLongOrdinaryReplyIsFrozenAndBounded(t *testing.T) {
	bind, err := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, err)
	req := agent.Request{Binding: bind, Key: bind.ContextID, PolicyVersion: LongReplyPolicy}
	text := strings.Repeat("a", MaxReplyTextBytes)
	o := agent.Observation{Step: 1, CallID: agent.StepCallID("run", 1), InvocationID: agent.StepCallID("run", 1), ObservedUsage: &agent.ObservedUsage{Known: true, UsageOnly: true, Tokens: 5000}}
	payload, err := json.Marshal(Result{Text: text})
	require.NoError(t, err)
	proposal := agent.DomainProposal{Kind: Kind, Payload: payload}
	validate := func(req agent.Request, h []agent.Observation) bool {
		v, e := (Validator{}).ValidateDomain(t.Context(), req, proposal, h)
		require.NoError(t, e)
		return v.Valid
	}
	require.True(t, validate(req, []agent.Observation{o}))
	old := req
	old.PolicyVersion = "commerce-goal-v1"
	require.False(t, validate(old, []agent.Observation{o}))
	require.False(t, validate(req, nil))
	raw, err := json.Marshal(proposal)
	require.NoError(t, err)
	hash := sha256.Sum256(raw)
	r := agent.Record{State: agent.State{RunID: "run", Request: req, Phase: agent.HumanReviewRequired, Usage: agent.Usage{Steps: 2, ModelCalls: 1, Tokens: 5000}, History: []agent.Observation{o}, DomainProposal: &proposal, Validation: &agent.Validation{Valid: true, PolicyVersion: LongReplyPolicy, CandidateHash: hex.EncodeToString(hash[:])}}}
	got, ok := LongPlainText(r)
	require.True(t, ok)
	require.Equal(t, text, got)
	require.False(t, SettledInlineReply(r))
	paid := r
	paid.State.History = []agent.Observation{o}
	paid.State.History[0].ObservedUsage = &agent.ObservedUsage{Known: true, Tokens: 5000, CostMicros: 220, Currency: "USD"}
	paid.State.Request.PromptVersion = "commerce-chat-v2"
	paid.State.Request.Limits = agent.Limits{Currency: "USD", CostMicros: 300}
	require.True(t, validate(paid.State.Request, paid.State.History))
	_, ok = LongPlainText(paid)
	require.False(t, ok, "record cost must match the observation")
	paid.State.Usage.CostMicros = 220
	_, ok = LongPlainText(paid)
	require.True(t, ok)
	paid.State.History[0].ObservedUsage.Currency = "CNY"
	require.False(t, validate(paid.State.Request, paid.State.History))
	// The new policy never promotes a second model call as an ordinary long reply.
	second := o
	second.Step = 3
	second.CallID = agent.StepCallID("run", 3)
	second.InvocationID = second.CallID
	r.State.History = append(r.State.History, second)
	r.State.Usage.ModelCalls = 2
	r.State.Usage.Tokens = 10000
	_, ok = LongPlainText(r)
	require.False(t, ok)
	require.False(t, validate(req, r.State.History))
	r.State.History = r.State.History[:1]
	r.State.Usage.ModelCalls = 1
	r.State.Usage.Tokens = 5000
	r.State.Usage.Tokens++
	_, ok = LongPlainText(r)
	require.False(t, ok)
	r.State.Usage.Tokens--
	r.State.History[0].CallID = "other:step:1"
	r.State.History[0].InvocationID = "other:step:1"
	_, ok = LongPlainText(r)
	require.False(t, ok)
	require.False(t, ValidReplyText(LongReplyPolicy, text+"a"))
	require.False(t, ValidReplyText(LongReplyPolicy, strings.Repeat("\u4e2d", MaxReplyTextBytes/3+1)))
}

func TestSettledInlineReplyRequiresOriginalSingleModelObservation(t *testing.T) {
	bind, err := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, err)
	req := agent.Request{Binding: bind, Key: bind.ContextID, PolicyVersion: LongReplyPolicy}
	text := "regular response"
	o := agent.Observation{Step: 1, CallID: agent.StepCallID("run", 1), InvocationID: agent.StepCallID("run", 1), ObservedUsage: &agent.ObservedUsage{Known: true, UsageOnly: true, Tokens: 5000}}
	payload, err := json.Marshal(Result{Text: text})
	require.NoError(t, err)
	proposal := agent.DomainProposal{Kind: Kind, Payload: payload}
	raw, err := json.Marshal(proposal)
	require.NoError(t, err)
	hash := sha256.Sum256(raw)
	r := agent.Record{State: agent.State{RunID: "run", Request: req, Phase: agent.HumanReviewRequired, Usage: agent.Usage{Steps: 2, ModelCalls: 1, Tokens: 5000}, History: []agent.Observation{o}, DomainProposal: &proposal, Validation: &agent.Validation{Valid: true, PolicyVersion: LongReplyPolicy, CandidateHash: hex.EncodeToString(hash[:])}}}
	require.True(t, SettledInlineReply(r))
	for name, change := range map[string]func(*agent.State){
		"paid reply is not eligible history": func(s *agent.State) {
			s.Request.PromptVersion = "commerce-chat-v2"
			s.Request.Limits = agent.Limits{Currency: "USD", CostMicros: 300}
			s.Usage.CostMicros = 220
			s.History[0].ObservedUsage = &agent.ObservedUsage{Known: true, Tokens: 5000, CostMicros: 220, Currency: "USD"}
		},
		"missing usage":   func(s *agent.State) { s.History[0].ObservedUsage = nil },
		"other run":       func(s *agent.State) { s.History[0].CallID = agent.StepCallID("other", 1) },
		"repaired":        func(s *agent.State) { s.Repairs = 1 },
		"usage mismatch":  func(s *agent.State) { s.Usage.Tokens++ },
		"extra call":      func(s *agent.State) { s.Usage.ModelCalls++ },
		"extra step":      func(s *agent.State) { s.History = append(s.History, agent.Observation{Step: 3}) },
		"lost validation": func(s *agent.State) { s.Validation = nil },
		"interrupted":     func(s *agent.State) { s.StopReason = "interrupted" },
	} {
		t.Run(name, func(t *testing.T) {
			mutated := r
			mutated.State.History = []agent.Observation{o}
			change(&mutated.State)
			require.False(t, SettledInlineReply(mutated))
		})
	}
}

func TestLongSourceProjectionMustFitWithoutTruncation(t *testing.T) {
	bind, err := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, err)
	req := agent.Request{Binding: bind, Key: bind.ContextID, PolicyVersion: LongReplyPolicy}
	o := agent.Observation{Step: 2, CallID: agent.StepCallID("run", 2), Tool: commercetool.ToolRef{ID: "test.discovery", Version: "v1.0.0"}, Output: json.RawMessage(`{"items":["x"]}`), AuditStatus: commercetool.AuditStatusRecorded}
	validator := Validator{LocalRefs: func(agent.Observation) ([]string, error) { return []string{"s1"}, nil }, DescribeSource: func(agent.Observation, string) (string, error) { return strings.Repeat("x", 1200), nil }}
	for _, tc := range []struct {
		size  int
		valid bool
	}{{8193, true}, {MaxReplyTextBytes - 1200, false}} {
		raw, err := json.Marshal(Result{Text: strings.Repeat("a", tc.size), Sources: []agent.ObservationInput{{CallID: o.CallID, Refs: []string{"s1"}}}})
		require.NoError(t, err)
		v, err := validator.ValidateDomain(t.Context(), req, agent.DomainProposal{Kind: Kind, Payload: raw}, []agent.Observation{o})
		require.NoError(t, err)
		require.Equal(t, tc.valid, v.Valid)
	}
}
