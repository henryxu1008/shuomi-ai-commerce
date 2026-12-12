package einoruntime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
	"github.com/stretchr/testify/require"
)

type nativeContentValidator func(context.Context, agent.Request, reviewproposal.Candidate, []agent.Observation) (agent.Validation, error)

func (f nativeContentValidator) Validate(ctx context.Context, request agent.Request, candidate reviewproposal.Candidate, history []agent.Observation) (agent.Validation, error) {
	return f(ctx, request, candidate, history)
}

func TestNativeContentSkillsUseTheSameADKRuntime(t *testing.T) {
	base, request, oldModel, gateway, _ := adkRuntimeFixture(t)
	config := base.config
	alternate := canonicalinspect.Definition()
	alternate.Ref.ID = "product.fixture-alternate.inspect"
	config.Tools = append(config.Tools, alternate)
	config.Definition.AllowedTools = append(config.Definition.AllowedTools, alternate.Ref)
	open := postgresRuntimeStore(t)
	config.Store = open()
	validationCalls := 0
	config.Validator = nativeContentValidator(func(_ context.Context, request agent.Request, candidate reviewproposal.Candidate, _ []agent.Observation) (agent.Validation, error) {
		validationCalls++
		require.Len(t, candidate.Changes, 1)
		require.Equal(t, request.ContentSelection.Fields(), []string{candidate.Changes[0].Field})
		return agent.Validation{Valid: true, PolicyVersion: request.PolicyVersion}, nil
	})
	titleShape := json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}},"required":["title"],"additionalProperties":false}`)
	descriptionShape := json.RawMessage(`{"oneOf":[{"type":"object","properties":{"description":{"type":"string"}},"required":["description"],"additionalProperties":false},{"type":"object","properties":{"missing":{"type":"string"}},"required":["missing"],"additionalProperties":false}]}`)
	config.NativeContentSkills = map[string]NativeContentSkill{
		"test-title-v1": {
			SystemPrompt: "Draft a title.",
			OutputSchema: titleShape,
			Allows:       func(r agent.Request) bool { return r.ContentSelection.TitleOnly() },
			Decode: func(_ agent.ModelInput, output string) (agent.Action, error) {
				var value struct{ Title string }
				if err := json.Unmarshal([]byte(output), &value); err != nil || value.Title == "" {
					return agent.Action{}, agent.ErrInvalid
				}
				return proposal(value.Title), nil
			},
		},
		"test-description-v1": {
			SystemPrompt: "Draft a description from the saved source.",
			OutputSchema: descriptionShape, UseSourceTool: true,
			Allows: func(r agent.Request) bool { return r.ContentSelection.DescriptionOnly() },
			Decode: func(_ agent.ModelInput, output string) (agent.Action, error) {
				var value struct{ Description, Missing string }
				if err := json.Unmarshal([]byte(output), &value); err != nil || (value.Description == "") == (value.Missing == "") {
					return agent.Action{}, agent.ErrInvalid
				}
				if value.Missing != "" {
					return agent.Action{Kind: "interrupt", Unresolved: []string{value.Missing}}, nil
				}
				return agent.Action{Kind: "propose", Candidate: reviewproposal.Candidate{
					Changes: []reviewproposal.FieldChange{{Field: "description", Value: value.Description, EvidenceIDs: []string{"evidence1"}}},
				}}, nil
			},
		},
	}
	roundsByRun := make(map[string]int)
	config.NativeContent = func(_ context.Context, in agent.ModelInput, round NativeContentRound) (*schema.Message, error) {
		roundsByRun[in.AgentRunID]++
		require.NotEmpty(t, in.InvocationID)
		require.Equal(t, canonicalinspect.Definition().Ref, in.History[0].Tool)
		var reply *schema.Message
		switch in.PromptVersion {
		case "test-title-v1":
			require.Empty(t, round.Tools)
			require.JSONEq(t, string(titleShape), string(round.OutputSchema))
			require.Equal(t, "Draft a title.", round.Messages[0].Content)
			reply = schema.AssistantMessage(`{"title":"Travel bottle"}`, nil)
		case "test-description-v1":
			require.JSONEq(t, string(descriptionShape), string(round.OutputSchema))
			if roundsByRun[in.AgentRunID] == 1 {
				require.Len(t, round.Tools, 1)
				require.Equal(t, adkSourceAlias, round.Tools[0].Name)
				reply = schema.AssistantMessage("", []schema.ToolCall{{
					ID: "source-1", Type: "function", Function: schema.FunctionCall{Name: adkSourceAlias, Arguments: "{}"},
				}})
			} else {
				require.Empty(t, round.Tools)
				last := round.Messages[len(round.Messages)-1]
				if roundsByRun[in.AgentRunID] == 3 {
					require.Equal(t, schema.User, last.Role)
					require.Contains(t, last.Content, "Use the recorded material.")
					last = round.Messages[len(round.Messages)-3]
				}
				require.Equal(t, schema.Tool, last.Role)
				require.Equal(t, "source-1", last.ToolCallID)
				found := false
				for _, observed := range in.History {
					if observed.Tool == sourceevidenceinspect.Definition().Ref && observed.ProviderToolCallID == last.ToolCallID {
						require.Equal(t, string(observed.Output), last.Content)
						found = true
					}
				}
				require.True(t, found)
				reply = schema.AssistantMessage(`{"missing":"Confirm the material wording."}`, nil)
				if roundsByRun[in.AgentRunID] == 3 {
					reply = schema.AssistantMessage(`{"description":"Travel bottle with a manual flip lid."}`, nil)
				}
			}
		default:
			t.Fatalf("unexpected skill %s", in.PromptVersion)
		}
		reply.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{TotalTokens: 15}}
		return reply, nil
	}
	runtime, err := New(config)
	require.NoError(t, err)
	request.RuntimeVersion = agent.RuntimeADKNativeContentV1
	request.ManualReviewOnly = true
	request.Limits.ModelCalls, request.Limits.Tokens, request.Limits.CostMicros, request.Limits.Currency = 0, 0, 0, ""
	request.Binding.TargetPlatform = "product"
	request.Key, request.PromptVersion = "title-key", "test-title-v1"

	title, err := runtime.Start(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, agent.HumanReviewRequired, title.State.Phase, title.State.StopReason)
	require.Equal(t, "title", title.State.Candidate.Changes[0].Field)
	require.Equal(t, 1, roundsByRun[title.State.RunID])
	require.Equal(t, 1, gateway.calls)

	request.Key, request.PromptVersion = "description-key", "test-description-v1"
	request.ContentSelection = reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
	paused, err := runtime.Start(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, agent.Interrupted, paused.State.Phase, paused.State.StopReason)
	require.NotEmpty(t, paused.Checkpoint)
	require.Equal(t, 2, roundsByRun[paused.State.RunID])

	wrongPreRead := config
	wrongPreRead.Store = open()
	wrongPreRead.PreReadTools = []commercetool.ToolRef{alternate.Ref}
	changedPreRead, err := New(wrongPreRead)
	require.NoError(t, err)
	_, err = changedPreRead.Resume(t.Context(), request, paused.State.Revision, "Use the recorded material.")
	require.ErrorIs(t, err, agent.ErrConflict)
	require.Equal(t, 2, roundsByRun[paused.State.RunID])

	config.Store = open()
	restarted, err := New(config)
	require.NoError(t, err)
	description, err := restarted.Resume(t.Context(), request, paused.State.Revision, "Use the recorded material.")
	require.NoError(t, err)
	require.Equal(t, paused.State.RunID, description.State.RunID)
	require.Equal(t, agent.HumanReviewRequired, description.State.Phase, description.State.StopReason)
	require.Equal(t, "description", description.State.Candidate.Changes[0].Field)
	require.Equal(t, 3, roundsByRun[description.State.RunID])
	require.Equal(t, 3, gateway.calls)
	require.Zero(t, oldModel.calls)
	require.Equal(t, 2, validationCalls)
	require.Equal(t, commercetool.AuditStatusRecorded, description.State.History[2].AuditStatus)

	replayed, err := restarted.Start(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, description, replayed)
	require.Equal(t, 3, roundsByRun[description.State.RunID])

	skill := config.NativeContentSkills[request.PromptVersion]
	skill.OutputSchema = json.RawMessage(`{"type":"object"}`)
	config.NativeContentSkills[request.PromptVersion] = skill
	drifted, err := New(config)
	require.NoError(t, err)
	_, err = drifted.Start(t.Context(), request)
	require.ErrorIs(t, err, agent.ErrConflict)
	require.Equal(t, 3, roundsByRun[description.State.RunID])
}
