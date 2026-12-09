package agentconfigpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

// CheckOwnIntakeUnknownHistory verifies the original receipt without returning a
// configuration that a caller could use to execute an old intake request.
func (s *Store) CheckOwnIntakeUnknownHistory(ctx context.Context, identity agent.ExecutionIdentity, run agent.Record) error {
	state := run.State
	scope := agent.Scope{OrganizationID: identity.OrganizationID, ActorID: identity.ActorID}
	if !identity.Valid() || state.Scope != scope {
		return agentconfig.ErrForbidden
	}
	if state.Phase != agent.Stopped || state.StopReason != agent.StopModelUnknown ||
		!agent.ValidID(state.PendingInvocationID) || len(run.Checkpoint) != 0 {
		return agentconfig.ErrUnavailable
	}
	row, err := s.loadSnapshotRow(ctx, scope, state.Request.ConfigurationSnapshotRef)
	if err != nil {
		return err
	}
	snapshot, err := snapshotViewWithTextCheck(row, validOwnIntakeUnknownHistory)
	if err != nil {
		return err
	}
	request := state.Request
	request.ConfigurationSnapshotRef = agent.ConfigurationSnapshotRef{}
	if snapshot.MemberID != identity.MemberID || request != snapshot.Request {
		return agentconfig.ErrForbidden
	}
	return nil
}

func validOwnIntakeUnknownHistory(snapshot agentconfig.Snapshot) bool {
	if snapshot.AgentID != agentconfig.OwnIntakeAgentID || snapshot.AgentVersion != "v1.0.0" ||
		snapshot.Request.RuntimeVersion != "" || snapshot.Request.PromptVersion != "own-product-intake-prompt-v1" ||
		snapshot.ExecutionModelProfile.PromptVersion != snapshot.Request.PromptVersion ||
		snapshot.ExecutionModelProfile.OutputSchemaVersion != "own-product-intake-candidate-v1" ||
		snapshot.Template != nil || snapshot.ImageAnalysis != nil {
		return false
	}
	// Validate the shared shape on a copy. The original versions still have to
	// match the Run and are never returned to the execution path.
	snapshot.AgentVersion = agentconfig.OwnIntakeAgentVersion
	snapshot.Request.PromptVersion = agentconfig.OwnIntakePromptVersion
	snapshot.ExecutionModelProfile.PromptVersion = agentconfig.OwnIntakePromptVersion
	snapshot.ExecutionModelProfile.OutputSchemaVersion = agentconfig.OwnIntakeActionVersion
	return validStoredTextConfiguration(snapshot)
}
