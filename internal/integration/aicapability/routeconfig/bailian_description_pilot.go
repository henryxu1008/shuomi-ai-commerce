package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
)

const (
	descriptionPilotPlanningMaximumMicropoints = 3_600_000
	descriptionPilotContentMaximumMicropoints  = 7_400_000
)

// BailianDescriptionPilotScope is the single approved Workbench command. Its
// owner reconstructs it from the original command for downstream execution.
type BailianDescriptionPilotScope struct {
	OrganizationID string `json:"organizationId"`
	MemberID       string `json:"memberId"`
	ConversationID string `json:"conversationId"`
	CommandKey     string `json:"commandKey"`
}

// BailianDescriptionPilot is private deployment authorization. The ordinary
// platform publication still requires evidence for every opened text use.
type BailianDescriptionPilot struct {
	Scope                BailianDescriptionPilotScope `json:"scope"`
	ConnectionID         string                       `json:"connectionId"`
	CredentialReference  string                       `json:"credentialReference"`
	EndpointDigest       string                       `json:"endpointDigest"`
	VerificationRevision string                       `json:"verificationRevision"`
	StartsAt             time.Time                    `json:"startsAt"`
	ExpiresAt            time.Time                    `json:"expiresAt"`
}

func (p *BailianDescriptionPilot) Validate() error {
	if p == nil {
		return nil
	}
	digest, err := hex.DecodeString(p.EndpointDigest)
	if !d.ValidFact(p.Scope.OrganizationID, 128) || p.Scope.OrganizationID == credential.PlatformOwner ||
		!d.ValidFact(p.Scope.MemberID, 128) || !agentconfig.UUID(p.Scope.ConversationID) || !agentconfig.UUID(p.Scope.CommandKey) ||
		!credential.IsRegisteredConnection(p.ConnectionID) || !d.ValidFact(p.CredentialReference, 128) ||
		!strings.HasPrefix(p.CredentialReference, "channel-credential-v1:") || !d.ValidFact(p.VerificationRevision, 128) || err != nil || len(digest) != sha256.Size ||
		strings.ToLower(p.EndpointDigest) != p.EndpointDigest || p.StartsAt.IsZero() || !p.StartsAt.Before(p.ExpiresAt) {
		return d.ErrInvalid
	}
	return nil
}

type BailianDescriptionPilotPolicies struct {
	Planning governed.RoutePolicy
	Content  governed.RoutePolicy
}

// QualifyDescriptionPilot requires a separately approved command and a current
// provider verification receipt. Qualification is read-only and never resolves the Key.
func (s *PlatformChannels) QualifyDescriptionPilot(ctx context.Context, scope BailianDescriptionPilotScope) (BailianDescriptionPilotPolicies, error) {
	now := time.Now()
	if s == nil || s.DescriptionPilot == nil {
		return BailianDescriptionPilotPolicies{}, d.ErrNeedsConfiguration
	}
	grant := s.DescriptionPilot
	if grant.Validate() != nil || grant.Scope != scope || now.Before(grant.StartsAt) || !now.Before(grant.ExpiresAt) ||
		s.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Catalog == nil || s.Reader == nil {
		return BailianDescriptionPilotPolicies{}, d.ErrNeedsConfiguration
	}
	target, revision, err := s.verifiedBailianPilotTarget(ctx, grant.ConnectionID, grant.CredentialReference, grant.EndpointDigest, true)
	if err != nil || revision != grant.VerificationRevision {
		return BailianDescriptionPilotPolicies{}, d.ErrNeedsConfiguration
	}

	raw, err := json.Marshal(grant)
	if err != nil {
		return BailianDescriptionPilotPolicies{}, d.ErrNeedsConfiguration
	}
	version := sha256.Sum256(raw)
	catalog := s.Catalog.Managed.Catalog
	plan, err := pilotPolicy(catalog, target, scope.OrganizationID, aicapability.OperationAIWorkbenchChatPlan,
		einoplanner.ShortDescriptionPromptVersion, hex.EncodeToString(version[:]), governed.BailianDescriptionPlanningInputCap, descriptionPilotPlanningMaximumMicropoints)
	if err != nil {
		return BailianDescriptionPilotPolicies{}, err
	}
	content, err := pilotPolicy(catalog, target, scope.OrganizationID, aicapability.OperationProductContentDecision,
		agentconfig.ShortDescriptionPilotPromptVersion, hex.EncodeToString(version[:]), governed.BailianDescriptionContentInputCap, descriptionPilotContentMaximumMicropoints)
	if err != nil {
		return BailianDescriptionPilotPolicies{}, err
	}
	return BailianDescriptionPilotPolicies{Planning: plan, Content: content}, nil
}

func successfulPilotProbe(sample *d.BailianVerificationSample) bool {
	return sample != nil && sample.Sent && sample.Passed && sample.UsageKnown
}

func (s *PlatformChannels) verifiedBailianPilotTarget(ctx context.Context, connection, reference, endpoint string, shortTask bool) (bailianVerificationTarget, string, error) {
	if s.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Registrations == nil ||
		s.Catalog.Managed.Metadata == nil || s.Reader == nil {
		return bailianVerificationTarget{}, "", d.ErrNeedsConfiguration
	}
	normalCap := governed.BailianVerificationNormalCap
	if shortTask {
		normalCap = governed.BailianShortTaskNormalCap
	}
	target, err := s.bailianVerificationTarget(ctx, connection, normalCap)
	if err != nil || target.meta.Reference != reference || target.meta.EndpointDigest != endpoint {
		return bailianVerificationTarget{}, "", d.ErrNeedsConfiguration
	}
	key, mode := verificationScope(target.meta, shortTask)
	revision, err := s.Reader.Current(ctx, key)
	record := revision.Payload.BailianVerification
	if err != nil || revision.Scope != key || revision.ID == "" || record == nil || record.Status != "verified" || record.Mode != mode ||
		record.ConnectionID != connection || record.CredentialReference != reference || record.EndpointDigest != endpoint ||
		record.Model != credential.BailianResponsesModel || record.PriceID != target.priceID || record.PriceVersion != target.tariff.PriceVersion ||
		!successfulPilotProbe(record.Normal) || !successfulPilotProbe(record.Capped) {
		return bailianVerificationTarget{}, "", d.ErrNeedsConfiguration
	}
	return target, revision.ID, nil
}

func pilotPolicy(catalog *Catalog, target bailianVerificationTarget, org string, operation aicapability.Operation, prompt, version string, inputCap, maximumMicropoints int64) (governed.RoutePolicy, error) {
	scope := d.Scope{OrganizationID: org, Capability: string(operation)}
	candidates := catalog.Candidates(scope)
	if len(candidates) != 1 {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	anchor := catalog.definitions[scope][candidates[0]]
	if anchor.Text == nil || anchor.MaximumMicropoints <= 0 {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	p := anchor.Text.ShapeProfile()
	p.PromptVersion = prompt
	if operation == aicapability.OperationAIWorkbenchChatPlan {
		p.OutputSchemaVersion = einoplanner.ShortDescriptionSchemaVersion
	}
	p.MaximumPromptTokens = min(p.MaximumPromptTokens, inputCap)
	p.MaximumCompletionTokens = min(p.MaximumCompletionTokens, governed.BailianDescriptionOutputCap)
	return bailianPilotPolicy(p, target, operation, "qwen-description-pilot", governed.BailianDescriptionPilotPolicy, version,
		anchor.MaximumCostMicros, min(anchor.MaximumMicropoints, maximumMicropoints))
}

func bailianPilotPolicy(p aicapability.ModelProfile, target bailianVerificationTarget, operation aicapability.Operation, name, adapterPolicy, version string, maxCost, maxPoints int64) (governed.RoutePolicy, error) {
	p.ClientName, p.ProviderID, p.ModelID = name, credential.BailianResponsesProvider, credential.BailianResponsesModel
	p.ConnectionID, p.CredentialVersion, p.EndpointIdentityDigest = target.meta.ConnectionID, target.meta.Reference, target.meta.EndpointDigest
	p.AdapterKind, p.AdapterPolicyVersion = string(governed.AdapterBailianResponses), adapterPolicy
	p.ThinkingMode, p.ImagePromptTokenEstimate, p.UsageMappingVersion = "", 0, aicapability.ReferenceTextTotalsV1
	p.RoutingPolicyVersion = version
	p.BillingMode, p.Currency, p.CostPricingVersion, p.OfficialTariff = aicapability.ModelPlatformPoints, "CNY", target.tariff.PriceVersion, target.tariff
	p.InputMicrosPerMillion, p.OutputMicrosPerMillion = target.tariff.Rates.InputText, target.tariff.Rates.OutputText
	amount, costErr := p.MaximumCost()
	points, pointsErr := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
	if costErr != nil || pointsErr != nil || amount > maxCost || points > maxPoints || !governed.ValidRouteProfile(p, operation) {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	return governed.RoutePolicy{CredentialOwner: credential.PlatformOwner, Profile: p,
		AdmittedCredentialVersion: p.CredentialVersion, AdmittedEndpointIdentityDigest: p.EndpointIdentityDigest}, nil
}
