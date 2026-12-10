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
)

// BailianContentVerificationSource is reconstructed from ProjectCenter, the
// original Workbench command and the settled task. It is not an HTTP input.
type BailianContentVerificationSource struct {
	OrganizationID  string `json:"organizationId"`
	ActorID         string `json:"actorId"`
	MemberID        string `json:"memberId"`
	ProjectID       string `json:"projectId"`
	ProjectRevision uint64 `json:"projectRevision"`
	RoundID         string `json:"roundId"`
	StepID          string `json:"stepId"`
	StepVersion     uint64 `json:"stepVersion"`
	ConversationID  string `json:"conversationId"`
	MessageID       string `json:"messageId"`
	CommandKey      string `json:"commandKey"`
	TaskID          string `json:"taskId"`
	ProductKey      string `json:"productKey"`
	ProductVersion  string `json:"productVersion"`
	FrozenDigest    string `json:"frozenDigest"`
}

// BailianContentVerification is private configuration for a read-only quote.
// Neither a preview nor this configuration authorizes sending a model request.
type BailianContentVerification struct {
	Source               BailianContentVerificationSource        `json:"source"`
	ConnectionID         string                                  `json:"connectionId"`
	CredentialReference  string                                  `json:"credentialReference"`
	EndpointDigest       string                                  `json:"endpointDigest"`
	VerificationRevision string                                  `json:"verificationRevision"`
	PriceID              string                                  `json:"priceId"`
	PriceVersion         string                                  `json:"priceVersion"`
	StartsAt             time.Time                               `json:"startsAt"`
	ExpiresAt            time.Time                               `json:"expiresAt"`
	Confirmation         *BailianContentVerificationConfirmation `json:"confirmation,omitempty"`
}

// BailianContentVerificationConfirmation is installed only after approval of
// the exact preview. The keys are for the original owners' normal commands.
type BailianContentVerificationConfirmation struct {
	RetryKey           string `json:"retryKey"`
	MessageKey         string `json:"messageKey"`
	ConfirmationKey    string `json:"confirmationKey"`
	ApprovalDigest     string `json:"approvalDigest"`
	MaximumMicropoints int64  `json:"maximumMicropoints"`
}

func (p *BailianContentVerification) Validate() error {
	if p == nil {
		return nil
	}
	s := p.Source
	if !d.ValidFact(s.OrganizationID, 128) || s.OrganizationID == credential.PlatformOwner ||
		!d.ValidFact(s.ActorID, 128) || !d.ValidFact(s.MemberID, 128) || s.ProjectRevision == 0 || s.StepVersion == 0 ||
		!agentconfig.UUID(s.ProjectID) || !agentconfig.UUID(s.RoundID) || !agentconfig.UUID(s.StepID) ||
		!agentconfig.UUID(s.ConversationID) || !agentconfig.UUID(s.MessageID) || !d.ValidFact(s.CommandKey, 128) ||
		!agentconfig.UUID(s.TaskID) || !d.ValidFact(s.ProductKey, 128) || !d.ValidFact(s.ProductVersion, 128) ||
		!pilotSHA256(s.FrozenDigest) || !pilotSHA256(p.EndpointDigest) || !credential.IsRegisteredConnection(p.ConnectionID) ||
		!d.ValidFact(p.CredentialReference, 128) || !strings.HasPrefix(p.CredentialReference, "channel-credential-v1:") ||
		!d.ValidFact(p.VerificationRevision, 128) || !d.ValidFact(p.PriceID, 128) || !d.ValidFact(p.PriceVersion, 128) ||
		p.StartsAt.IsZero() || !p.StartsAt.Before(p.ExpiresAt) {
		return d.ErrInvalid
	}
	if c := p.Confirmation; c != nil {
		if !agentconfig.UUID(c.RetryKey) || !agentconfig.UUID(c.MessageKey) || !agentconfig.UUID(c.ConfirmationKey) ||
			c.MessageKey == s.CommandKey || c.MessageKey == c.ConfirmationKey || c.RetryKey == c.ConfirmationKey ||
			c.RetryKey == c.MessageKey || !pilotSHA256(c.ApprovalDigest) || c.MaximumMicropoints <= 0 {
			return d.ErrInvalid
		}
	}
	return nil
}

// PreviewBailianContentVerification reuses the current non-thinking receipt
// without resolving an API key. The returned profile is only for quote
// calculation and is rejected by the shared catalog.
func (s *PlatformChannels) PreviewBailianContentVerification(ctx context.Context, source BailianContentVerificationSource, original aicapability.TextProfileSnapshot) (aicapability.TextProfileSnapshot, error) {
	if s == nil || s.ContentVerification == nil {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	grant := s.ContentVerification
	now := time.Now().UTC()
	base := original.Profile
	capacity := original.FrozenExecutionBudget.Capacity
	if grant.Validate() != nil || grant.Source != source || now.Before(grant.StartsAt) || !now.Before(grant.ExpiresAt) ||
		original.EstimateApproval != source.FrozenDigest || !capacity.CurrentAt(now) || !capacity.UsesEstimate() ||
		!capacity.MatchesProfile(base) || base.AdapterKind != string(governed.AdapterBailianResponses) ||
		base.PromptVersion != agentconfig.BailianScopedContentPromptVersion || base.OutputSchemaVersion != agentconfig.ContentActionVersion ||
		base.ConnectionID != grant.ConnectionID || base.CredentialVersion != grant.CredentialReference ||
		base.EndpointIdentityDigest != grant.EndpointDigest || base.OfficialTariff.PriceVersion != grant.PriceVersion {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	target, revision, err := s.verifiedBailianTarget(ctx, grant.ConnectionID, grant.CredentialReference, grant.EndpointDigest, true)
	if err != nil || target.priceID != grant.PriceID || target.tariff != base.OfficialTariff || revision != grant.VerificationRevision {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	preview := *grant
	preview.Confirmation = nil // Approval must not change the preview digest.
	raw, err := json.Marshal(preview)
	if err != nil {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	version := sha256.Sum256(raw)
	return boundedContentQuoteProfile(base, capacity, hex.EncodeToString(version[:]), grant.ExpiresAt, now)
}

func boundedContentQuoteProfile(base aicapability.ModelProfile, capacity aicapability.TextCapacityEvidence, version string, expires, now time.Time) (aicapability.TextProfileSnapshot, error) {
	base.RoutingPolicyVersion = version
	base.AdapterPolicyVersion = governed.BailianBuyerCopyVerificationPolicy
	base.MaximumPromptTokens = min(base.MaximumPromptTokens, capacity.InputTokens)
	capacity.InputTokens = base.MaximumPromptTokens
	// Keep the original input, context and wire envelope. The Responses
	// provider limit is for Qwen4-Max with reasoning.effort=none.
	const maximumProviderOutput = 131072
	capacity.OutputTokens = min(capacity.ContextTokens, maximumProviderOutput, governed.ResponsesTextMaximumOutputTokens)
	base.MaximumCompletionTokens = capacity.OutputTokens
	capacity.ValidUntil = min(capacity.ValidUntil, expires.Unix())
	capacity.Version = base.RoutingPolicyVersion
	if !capacity.CurrentAt(now) || !governed.ValidRouteProfile(base, aicapability.OperationProductContentDecision) {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	return aicapability.TextProfileSnapshot{Profile: base, Capacity: capacity}, nil
}
