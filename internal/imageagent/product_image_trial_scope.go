package imageagent

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

// ProductImageTrialScope is installed by the deployment owner, never taken
// from the browser. TaskKey remains the same across all client retries.
type ProductImageTrialScope struct {
	OrganizationID string
	ActorID        string
	MemberID       string
	ItemID         string
	PublicationID  string
	SourceVersion  uint64
	TaskKey        string
	ExpiresUnix    int64
	Goals          []ProductImageGoal
}

func (s ProductImageTrialScope) Valid() bool {
	if !agent.ValidID(s.OrganizationID) || !agent.ValidID(s.ActorID) || !agent.ValidID(s.MemberID) ||
		!agentconfig.UUID(s.ItemID) || !agent.ValidID(s.PublicationID) || s.SourceVersion <= 0 ||
		!agentconfig.UUID(s.TaskKey) || s.ExpiresUnix <= 0 {
		return false
	}
	basis := ProductImagePlanningBasis{Goals: s.Goals, Originals: []PlanningOriginal{{ID: "scope"}}}
	_, err := basis.ImageObservationInput()
	return err == nil
}
