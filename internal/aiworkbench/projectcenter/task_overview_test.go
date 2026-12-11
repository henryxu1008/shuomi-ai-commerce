package projectcenter

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectViewsUseTheOriginalExecutionTask(t *testing.T) {
	scope := Scope{"org-a", "user-a"}
	projectID := "a1111111-1111-4111-8111-111111111111"
	taskID := "b1111111-1111-4111-8111-111111111111"
	slotID := "c1111111-1111-4111-8111-111111111111"
	href := "/workbench/ai/tasks/" + taskID
	p := Project{ID: projectID, Scope: scope}
	repo := &repositorySpy{p: p, projects: []Project{p}}
	rounds := &taskOverviewRounds{round: ExecutionRound{
		ID: "d1111111-1111-4111-8111-111111111111", State: RoundActive,
		Steps: []ExecutionStep{{ID: "e1111111-1111-4111-8111-111111111111", Intent: &StepIntent{}, PlanStage: PlanStage{Title: "英文标题", Description: "仅用原商品资料"}}},
	}}
	gateway := &taskOverviewGateway{task: StepTask{ID: taskID, State: "WAITING_CONFIRMATION", Href: href}}
	service := Service{Store: repo, Reader: &cardReader{}, ExecutionRounds: rounds, ExecutionGateway: gateway,
		Authorize: func(context.Context, Scope, bool) error { return nil }}
	ctx := context.Background()
	check := func(completed, pending int, slot string) {
		t.Helper()
		view, err := service.Get(ctx, scope, projectID)
		require.NoError(t, err)
		require.True(t, view.TaskSummaryAvailable)
		require.Equal(t, 1, view.TaskTotal)
		require.Equal(t, completed, view.TaskCompleted)
		require.Equal(t, pending, view.TaskPending)
		require.Len(t, view.Tasks, 1)
		require.Equal(t, slot, view.Tasks[0].SlotID)
		require.Equal(t, taskID, view.Tasks[0].TargetID)
		require.Equal(t, href, view.Tasks[0].Href)
		require.Equal(t, gateway.task.State, view.Tasks[0].TaskState)
		require.Equal(t, href, view.Execution.Steps[0].TaskHref)
		require.Len(t, view.References, len(repo.refs))
		page, err := service.List(ctx, scope, Query{Mode: "active"})
		require.NoError(t, err)
		require.Equal(t, view.TaskTotal, page.Projects[0].TaskTotal)
		require.Equal(t, completed, page.Projects[0].TaskCompleted)
		require.Equal(t, pending, page.Projects[0].TaskPending)
		require.Empty(t, page.Projects[0].Tasks)
	}
	check(0, 1, "")
	repo.refs = []Reference{{SlotID: slotID, Kind: "BUSINESS_TASK", TargetID: taskID}}
	gateway.task.State = "COMPLETED" // The manually attached task also reports COMPLETED.
	check(0, 0, slotID)              // No result was adopted; it is not project completion.
	gateway.task.Applied, gateway.task.ResultHref = true, href
	check(1, 0, slotID)
	check(1, 0, slotID) // Refresh produces exactly the same record and count.
}

func TestProjectTaskProjectionDoesNotExposeAnUnreadableExecutionTask(t *testing.T) {
	view := View{Execution: &ExecutionView{Steps: []ExecutionStepView{
		{taskID: "b1111111-1111-4111-8111-111111111111", taskUnavailable: true, TaskHref: "/workbench/ai/tasks/b1111111-1111-4111-8111-111111111111", TaskState: "COMPLETED"},
		{taskUnavailable: true},
	}}}
	projectTasks(&view, nil, true)
	require.False(t, view.TaskSummaryAvailable)
	require.Zero(t, view.TaskCompleted)
	require.Empty(t, view.Tasks)
}

type taskOverviewGateway struct {
	ExecutionGateway
	task StepTask
}

func (g *taskOverviewGateway) ReadProjectStepTask(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (StepTask, error) {
	return g.task, nil
}

type taskOverviewRounds struct {
	ExecutionRepository
	round ExecutionRound
}

func (r *taskOverviewRounds) CurrentRound(context.Context, Scope, string) (ExecutionRound, error) {
	return r.round, nil
}

func (r *taskOverviewRounds) PriorRoundID(context.Context, Scope, string, uint64) (string, error) {
	return "", nil
}
