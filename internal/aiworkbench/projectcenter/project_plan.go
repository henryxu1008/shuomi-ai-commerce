package projectcenter

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	"github.com/google/uuid"
	strict "sigs.k8s.io/json"
)

const createFromPlan = "create_from_plan"
const PlanMaxBytes = 16 * 1024
const PlanPromptVersion = "ai-workbench-project-plan-v1"
const PlanPilotPromptVersion = "ai-workbench-project-plan-pilot-v1"
const PlanSchemaVersion = "ai-workbench-project-plan-draft-v1"

type PlanStage struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Outcome     string `json:"outcome,omitempty"`
}

type Plan struct {
	Version    int         `json:"version"`
	Stages     []PlanStage `json:"stages"`
	Unverified []string    `json:"unverified,omitempty"`
}

type PlanDraft struct {
	Fields
	Plan Plan `json:"plan"`
}

type PlanCreation struct {
	DraftID        string      `json:"draftId"`
	ConversationID string      `json:"conversationId"`
	Plan           Plan        `json:"plan"`
	References     []Reference `json:"references,omitempty"`
}

type PlanReader interface {
	PlanForProject(context.Context, Scope, string) (*Plan, error)
	PlannedProjects(context.Context, Scope, []string) (map[string]bool, error)
	PlanReceipt(context.Context, Scope, string, string) (Receipt, error)
}

// ParsePlanDraft accepts structured suggestions only. It never interprets text
// as a route, permission, resource identity, or executable task.
func ParsePlanDraft(raw []byte) (PlanDraft, error) {
	var draft PlanDraft
	if len(raw) == 0 || len(raw) > PlanMaxBytes || !utf8.Valid(raw) {
		return draft, ErrInvalid
	}
	issues, err := strict.UnmarshalStrict(raw, &draft)
	if err != nil || len(issues) != 0 || ValidateFields(draft.Fields) != nil || ValidatePlan(draft.Plan) != nil {
		return PlanDraft{}, ErrInvalid
	}
	return draft, nil
}

func ValidatePlan(plan Plan) error {
	if plan.Version != 1 || len(plan.Stages) < 1 || len(plan.Stages) > 10 || len(plan.Unverified) > 10 {
		return ErrInvalid
	}
	for _, stage := range plan.Stages {
		if !text(stage.Title, 256, true) || !text(stage.Description, 1024, true) || !text(stage.Outcome, 1024, false) {
			return ErrInvalid
		}
	}
	for _, item := range plan.Unverified {
		if !text(item, 512, true) {
			return ErrInvalid
		}
	}
	raw, err := json.Marshal(plan)
	if err != nil || len(raw) > PlanMaxBytes {
		return ErrInvalid
	}
	return nil
}

func validPlanCreation(plan *PlanCreation) bool {
	if plan == nil || !ValidID(plan.DraftID) || !ValidID(plan.ConversationID) || ValidatePlan(plan.Plan) != nil || len(plan.References) > 10 {
		return false
	}
	seen := make(map[Reference]bool, len(plan.References))
	for _, ref := range plan.References {
		if ref.SlotID != "" || !ValidReference(ref) || ref.Kind == "CONVERSATION" || ref.Kind == "BUSINESS_TASK" || seen[ref] {
			return false
		}
		seen[ref] = true
	}
	return true
}

func planCommandKey(draftID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("shuomi:project:center:plan:v1:"+draftID)).String()
}

func (s *Service) CreateFromPlan(ctx context.Context, scope Scope, fields Fields, storeID *string, plan PlanCreation) (Receipt, error) {
	command := Command{Operation: createFromPlan, Fields: &fields, StoreID: storeID, Plan: &plan}
	return s.Execute(ctx, scope, planCommandKey(plan.DraftID), command)
}

func (s *Service) ReadPlanReceipt(ctx context.Context, scope Scope, conversationID, draftID string) (Receipt, error) {
	if err := s.authorized(ctx, scope, false); err != nil {
		return Receipt{}, err
	}
	if !ValidID(conversationID) || !ValidID(draftID) {
		return Receipt{}, ErrInvalid
	}
	if s.Plans == nil || s.AuthorizePlanDraft == nil {
		return Receipt{}, ErrUnavailable
	}
	if err := s.AuthorizePlanDraft(ctx, scope, conversationID, draftID, false); err != nil {
		return Receipt{}, err
	}
	return s.Plans.PlanReceipt(ctx, scope, conversationID, draftID)
}
