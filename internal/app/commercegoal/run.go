// Package commercegoal assembles the existing governed runtime for ordinary
// Chat's commerce task. It owns no credentials, permissions or durable state.
package commercegoal

import (
	"context"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

// Definition is the approved menu, not a list of everything the domain exports.
// Its order is also part of what the model sees. The registry and runner both
// use this definition; a new tool registration alone does not grant access.
func Definition() commercetool.AgentDefinition {
	return commercetool.AgentDefinition{ID: "commerce.chat", Version: "v1.0.0",
		AllowedTools: []commercetool.ToolRef{goalread.DiscoverRef(), goalread.SamplesRef(), goalread.InspectRef(), goalread.AssessmentRef()}}
}

// Request recreates the same frozen request for dispatch and readback. It
// does not bind a model, read credentials, or begin a run.
func Request(key string, binding agent.Binding, prompt string, limits agent.Limits, models ...ai.ModelProfile) agent.Request {
	request := agent.Request{Key: key, Binding: binding, GoalSummary: prompt, Limits: limits, RuntimeVersion: agent.RuntimeADKV2, PolicyVersion: "commerce-goal-v1", PromptVersion: "commerce-chat-v1"}
	if len(models) == 1 {
		if models[0].OutputSchemaVersion == ai.CommerceDecisionSchemaV2 {
			request.PromptVersion = "commerce-chat-v2"
		}
		if models[0].LongCommerceReplies() {
			request.PolicyVersion = goalresult.LongReplyPolicy
		}
	}
	return request
}

// Dependencies are supplied only after the original message admission. Tool
// invocations and disclosures must still pass the caller's fresh checks.
type Dependencies struct {
	BindModel func(context.Context) (agent.GovernedModel, error)
	Gateway   interface {
		BoundDefinitions() []commercetool.Definition
		agent.ObservationToolGateway
	}
	// LocalSamples is the native text-only Chat composition, not a data grant.
	LocalSamples         bool
	AuthorizePreparation func(context.Context) bool
	Revalidate           func(context.Context, agent.Binding, []agent.Observation) error
	Authorizer           agent.Authorizer
	Store                agent.Store
}

// Start preserves the original claim boundary: even an ambiguous store claim
// is attempted. A model-binding or construction failure is not.
func Start(ctx context.Context, request agent.Request, d Dependencies) (agent.Record, bool, error) {
	if d.BindModel == nil || d.Gateway == nil || d.Revalidate == nil {
		return agent.Record{}, false, agent.ErrUnavailable
	}
	model, err := d.BindModel(ctx)
	if err != nil {
		return agent.Record{}, false, err
	}
	definitions := d.Gateway.BoundDefinitions()
	var localRead *einoruntime.LocalGoalReadPlan
	if d.LocalSamples {
		intent, root, description := goalread.LocalSamplesRootRead()
		compare, compareDescription := goalread.LocalInspectRootRead()
		definitions = slices.Clone(definitions)
		for i := range definitions {
			if definitions[i].Ref == root {
				definitions[i].Description = "Discover eligible active private research projects. If none are visible, also check recent already saved queries locally; never start acquisition or infer matching keyword or market demand."
			} else if definitions[i].Ref == intent {
				definitions[i].Description = description
			} else if definitions[i].Ref == compare {
				definitions[i].Description = compareDescription
			}
		}
		localRead = &einoruntime.LocalGoalReadPlan{
			IntentTool: intent, RootTool: root, Marker: []byte(goalread.LocalSamplesIntent), Followup: goalread.LocalSamplesInput,
			FinalIntentTool: compare, FinalMarker: []byte(goalread.LocalInspectIntent), FinalFollowup: goalread.LocalInspectInput,
		}
	}
	validator := goalresult.Validator{LocalRefs: goalread.LocalRefs, DescribeSource: goalread.DescribeSource}
	if request.PromptVersion == "commerce-chat-v2" && d.AuthorizePreparation != nil {
		validator.Prepare = func(ctx context.Context, p goalresult.Preparation, notes string) bool {
			_, ok := ownCandidate(p, notes)
			return ok && d.AuthorizePreparation(ctx)
		}
	}
	runtime, err := einoruntime.New(einoruntime.Config{
		Definition: Definition(), Tools: definitions, Model: model, Gateway: d.Gateway, LocalGoalRead: localRead,
		GoalModelRefs: goalread.ModelRefs, GoalModelOutput: goalread.ModelOutput, GoalAuthorizeObservations: d.Revalidate,
		DomainProposalKind: goalresult.Kind, DomainValidator: validator,
		// This policy already received and settled its bounded result. Failed
		// local validation must not send the identical input to the provider again.
		StopOnInvalidCandidate: func(checked agent.Request) bool { return checked.PolicyVersion == goalresult.LongReplyPolicy },
		Authorizer:             d.Authorizer, Store: d.Store,
	})
	if err != nil {
		return agent.Record{}, false, err
	}
	return runtime.StartWithClaimAttempt(ctx, request)
}
