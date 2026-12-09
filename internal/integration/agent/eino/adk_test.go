package einoruntime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
	"github.com/stretchr/testify/require"
)

func TestRuntimeRejectsUnknownFrozenExecutionVersionBeforeClaim(t *testing.T) {
	runtime, request, model, tools, _, _, store := fixture(t, proposal("supported title"))
	require.NoError(t, json.Unmarshal([]byte("{\"RuntimeVersion\":\"unknown-engine-v1\"}"), &request))
	_, attempted, err := runtime.StartWithClaimAttempt(context.Background(), request)
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.False(t, attempted)
	require.Zero(t, model.calls)
	require.Zero(t, tools.calls)
	require.False(t, store.exists)
}

func TestRuntimeRejectsRetiredComposeBeforeClaim(t *testing.T) {
	runtime, request, model, tools, _, _, store := fixture(t, proposal("original title"))
	request.RuntimeVersion = ""
	_, attempted, err := runtime.StartWithClaimAttempt(context.Background(), request)
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.False(t, attempted)
	require.Zero(t, model.calls)
	require.Zero(t, tools.calls)
	require.False(t, store.exists)
}

func TestADKCheckpointRejectsOversizedPayload(t *testing.T) {
	buffer := &checkpointBuffer{key: "run"}
	checkpoint := adkCheckpoint{checkpointBuffer: buffer, format: adkV2CheckpointFormat}
	err := checkpoint.Set(context.Background(), "run", make([]byte, agent.MaxStateBytes))
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.True(t, buffer.tooLarge)
	require.False(t, buffer.saved)
	require.Empty(t, buffer.data)
}

func adkRuntimeFixture(t *testing.T, actions ...agent.Action) (*Runtime, agent.Request, *fakeModel, *fakeTools, *fakeValidator) {
	t.Helper()
	base, request, model, tools, validator, _, _ := fixture(t, actions...)
	config := base.config
	config.PreReadTools = []commercetool.ToolRef{canonicalinspect.Definition().Ref}
	source := sourceevidenceinspect.Definition()
	config.Tools = append(config.Tools, source)
	config.Definition.AllowedTools = append(config.Definition.AllowedTools, source.Ref)
	config.ADKSourceTool = source.Ref
	runtime, err := New(config)
	require.NoError(t, err)
	request.RuntimeVersion = agent.RuntimeADKV1
	request.PolicyVersion = reviewproposal.ContentPolicyVersion
	request.ContentSelection = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
	request.Limits.Steps, request.Limits.ModelCalls = 8, 2
	return runtime, request, model, tools, validator
}

func TestADKModelEnforcesTheNativeToolSet(t *testing.T) {
	ctx := context.Background()
	source := &schema.ToolInfo{Name: adkSourceAlias}
	unadmitted := &schema.ToolInfo{Name: "unadmitted_tool"}
	for _, test := range []struct {
		name     string
		tools    []*schema.ToolInfo
		extra    einomodel.Option
		extraSet bool
	}{
		{name: "unknown", tools: []*schema.ToolInfo{unadmitted}},
		{name: "missing"},
		{name: "nil tool", tools: []*schema.ToolInfo{nil}},
		{name: "duplicate", tools: []*schema.ToolInfo{source, source}},
		{name: "deferred", tools: []*schema.ToolInfo{source}, extra: einomodel.WithDeferredTools([]*schema.ToolInfo{unadmitted}), extraSet: true},
		{name: "search", tools: []*schema.ToolInfo{source}, extra: einomodel.WithToolSearchTool(unadmitted), extraSet: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			driver, supplier, gateway := adkModelFixture(t, "model")
			options := []einomodel.Option{einomodel.WithTools(test.tools)}
			if test.extraSet {
				options = append(options, test.extra)
			} else {
				_, err := driver.WithTools(test.tools)
				require.ErrorIs(t, err, agent.ErrInvalid)
			}
			_, err := driver.Generate(ctx, nil, options...)
			require.ErrorIs(t, err, agent.ErrInvalid)
			require.Equal(t, agent.StopTool, driver.last.State.StopReason)
			require.Zero(t, supplier.calls)
			require.Zero(t, gateway.calls)
			require.Empty(t, driver.last.State.History)
			require.Empty(t, driver.last.State.PendingInvocationID)
		})
	}
}

func TestADKModelUsesGovernedStateInsteadOfComposeRouteOrSDKMessages(t *testing.T) {
	driver, supplier, gateway := adkModelFixture(t, "unused_legacy_route")
	tools := []*schema.ToolInfo{{Name: adkSourceAlias}}
	model, err := driver.WithTools(tools)
	require.NoError(t, err)
	message, err := model.Generate(context.Background(), []*schema.Message{schema.UserMessage("untrusted SDK message")}, einomodel.WithTools(tools))
	require.NoError(t, err)
	require.Empty(t, message.ToolCalls)
	require.Equal(t, "propose", driver.last.Action.Kind)
	require.Equal(t, 1, supplier.calls)
	require.Zero(t, gateway.calls)
	require.Equal(t, driver.record.State.Request.Binding, supplier.lastInput.Binding)
	require.Empty(t, supplier.lastInput.UserFeedback)
	require.Empty(t, supplier.lastInput.History)
}

func adkModelFixture(t *testing.T, legacyRoute string) (*adkExecution, *fakeModel, *fakeTools) {
	t.Helper()
	runtime, request, supplier, gateway, _ := adkRuntimeFixture(t, proposal("supported title"))
	scope, err := runtime.config.Authorizer.Authorize(context.Background(), request.Binding)
	require.NoError(t, err)
	state := agent.State{RunID: "run-1", Scope: scope, Request: request, Phase: agent.Running}
	driver := &adkExecution{execution: &execution{runtime: runtime, record: agent.Record{State: state}, last: &flowState{State: state, Next: legacyRoute}}}
	driver.nativeTools()
	return driver, supplier, gateway
}

func TestADKRuntimeDispatchesOnlyGovernedSourceReads(t *testing.T) {
	source := sourceevidenceinspect.Definition().Ref
	runtime, request, model, tools, validator := adkRuntimeFixture(t,
		agent.Action{Kind: "tool", Tool: source},
		proposal("supported title"),
	)
	result, err := runtime.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.HumanReviewRequired, result.State.Phase, result.State.StopReason)
	require.True(t, result.State.Validation.Valid)
	require.Empty(t, result.Checkpoint)
	require.Equal(t, 2, model.calls)
	require.Equal(t, 2, tools.calls)
	require.Equal(t, 1, validator.calls)
	require.Equal(t, request.Binding, tools.last)
	require.Equal(t, source, model.lastInput.History[2].Tool)
	require.Equal(t, commercetool.AuditStatusRecorded, model.lastInput.History[2].AuditStatus)
	require.Equal(t, result.State.RunID+":step:3", model.lastInput.History[2].CallID)
}

func TestADKRuntimeCheckpointAcrossNewStoreConnections(t *testing.T) {
	for _, version := range []struct {
		runtime agent.RuntimeVersion
		format  string
	}{{agent.RuntimeADKV1, adkCheckpointFormat}, {agent.RuntimeADKV2, adkV2CheckpointFormat}} {
		t.Run(string(version.runtime), func(t *testing.T) {
			testADKRuntimeCheckpointAcrossNewStoreConnections(t, version.runtime, version.format)
		})
	}
}

func testADKRuntimeCheckpointAcrossNewStoreConnections(t *testing.T, version agent.RuntimeVersion, format string) {
	t.Helper()
	open := postgresRuntimeStore(t)
	runtime, request, model, tools, validator := adkRuntimeFixture(t,
		agent.Action{Kind: "tool", Tool: sourceevidenceinspect.Definition().Ref},
		agent.Action{Kind: "interrupt", Unresolved: []string{"Confirm the material"}},
		proposal("supported title"),
	)
	request.RuntimeVersion = version
	request.Limits.ModelCalls = 3
	runtime.config.Store = open()
	ctx := context.Background()
	paused, err := runtime.Start(ctx, request)
	require.NoError(t, err)
	require.Equal(t, agent.Interrupted, paused.State.Phase, paused.State.StopReason)
	require.True(t, strings.HasPrefix(string(paused.Checkpoint), format))
	require.Equal(t, 2, model.calls)
	require.Equal(t, 2, tools.calls)
	require.Empty(t, paused.State.PendingInvocationID)

	config := runtime.config
	config.Store = open()
	next, err := New(config)
	require.NoError(t, err)
	_, err = next.Resume(ctx, request, paused.State.Revision-1, "stale revision")
	require.ErrorIs(t, err, agent.ErrConflict)
	require.Equal(t, 2, model.calls)
	resumed, err := next.Resume(ctx, request, paused.State.Revision, "Confirm the original material")
	require.NoError(t, err)
	require.Equal(t, agent.HumanReviewRequired, resumed.State.Phase, resumed.State.StopReason)
	require.Empty(t, resumed.Checkpoint)
	require.Equal(t, paused.State.RunID, resumed.State.RunID)
	require.Equal(t, paused.State.Request, resumed.State.Request)
	require.Equal(t, paused.State.Deadline, resumed.State.Deadline)
	require.Equal(t, paused.State.History, resumed.State.History[:len(paused.State.History)])
	require.Equal(t, sourceevidenceinspect.Definition().Ref, resumed.State.History[2].Tool)
	require.Equal(t, "Confirm the original material", model.lastFeedback)
	require.Equal(t, 3, model.calls)
	require.Equal(t, 2, tools.calls)
	require.Equal(t, 1, validator.calls)
	replayed, err := runtime.Start(ctx, request)
	require.NoError(t, err)
	require.Equal(t, resumed, replayed)
	require.Equal(t, 3, model.calls)
}

func TestUnifiedADKRunsDomainToolsThroughOriginalOwners(t *testing.T) {
	ref := canonicalinspect.Definition().Ref
	runtime, request, model, validator, _ := listingDomainFixture(t,
		agent.Action{Kind: "tool", Tool: ref}, domainProposalFixture())
	request.RuntimeVersion = agent.RuntimeADKV2
	result, err := runtime.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.HumanReviewRequired, result.State.Phase, result.State.StopReason)
	require.True(t, result.State.Validation.Valid)
	require.Equal(t, 2, model.calls)
	require.Equal(t, ref, model.lastInput.History[1].Tool)
	require.Equal(t, commercetool.AuditStatusRecorded, model.lastInput.History[1].AuditStatus)
	require.Equal(t, 1, validator.calls)
}

func TestUnifiedADKRejectsUnregisteredToolBeforeRead(t *testing.T) {
	ref := canonicalinspect.Definition().Ref
	ref.Version = "v99.0.0"
	runtime, request, model, validator, _ := listingDomainFixture(t,
		agent.Action{Kind: "tool", Tool: ref}, domainProposalFixture())
	request.RuntimeVersion = agent.RuntimeADKV2
	result, err := runtime.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.StopTool, result.State.StopReason)
	require.Zero(t, runtime.config.Gateway.(*fakeTools).calls)
	require.Zero(t, validator.calls)
	require.Equal(t, 1, model.calls)
}

func TestUnifiedADKCompletesBothFixedReadsBeforeSingleDecision(t *testing.T) {
	base, request, model, tools, validator, _ := readonlyRuntime(t)
	source := sourceevidenceinspect.Definition()
	config := base.config
	config.Definition.AllowedTools = append(config.Definition.AllowedTools, source.Ref)
	config.Tools = append(config.Tools, source)
	config.PreReadTools = append(config.PreReadTools, source.Ref)
	runtime, err := New(config)
	require.NoError(t, err)
	request.RuntimeVersion = agent.RuntimeADKV2
	result, err := runtime.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.HumanReviewRequired, result.State.Phase, result.State.StopReason)
	require.Equal(t, 2, tools.calls)
	require.Equal(t, 1, model.calls)
	require.Equal(t, 1, validator.calls)
	require.Len(t, model.lastInput.History, 2)
	for i, observed := range model.lastInput.History {
		require.Equal(t, config.PreReadTools[i], observed.Tool)
		require.Equal(t, commercetool.AuditStatusRecorded, observed.AuditStatus)
	}
	_, err = runtime.Resume(context.Background(), request, result.State.Revision, "retry")
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.Equal(t, 1, model.calls)
}
