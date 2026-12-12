package routeconfiguration

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// StoreRouteChoiceBinding is the deployment scope for the existing published
// Choice price and a dedicated, already qualified platform payer. The scope
// remains selected when a live credential or publication becomes unavailable.
type StoreRouteChoiceBinding struct {
	Organizations     []string                              `json:"organizations"`
	ConnectionID      string                                `json:"connectionId"`
	CredentialVersion string                                `json:"credentialVersion"`
	Model             string                                `json:"model"`
	PriceID           string                                `json:"priceId"`
	Qualification     string                                `json:"qualification"`
	ValidUntil        time.Time                             `json:"validUntil"`
	MaximumTokens     int64                                 `json:"maximumInputTokens"`
	MaximumBytes      int                                   `json:"maximumInputBytes"`
	ResponseBytes     int                                   `json:"maximumResponseBytes"`
	DeadlineSeconds   int                                   `json:"deadlineSeconds"`
	Policy            aicapability.SharedPlatformSendPolicy `json:"sendPolicy"`
	SystemOne         *BailianSystemOneChoiceEvidence       `json:"systemOne,omitempty"`
}

// BailianSystemOneChoiceEvidence binds a deployment-owned qualification for
// System One to the current payer, credential, endpoint and published tariff.
// Workbench only assembles a sender for the isolated composition.
type BailianSystemOneChoiceEvidence struct {
	Version           string `json:"version"`
	ConnectionID      string `json:"connectionId"`
	CredentialVersion string `json:"credentialVersion"`
	Account           string `json:"account"`
	EndpointDigest    string `json:"endpointDigest"`
	PriceVersion      string `json:"priceVersion"`
}

func (b StoreRouteChoiceBinding) Valid() bool {
	systemOne := b.SystemOne
	if systemOne != nil {
		if b.Model != aicapability.BailianSystemOneChoiceModel || b.MaximumTokens > aicapability.BailianSystemOneMaxInput ||
			systemOne.Version != b.Qualification || systemOne.ConnectionID != b.ConnectionID ||
			systemOne.CredentialVersion != b.CredentialVersion || systemOne.Account != b.Policy.Account ||
			!d.ValidFact(systemOne.EndpointDigest, 64) || len(systemOne.EndpointDigest) != 64 || !d.ValidFact(systemOne.PriceVersion, 128) {
			return false
		}
	} else if b.Model == aicapability.BailianSystemOneChoiceModel {
		return false
	}
	return len(b.Organizations) != 0 && len(b.Organizations) <= 64 && credential.IsRegisteredConnection(b.ConnectionID) &&
		d.ValidFact(b.CredentialVersion, 128) && d.ValidFact(b.Model, 128) && d.ValidFact(b.PriceID, 64) &&
		d.ValidFact(b.Qualification, 128) && !b.ValidUntil.IsZero() && b.Policy.Valid() && b.Policy.MaxInFlight == 1 &&
		b.MaximumTokens > 0 && b.MaximumTokens <= 1<<20 && b.MaximumBytes > 0 && b.MaximumBytes <= 1<<20 &&
		b.ResponseBytes > 0 && b.ResponseBytes <= 1<<20 && b.DeadlineSeconds > 0 && b.DeadlineSeconds <= 120
}

func (s *PlatformChannels) QualifyStoreRouteChoice(ctx context.Context, org string, b StoreRouteChoiceBinding) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
	var empty governed.QualifiedRoute
	var noPolicy aicapability.SharedPlatformSendPolicy
	if s == nil || s.Catalog == nil || s.Catalog.Prices == nil || s.Management == nil || s.VerificationSecrets == nil || s.Reader == nil ||
		!b.Valid() || !slices.Contains(b.Organizations, org) || !s.Catalog.now().Before(b.ValidUntil) {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	// Refuse a payer shared with an enabled legacy connection. The dedicated
	// connection itself must have no model published through the old text path.
	connections, err := s.Management.RegisteredConnections(ctx, credential.PlatformOwner)
	if err != nil {
		return empty, noPolicy, err
	}
	provider, credentialChannel, priceChannel := "openai", credential.OfficialOpenAIChannel, credential.OfficialOpenAIChannel
	adapter, usage := aicapability.StoreRouteDecisionAdapter, aicapability.DecisionChoiceUsageV1
	if b.SystemOne != nil {
		provider, credentialChannel, priceChannel = credential.BailianResponsesProvider, credential.BailianResponsesChannel, aicapability.BailianSystemOneChoiceAdapter
		adapter, usage = aicapability.BailianSystemOneChoiceAdapter, aicapability.BailianSystemOneChoiceUsageV1
		staticConnections, err := s.Management.List(ctx, credential.PlatformOwner)
		if err != nil {
			return empty, noPolicy, err
		}
		connections = append(connections, staticConnections...)
	}
	matched := false
	for _, c := range connections {
		bailianAlias := b.SystemOne != nil && (c.Provider == "qwen" || c.Account == b.Policy.Account)
		if !c.Enabled || c.Provider != provider && !bailianAlias {
			continue
		}
		if c.ConnectionID == b.ConnectionID && c.Account == b.Policy.Account && c.Provider == provider && c.Channel == credentialChannel && c.KeyPresent {
			matched = true
			continue
		}
		if c.Account == "" || c.Account == b.Policy.Account || c.ConnectionID == b.ConnectionID {
			return empty, noPolicy, d.ErrUnavailable
		}
	}
	if !matched {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	legacy, _, err := s.read(ctx, b.ConnectionID)
	if err != nil && !errors.Is(err, d.ErrNotFound) || err == nil && (len(legacy.Organizations) != 0 || len(legacy.TextModels) != 0) {
		return empty, noPolicy, d.ErrUnavailable
	}
	secret, err := s.VerificationSecrets.Resolve(ctx, credential.PlatformOwner, b.ConnectionID, b.CredentialVersion)
	meta := secret.Metadata
	validEndpoint := meta.BaseURL == credential.OfficialOpenAIBaseURL
	if b.SystemOne != nil {
		validEndpoint = meta.Region == credential.BailianResponsesRegion && meta.BaseURL != "" &&
			credential.BailianResponsesBaseURL(meta.BaseURL) == meta.BaseURL &&
			b.SystemOne.EndpointDigest == governed.EndpointIdentityDigest(meta.BaseURL)
	}
	if err != nil || meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != b.ConnectionID || meta.Reference != b.CredentialVersion ||
		!meta.Enabled || !meta.KeyPresent || meta.Account != b.Policy.Account || meta.Provider != provider || meta.Channel != credentialChannel ||
		!validEndpoint || secret.APIKey == "" {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	publication, err := s.Catalog.Prices.Current(ctx)
	if err != nil {
		return empty, noPolicy, err
	}
	prices := publication.Payload.PlatformPrices
	now := s.Catalog.now()
	if !slices.ContainsFunc(prices.Prices, func(p d.PublishedModelPrice) bool {
		return p.ID == b.PriceID && p.Model == b.Model && p.Provider == provider && p.PlatformConnectionID == b.ConnectionID &&
			p.Channel == priceChannel && p.Region == meta.Region && p.UsageVersion == usage &&
			!now.Before(p.EffectiveFrom) && now.Before(p.EffectiveUntil)
	}) {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	tariff, err := prices.Resolve(b.PriceID, b.Model, priceChannel, now)
	if err != nil || tariff.UsageVersion != usage || b.SystemOne != nil && tariff.PriceVersion != b.SystemOne.PriceVersion {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	profile := aicapability.ModelProfile{
		ClientName: b.ConnectionID, ConnectionID: b.ConnectionID, ModelID: b.Model, ProviderID: provider, BillingMode: aicapability.ModelPlatformPoints,
		AdapterKind: adapter, AdapterPolicyVersion: adapter,
		EndpointIdentityDigest: governed.EndpointIdentityDigest(meta.BaseURL), CredentialVersion: meta.Reference, RoutingPolicyVersion: b.Qualification,
		PromptVersion: aicapability.StoreRouteDecisionPromptVersion, OutputSchemaVersion: aicapability.StoreRouteDecisionSchemaVersion,
		UsageMappingVersion: tariff.UsageVersion, CostPricingVersion: tariff.PriceVersion, OfficialTariff: tariff, Currency: tariff.Currency,
		MaximumPromptTokens: b.MaximumTokens, MaximumInputBytes: b.MaximumBytes, MaximumOutputBytes: b.ResponseBytes,
		DeadlineBound: time.Duration(b.DeadlineSeconds) * time.Second,
	}
	return governed.QualifiedRoute{Profile: profile, Endpoint: meta.BaseURL, APIKey: secret.APIKey, CredentialOwner: credential.PlatformOwner}, b.Policy, nil
}
