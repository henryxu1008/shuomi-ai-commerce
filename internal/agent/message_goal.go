package agent

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

// The user message is the durable business subject; neither a SKU nor a
// project selected by a model can stand in for it.
const MessageGoalContextKind = "conversation-message-goal-v1"

// Ordinary Chat preserves the original message rather than forcing it into
// the legacy short product-goal summary or silently truncating it.
func ValidMessageGoalText(text string) bool {
	return len(text) <= 8192 && utf8.ValidString(text) && !strings.ContainsRune(text, 0) && strings.TrimSpace(text) != ""
}

type MessageGoalRef struct{ ConversationID, MemberID, ProjectID string }

func NewMessageGoalBinding(conversationID, messageID, memberID, projectID string) (Binding, error) {
	b := Binding{ContextKind: MessageGoalContextKind, ContextID: messageID, MessageGoal: MessageGoalRef{conversationID, memberID, projectID}}
	if !b.Valid() {
		return Binding{}, ErrInvalid
	}
	return b, nil
}

func (b Binding) validMessageGoal() bool {
	m := b.MessageGoal
	if !selectionUUID(b.ContextID) || !selectionUUID(m.ConversationID) || !ValidID(m.MemberID) || m.ProjectID != "" && !selectionUUID(m.ProjectID) {
		return false
	}
	return b == (Binding{ContextKind: MessageGoalContextKind, ContextID: b.ContextID, MessageGoal: m})
}

// The only argument a model can supply to a read that follows a prior read.
// Ref names are local to one recorded call, not database/authority identifiers.
type ObservationInput struct {
	CallID string   `json:"callId"`
	Refs   []string `json:"refs,omitempty"`
}

const MaxObservationRefs = 20

func ValidLocalRef(value string) bool {
	if len(value) < 2 || len(value) > 3 || value[0] != 's' {
		return false
	}
	i, e := strconv.Atoi(value[1:])
	return e == nil && i >= 1 && i <= MaxObservationRefs && value == "s"+strconv.Itoa(i)
}

func (in ObservationInput) ValidRefs(allowPage, allowEmpty bool) bool {
	if !ValidID(in.CallID) || len(in.Refs) > MaxObservationRefs || len(in.Refs) == 0 && !allowEmpty {
		return false
	}
	seen := map[string]bool{}
	for _, v := range in.Refs {
		if v == "next" {
			return allowPage && len(in.Refs) == 1
		}
		if !ValidLocalRef(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// Previous only returns an actual non-model observation made by this run.
// The domain owner must then validate the source tool, cardinality, returned
// refs and freshness, and gate the read through its normal authority.
func (in ObservationInput) Previous(run string, history []Observation) (Observation, bool) {
	if !in.ValidRefs(true, false) {
		return Observation{}, false
	}
	var found *Observation
	for n := range history {
		o := &history[n]
		if o.CallID != in.CallID {
			continue
		}
		if found != nil || o.Step < 1 || o.CallID != StepCallID(run, o.Step) || o.Tool.Validate() != nil || o.NotDispatched || o.ObservedUsage != nil || o.InvocationID != "" || o.AuditStatus != commercetool.AuditStatusRecorded || !json.Valid(o.Output) {
			return Observation{}, false
		}
		found = o
	}
	if found == nil {
		return Observation{}, false
	}
	return *found, true
}

// ObservationToolGateway is an extension of the same governed gateway.
// Ordinary zero-argument tools still receive only their trusted Binding.
type ObservationToolGateway interface {
	ToolGateway
	InvokeObserved(context.Context, commercetool.ToolRef, commercetool.CallMetadata, Binding, Observation, ObservationInput) (commercetool.Result, error)
}
