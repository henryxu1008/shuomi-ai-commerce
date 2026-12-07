package einoruntime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
	open := postgresRuntimeStore(t)
	runtime, request, model, tools, validator := adkRuntimeFixture(t,
		agent.Action{Kind: "tool", Tool: sourceevidenceinspect.Definition().Ref},
		agent.Action{Kind: "interrupt", Unresolved: []string{"Confirm the material"}},
		proposal("supported title"),
	)
	request.Limits.ModelCalls = 3
	runtime.config.Store = open()
	ctx := context.Background()
	paused, err := runtime.Start(ctx, request)
	require.NoError(t, err)
	require.Equal(t, agent.Interrupted, paused.State.Phase, paused.State.StopReason)
	require.True(t, strings.HasPrefix(string(paused.Checkpoint), adkCheckpointFormat))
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
