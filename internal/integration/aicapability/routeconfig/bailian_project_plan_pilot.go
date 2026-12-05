package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

const (
	projectPlanPilotPrefix             = "qwen-project-plan:"
	projectPlanPilotInputTokens        = 4096
	projectPlanPilotOutputTokens       = 1024
	ProjectPlanPilotMaximumTokens      = projectPlanPilotInputTokens + projectPlanPilotOutputTokens
	projectPlanPilotMaximumMicropoints = 7_168_000
)

func IsProjectPlanPilotKey(key string) bool {
	value, ok := strings.CutPrefix(key, projectPlanPilotPrefix)
	id, err := uuid.Parse(value)
	return ok && err == nil && id != uuid.Nil && id.String() == value && id.Variant() == uuid.RFC4122
}

type BailianProjectPlanPilotScope struct {
	OrganizationID string `json:"organizationId"`
	ActorID        string `json:"actorId"`
	MemberID       string `json:"memberId"`
	ConversationID string `json:"conversationId"`
	CommandKey     string `json:"commandKey"`
}

// BailianProjectPlanPilot admits one project generation without opening the
// project purpose on the enterprise's shared text model.
type BailianProjectPlanPilot struct {
	Scope                BailianProjectPlanPilotScope `json:"scope"`
	RequirementDigest    string                       `json:"requirementDigest"`
	ConnectionID         string                       `json:"connectionId"`
	CredentialReference  string                       `json:"credentialReference"`
	EndpointDigest       string                       `json:"endpointDigest"`
	VerificationRevision string                       `json:"verificationRevision"`
	PriceID              string                       `json:"priceId"`
	PriceVersion         string                       `json:"priceVersion"`
	MaximumMicropoints   int64                        `json:"maximumMicropoints"`
	StartsAt             time.Time                    `json:"startsAt"`
	ExpiresAt            time.Time                    `json:"expiresAt"`
}

func (p *BailianProjectPlanPilot) Validate() error {
	if p == nil {
		return nil
	}
	scope := p.Scope
	if !d.ValidFact(scope.OrganizationID, 128) || scope.OrganizationID == credential.PlatformOwner ||
		!d.ValidFact(scope.ActorID, 128) || !d.ValidFact(scope.MemberID, 128) || !agentconfig.UUID(scope.ConversationID) ||
		!IsProjectPlanPilotKey(scope.CommandKey) || !pilotSHA256(p.RequirementDigest) || !pilotSHA256(p.EndpointDigest) ||
		!credential.IsRegisteredConnection(p.ConnectionID) || !d.ValidFact(p.CredentialReference, 128) ||
		!strings.HasPrefix(p.CredentialReference, "channel-credential-v1:") || !d.ValidFact(p.VerificationRevision, 128) ||
		!d.ValidFact(p.PriceID, 128) || !d.ValidFact(p.PriceVersion, 128) ||
		p.MaximumMicropoints <= 0 || p.MaximumMicropoints > projectPlanPilotMaximumMicropoints ||
		p.StartsAt.IsZero() || !p.StartsAt.Before(p.ExpiresAt) {
		return d.ErrInvalid
	}
	return nil
}

func pilotSHA256(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == value
}

// QualifyProjectPlanPilot reads the current channel and fee evidence, without
// resolving the credential or writing a request. The guarded executor invokes
// it again before dispatch through the project plan's route reader.
func (s *PlatformChannels) QualifyProjectPlanPilot(ctx context.Context, scope BailianProjectPlanPilotScope, requirementDigest string) (governed.RoutePolicy, error) {
	if s == nil || s.ProjectPlanPilot == nil {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	grant := s.ProjectPlanPilot
	now := time.Now()
	if grant.Validate() != nil || grant.Scope != scope || grant.RequirementDigest != requirementDigest ||
		now.Before(grant.StartsAt) || !now.Before(grant.ExpiresAt) || s.ProjectPlanPilotMaximumCostMicros <= 0 {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	target, revision, err := s.verifiedBailianPilotTarget(ctx, grant.ConnectionID, grant.CredentialReference, grant.EndpointDigest, false)
	if err != nil || target.priceID != grant.PriceID || target.tariff.PriceVersion != grant.PriceVersion || revision != grant.VerificationRevision {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	raw, err := json.Marshal(grant)
	if err != nil {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	version := sha256.Sum256(raw)
	profile := aicapability.ModelProfile{
		PromptVersion: pc.PlanPromptVersion, OutputSchemaVersion: pc.PlanSchemaVersion,
		MaximumPromptTokens: projectPlanPilotInputTokens, MaximumCompletionTokens: projectPlanPilotOutputTokens,
		MaximumInputBytes: 16 << 10, MaximumOutputBytes: pc.PlanMaxBytes, DeadlineBound: 45 * time.Second,
	}
	return bailianPilotPolicy(profile, target, aicapability.OperationAIWorkbenchProjectPlan, "qwen-project-plan-pilot", governed.BailianResponsesPolicy,
		hex.EncodeToString(version[:]), s.ProjectPlanPilotMaximumCostMicros, grant.MaximumMicropoints)
}
