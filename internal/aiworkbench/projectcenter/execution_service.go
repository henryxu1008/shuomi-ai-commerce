package projectcenter

import (
	"context"
	"encoding/hex"
	"slices"

	"github.com/google/uuid"
)

type ExecutionControl struct {
	Action       string     `json:"action"`
	RoundID      string     `json:"roundId,omitempty"`
	StageIndexes []int      `json:"stageIndexes,omitempty"`
	StepID       string     `json:"stepId,omitempty"`
	Edits        []StepEdit `json:"edits,omitempty"`
}

type ExecutionReceipt struct {
	Receipt
	Href string `json:"href,omitempty"`
}

func (s *Service) loadExecution(ctx context.Context, scope Scope, id string, manage bool) (Project, ExecutionRound, error) {
	if err := s.authorized(ctx, scope, manage); err != nil {
		return Project{}, ExecutionRound{}, err
	}
	if !ValidID(id) {
		return Project{}, ExecutionRound{}, ErrInvalid
	}
	if s.ExecutionRounds == nil || s.ExecutionGateway == nil || s.Plans == nil {
		return Project{}, ExecutionRound{}, ErrUnavailable
	}
	project, _, err := s.Store.Get(ctx, scope, id)
	if err != nil {
		return Project{}, ExecutionRound{}, err
	}
	if project.Scope != scope || project.ID != id {
		return Project{}, ExecutionRound{}, ErrUnavailable
	}
	round, err := s.ExecutionRounds.CurrentRound(ctx, scope, id)
	return project, round, err
}

func (s *Service) ProjectRoundState(ctx context.Context, scope Scope, projectID, roundID string) (string, error) {
	_, round, err := s.loadExecution(ctx, scope, projectID, false)
	if err != nil || round.ID != roundID {
		return "", err
	}
	return round.State, nil
}

// CheckProjectStepRetryReceipt verifies that the original settled step was
// retried with the expected command and that its successor is still current.
func (s *Service) CheckProjectStepRetryReceipt(ctx context.Context, scope Scope, step StepAdmission, key string, previousRevision uint64) error {
	if !ValidID(key) || previousRevision == 0 {
		return ErrExecutionOrder
	}
	if err := s.CheckProjectStepPlanning(ctx, scope, step); err != nil {
		return err
	}
	change := ExecutionChange{Action: ExecutionRetry, RoundID: step.RoundID, StepID: step.StepID}
	receipt, found, err := s.Store.Replay(ctx, scope, key, Command{Operation: change.Action, ID: step.ProjectID, Expected: previousRevision, Execution: &change})
	if err != nil || !found || receipt.ID != step.ProjectID || receipt.Revision != previousRevision+1 {
		return ErrExecutionOrder
	}
	return nil
}

// CheckProjectStepVersion validates the exact binding without requiring the step to
// be pending. Current review and stop handling still belong to their own owners.
func (s *Service) CheckProjectStepVersion(ctx context.Context, scope Scope, step StepAdmission) error {
	if err := s.authorized(ctx, scope, false); err != nil {
		return err
	}
	if s.ExecutionRounds == nil {
		return ErrExecutionOrder
	}
	round, err := s.ExecutionRounds.Round(ctx, scope, step.ProjectID, step.RoundID)
	if err != nil || round.ID != step.RoundID || round.MemberID != step.MemberID {
		return ErrExecutionOrder
	}
	for _, current := range round.Steps {
		if current.ID == step.StepID && current.Version == step.Version {
			return nil
		}
	}
	return ErrExecutionOrder
}

// CheckProjectStepPlanning reads project authority before planning a proposal.
// The Workbench caller supplies the durable conversation's step binding.
func (s *Service) CheckProjectStepPlanning(ctx context.Context, scope Scope, step StepAdmission) error {
	project, round, err := s.loadExecution(ctx, scope, step.ProjectID, true)
	if err != nil {
		return err
	}
	if project.Archived || round.ID != step.RoundID || round.MemberID != step.MemberID ||
		round.State != RoundActive || round.NeedsConfirmation {
		return ErrExecutionOrder
	}
	current := slices.IndexFunc(round.Steps, func(candidate ExecutionStep) bool {
		return candidate.ID == step.StepID && candidate.Version == step.Version
	})
	if current == -1 || s.executionView(ctx, project, round).CurrentStepID != step.StepID {
		return ErrExecutionOrder
	}
	return nil
}

func (s *Service) executionView(ctx context.Context, project Project, round ExecutionRound) ExecutionView {
	tasks := make([]StepTask, len(round.Steps))
	for i, step := range round.Steps {
		if step.Intent == nil {
			continue
		}
		task, err := s.ExecutionGateway.ReadProjectStepTask(ctx, project.Scope, project, round, step)
		if err != nil {
			task = StepTask{Unavailable: true}
		}
		tasks[i] = task
	}
	view := projectExecutionView(round, tasks)
	if project.Archived {
		view.Status, view.CurrentStepID = StatusArchived, ""
		for i := range view.Steps {
			view.Steps[i].CanRetry = false
		}
	}
	view.CanRestart = view.Status == StatusStopped || view.Status == StatusComplete
	return view
}

func (s *Service) attachExecution(ctx context.Context, view *View, compact bool, requested string) error {
	if s.ExecutionRounds == nil || s.ExecutionGateway == nil {
		if requested != "" {
			return ErrNotFound
		}
		return nil
	}
	round, err := s.ExecutionRounds.CurrentRound(ctx, view.Scope, view.ID)
	if err != nil {
		return err
	}
	historical := requested != "" && requested != round.ID
	if historical {
		round, err = s.ExecutionRounds.Round(ctx, view.Scope, view.ID, requested)
		if err != nil {
			return err
		}
		if round.ID != requested {
			return ErrNotFound
		}
	}
	if round.ID != "" {
		project := view.Project
		if historical {
			project.Archived = false
		}
		execution := s.executionView(ctx, project, round)
		execution.Historical = historical
		if compact || historical {
			for i := range execution.Steps {
				execution.Steps[i].CanRetry = false
			}
		}
		if compact {
			for i := range execution.Steps {
				execution.Steps[i].Description, execution.Steps[i].Outcome = "", ""
			}
		} else {
			execution.PriorRoundID, err = s.ExecutionRounds.PriorRoundID(ctx, view.Scope, view.ID, round.PlanRevision)
			if err != nil {
				return err
			}
		}
		view.Execution = &execution
	} else if view.PlanSaved && !view.Archived {
		if _, err := s.ExecutionGateway.CheckProjectExecution(ctx, view.Scope, view.Project); err != nil {
			return nil
		}
		view.Execution = &ExecutionView{Status: StatusReady, Steps: []ExecutionStepView{}}
	}
	return nil
}

func (s *Service) verifyOldRound(ctx context.Context, project Project, round ExecutionRound) error {
	if round.ID == "" {
		return nil
	}
	if round.State != RoundStopped && s.executionView(ctx, project, round).Status != StatusComplete {
		return ErrExecutionOrder
	}
	for _, step := range round.Steps {
		if step.Intent == nil {
			continue
		}
		settled, err := s.ExecutionGateway.ProjectStepSettled(ctx, project.Scope, project, round, step)
		if err != nil {
			return err
		}
		if !settled {
			return ErrExecutionOrder
		}
	}
	return nil
}

func (s *Service) ControlExecution(ctx context.Context, scope Scope, id, key string, expected uint64, control ExecutionControl) (ExecutionReceipt, error) {
	if !ValidID(key) || expected == 0 || control.RoundID != "" && !ValidID(control.RoundID) {
		return ExecutionReceipt{}, ErrInvalid
	}
	if (control.Action == "edit") != (len(control.Edits) != 0) || len(control.Edits) > 10 {
		return ExecutionReceipt{}, ErrInvalid
	}
	if control.Action == "retry" {
		if !ValidID(control.RoundID) || !ValidID(control.StepID) || len(control.StageIndexes) != 0 {
			return ExecutionReceipt{}, ErrInvalid
		}
		return s.retryExecutionStep(ctx, scope, id, key, expected, control)
	}
	project, round, err := s.loadExecution(ctx, scope, id, true)
	if err != nil {
		return ExecutionReceipt{}, err
	}
	if project.Archived {
		return ExecutionReceipt{}, ErrArchived
	}
	if control.Action == "stop" && round.State == RoundStopping && control.RoundID == round.ID && control.StepID == "" && len(control.StageIndexes) == 0 {
		receipt, err := s.completeStop(ctx, scope, id, round.ID, round.StopKey, Receipt{ID: id, Revision: project.Revision})
		return ExecutionReceipt{Receipt: receipt}, err
	}
	if control.Action == "evaluate" {
		if project.Revision != expected || round.ID != control.RoundID {
			return ExecutionReceipt{}, ErrRevision
		}
		plan, err := s.Plans.PlanForProject(ctx, scope, id)
		if err != nil {
			return ExecutionReceipt{}, err
		}
		if plan == nil || !validStageIndexes(control.StageIndexes, len(plan.Stages)) || control.StepID != "" {
			return ExecutionReceipt{}, ErrInvalid
		}
		if _, err := s.ExecutionGateway.CheckProjectExecution(ctx, scope, project); err != nil {
			return ExecutionReceipt{}, err
		}
		if err := s.verifyOldRound(ctx, project, round); err != nil {
			return ExecutionReceipt{}, err
		}
		return ExecutionReceipt{Receipt: Receipt{ID: id, Revision: expected}}, nil
	}
	if control.Action == "open" {
		if project.Revision != expected || round.ID != control.RoundID {
			return ExecutionReceipt{}, ErrRevision
		}
		if !ValidID(control.StepID) || len(control.StageIndexes) != 0 ||
			s.executionView(ctx, project, round).CurrentStepID != control.StepID {
			return ExecutionReceipt{}, ErrExecutionOrder
		}
		for _, step := range round.Steps {
			if step.ID == control.StepID {
				href, err := s.ExecutionGateway.OpenProjectStep(ctx, scope, project, round, step)
				return ExecutionReceipt{Receipt: Receipt{ID: id, Revision: expected}, Href: href}, err
			}
		}
		return ExecutionReceipt{}, ErrExecutionOrder
	}
	if control.StepID != "" || control.Action != "start" && len(control.StageIndexes) != 0 {
		return ExecutionReceipt{}, ErrInvalid
	}
	change := ExecutionChange{RoundID: control.RoundID}
	switch control.Action {
	case "start":
		change.Action = ExecutionStart
		plan, err := s.Plans.PlanForProject(ctx, scope, id)
		if err != nil {
			return ExecutionReceipt{}, err
		}
		if plan == nil || !validStageIndexes(control.StageIndexes, len(plan.Stages)) {
			return ExecutionReceipt{}, ErrInvalid
		}
		member, err := s.ExecutionGateway.CheckProjectExecution(ctx, scope, project)
		if err != nil {
			return ExecutionReceipt{}, err
		}
		change.Round = &ExecutionRound{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("project-round:"+id+":"+key)).String(), MemberID: member}
		for _, i := range control.StageIndexes {
			change.Round.Steps = append(change.Round.Steps, ExecutionStep{ID: uuid.NewSHA1(uuid.MustParse(change.Round.ID), []byte{byte(i)}).String(), Version: 1, PlanStage: plan.Stages[i]})
		}
	case "pause":
		change.Action = ExecutionPause
	case "resume":
		change.Action = ExecutionResume
	case "stop":
		change.Action = ExecutionStop
	case "edit":
		change.Action, change.Edits = ExecutionEdit, control.Edits
	case "reconfirm":
		change.Action = ExecutionReconfirm
	default:
		return ExecutionReceipt{}, ErrInvalid
	}
	command := Command{Operation: change.Action, ID: id, Expected: expected, Execution: &change}
	receipt, replay, err := s.Store.Replay(ctx, scope, key, command)
	if err != nil {
		return ExecutionReceipt{}, err
	}
	if !replay {
		if expected != project.Revision || control.RoundID != round.ID {
			return ExecutionReceipt{}, ErrRevision
		}
		var validation error
		switch change.Action {
		case ExecutionStart:
			validation = s.verifyOldRound(ctx, project, round)
		case ExecutionResume, ExecutionReconfirm:
			var member string
			member, validation = s.ExecutionGateway.CheckProjectExecution(ctx, scope, project)
			if validation == nil && member != round.MemberID {
				validation = ErrForbidden
			}
			if validation == nil && change.Action == ExecutionReconfirm && round.State == RoundActive && round.NeedsConfirmation {
				for _, step := range round.Steps {
					if step.Intent == nil {
						continue
					}
					sealed, err := s.ExecutionGateway.SealStaleProjectProposal(ctx, scope, project, round, step)
					if err != nil {
						validation = err
						break
					}
					if sealed {
						command.ExecutionSeals = append(command.ExecutionSeals, *step.Intent)
					}
				}
			}
		}
		receipt, err = s.Store.Commit(ctx, scope, key, command, validation)
		if err != nil {
			return ExecutionReceipt{}, err
		}
	}
	if change.Action == ExecutionStop {
		receipt, err = s.completeStop(ctx, scope, id, control.RoundID, key, receipt)
	}
	return ExecutionReceipt{Receipt: receipt}, err
}

func (s *Service) retryExecutionStep(ctx context.Context, scope Scope, id, key string, expected uint64, control ExecutionControl) (ExecutionReceipt, error) {
	if err := s.authorized(ctx, scope, true); err != nil {
		return ExecutionReceipt{}, err
	}
	if !ValidID(id) {
		return ExecutionReceipt{}, ErrInvalid
	}
	change := ExecutionChange{Action: ExecutionRetry, RoundID: control.RoundID, StepID: control.StepID}
	command := Command{Operation: change.Action, ID: id, Expected: expected, Execution: &change}
	receipt, replay, err := s.Store.Replay(ctx, scope, key, command)
	if err != nil || replay {
		return ExecutionReceipt{Receipt: receipt}, err
	}
	project, round, err := s.loadExecution(ctx, scope, id, true)
	if err != nil {
		return ExecutionReceipt{}, err
	}
	validation := ErrExecutionOrder
	switch {
	case project.Archived:
		validation = ErrArchived
	case project.Revision != expected || round.ID != control.RoundID:
		validation = ErrRevision
	case round.State == RoundActive && !round.NeedsConfirmation:
		member, err := s.ExecutionGateway.CheckProjectExecution(ctx, scope, project)
		switch {
		case err != nil:
			validation = err
		case member != round.MemberID:
			validation = ErrForbidden
		default:
			view := s.executionView(ctx, project, round)
			if view.CurrentStepID == change.StepID {
				for i, step := range view.Steps {
					if step.ID == change.StepID && step.CanRetry && round.Steps[i].Intent != nil {
						command.ExecutionSeals = []StepIntent{*round.Steps[i].Intent}
						validation = nil
						break
					}
				}
			}
		}
	}
	receipt, err = s.Store.Commit(ctx, scope, key, command, validation)
	return ExecutionReceipt{Receipt: receipt}, err
}

func validStageIndexes(indexes []int, total int) bool {
	if len(indexes) < 1 || len(indexes) > total {
		return false
	}
	last := -1
	for _, index := range indexes {
		if index <= last || index >= total {
			return false
		}
		last = index
	}
	return true
}

func (s *Service) completeStop(ctx context.Context, scope Scope, id, roundID, key string, receipt Receipt) (Receipt, error) {
	project, round, err := s.loadExecution(ctx, scope, id, true)
	if err != nil {
		return Receipt{}, err
	}
	if round.ID != roundID || round.State == RoundStopped {
		return receipt, nil
	}
	if round.State != RoundStopping || round.StopKey != key {
		return Receipt{}, ErrExecutionOrder
	}
	for _, step := range round.Steps {
		if step.Intent == nil {
			continue
		}
		if err := s.ExecutionGateway.StopProjectStep(ctx, scope, project, round, step); err != nil {
			return Receipt{}, err
		}
	}
	finish := ExecutionChange{Action: ExecutionFinishStop, RoundID: roundID, StopKey: key}
	return s.Store.Commit(ctx, scope, uuid.NewSHA1(uuid.MustParse(key), []byte("stop-proof")).String(),
		Command{Operation: finish.Action, ID: id, Expected: project.Revision, Execution: &finish}, nil)
}

// AcceptProjectStep is invoked by the original Chat confirmation route after
// resolving the conversation's durable project binding in Workbench.
func (s *Service) AcceptProjectStep(ctx context.Context, scope Scope, approval StepAdmission) error {
	project, round, err := s.loadExecution(ctx, scope, approval.ProjectID, true)
	if err != nil {
		return err
	}
	if project.Archived || round.ID != approval.RoundID || round.MemberID != approval.MemberID || round.NeedsConfirmation {
		return ErrExecutionOrder
	}
	intent := approval.StepIntent
	if !ValidID(intent.StepID) || !ValidID(intent.ConversationID) || !ValidID(intent.ProposalID) || !ValidID(intent.Key) || len(intent.ProposalDigest) != 64 {
		return ErrInvalid
	}
	if _, err := hex.DecodeString(intent.ProposalDigest); err != nil {
		return ErrInvalid
	}
	i := slices.IndexFunc(round.Steps, func(step ExecutionStep) bool { return step.ID == intent.StepID })
	if i == -1 || round.Steps[i].Version != approval.Version {
		return ErrExecutionOrder
	}
	previous := round.Steps[i].Intent
	if previous != nil && *previous == intent && round.State == RoundActive {
		return nil
	}
	if s.executionView(ctx, project, round).CurrentStepID != intent.StepID {
		return ErrExecutionOrder
	}
	if previous != nil {
		if err := s.ExecutionGateway.SealReplacedProjectProposal(ctx, scope, project, round, round.Steps[i], intent); err != nil {
			return err
		}
	}
	change := ExecutionChange{Action: ExecutionRegister, RoundID: round.ID, Intent: &intent, Previous: previous}
	_, err = s.Store.Commit(ctx, scope, intent.Key, Command{Operation: change.Action, ID: project.ID, Expected: project.Revision, Execution: &change}, nil)
	return err
}
