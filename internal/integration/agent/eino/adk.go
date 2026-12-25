package einoruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

const (
	adkCheckpointFormat   = "product-agent-adk-v1\x00"
	adkV2CheckpointFormat = "product-agent-adk-v2\x00"
	adkSourceAlias        = "inspect_product_source"
)

type adkCheckpoint struct {
	*checkpointBuffer
	format string
}

func (b adkCheckpoint) Get(ctx context.Context, key string) ([]byte, bool, error) {
	raw, found, err := b.checkpointBuffer.Get(ctx, key)
	if err != nil || !found {
		return raw, found, err
	}
	body, valid := bytes.CutPrefix(raw, []byte(b.format))
	if !valid || len(body) == 0 {
		return nil, false, agent.ErrInvalid
	}
	return body, true, nil
}

func (b adkCheckpoint) Set(ctx context.Context, key string, raw []byte) error {
	if len(raw) == 0 {
		return agent.ErrInvalid
	}
	if len(raw) > agent.MaxStateBytes-len(b.format) {
		b.tooLarge = true
		return agent.ErrInvalid
	}
	return b.checkpointBuffer.Set(ctx, key, append([]byte(b.format), raw...))
}

// The ADK message is a scheduling signal. Accounting, evidence, validation,
// and the candidate all come from the same governed steps as the old runtime.
type adkExecution struct {
	adk.BaseChatModelAgentMiddleware
	*execution
	resuming         bool
	aliases          map[commercetool.ToolRef]string
	nativeSourceCall string
}

func (e *execution) runADK(ctx context.Context, resuming bool) error {
	request := e.last.State.Request
	driver := &adkExecution{execution: e, resuming: resuming}
	checkpointFormat, childName, loopName := adkV2CheckpointFormat, "governed_agent_v2", "governed_agent_run_v2"
	// The framework cap allows the first over-budget turn to be refused by
	// the original Usage guard, which owns the business stop reason.
	maxIterations := min(request.Limits.ModelCalls, request.Limits.Steps) + 1
	if e.runtime.config.LocalGoalRead != nil && request.Binding.ContextKind == agent.MessageGoalContextKind {
		// Native local read scheduling may need another tool turn and its
		// terminal check even when the model-call budget is already used up.
		// Usage.Step/Reserve still own the actual tool and model limits.
		localIterations := 3
		if e.runtime.config.LocalGoalRead.FinalIntentTool != (commercetool.ToolRef{}) {
			localIterations = 4
		}
		maxIterations = max(maxIterations, min(localIterations, request.Limits.Steps+1))
	}
	if driver.nativeTitle() {
		checkpointFormat, childName, loopName = nativeTitleCheckpointFormat, "native_product_title", "native_product_title_run"
		maxIterations = request.Limits.Steps
	} else if driver.nativeContent() {
		checkpointFormat, childName, loopName = nativeContentCheckpointFormat, "native_product_content", "native_product_content_run"
		maxIterations = request.Limits.Steps
	} else if request.RuntimeVersion == agent.RuntimeADKV1 {
		checkpointFormat, childName, loopName = adkCheckpointFormat, "product_content_v1", "product_content_run_v1"
		maxIterations = request.Limits.ModelCalls + 1
	}
	var tools adk.ToolsConfig
	tools.ToolsNodeConfig.Tools = driver.nativeTools()
	child, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: childName, Description: "Run a governed product-content decision",
		Model: driver, ToolsConfig: tools, MaxIterations: maxIterations,
		Handlers: []adk.ChatModelAgentMiddleware{driver},
	})
	if err != nil {
		return err
	}
	lifecycle, err := adk.NewLoopAgent(ctx, &adk.LoopAgentConfig{
		Name: loopName, Description: "Continue bounded product-content decisions",
		SubAgents: []adk.Agent{child}, MaxIterations: maxIterations,
	})
	if err != nil {
		return err
	}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: lifecycle, CheckPointStore: adkCheckpoint{e.checkpoint, checkpointFormat}})
	var iter *adk.AsyncIterator[*adk.AgentEvent]
	if resuming {
		iter, err = runner.Resume(ctx, e.record.State.RunID)
		if err != nil {
			return err
		}
	} else {
		if !driver.prepareModel(ctx) {
			return agent.ErrUnavailable
		}
		if driver.nativeContent() {
			messages, prepareErr := driver.nativeContentMessages(ctx)
			if prepareErr != nil {
				return prepareErr
			}
			iter = runner.Run(ctx, messages, adk.WithCheckPointID(e.record.State.RunID))
		} else {
			iter = runner.Query(ctx, "Execute the admitted product-content decision.", adk.WithCheckPointID(e.record.State.RunID))
		}
	}

	interrupted := false
	for event, ok := iter.Next(); ok; event, ok = iter.Next() {
		if event.Err != nil {
			err = event.Err
		}
		if event.Action != nil && event.Action.Interrupted != nil {
			interrupted = true
		}
	}
	if err != nil {
		return err
	}
	if interrupted && e.last.Action.Kind == "interrupt" && e.checkpoint.saved && !driver.resuming &&
		e.last.State.PendingInvocationID == "" && ctx.Err() == nil && e.guard(ctx, e.last) {
		e.last.State.Phase = agent.Interrupted
		return nil
	}
	if e.last.State.Phase == agent.HumanReviewRequired && e.last.State.PendingInvocationID == "" {
		return nil
	}
	return agent.ErrUnavailable
}

func (d *adkExecution) prepareModel(ctx context.Context) bool {
	if !d.ready(ctx) {
		return false
	}
	if len(d.runtime.config.PreReadTools) != 0 {
		for d.preRead(ctx, d.last) {
			if !d.ready(ctx) {
				return false
			}
		}
	}
	return d.last.State.Phase == agent.Running
}

func (d *adkExecution) nativeTools() []tool.BaseTool {
	request, config := d.last.State.Request, d.runtime.config
	d.aliases = make(map[commercetool.ToolRef]string)
	if d.nativeContent() || request.RuntimeVersion == agent.RuntimeADKV1 {
		if d.nativeContent() && !d.nativeSkill.UseSourceTool ||
			request.RuntimeVersion == agent.RuntimeADKV1 && !request.ContentSelection.TitleOnly() {
			return nil
		}
		d.aliases[config.ADKSourceTool] = adkSourceAlias
		return []tool.BaseTool{adkGovernedTool{d, config.ADKSourceTool, adkSourceAlias}}
	}
	if config.SingleCallReadOnly || config.BlockDynamicADKTools != nil && config.BlockDynamicADKTools(request) {
		return nil
	}
	var tools []tool.BaseTool
	for index, ref := range config.Definition.AllowedTools {
		if slices.Contains(config.PreReadTools, ref) {
			continue
		}
		name := "governed_tool_" + strconv.Itoa(index)
		d.aliases[ref] = name
		tools = append(tools, adkGovernedTool{d, ref, name})
	}
	return tools
}

func (d *adkExecution) ready(ctx context.Context) bool {
	s := d.last
	if s.State.Phase != agent.Running {
		return false
	}
	if !fits(s, agent.MaxStateBytes-stateHeadroom) {
		s.stop(agent.StopTooLarge)
		return false
	}
	return d.guard(ctx, s)
}

func (d *adkExecution) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	s := d.last
	if d.resuming || s.Action.Kind != "" || !d.ready(ctx) {
		return nil, agent.ErrUnavailable
	}
	options := model.GetCommonOptions(nil, opts...)
	if !d.hasNativeTools(options.Tools) || len(options.DeferredTools) != 0 || options.ToolSearchTool != nil {
		s.stop(agent.StopTool)
		return nil, agent.ErrInvalid
	}
	if d.nativeContent() {
		return d.generateNativeContent(ctx, messages, options.Tools)
	}
	// Only the governed State becomes ModelInput. SDK messages and tool
	// options drive scheduling and are never forwarded to the provider.
	d.model(ctx, s)
	if s.State.Phase != agent.Running {
		return nil, agent.ErrUnavailable
	}
	if s.Action.Kind == "tool" {
		name, allowed := d.aliases[s.Action.Tool]
		if !allowed {
			s.stop(agent.StopTool)
			return nil, agent.ErrUnavailable
		}
		id := callID(s)
		if s.State.Request.Binding.ContextKind == agent.MessageGoalContextKind {
			// The generated SDK tool request and its gateway audit use the same
			// receipt, not the preceding model decision's step.
			id = agent.StepCallID(s.State.RunID, s.State.Usage.Steps+1)
		}
		return schema.AssistantMessage("", []schema.ToolCall{{
			ID: id, Function: schema.FunctionCall{Name: name, Arguments: adkToolArguments(s.Action)},
		}}), nil
	}
	return schema.AssistantMessage("Governed decision received.", nil), nil
}

func (*adkExecution) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("governed agent execution does not stream")
}

func (d *adkExecution) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if !d.hasNativeTools(tools) {
		return nil, agent.ErrInvalid
	}
	return d, nil
}

func (d *adkExecution) hasNativeTools(tools []*schema.ToolInfo) bool {
	if len(tools) != len(d.aliases) {
		return false
	}
	names := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if tool == nil {
			return false
		}
		names[tool.Name] = true
	}
	for _, name := range d.aliases {
		if !names[name] {
			return false
		}
	}
	return true
}

func (d *adkExecution) AfterAgent(ctx context.Context, _ *adk.ChatModelAgentState) (context.Context, error) {
	s := d.last
	if interrupted, hasState, runID := compose.GetInterruptState[string](ctx); interrupted {
		if !d.resuming || !hasState || runID != s.State.RunID || !d.ready(ctx) ||
			s.State.PendingInvocationID != "" {
			return ctx, agent.ErrConflict
		}
		d.resuming = false
		d.resume(ctx, s)
		if s.State.Phase != agent.Running {
			return ctx, agent.ErrUnavailable
		}
		return ctx, nil
	}
	switch s.Action.Kind {
	case "interrupt":
		if !d.resuming && d.ready(ctx) && s.State.PendingInvocationID == "" {
			return ctx, compose.StatefulInterrupt(ctx, "product_content_feedback", s.State.RunID)
		}
	case "propose":
		if s.State.Request.ScriptSelected() {
			if !d.ready(ctx) {
				return ctx, agent.ErrUnavailable
			}
			d.script(ctx, s)
		}
		if !d.ready(ctx) {
			return ctx, agent.ErrUnavailable
		}
		d.validate(ctx, s)
		if s.State.Phase == agent.HumanReviewRequired {
			return ctx, adk.SendEvent(ctx, &adk.AgentEvent{Action: adk.NewExitAction()})
		}
		if s.State.Phase == agent.Running && s.Action.Kind == "" {
			return ctx, nil
		}
	}
	return ctx, agent.ErrUnavailable
}

type adkGovernedTool struct {
	*adkExecution
	ref  commercetool.ToolRef
	name string
}

func (t adkGovernedTool) Info(context.Context) (*schema.ToolInfo, error) {
	if t.name == adkSourceAlias {
		if t.nativeContent() {
			return NativeContentSourceInfo(), nil
		}
		return &schema.ToolInfo{Name: t.name, Desc: "Read the authorized source for the bound product version"}, nil
	}
	return &schema.ToolInfo{Name: t.name, Desc: "Run the authorized tool for the bound business input"}, nil
}

// Generated solely from the accepted governed action, never from a
// destination record, scope, SKU or publication supplied by the model.
func adkToolArguments(a agent.Action) string {
	if a.ObservationInput == nil {
		return "{}"
	}
	raw, _ := json.Marshal(a.ObservationInput)
	return string(raw)
}

func (t adkGovernedTool) InvokableRun(ctx context.Context, arguments string, _ ...tool.Option) (string, error) {
	s := t.last
	// The Gateway derives input from the trusted Binding, not SDK arguments.
	validArguments := arguments == adkToolArguments(s.Action)
	if t.nativeContent() {
		validArguments = validNativeContentSourceArguments(arguments) && t.nativeSourceCall != ""
	}
	if !validArguments || s.Action.Kind != "tool" || !t.ready(ctx) || s.Action.Tool != t.ref {
		return "", agent.ErrUnavailable
	}
	t.tool(ctx, s)
	if s.State.Phase != agent.Running {
		return "", agent.ErrUnavailable
	}
	if t.nativeContent() {
		observation := &s.State.History[len(s.State.History)-1]
		observation.ProviderToolCallID = t.nativeSourceCall
		t.nativeSourceCall = ""
		return string(observation.Output), nil
	}
	return "Bound source read completed.", nil
}
