package einoruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

const nativeContentCheckpointFormat = "native-product-content-v1\x00"

// NativeContentSkill is platform-owned. Its map key is the frozen PromptVersion
// on the request. Tenant methods and model output cannot select or change it.
type NativeContentSkill struct {
	SystemPrompt  string
	OutputSchema  json.RawMessage
	UseSourceTool bool
	Allows        func(agent.Request) bool
	ReadContext   func(context.Context, agent.ModelInput) (any, error)
	Decode        func(agent.ModelInput, string) (agent.Action, error)
}

func (s NativeContentSkill) valid() bool {
	raw := bytes.TrimSpace(s.OutputSchema)
	return strings.TrimSpace(s.SystemPrompt) != "" && len(s.SystemPrompt) <= agent.MaxModelOutputBytes &&
		len(raw) > 0 && len(raw) <= agent.MaxModelOutputBytes && raw[0] == '{' &&
		json.Valid(raw) && s.Allows != nil && s.Decode != nil
}

// NativeContentRound hands a single set of ADK messages and approved tool
// definitions to the model owner. It does not acquire a send or settle usage.
type NativeContentRound struct {
	Messages     []*schema.Message
	Tools        []*schema.ToolInfo
	OutputSchema json.RawMessage
}

func (d *adkExecution) nativeContent() bool {
	return d.nativeSkill != nil
}

func nativeContentSourceInfo() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: adkSourceAlias, Desc: "Check the saved product source lineage and missing-fact diagnostics when needed.",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Type: "object", AdditionalProperties: jsonschema.FalseSchema}),
	}
}

func validNativeContentSourceArguments(arguments string) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal([]byte(arguments), &object) == nil && object != nil && len(object) == 0
}

func (d *adkExecution) nativeContentMessages(ctx context.Context) ([]*schema.Message, error) {
	s := d.last.State
	if len(s.History) != 1 || s.History[0].Tool != d.runtime.config.PreReadTools[0] || s.History[0].AuditStatus != commercetool.AuditStatusRecorded || !json.Valid(s.History[0].Output) {
		return nil, agent.ErrUnavailable
	}
	var workContext any
	if read := d.nativeSkill.ReadContext; read != nil {
		var err error
		workContext, err = read(ctx, cloneModelInput(s.ModelInput(d.runtime.config.Definition)))
		if err != nil {
			return nil, err
		}
	}
	input, err := json.Marshal(struct {
		WorkContext any `json:",omitempty"`
		Goal        string
		Canonical   json.RawMessage
	}{workContext, s.Request.GoalSummary, s.History[0].Output})
	if err != nil {
		return nil, err
	}
	return []*schema.Message{
		schema.SystemMessage(d.nativeSkill.SystemPrompt),
		schema.UserMessage(string(input)),
	}, nil
}

func (d *adkExecution) nativeContentSourceObservation() *agent.Observation {
	if !d.nativeSkill.UseSourceTool {
		return nil
	}
	for i := range d.last.State.History {
		observation := &d.last.State.History[i]
		if observation.Tool == d.runtime.config.ADKSourceTool {
			return observation
		}
	}
	return nil
}

// On a subsequent round the actual provider tool ID and the result must both
// match the observation authorized and audited by the original Gateway.
func (d *adkExecution) checkNativeContentSource(messages []*schema.Message) bool {
	source := d.nativeContentSourceObservation()
	var priorCall string
	for _, message := range messages {
		if message == nil {
			return false
		}
		if message.Role == schema.Assistant && len(message.ToolCalls) != 0 {
			call := message.ToolCalls[0]
			if priorCall != "" || len(message.ToolCalls) != 1 || call.Type != "function" || call.Function.Name != adkSourceAlias || !agent.ValidID(call.ID) || !validNativeContentSourceArguments(call.Function.Arguments) {
				return false
			}
			priorCall = call.ID
		}
		if message.Role == schema.Tool {
			if source == nil || source.AuditStatus != commercetool.AuditStatusRecorded ||
				priorCall == "" || priorCall != message.ToolCallID || source.ProviderToolCallID != message.ToolCallID ||
				string(source.Output) != message.Content {
				return false
			}
			priorCall, source = "", nil
		}
	}
	return source == nil && priorCall == ""
}

func (d *adkExecution) generateNativeContent(ctx context.Context, messages []*schema.Message, tools []*schema.ToolInfo) (*schema.Message, error) {
	s := d.last
	if !d.checkNativeContentSource(messages) {
		s.stop(agent.StopTool)
		return nil, agent.ErrInvalid
	}
	in := s.State.ModelInput(d.runtime.config.Definition)
	if stop := s.State.Usage.Step(s.State.Request.Limits); stop != "" {
		s.stop(stop)
		return nil, agent.ErrUnavailable
	}
	in.InvocationID = callID(s)
	s.State.History = append(s.State.History, agent.Observation{Step: s.State.Usage.Steps, CallID: in.InvocationID, InvocationID: in.InvocationID})
	s.State.PendingInvocationID = in.InvocationID
	var msg *schema.Message
	var err error
	if d.nativeTitle() {
		msg, err = d.runtime.config.NativeTitle(ctx, cloneModelInput(in), messages, tools[0])
	} else {
		if d.nativeContentSourceObservation() != nil {
			tools = nil
		}
		msg, err = d.runtime.config.NativeContent(ctx, cloneModelInput(in), NativeContentRound{
			Messages: messages, Tools: tools, OutputSchema: append(json.RawMessage(nil), d.nativeSkill.OutputSchema...),
		})
	}
	observedInvalid := errors.Is(err, agent.ErrModelInvalidOutput)
	if err != nil && !observedInvalid {
		if errors.Is(err, agent.ErrModelNotDispatched) {
			s.State.History[len(s.State.History)-1].NotDispatched = true
			s.State.PendingInvocationID = ""
			reason := agent.StopDependency
			if errors.Is(err, agent.ErrContentInputLimit) {
				reason = agent.StopContentInputLimit
			}
			s.stop(reason)
		}
		return nil, err
	}
	if msg == nil || msg.Role != schema.Assistant || msg.ResponseMeta == nil || msg.ResponseMeta.Usage == nil {
		return nil, agent.ErrUnavailable
	}
	tokens := int64(msg.ResponseMeta.Usage.TotalTokens)
	if tokens < 0 || tokens > math.MaxInt64-s.State.Usage.Tokens {
		return nil, agent.ErrUnavailable
	}
	s.State.PendingInvocationID = ""
	s.State.Usage.ModelCalls++
	s.State.Usage.Tokens += tokens
	if observedInvalid {
		s.stop(agent.StopInvalidOutput)
		return nil, err
	}
	return msg, nil
}

func (d *adkExecution) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if d.nativeContent() && d.feedback != "" && !d.resuming {
		state.Messages = append(state.Messages, schema.UserMessage(d.feedback))
		d.feedback = ""
	}
	return ctx, state, nil
}

func (d *adkExecution) AfterModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if !d.nativeContent() {
		return ctx, state, nil
	}
	if !d.ready(ctx) || len(state.Messages) == 0 {
		return ctx, nil, agent.ErrUnavailable
	}
	s := d.last
	message := state.Messages[len(state.Messages)-1]
	if message == nil || message.Role != schema.Assistant {
		s.stop(agent.StopInvalidOutput)
		return ctx, nil, agent.ErrInvalid
	}
	if len(message.ToolCalls) != 0 {
		call := message.ToolCalls[0]
		if len(message.ToolCalls) != 1 || call.Type != "function" || call.Function.Name != adkSourceAlias ||
			!agent.ValidID(call.ID) || !validNativeContentSourceArguments(call.Function.Arguments) ||
			!d.nativeSkill.UseSourceTool || d.nativeContentSourceObservation() != nil || strings.TrimSpace(message.Content) != "" {
			s.stop(agent.StopTool)
			return ctx, nil, agent.ErrInvalid
		}
		d.nativeSourceCall = call.ID
		s.Action = agent.Action{Kind: "tool", Tool: d.runtime.config.ADKSourceTool}
		return ctx, state, nil
	}

	if len(message.Content) > agent.MaxModelOutputBytes {
		s.stop(agent.StopInvalidOutput)
		return ctx, nil, agent.ErrInvalid
	}
	action, err := d.nativeSkill.Decode(cloneModelInput(s.State.ModelInput(d.runtime.config.Definition)), message.Content)
	if err != nil {
		s.stop(agent.StopInvalidOutput)
		return ctx, nil, agent.ErrInvalid
	}
	action = clone(action)
	next := *s
	switch action.Kind {
	case "interrupt":
		if len(action.Unresolved) == 0 || len(action.Candidate.Changes) != 0 {
			s.stop(agent.StopInvalidOutput)
			return ctx, nil, agent.ErrInvalid
		}
		next.Action = action
		next.State.Unresolved = action.Unresolved
		next.Next = "resume"
	case "propose":
		confidence, valid := d.proposalConfidence(action)
		if !valid {
			s.stop(agent.StopInvalidOutput)
			return ctx, nil, agent.ErrInvalid
		}
		next.Action = action
		next.State.Candidate = action.Candidate
		next.State.Confidence = confidence
		next.State.Unresolved = nil
		next.Next = "validate"
	default:
		s.stop(agent.StopInvalidOutput)
		return ctx, nil, agent.ErrInvalid
	}
	s.accept(next, "model", s.State.History[len(s.State.History)-1].InvocationID, []byte(message.Content))
	return ctx, state, nil
}
