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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// BailianIndependentContentQuote identifies one direct Workbench quote. It has
// no confirmation, credential secret, or capability to dispatch.
type BailianIndependentContentQuote struct {
	OrganizationID           string                                 `json:"organizationId"`
	ActorID                  string                                 `json:"actorId"`
	MemberID                 string                                 `json:"memberId"`
	CreateKey                string                                 `json:"createKey"`
	MessageKey               string                                 `json:"messageKey"`
	Message                  string                                 `json:"message"`
	MessageDigest            string                                 `json:"messageDigest"`
	ItemID                   string                                 `json:"itemId"`
	ProductKey               string                                 `json:"productKey"`
	ProductVersion           string                                 `json:"productVersion"`
	PublicationID            string                                 `json:"publicationId"`
	Selection                proposal.ContentSelection              `json:"selection"`
	ConnectionID             string                                 `json:"connectionId"`
	CredentialReference      string                                 `json:"credentialReference"`
	EndpointDigest           string                                 `json:"endpointDigest"`
	VerificationRevision     string                                 `json:"verificationRevision"`
	PriceID                  string                                 `json:"priceId"`
	PriceVersion             string                                 `json:"priceVersion"`
	StartsAt                 time.Time                              `json:"startsAt"`
	ExpiresAt                time.Time                              `json:"expiresAt"`
	ConfirmedAttributes      []contentagent.ConfirmedTrialAttribute `json:"confirmedAttributes,omitempty"`
	RequireSellingPointFacts bool                                   `json:"requireSellingPointFacts,omitempty"`

	ConfirmedSellingPointEvidence *contentagent.ConfirmedSellingPointEvidence `json:"confirmedSellingPointEvidence,omitempty"`
}

// BailianIndependentContentConfirmation binds one execution to an existing quote.
type BailianIndependentContentConfirmation struct {
	ConversationID     string `json:"conversationId"`
	ProposalID         string `json:"proposalId"`
	ProposalDigest     string `json:"proposalDigest"`
	ApprovalDigest     string `json:"approvalDigest"`
	MaximumMicropoints int64  `json:"maximumMicropoints"`
	ConfirmationKey    string `json:"confirmationKey"`
}

func (c *BailianIndependentContentConfirmation) Validate(quote *BailianIndependentContentQuote) error {
	if c == nil {
		return nil
	}
	if quote == nil || !agentconfig.UUID(c.ConversationID) || !agentconfig.UUID(c.ProposalID) ||
		!pilotSHA256(c.ProposalDigest) || !pilotSHA256(c.ApprovalDigest) || c.MaximumMicropoints <= 0 ||
		!agentconfig.UUID(c.ConfirmationKey) || c.ConfirmationKey == quote.CreateKey || c.ConfirmationKey == quote.MessageKey {
		return d.ErrInvalid
	}
	return nil
}

func (p *BailianIndependentContentQuote) Validate() error {
	if p == nil {
		return nil
	}
	digest := sha256.Sum256([]byte(p.Message))
	if !d.ValidFact(p.OrganizationID, 128) || p.OrganizationID == credential.PlatformOwner ||
		!d.ValidFact(p.ActorID, 128) || !d.ValidFact(p.MemberID, 128) ||
		!agentconfig.UUID(p.CreateKey) || !agentconfig.UUID(p.MessageKey) || p.CreateKey == p.MessageKey ||
		!d.ValidFact(p.Message, 8192) || p.MessageDigest != hex.EncodeToString(digest[:]) || !agentconfig.UUID(p.ItemID) || !d.ValidFact(p.ProductKey, 128) ||
		!d.ValidFact(p.ProductVersion, 128) || !d.ValidFact(p.PublicationID, 128) ||
		!p.Selection.ReadyForDirectGeneration() || p.RequireSellingPointFacts && !p.Selection.SellingPoints ||
		p.ConfirmedSellingPointEvidence != nil && (p.RequireSellingPointFacts || !p.Selection.SellingPoints ||
			!p.ConfirmedSellingPointEvidence.Valid()) ||
		!contentagent.ValidConfirmedTrialAttributes(p.ConfirmedAttributes) ||
		!credential.IsRegisteredConnection(p.ConnectionID) ||
		!strings.HasPrefix(p.CredentialReference, "channel-credential-v1:") || !d.ValidFact(p.CredentialReference, 128) ||
		!pilotSHA256(p.EndpointDigest) || !d.ValidFact(p.VerificationRevision, 128) ||
		!d.ValidFact(p.PriceID, 128) || !d.ValidFact(p.PriceVersion, 128) ||
		p.StartsAt.IsZero() || !p.StartsAt.Before(p.ExpiresAt) {
		return d.ErrInvalid
	}
	return nil
}

func (p *BailianIndependentContentQuote) CurrentAt(now time.Time) bool {
	return p != nil && p.Validate() == nil && !now.Before(p.StartsAt) && now.Before(p.ExpiresAt)
}

func (s *PlatformChannels) PreviewIndependentBailianContent(ctx context.Context, base aicapability.ModelProfile, capacity aicapability.TextCapacityEvidence) (aicapability.TextProfileSnapshot, error) {
	if s == nil {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	p := s.IndependentContentQuote
	now := time.Now().UTC()
	if !p.CurrentAt(now) || !capacity.CurrentAt(now) || !capacity.UsesEstimate() || !capacity.MatchesProfile(base) ||
		base.AdapterKind != string(governed.AdapterBailianResponses) ||
		base.PromptVersion != agentconfig.BailianScopedContentPromptVersion || base.OutputSchemaVersion != agentconfig.ContentActionVersion ||
		base.ConnectionID != p.ConnectionID || base.CredentialVersion != p.CredentialReference ||
		base.EndpointIdentityDigest != p.EndpointDigest || base.OfficialTariff.PriceVersion != p.PriceVersion {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	target, revision, err := s.verifiedBailianTarget(ctx, p.ConnectionID, p.CredentialReference, p.EndpointDigest, true)
	if err != nil || target.priceID != p.PriceID || target.tariff != base.OfficialTariff || revision != p.VerificationRevision {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return aicapability.TextProfileSnapshot{}, d.ErrNeedsConfiguration
	}
	digest := sha256.Sum256(raw)
	if p.ConfirmedSellingPointEvidence != nil {
		base.OutputSchemaVersion = agentconfig.ContentConfirmedSellingPointsActionVersion
	} else if p.RequireSellingPointFacts {
		base.OutputSchemaVersion = agentconfig.ContentSellingPointFactsActionVersion
	}
	return boundedContentQuoteProfile(base, capacity, hex.EncodeToString(digest[:]), p.ExpiresAt, now)
}
