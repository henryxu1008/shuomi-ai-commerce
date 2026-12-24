// Package commercegoal assembles the existing governed runtime for ordinary
// Chat's commerce task. It owns no credentials, permissions or durable state.
package commercegoal

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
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
func Request(key string, binding agent.Binding, prompt string, limits agent.Limits) agent.Request {
	return agent.Request{Key: key, Binding: binding, GoalSummary: prompt, Limits: limits, RuntimeVersion: agent.RuntimeADKV2, PolicyVersion: "commerce-goal-v1", PromptVersion: "commerce-chat-v1"}
}

// Dependencies are supplied only after the original message admission. Tool
// invocations and disclosures must still pass the caller's fresh checks.
type Dependencies struct {
	BindModel func(context.Context) (agent.GovernedModel, error)
	Gateway   interface {
		BoundDefinitions() []commercetool.Definition
		agent.ObservationToolGateway
	}
	Revalidate func(context.Context, agent.Binding, []agent.Observation) error
	Authorizer agent.Authorizer
	Store      agent.Store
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
	runtime, err := einoruntime.New(einoruntime.Config{
		Definition: Definition(), Tools: d.Gateway.BoundDefinitions(), Model: model, Gateway: d.Gateway,
		GoalModelRefs: goalread.ModelRefs, GoalModelOutput: goalread.ModelOutput, GoalAuthorizeObservations: d.Revalidate,
		DomainProposalKind: goalresult.Kind, DomainValidator: goalresult.Validator{LocalRefs: goalread.LocalRefs},
		Authorizer: d.Authorizer, Store: d.Store,
	})
	if err != nil {
		return agent.Record{}, false, err
	}
	return runtime.StartWithClaimAttempt(ctx, request)
}
