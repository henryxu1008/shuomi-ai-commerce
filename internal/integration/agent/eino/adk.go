package einoruntime

import (
	"bytes"
	"context"
	"errors"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

const (
	adkCheckpointFormat = "product-agent-adk-v1\x00"
	adkSourceAlias      = "inspect_product_source"
)

type adkCheckpoint struct{ *checkpointBuffer }

func (b adkCheckpoint) Get(ctx context.Context, key string) ([]byte, bool, error) {
	raw, found, err := b.checkpointBuffer.Get(ctx, key)
	if err != nil || !found {
		return raw, found, err
	}
	body, valid := bytes.CutPrefix(raw, []byte(adkCheckpointFormat))
	if !valid || len(body) == 0 {
		return nil, false, agent.ErrInvalid
	}
	return body, true, nil
}

func (b adkCheckpoint) Set(ctx context.Context, key string, raw []byte) error {
	if len(raw) == 0 {
		return agent.ErrInvalid
	}
	if len(raw) > agent.MaxStateBytes-len(adkCheckpointFormat) {
		b.tooLarge = true
		return agent.ErrInvalid
	}
	return b.checkpointBuffer.Set(ctx, key, append([]byte(adkCheckpointFormat), raw...))
}

// The ADK message is a scheduling signal. Accounting, evidence, validation,
// and the candidate all come from the same governed steps as the old runtime.
type adkContentExecution struct {
	adk.BaseChatModelAgentMiddleware
	*execution
	resuming bool
}

func (e *execution) runADK(ctx context.Context, resuming bool) error {
	driver := &adkContentExecution{execution: e, resuming: resuming}
	buf := adkCheckpoint{e.checkpoint}
	var tools adk.ToolsConfig
	if e.last.State.Request.ContentSelection.TitleOnly() {
		tools.ToolsNodeConfig.Tools = []tool.BaseTool{adkContentSource{driver}}
	}
	// The framework cap allows the first over-budget turn to be refused by
	// the original Usage guard, which owns the business stop reason.
	maxIterations := e.last.State.Request.Limits.ModelCalls + 1
	child, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "product_content_v1", Description: "Run a governed product-content decision",
		Model: driver, ToolsConfig: tools, MaxIterations: maxIterations,
		Handlers: []adk.ChatModelAgentMiddleware{driver},
	})
	if err != nil {
		return err
	}
	lifecycle, err := adk.NewLoopAgent(ctx, &adk.LoopAgentConfig{
		Name: "product_content_run_v1", Description: "Continue bounded product-content decisions",
		SubAgents: []adk.Agent{child}, MaxIterations: maxIterations,
	})
	if err != nil {
		return err
	}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: lifecycle, CheckPointStore: buf})
	var iter *adk.AsyncIterator[*adk.AgentEvent]
	if resuming {
		e.last.Next = "resume"
		iter, err = runner.Resume(ctx, e.record.State.RunID)
		if err != nil {
			return err
		}
	} else {
		if !driver.ready(ctx, "model") {
			return agent.ErrUnavailable
		}
		e.preRead(ctx, e.last)
		if e.last.Next != "pre_read" || e.last.State.Phase != agent.Running {
			return agent.ErrUnavailable
		}
		e.last.Next = "model"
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

func (d *adkContentExecution) ready(ctx context.Context, expected string) bool {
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

func (d *adkContentExecution) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	if d.resuming || !d.ready(ctx, "model") {
		return nil, agent.ErrUnavailable
	}
	s := d.last
	d.model(ctx, s)
	if s.State.Phase != agent.Running {
		return nil, agent.ErrUnavailable
	}
	if s.Next == "tool" {
		if !s.State.Request.ContentSelection.TitleOnly() || s.Action.Tool != d.runtime.config.ADKSourceTool {
			s.stop(agent.StopTool)
			return nil, agent.ErrUnavailable
		}
		return schema.AssistantMessage("", []schema.ToolCall{{
			ID: callID(s), Function: schema.FunctionCall{Name: adkSourceAlias, Arguments: "{}"},
		}}), nil
	}
	return schema.AssistantMessage("Governed decision received.", nil), nil
}

func (*adkContentExecution) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("product-content execution does not stream")
}

func (d *adkContentExecution) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return d, nil
}

func (d *adkContentExecution) AfterAgent(ctx context.Context, _ *adk.ChatModelAgentState) (context.Context, error) {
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

type adkContentSource struct{ *adkContentExecution }

func (adkContentSource) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: adkSourceAlias, Desc: "Read the authorized source for the bound product version"}, nil
}

func (t adkContentSource) InvokableRun(ctx context.Context, arguments string, _ ...tool.Option) (string, error) {
	s := t.last
	if arguments != "{}" || !t.ready(ctx, "tool") || s.Action.Tool != t.runtime.config.ADKSourceTool {
		return "", agent.ErrUnavailable
	}
	t.tool(ctx, s)
	if s.State.Phase != agent.Running || s.Next != "model" {
		return "", agent.ErrUnavailable
	}
	return "Bound source read completed.", nil
}
