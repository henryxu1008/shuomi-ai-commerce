package aiworkbench

import (
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

// CommerceGoalSettings is a deployment ceiling, not an enterprise model
// choice, balance, data-use right, or consent to bill an original message.
type CommerceGoalSettings struct {
	OrganizationID     string       `json:"organizationId"`
	ProjectID          string       `json:"projectId,omitempty"`
	DisclosureRevision string       `json:"disclosureRevision"`
	Limits             agent.Limits `json:"limits"`
	MaxMicropoints     int64        `json:"maxMicropoints"`
}

func (s CommerceGoalSettings) Valid() bool {
	if s.ProjectID != "" {
		id, e := uuid.Parse(s.ProjectID)
		if e != nil || id == uuid.Nil || id.String() != s.ProjectID {
			return false
		}
	}
	return agent.ValidID(s.OrganizationID) && agent.ValidID(s.DisclosureRevision) && s.MaxMicropoints >= 0 && s.Limits.Valid() && s.Limits.Steps <= 16 && s.Limits.ModelCalls <= 8 && s.Limits.Runtime <= 2*time.Minute
}

// An optional publication by the source owner for the existing bounded
// read-only research projection, pinned to one project and destination. No
// rights to other projects, protocols, recipients or future credential versions.
type CommerceGoalDestination struct {
	Owner             string `json:"owner"`
	ConnectionID      string `json:"connectionId"`
	CredentialVersion string `json:"credentialVersion"`
	EndpointDigest    string `json:"endpointDigest"`
}
type CommerceGoalDeployment struct {
	Task         CommerceGoalSettings      `json:"task"`
	Destinations []CommerceGoalDestination `json:"destinations"`
}

func (d CommerceGoalDeployment) Valid() bool {
	if !d.Task.Valid() || d.Task.ProjectID == "" || len(d.Destinations) == 0 || len(d.Destinations) > 8 {
		return false
	}
	seen := map[CommerceGoalDestination]bool{}
	for _, r := range d.Destinations {
		if seen[r] || !agent.ValidID(r.Owner) || !agent.ValidID(r.ConnectionID) || !agent.ValidID(r.CredentialVersion) || !ValidCommerceDigest(r.EndpointDigest) {
			return false
		}
		seen[r] = true
	}
	return true
}
