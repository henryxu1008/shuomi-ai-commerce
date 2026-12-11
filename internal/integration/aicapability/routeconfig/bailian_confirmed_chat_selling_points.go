package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// BailianConfirmedChatSellingPointsEvidence describes the separately admitted
// ordinary use. ContractRevision references the operator's exact protocol and
// output-contract evidence, independently of the connection's short probe.
type BailianConfirmedChatSellingPointsEvidence struct {
	OrganizationID   string                            `json:"organizationId"`
	PriceID          string                            `json:"priceId"`
	PriceVersion     string                            `json:"priceVersion"`
	ContractRevision string                            `json:"contractRevision"`
	Capacity         aicapability.TextCapacityEvidence `json:"capacity"`
}

func (row BailianTextEvidence) validConfirmedChatSellingPoints() bool {
	p := row.ConfirmedChatSellingPoints
	return p != nil && row.ShortTaskVerificationRevision != "" &&
		slices.Contains(row.Purposes, aicapability.OperationProductContentDecision) &&
		d.ValidFact(p.OrganizationID, 128) && p.OrganizationID != credential.PlatformOwner &&
		d.ValidFact(p.PriceID, 128) && d.ValidFact(p.PriceVersion, 128) && d.ValidFact(p.ContractRevision, 128) &&
		p.Capacity.Valid() && p.Capacity.UsesEstimate() && p.Capacity.EndpointDigest == row.EndpointDigest &&
		p.Capacity.PriceVersion == p.PriceVersion && p.Capacity.OutputTokens >= 16 &&
		p.Capacity.OutputTokens <= governed.ResponsesTextMaximumOutputTokens
}

// QualifyConfirmedChatSellingPoints uses an already selected ordinary content
// route. It neither grants business authority nor expands that route's limits.
func (s *PlatformChannels) QualifyConfirmedChatSellingPoints(ctx context.Context, org string, base governed.RoutePolicy) (governed.RoutePolicy, error) {
	profile, capacity := base.ShapeProfile(), base.TextCapacity
	now := time.Now()
	if s == nil || base.CredentialOwner != credential.PlatformOwner ||
		profile.ProviderID != credential.BailianResponsesProvider || profile.ModelID != credential.BailianResponsesModel ||
		profile.AdapterKind != string(governed.AdapterBailianResponses) || profile.AdapterPolicyVersion != governed.BailianResponsesPolicy ||
		profile.PromptVersion != agentconfig.BailianContentPromptVersion || profile.OutputSchemaVersion != agentconfig.ContentActionVersion ||
		!capacity.UsesEstimate() || !capacity.CurrentAt(now) || !capacity.MatchesProfile(profile) {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	for _, row := range s.BailianTextEvidence {
		if row.ConnectionID != profile.ConnectionID || row.CredentialReference != profile.CredentialVersion ||
			row.EndpointDigest != profile.EndpointIdentityDigest || row.Model != profile.ModelID || !row.validConfirmedChatSellingPoints() {
			continue
		}
		proof := *row.ConfirmedChatSellingPoints
		if org != proof.OrganizationID || proof.PriceVersion != profile.OfficialTariff.PriceVersion ||
			!proof.Capacity.CurrentAt(now) || proof.Capacity.EstimatePolicy != capacity.EstimatePolicy {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		target, revision, err := s.verifiedBailianTarget(ctx, row.ConnectionID, row.CredentialReference, row.EndpointDigest, true)
		if err != nil || revision != row.ShortTaskVerificationRevision || target.priceID != proof.PriceID || target.tariff != profile.OfficialTariff {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		capacity.ContextTokens = min(capacity.ContextTokens, proof.Capacity.ContextTokens)
		capacity.InputTokens = min(profile.MaximumPromptTokens, capacity.InputTokens, proof.Capacity.InputTokens, capacity.ContextTokens)
		capacity.OutputTokens = min(profile.MaximumCompletionTokens, capacity.OutputTokens, proof.Capacity.OutputTokens, capacity.ContextTokens, governed.ResponsesTextMaximumOutputTokens)
		capacity.ValidUntil = min(capacity.ValidUntil, proof.Capacity.ValidUntil)
		capacity.WireBytes = min(capacity.WireBytes, proof.Capacity.WireBytes)
		capacity.ContextFraming = max(capacity.ContextFraming, proof.Capacity.ContextFraming)
		if profile.MaximumInputBytes <= 0 || int64(profile.MaximumInputBytes) > capacity.WireBytes {
			profile.MaximumInputBytes = int(capacity.WireBytes)
		}
		profile.MaximumPromptTokens, profile.MaximumCompletionTokens = capacity.InputTokens, capacity.OutputTokens
		encoded, err := json.Marshal(struct {
			Base            string
			ConnectionProof string
			Evidence        BailianConfirmedChatSellingPointsEvidence
		}{profile.RoutingPolicyVersion, revision, proof})
		if err != nil {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		digest := sha256.Sum256(encoded)
		profile.RoutingPolicyVersion = hex.EncodeToString(digest[:])
		capacity.Version = profile.RoutingPolicyVersion
		profile.AdapterPolicyVersion = aicapability.BailianConfirmedChatSellingPointsPolicy
		profile.PromptVersion = agentconfig.BailianScopedContentPromptVersion
		profile.OutputSchemaVersion = agentconfig.ContentConfirmedSellingPointsActionVersion
		if !capacity.CurrentAt(now) || !capacity.MatchesProfile(profile) ||
			!governed.ValidRouteProfile(profile, aicapability.OperationProductContentDecision) {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		base.Profile, base.TextCapacity = profile, capacity
		return base, nil
	}
	return governed.RoutePolicy{}, d.ErrNeedsConfiguration
}
