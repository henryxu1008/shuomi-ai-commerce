package imageagent

import (
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

// ProductImageTrialScope is installed by the deployment owner, never taken
// from the browser. TaskKey remains the same across all client retries.
type ProductImageTrialScope struct {
	OrganizationID      string
	ActorID             string
	MemberID            string
	ItemID              string
	PublicationID       string
	SourceVersion       uint64
	TaskKey             string
	ExpiresUnix         int64
	Goals               []ProductImageGoal
	ExistingFill        *ProductImageExistingFill
	PriorPlanningTaskID string
}

// ProductImageExistingFill pins one staged file and the exact source photos
// to the current trial. This authorization has no generation permission.
type ProductImageExistingFill struct {
	GoalID         string                     `json:"goalId"`
	Media          asset.ManualImageReference `json:"media"`
	OriginalSHA256 []string                   `json:"originalSha256"`
}

func (f ProductImageExistingFill) ValidFor(goals []ProductImageGoal) bool {
	if !f.Media.Valid() || len(f.OriginalSHA256) == 0 ||
		len(f.OriginalSHA256) > aicapability.MaximumGRSaiProductVisionImages {
		return false
	}
	found := false
	for _, goal := range goals {
		if goal.GenerationApproved {
			return false
		}
		found = found || f.GoalID == goal.ID && goal.VariantID == ""
	}
	for _, hash := range f.OriginalSHA256 {
		if !agentconfig.ImageDigest(hash) {
			return false
		}
	}
	return found
}

func (s ProductImageTrialScope) Valid() bool {
	if !agent.ValidID(s.OrganizationID) || !agent.ValidID(s.ActorID) || !agent.ValidID(s.MemberID) ||
		!agentconfig.UUID(s.ItemID) || !agent.ValidID(s.PublicationID) || s.SourceVersion <= 0 ||
		!agentconfig.UUID(s.TaskKey) || s.ExpiresUnix <= 0 {
		return false
	}
	if s.PriorPlanningTaskID != "" && (s.ExistingFill != nil || s.TaskKey != ProductImagePlanningContinuationKey(s.PriorPlanningTaskID)) {
		return false
	}
	basis := ProductImagePlanningBasis{Goals: s.Goals, Originals: []PlanningOriginal{{ID: "scope"}}}
	_, err := basis.ImageObservationInput()
	return err == nil && (s.ExistingFill == nil || s.ExistingFill.ValidFor(s.Goals))
}

func ProductImagePlanningContinuationKey(priorTaskID string) string {
	if !agentconfig.UUID(priorTaskID) {
		return ""
	}
	return uuid.NewSHA1(uuid.MustParse(priorTaskID), []byte("product-image-planning-continuation-task-v1")).String()
}
