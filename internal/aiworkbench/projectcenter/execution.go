package projectcenter

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

var ErrExecutionOrder = errors.New("PROJECT_EXECUTION_ORDER")

const (
	RoundActive   = "active"
	RoundPaused   = "paused"
	RoundStopping = "stopping"
	RoundStopped  = "stopped"

	StatusReady        = "READY"
	StatusActive       = "ACTIVE"
	StatusConfirmation = "WAITING_CONFIRMATION"
	StatusIssue        = "ISSUE"
	StatusPaused       = "PAUSED"
	StatusStopping     = "STOPPING"
	StatusStopped      = "STOPPED"
	StatusComplete     = "COMPLETED"
	StatusArchived     = "ARCHIVED"

	ExecutionStart      = "execution_start"
	ExecutionPause      = "execution_pause"
	ExecutionResume     = "execution_resume"
	ExecutionStop       = "execution_stop"
	ExecutionFinishStop = "execution_finish_stop"
	ExecutionRegister   = "execution_register"
)

func ValidExecutionStatus(status string) bool {
	switch status {
	case "", StatusReady, StatusActive, StatusConfirmation, StatusIssue, StatusPaused, StatusStopping, StatusStopped, StatusComplete, StatusArchived:
		return true
	default:
		return false
	}
}

type ExecutionRound struct {
	ID, State, MemberID, StopKey string
	PlanRevision                 uint64
	StartedAt                    time.Time
	Steps                        []ExecutionStep
}

type ExecutionStep struct {
	ID string
	PlanStage
	Intent *StepIntent `json:",omitempty"`
}

type StepIntent struct {
	StepID, ConversationID, ProposalID, ProposalDigest, Key string
}

type ExecutionChange struct {
	Action   string
	RoundID  string
	StopKey  string          `json:",omitempty"`
	Round    *ExecutionRound `json:",omitempty"`
	Intent   *StepIntent     `json:",omitempty"`
	Previous *StepIntent     `json:",omitempty"`
}

type ExecutionRepository interface {
	CurrentRound(context.Context, Scope, string) (ExecutionRound, error)
}

type StepTask struct {
	State, Reason, Href, ResultHref string
	Applied, Unavailable            bool
}

type ExecutionGateway interface {
	CheckProjectExecution(context.Context, Scope, Project) (string, error)
	OpenProjectStep(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (string, error)
	ReadProjectStepTask(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (StepTask, error)
	StopProjectStep(context.Context, Scope, Project, ExecutionRound, ExecutionStep) error
	ProjectStepSettled(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (bool, error)
	SealReplacedProjectProposal(context.Context, Scope, Project, ExecutionRound, ExecutionStep, StepIntent) error
}

type ExecutionView struct {
	RoundID       string              `json:"roundId,omitempty"`
	Status        string              `json:"status"`
	CurrentStepID string              `json:"currentStepId,omitempty"`
	StartedAt     *time.Time          `json:"startedAt,omitempty"`
	Completed     int                 `json:"completed"`
	Steps         []ExecutionStepView `json:"steps"`
	CanRestart    bool                `json:"canRestart,omitempty"`
}

type ExecutionStepView struct {
	ID string `json:"id"`
	PlanStage
	State      string `json:"state"`
	TaskState  string `json:"taskState,omitempty"`
	TaskHref   string `json:"taskHref,omitempty"`
	ResultHref string `json:"resultHref,omitempty"`
}

func ChangeRound(round ExecutionRound, change ExecutionChange, key string) (ExecutionRound, error) {
	if round.ID == "" || round.ID != change.RoundID {
		return ExecutionRound{}, ErrExecutionOrder
	}
	switch change.Action {
	case ExecutionPause:
		if round.State != RoundActive {
			return ExecutionRound{}, ErrExecutionOrder
		}
		round.State = RoundPaused
	case ExecutionResume:
		if round.State != RoundPaused {
			return ExecutionRound{}, ErrExecutionOrder
		}
		round.State = RoundActive
	case ExecutionStop:
		if round.State != RoundActive && round.State != RoundPaused {
			return ExecutionRound{}, ErrExecutionOrder
		}
		round.State, round.StopKey = RoundStopping, key
	case ExecutionFinishStop:
		if round.State != RoundStopping || round.StopKey != change.StopKey {
			return ExecutionRound{}, ErrExecutionOrder
		}
		round.State = RoundStopped
	case ExecutionRegister:
		if round.State != RoundActive || change.Intent == nil {
			return ExecutionRound{}, ErrExecutionOrder
		}
		for i := range round.Steps {
			if round.Steps[i].ID != change.Intent.StepID {
				continue
			}
			if round.Steps[i].Intent == nil && change.Previous != nil || round.Steps[i].Intent != nil &&
				(change.Previous == nil || *round.Steps[i].Intent != *change.Previous) {
				return ExecutionRound{}, ErrExecutionOrder
			}
			round.Steps[i].Intent = change.Intent
			return round, nil
		}
		return ExecutionRound{}, ErrExecutionOrder
	default:
		return ExecutionRound{}, ErrInvalid
	}
	return round, nil
}

func projectExecutionView(round ExecutionRound, tasks []StepTask) ExecutionView {
	view := ExecutionView{RoundID: round.ID, Status: StatusActive, StartedAt: &round.StartedAt, Steps: make([]ExecutionStepView, 0, len(round.Steps))}
	for i, step := range round.Steps {
		task := tasks[i]
		item := ExecutionStepView{ID: step.ID, PlanStage: step.PlanStage, State: "WAITING", TaskState: task.State, TaskHref: task.Href, ResultHref: task.ResultHref}
		if task.Applied && task.ResultHref != "" && !task.Unavailable {
			item.State = "COMPLETE"
			view.Completed++
		} else if view.CurrentStepID == "" {
			view.CurrentStepID = step.ID
			item.State = "CURRENT"
			switch {
			case task.Unavailable:
				item.State, view.Status = "UNAVAILABLE", StatusIssue
			case task.State == string(aiworkbench.TaskWaitingConfirmation):
				view.Status = StatusConfirmation
			case task.Reason == "START_NOT_CLAIMED":
				item.State = "SUBMITTED"
			case task.State == string(aiworkbench.TaskCompleted), task.State == string(aiworkbench.TaskError), task.State == string(aiworkbench.TaskPaused):
				view.Status = StatusIssue
			}
		}
		view.Steps = append(view.Steps, item)
	}
	if view.Completed == len(round.Steps) {
		view.Status = StatusComplete
	}
	switch round.State {
	case RoundPaused:
		view.Status, view.CurrentStepID = StatusPaused, ""
	case RoundStopping:
		view.Status, view.CurrentStepID = StatusStopping, ""
	case RoundStopped:
		view.Status, view.CurrentStepID = StatusStopped, ""
	}
	return view
}
