package einoruntime

import (
	"bytes"
	"context"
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
	resuming bool
	aliases  map[commercetool.ToolRef]string
}

func (e *execution) runADK(ctx context.Context, resuming bool) error {
	request := e.last.State.Request
	driver := &adkExecution{execution: e, resuming: resuming}
	checkpointFormat, childName, loopName := adkV2CheckpointFormat, "governed_agent_v2", "governed_agent_run_v2"
	// The framework cap allows the first over-budget turn to be refused by
	// the original Usage guard, which owns the business stop reason.
	maxIterations := min(request.Limits.ModelCalls, request.Limits.Steps) + 1
	if request.RuntimeVersion == agent.RuntimeADKV1 {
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
		e.last.Next = "resume"
		iter, err = runner.Resume(ctx, e.record.State.RunID)
		if err != nil {
			return err
		}
	} else {
		if !driver.prepareModel(ctx) {
			return agent.ErrUnavailable
		}
		iter = runner.Query(ctx, "Execute the admitted product-content decision.", adk.WithCheckPointID(e.record.State.RunID))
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
	if interrupted && e.last.Next == "resume" && e.checkpoint.saved && !driver.resuming &&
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
	if !d.ready(ctx, "model") {
		return false
	}
	if len(d.runtime.config.PreReadTools) == 0 {
		return true
	}
	d.preRead(ctx, d.last)
	for d.last.Next == "pre_read" && d.ready(ctx, "pre_read") {
		d.preRead(ctx, d.last)
	}
	return d.last.Next == "model" && d.last.State.Phase == agent.Running
}

func (d *adkExecution) nativeTools() []tool.BaseTool {
	request, config := d.last.State.Request, d.runtime.config
	d.aliases = make(map[commercetool.ToolRef]string)
	if request.RuntimeVersion == agent.RuntimeADKV1 {
		if !request.ContentSelection.TitleOnly() {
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

func (d *adkExecution) ready(ctx context.Context, expected string) bool {
	s := d.last
	if s.State.Phase != agent.Running || s.Next != expected {
		return false
	}
	if !fits(s, agent.MaxStateBytes-stateHeadroom) {
		s.stop(agent.StopTooLarge)
		return false
	}
	return d.guard(ctx, s)
}

func (d *adkExecution) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	if d.resuming || !d.ready(ctx, "model") {
		return nil, agent.ErrUnavailable
	}
	s := d.last
	d.model(ctx, s)
	if s.State.Phase != agent.Running {
		return nil, agent.ErrUnavailable
	}
	if s.Next == "tool" {
		name, allowed := d.aliases[s.Action.Tool]
		if !allowed {
			s.stop(agent.StopTool)
			return nil, agent.ErrUnavailable
		}
		return schema.AssistantMessage("", []schema.ToolCall{{
			ID: callID(s), Function: schema.FunctionCall{Name: name, Arguments: "{}"},
		}}), nil
	}
	return schema.AssistantMessage("Governed decision received.", nil), nil
}

func (*adkExecution) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("governed agent execution does not stream")
}

func (d *adkExecution) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return d, nil
}

func (d *adkExecution) AfterAgent(ctx context.Context, _ *adk.ChatModelAgentState) (context.Context, error) {
	s := d.last
	if interrupted, hasState, runID := compose.GetInterruptState[string](ctx); interrupted {
		if !d.resuming || !hasState || runID != s.State.RunID || !d.ready(ctx, "resume") ||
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
	if s.Next == "script" {
		if !d.ready(ctx, "script") {
			return ctx, agent.ErrUnavailable
		}
		d.script(ctx, s)
	}
	switch s.Next {
	case "resume":
		if !d.resuming && d.ready(ctx, "resume") && s.State.PendingInvocationID == "" {
			return ctx, compose.StatefulInterrupt(ctx, "product_content_feedback", s.State.RunID)
		}
	case "validate":
		if !d.ready(ctx, "validate") {
			return ctx, agent.ErrUnavailable
		}
		d.validate(ctx, s)
		if s.State.Phase == agent.HumanReviewRequired {
			return ctx, adk.SendEvent(ctx, &adk.AgentEvent{Action: adk.NewExitAction()})
		}
		if s.State.Phase == agent.Running && s.Next == "model" {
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
		return &schema.ToolInfo{Name: t.name, Desc: "Read the authorized source for the bound product version"}, nil
	}
	return &schema.ToolInfo{Name: t.name, Desc: "Run the authorized tool for the bound business input"}, nil
}

func (t adkGovernedTool) InvokableRun(ctx context.Context, arguments string, _ ...tool.Option) (string, error) {
	s := t.last
	if arguments != "{}" || !t.ready(ctx, "tool") || s.Action.Tool != t.ref {
		return "", agent.ErrUnavailable
	}
	t.tool(ctx, s)
	if s.State.Phase != agent.Running || s.Next != "model" {
		return "", agent.ErrUnavailable
	}
	return "Bound source read completed.", nil
}
