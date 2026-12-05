package projectcenter

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestProjectExecutionUsesAppliedResultForCurrentStep(t *testing.T) {
	first, second := uuid.NewString(), uuid.NewString()
	round := ExecutionRound{State: RoundActive, Steps: []ExecutionStep{{ID: first}, {ID: second}}}
	firstTask := StepTask{State: "COMPLETED", Href: "/workbench/ai/tasks/task-1", ResultHref: "/workbench/ai/tasks/task-1"}
	view := projectExecutionView(round, []StepTask{firstTask, {}})
	require.Equal(t, StatusIssue, view.Status)
	require.Equal(t, 0, view.Completed)
	require.Equal(t, first, view.CurrentStepID)

	firstTask.Applied = true
	view = projectExecutionView(round, []StepTask{firstTask, {}})
	require.Equal(t, StatusActive, view.Status)
	require.Equal(t, 1, view.Completed)
	require.Equal(t, second, view.CurrentStepID)

	round.State = RoundStopped
	view = projectExecutionView(round, []StepTask{firstTask, {State: "RUNNING"}})
	require.Equal(t, StatusStopped, view.Status)
	require.Equal(t, "RUNNING", view.Steps[1].TaskState)
	require.Empty(t, view.CurrentStepID)
}

func TestProjectExecutionStopFreezesNewIntents(t *testing.T) {
	id := uuid.NewString()
	key := uuid.NewString()
	round := ExecutionRound{ID: uuid.NewString(), State: RoundActive, Steps: []ExecutionStep{{ID: id}}}
	updated, err := ChangeRound(round, ExecutionChange{Action: ExecutionStop, RoundID: round.ID}, key, nil)
	require.NoError(t, err)
	require.Equal(t, RoundStopping, updated.State)
	require.Equal(t, key, updated.StopKey)
	_, err = ChangeRound(updated, ExecutionChange{Action: ExecutionRegister, RoundID: round.ID, Intent: &StepIntent{StepID: id}}, uuid.NewString(), nil)
	require.ErrorIs(t, err, ErrExecutionOrder)
	_, err = ChangeRound(updated, ExecutionChange{Action: ExecutionFinishStop, RoundID: round.ID, StopKey: uuid.NewString()}, uuid.NewString(), nil)
	require.ErrorIs(t, err, ErrExecutionOrder)
	stopped, err := ChangeRound(updated, ExecutionChange{Action: ExecutionFinishStop, RoundID: round.ID, StopKey: key}, uuid.NewString(), nil)
	require.NoError(t, err)
	require.Equal(t, RoundStopped, stopped.State)
}
