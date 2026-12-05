package agentpersistence

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/stretchr/testify/require"
)

func TestProjectStopFencesFirstStartAndResume(t *testing.T) {
	_, s := storeFixture(t)
	ctx := context.Background()
	before := initialRecord()

	stop, err := s.StopProjectExecution(ctx, before.State.Scope, before.State.Request)
	require.NoError(t, err)
	require.Nil(t, stop.Run)
	replay, err := s.StopProjectExecution(ctx, before.State.Scope, before.State.Request)
	require.NoError(t, err)
	require.Equal(t, stop, replay)

	_, acquired, err := s.Claim(ctx, before, 0)
	require.ErrorIs(t, err, agent.ErrProjectExecutionStopped)
	require.False(t, acquired)

	different := before
	different.State.Scope.OrganizationID = "other-org"
	_, acquired, err = s.Claim(ctx, different, 0)
	require.NoError(t, err)
	require.True(t, acquired)

	active := initialRecord()
	active.State.Request.Key = "another-request"
	run, acquired, err := s.Claim(ctx, active, 0)
	require.NoError(t, err)
	require.True(t, acquired)

	stopping, err := s.StopProjectExecution(ctx, active.State.Scope, active.State.Request)
	require.NoError(t, err)
	require.NotNil(t, stopping.Run)
	require.Equal(t, agent.Running, stopping.Run.Phase)

	run.State.Phase = agent.Interrupted
	run.Checkpoint = []byte("original-checkpoint")
	interrupted, err := s.Commit(ctx, run, run.State.Revision)
	require.NoError(t, err, "the in-flight run is allowed to finish its own commit")
	_, acquired, err = s.Claim(ctx, active, interrupted.State.Revision)
	require.ErrorIs(t, err, agent.ErrProjectExecutionStopped)
	require.False(t, acquired)
	finished, err := s.StopProjectExecution(ctx, active.State.Scope, active.State.Request)
	require.NoError(t, err)
	require.Equal(t, stopping.StoppedAt, finished.StoppedAt)
	require.Equal(t, &interrupted.State, finished.Run)

	racing := initialRecord()
	racing.State.Request.Key = "stop-racing-first-claim"
	type claimResult struct {
		acquired bool
		err      error
	}
	claim := make(chan claimResult, 1)
	go func() {
		_, acquired, err := s.Claim(ctx, racing, 0)
		claim <- claimResult{acquired: acquired, err: err}
	}()
	proof, err := s.StopProjectExecution(ctx, racing.State.Scope, racing.State.Request)
	require.NoError(t, err)
	claimed := <-claim
	if claimed.acquired {
		require.NoError(t, claimed.err)
		require.NotNil(t, proof.Run)
		require.Equal(t, agent.Running, proof.Run.Phase)
	} else {
		require.ErrorIs(t, claimed.err, agent.ErrProjectExecutionStopped)
		require.Nil(t, proof.Run)
	}
	readBack, err := s.ReadProjectExecutionStop(ctx, racing.State.Scope, racing.State.Request)
	require.NoError(t, err)
	require.Equal(t, proof, readBack)
}
