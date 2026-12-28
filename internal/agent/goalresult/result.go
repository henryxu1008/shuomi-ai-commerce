// Package goalresult validates the ordinary reply to an original business
// goal. It owns citation structure, not any business decision or permission.
package goalresult

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	strict "sigs.k8s.io/json"
)

const Kind = "message-goal-answer-v1"
const LongReplyPolicy = "commerce-goal-long-reply-v2"
const MaxReplyTextBytes = 24 << 10
const InlineReplyBytes = 16 << 10

func ValidReplyText(policy, text string) bool {
	if policy != LongReplyPolicy {
		return agent.ValidMessageGoalText(text)
	}
	return len(text) <= MaxReplyTextBytes && utf8.ValidString(text) && !strings.ContainsRune(text, 0) && strings.TrimSpace(text) != ""
}

// Preparation is a structured, owner-validated suggestion, never an
// execution command. The composition grants one closed operation target.
type Preparation struct {
	Operation commercetool.ToolRef `json:"operation"`
	Args      json.RawMessage      `json:"args"`
}
type Result struct {
	Preparation      *Preparation             `json:"preparation,omitempty"`
	Text             string                   `json:"text"`
	Sources          []agent.ObservationInput `json:"sources,omitempty"`
	ListingSuggested bool                     `json:"listingSuggested,omitempty"`
	RevisionHint     string                   `json:"revisionHint,omitempty"`
}
type Validator struct {
	// The source owner enumerates only the actual references disclosed in this
	// audited observation. An empty page may itself be cited as evidence of scope.
	LocalRefs      func(agent.Observation) ([]string, error)
	DescribeSource func(agent.Observation, string) (string, error)
	Prepare        func(context.Context, Preparation, string) bool
}

func decode(p agent.DomainProposal, policy string) (Result, bool) {
	var r Result
	if p.Kind != Kind || len(p.Payload) == 0 || len(p.Payload) > agent.MaxModelOutputBytes || !utf8.Valid(p.Payload) {
		return r, false
	}
	errs, err := strict.UnmarshalStrict(p.Payload, &r)
	if err != nil || len(errs) > 0 || (r.Preparation == nil && !ValidReplyText(policy, r.Text)) || len(r.Sources) > agent.MaxObservationRefs || len(r.RevisionHint) > 64 || r.ListingSuggested && r.RevisionHint != "" {
		return Result{}, false
	}
	if r.Preparation != nil && (r.Text != "" || len(r.Sources) != 0 || r.ListingSuggested || r.RevisionHint != "" || r.Preparation.Operation.Validate() != nil || len(r.Preparation.Args) == 0 || !json.Valid(r.Preparation.Args)) {
		return Result{}, false
	}
	return r, true
}

func (v Validator) ValidateDomain(ctx context.Context, req agent.Request, p agent.DomainProposal, history []agent.Observation) (agent.Validation, error) {
	out := agent.Validation{PolicyVersion: req.PolicyVersion}
	answer, ok := decode(p, req.PolicyVersion)
	if !ok || !req.Binding.Valid() || req.Binding.ContextKind != agent.MessageGoalContextKind || req.Key != req.Binding.ContextID {
		return out, nil
	}
	if answer.Preparation != nil {
		out.Valid = v.Prepare != nil && len(history) == 1 && settledPreparationObservation(req, history[0]) && v.Prepare(ctx, *answer.Preparation, req.GoalSummary)
		return out, nil
	}
	tools := map[string]agent.Observation{}
	for _, o := range history {
		if o.Tool == (commercetool.ToolRef{}) {
			continue
		}
		if _, dup := tools[o.CallID]; dup || !agent.ValidID(o.CallID) || o.Step < 1 || o.Tool.Validate() != nil || o.NotDispatched || o.ObservedUsage != nil || o.InvocationID != "" || o.AuditStatus != commercetool.AuditStatusRecorded || !json.Valid(o.Output) {
			return out, nil
		}
		tools[o.CallID] = o
	}
	if len(tools) > 0 && (len(answer.Sources) == 0 || answer.ListingSuggested || answer.RevisionHint != "") {
		return out, nil
	}
	seen := map[string]bool{}
	for _, c := range answer.Sources {
		o, ok := tools[c.CallID]
		if !ok || seen[c.CallID] || !c.ValidRefs(false, true) || v.LocalRefs == nil {
			return out, nil
		}
		seen[c.CallID] = true
		refs, err := v.LocalRefs(o)
		if err != nil {
			return out, err
		}
		available := map[string]bool{}
		for _, r := range refs {
			if !agent.ValidLocalRef(r) || available[r] {
				return out, agent.ErrInvalid
			}
			available[r] = true
		}
		if len(c.Refs) == 0 && len(available) > 0 {
			return out, nil
		}
		for _, r := range c.Refs {
			if !available[r] {
				return out, nil
			}
		}
	}
	if req.PolicyVersion == LongReplyPolicy {
		if _, err := displayResult(answer, history, v.DescribeSource, ""); err != nil {
			return out, nil
		}
		if len(answer.Text) > InlineReplyBytes && len(answer.Sources) == 0 && !settledLongPlain(req, answer, history) {
			return out, nil
		}
	}
	out.Valid = true
	return out, nil
}

func settledPreparationObservation(req agent.Request, o agent.Observation) bool {
	u := o.ObservedUsage
	if u == nil || !u.Known || u.Tokens <= 0 {
		return false
	}
	if u.UsageOnly {
		if u.Currency != "" || u.CostMicros != 0 {
			return false
		}
	} else if req.PromptVersion != "commerce-chat-v2" || u.Currency != "USD" || req.Limits.Currency != u.Currency || u.CostMicros <= 0 || u.CostMicros > req.Limits.CostMicros {
		return false
	}
	return o.Tool == (commercetool.ToolRef{}) && o.Step == 1 && o.InvocationID != "" && o.CallID == o.InvocationID && !o.NotDispatched && o.AuditStatus == "" && o.ObservationInput == nil && o.ProviderToolCallID == "" && len(o.Output) == 0
}

// FromRecord only decodes a terminal validated result. It grants no
// disclosure: the caller must recheck all observed sources on each read.
func FromRecord(r agent.Record) (Result, bool) {
	s := r.State
	if !s.Request.Binding.Valid() || s.Request.Binding.ContextKind != agent.MessageGoalContextKind || s.Request.Key != s.Request.Binding.ContextID || s.Phase != agent.HumanReviewRequired || s.StopReason != "" || s.PendingInvocationID != "" || s.Validation == nil || !s.Validation.Valid || s.Validation.PolicyVersion != s.Request.PolicyVersion || s.DomainProposal == nil {
		return Result{}, false
	}
	raw, err := json.Marshal(s.DomainProposal)
	if err != nil {
		return Result{}, false
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != s.Validation.CandidateHash {
		return Result{}, false
	}
	return decode(*s.DomainProposal, s.Request.PolicyVersion)
}

// LongPlainText identifies only an original validated, settled natural answer.
// It is not the source-bearing result or a preparation/listing authority.
func LongPlainText(r agent.Record) (string, bool) {
	result, ok := FromRecord(r)
	if !ok || r.State.Request.PolicyVersion != LongReplyPolicy || !settledLongPlain(r.State.Request, result, r.State.History) {
		return "", false
	}
	if !singleSettledReply(r.State) {
		return "", false
	}
	return result.Text, true
}

// SettledInlineReply only admits a single usage-only observation for future
// ordinary history. Paid replies can be read but never grant that disclosure.
func SettledInlineReply(r agent.Record) bool {
	result, ok := FromRecord(r)
	return ok && len(result.Text) > 0 && len(result.Text) <= InlineReplyBytes &&
		result.Preparation == nil && len(result.Sources) == 0 &&
		singleSettledReply(r.State) && r.State.History[0].ObservedUsage.UsageOnly
}

func singleSettledReply(s agent.State) bool {
	if len(s.History) != 1 || !settledPreparationObservation(s.Request, s.History[0]) {
		return false
	}
	o := s.History[0]
	return s.Usage.ModelCalls == 1 && s.Usage.Steps == 2 && s.Repairs == 0 && s.RejectedPayload == nil &&
		len(s.Unresolved) == 0 && o.CallID == agent.StepCallID(s.RunID, 1) &&
		s.Usage.Tokens == o.ObservedUsage.Tokens && s.Usage.CostMicros == o.ObservedUsage.CostMicros
}

func settledLongPlain(req agent.Request, r Result, history []agent.Observation) bool {
	return len(r.Text) > InlineReplyBytes && r.Preparation == nil && len(r.Sources) == 0 && !r.ListingSuggested && r.RevisionHint == "" && len(history) == 1 && settledPreparationObservation(req, history[0])
}
