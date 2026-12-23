package httpapi

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	runstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// readDecisionRun recovers the original record; each domain still owns who may see it.
func readDecisionRun(ctx context.Context, contextID, key, kind string, definition commercetool.AgentRef,
	currentIdentity func(context.Context) (agent.ExecutionIdentity, error), store *runstore.Store, configuration *configstore.Store,
	authorizeHistory func(context.Context, agent.Binding) (collection.Scope, error),
) (agent.Record, agentconfig.Snapshot, error) {
	run, frozen, e := loadAuthorizedDecisionRun(ctx, contextID, key, kind, definition, currentIdentity, store, configuration, authorizeHistory)
	if e != nil {
		return run, frozen, e
	}
	// Only the existing Agent expiration owner fences an abandoned runtime.
	// This never redispatches a model or resolves uncertain charges by guessing.
	if now := time.Now(); decisionReadbackExpired(&run.State, now) {
		run, e = store.FinalizeExpiredRunning(ctx, frozen.Scope, run.State.Request.Binding, key, run.State.Revision, now)
	}
	return run, frozen, e
}

// loadAuthorizedDecisionRun is also used by read-only consumers. It must never finalize or dispatch.
func loadAuthorizedDecisionRun(ctx context.Context, contextID, key, kind string, definition commercetool.AgentRef,
	currentIdentity func(context.Context) (agent.ExecutionIdentity, error), store *runstore.Store, configuration *configstore.Store,
	authorizeHistory func(context.Context, agent.Binding) (collection.Scope, error),
) (agent.Record, agentconfig.Snapshot, error) {
	if !agentconfig.UUID(contextID) || !agentconfig.UUID(key) {
		return agent.Record{}, agentconfig.Snapshot{}, agent.ErrInvalid
	}
	id, e := currentIdentity(ctx)
	if e != nil {
		return agent.Record{}, agentconfig.Snapshot{}, e
	}
	if store == nil || configuration == nil {
		return agent.Record{}, agentconfig.Snapshot{}, agent.ErrUnavailable
	}
	scope := agent.Scope{OrganizationID: id.OrganizationID, ActorID: id.ActorID}
	run, found, e := store.LookupContext(ctx, scope, kind, contextID, key)
	if e != nil {
		return run, agentconfig.Snapshot{}, e
	}
	if !found {
		return run, agentconfig.Snapshot{}, agentconfig.ErrNotFound
	}
	frozen, e := configuration.LoadSnapshot(ctx, scope, run.State.Request.ConfigurationSnapshotRef)
	if e != nil {
		return run, frozen, e
	}
	expected := run.State.Request
	expected.ConfigurationSnapshotRef = agent.ConfigurationSnapshotRef{}
	if frozen.Scope != scope || frozen.MemberID != id.MemberID ||
		frozen.AgentID != definition.ID || frozen.AgentVersion != definition.Version ||
		frozen.Request != expected || expected.Binding.ContextID != contextID || expected.Key != key {
		return run, frozen, agent.ErrConflict
	}
	current, e := authorizeHistory(ctx, expected.Binding)
	if e == nil && current != (collection.Scope{OrganizationID: id.OrganizationID, ActorID: id.ActorID, MemberID: id.MemberID}) {
		e = agentconfig.ErrForbidden
	}
	if e != nil {
		return run, frozen, e
	}
	return run, frozen, nil
}

func decisionReadbackExpired(state *agent.State, now time.Time) bool {
	return state.Phase == agent.Running && now.After(state.Deadline.Add(30*time.Second))
}
