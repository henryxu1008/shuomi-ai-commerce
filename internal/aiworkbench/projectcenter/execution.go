package projectcenter

import (
	"context"
	"errors"
	"time"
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
	ExecutionEdit       = "execution_edit"
	ExecutionReconfirm  = "execution_reconfirm"
	ExecutionRetry      = "execution_retry"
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
	NeedsConfirmation            bool
	StartedAt                    time.Time
	Steps                        []ExecutionStep
}

type ExecutionStep struct {
	ID      string
	Version uint64
	PlanStage
	Intent *StepIntent `json:",omitempty"`
}

type StepIntent struct {
	StepID, ConversationID, ProposalID, ProposalDigest, Key string
}

type StepAdmission struct {
	StepIntent
	ProjectID, RoundID, MemberID string
	Version                      uint64
}

type StepEdit struct {
	ID string `json:"id"`
	PlanStage
}

type ExecutionChange struct {
	Action   string
	RoundID  string
	StepID   string          `json:",omitempty"`
	StopKey  string          `json:",omitempty"`
	Round    *ExecutionRound `json:",omitempty"`
	Intent   *StepIntent     `json:",omitempty"`
	Previous *StepIntent     `json:",omitempty"`
	Edits    []StepEdit      `json:",omitempty"`
}

type ExecutionRepository interface {
	CurrentRound(context.Context, Scope, string) (ExecutionRound, error)
	Round(context.Context, Scope, string, string) (ExecutionRound, error)
	PriorRoundID(context.Context, Scope, string, uint64) (string, error)
}

type StepTask struct {
	ID, State, Reason, Href, ResultHref string
	Applied, Unavailable, CanRetry      bool
}

type ExecutionGateway interface {
	CheckProjectExecution(context.Context, Scope, Project) (string, error)
	OpenProjectStep(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (string, error)
	ReadProjectStepTask(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (StepTask, error)
	StopProjectStep(context.Context, Scope, Project, ExecutionRound, ExecutionStep) error
	ProjectStepSettled(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (bool, error)
	SealReplacedProjectProposal(context.Context, Scope, Project, ExecutionRound, ExecutionStep, StepIntent) error
	SealStaleProjectProposal(context.Context, Scope, Project, ExecutionRound, ExecutionStep) (bool, error)
}

type ExecutionView struct {
	RoundID           string              `json:"roundId,omitempty"`
	Status            string              `json:"status"`
	CurrentStepID     string              `json:"currentStepId,omitempty"`
	StartedAt         *time.Time          `json:"startedAt,omitempty"`
	Completed         int                 `json:"completed"`
	Steps             []ExecutionStepView `json:"steps"`
	CanRestart        bool                `json:"canRestart,omitempty"`
	NeedsConfirmation bool                `json:"needsConfirmation,omitempty"`
	Historical        bool                `json:"historical,omitempty"`
	PriorRoundID      string              `json:"priorRoundId,omitempty"`
}

type ExecutionStepView struct {
	ID string `json:"id"`
	PlanStage
	State           string `json:"state"`
	TaskState       string `json:"taskState,omitempty"`
	TaskHref        string `json:"taskHref,omitempty"`
	ResultHref      string `json:"resultHref,omitempty"`
	CanEdit         bool   `json:"canEdit,omitempty"`
	CanRetry        bool   `json:"canRetry,omitempty"`
	taskID          string
	taskUnavailable bool
}

// Cleared intents have exact Workbench proof: no original task for reconfirm,
// or a terminal, settled task for retry.
func ChangeRound(round ExecutionRound, change ExecutionChange, key string, cleared []StepIntent) (ExecutionRound, error) {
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
		if round.State != RoundActive || round.NeedsConfirmation || change.Intent == nil {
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
	case ExecutionRetry:
		if round.State != RoundActive || round.NeedsConfirmation || len(cleared) != 1 {
			return ExecutionRound{}, ErrExecutionOrder
		}
		for i := range round.Steps {
			step := &round.Steps[i]
			if step.ID != change.StepID {
				continue
			}
			if step.Intent == nil || *step.Intent != cleared[0] || step.Version == ^uint64(0) {
				return ExecutionRound{}, ErrExecutionOrder
			}
			step.Intent = nil
			step.Version++
			return round, nil
		}
		return ExecutionRound{}, ErrExecutionOrder
	case ExecutionEdit:
		if round.State != RoundActive && round.State != RoundPaused || len(change.Edits) == 0 || len(change.Edits) > len(round.Steps) {
			return ExecutionRound{}, ErrExecutionOrder
		}
		edits := make(map[string]PlanStage, len(change.Edits))
		for _, edit := range change.Edits {
			if _, duplicate := edits[edit.ID]; duplicate || !ValidID(edit.ID) {
				return ExecutionRound{}, ErrInvalid
			}
			edits[edit.ID] = edit.PlanStage
		}
		stages := make([]PlanStage, len(round.Steps))
		for i, step := range round.Steps {
			if edited, found := edits[step.ID]; found {
				if step.Intent != nil {
					return ExecutionRound{}, ErrExecutionOrder
				}
				round.Steps[i].PlanStage = edited
				delete(edits, step.ID)
			}
			stages[i] = round.Steps[i].PlanStage
		}
		if len(edits) != 0 || ValidatePlan(Plan{Version: 1, Stages: stages}) != nil {
			return ExecutionRound{}, ErrInvalid
		}
		round.NeedsConfirmation = true
	case ExecutionReconfirm:
		if round.State != RoundActive || !round.NeedsConfirmation {
			return ExecutionRound{}, ErrExecutionOrder
		}
		seals := make(map[StepIntent]struct{}, len(cleared))
		for _, intent := range cleared {
			seals[intent] = struct{}{}
		}
		for i := range round.Steps {
			if intent := round.Steps[i].Intent; intent != nil {
				if _, sealed := seals[*intent]; sealed {
					round.Steps[i].Intent = nil
					delete(seals, *intent)
				}
			}
			if round.Steps[i].Intent == nil {
				round.Steps[i].Version++
			}
		}
		if len(seals) != 0 {
			return ExecutionRound{}, ErrExecutionOrder
		}
		round.NeedsConfirmation = false
	default:
		return ExecutionRound{}, ErrInvalid
	}
	return round, nil
}

func projectExecutionView(round ExecutionRound, tasks []StepTask) ExecutionView {
	view := ExecutionView{RoundID: round.ID, Status: StatusActive, StartedAt: &round.StartedAt, Steps: make([]ExecutionStepView, 0, len(round.Steps))}
	for i, step := range round.Steps {
		task := tasks[i]
		item := ExecutionStepView{ID: step.ID, PlanStage: step.PlanStage, State: "WAITING", TaskState: task.State, TaskHref: task.Href, ResultHref: task.ResultHref, taskID: task.ID, taskUnavailable: task.Unavailable}
		item.CanEdit = step.Intent == nil && (round.State == RoundActive || round.State == RoundPaused)
		if task.Applied && task.ResultHref != "" && !task.Unavailable {
			item.State = "COMPLETE"
			view.Completed++
		} else if view.CurrentStepID == "" {
			view.CurrentStepID = step.ID
			item.State = "CURRENT"
			item.CanRetry = round.State == RoundActive && !round.NeedsConfirmation && task.CanRetry
			switch {
			case task.Unavailable:
				item.State, view.Status = "UNAVAILABLE", StatusIssue
			case task.State == "WAITING_CONFIRMATION":
				view.Status = StatusConfirmation
			case task.Reason == "START_NOT_CLAIMED":
				item.State = "SUBMITTED"
			case task.State == "COMPLETED", task.State == "ERROR", task.State == "PAUSED":
				view.Status = StatusIssue
			}
		}
		view.Steps = append(view.Steps, item)
	}
	if view.Completed == len(round.Steps) {
		view.Status = StatusComplete
	} else if round.NeedsConfirmation && round.State == RoundActive {
		view.Status, view.CurrentStepID, view.NeedsConfirmation = StatusConfirmation, "", true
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
