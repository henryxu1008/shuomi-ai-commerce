package routeconfiguration

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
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
	provider, channel := "openai", credential.OfficialOpenAIChannel
	adapter, priceChannel, usage := aicapability.StoreRouteDecisionAdapter, credential.OfficialOpenAIChannel, aicapability.DecisionChoiceUsageV1
	if b.SystemOne != nil {
		provider, channel = credential.BailianResponsesProvider, credential.BailianResponsesChannel
		adapter, priceChannel, usage = aicapability.BailianSystemOneChoiceAdapter, aicapability.BailianSystemOneChoiceAdapter, aicapability.BailianSystemOneChoiceUsageV1
	}
	payer := storeRouteChoicePayer{connection: b.ConnectionID, account: b.Policy.Account, provider: provider, channel: channel}
	if err := s.verifyStoreRouteChoicePayer(ctx, payer); err != nil {
		return empty, noPolicy, err
	}
	secret, err := s.VerificationSecrets.Resolve(ctx, credential.PlatformOwner, b.ConnectionID, b.CredentialVersion)
	if err != nil || secret.APIKey == "" {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	meta := secret.Metadata
	expectedPrice := d.PublishedModelPrice{
		ID: b.PriceID, Model: b.Model, Provider: provider, PlatformConnectionID: b.ConnectionID,
		Channel: priceChannel, Region: meta.Region, UsageVersion: usage,
	}
	if b.SystemOne != nil {
		if !matchesSystemOneChoiceCredential(meta, payer, b.CredentialVersion, b.SystemOne.EndpointDigest) {
			return empty, noPolicy, d.ErrNeedsConfiguration
		}
		expectedPrice.Version = b.SystemOne.PriceVersion
	} else if !payer.matchesMetadata(meta, b.CredentialVersion) || meta.BaseURL != credential.OfficialOpenAIBaseURL {
		return empty, noPolicy, d.ErrNeedsConfiguration
	}
	tariff, err := s.publishedPlatformTariff(ctx, expectedPrice)
	if err != nil {
		return empty, noPolicy, err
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

type storeRouteChoicePayer struct {
	connection, account, provider, channel string
}

func (p storeRouteChoicePayer) matchesMetadata(meta credential.Metadata, reference string) bool {
	return meta.OrganizationID == credential.PlatformOwner && meta.ConnectionID == p.connection &&
		meta.Reference == reference && meta.Enabled && meta.KeyPresent && meta.Account == p.account &&
		meta.Provider == p.provider && meta.Channel == p.channel
}

func matchesSystemOneChoiceCredential(meta credential.Metadata, payer storeRouteChoicePayer, reference, endpointDigest string) bool {
	return payer.matchesMetadata(meta, reference) && meta.Region == credential.BailianResponsesRegion &&
		meta.BaseURL != "" && credential.BailianResponsesBaseURL(meta.BaseURL) == meta.BaseURL &&
		governed.EndpointIdentityDigest(meta.BaseURL) == endpointDigest
}

func (s *PlatformChannels) verifyStoreRouteChoicePayer(ctx context.Context, payer storeRouteChoicePayer) error {
	// An enabled alias on the same payer or a legacy model publication on the
	// selected connection makes this dedicated use unavailable.
	connections, err := s.Management.RegisteredConnections(ctx, credential.PlatformOwner)
	if err != nil {
		return err
	}
	static, err := s.Management.List(ctx, credential.PlatformOwner)
	if err != nil {
		return err
	}
	matched := false
	for _, c := range append(connections, static...) {
		// An exact setup-only identity cannot dispatch or compete for a payer.
		if c.Registration != nil && c.Channel == c.Registration.Template && providerpreset.IsPlatformTextSetup(c.Channel) {
			continue
		}
		bailianAlias := payer.provider == credential.BailianResponsesProvider && (c.Provider == "qwen" || c.Account == payer.account)
		if !c.Enabled || c.Provider != payer.provider && !bailianAlias {
			continue
		}
		if c.ConnectionID == payer.connection && c.Account == payer.account && c.Provider == payer.provider && c.Channel == payer.channel && c.KeyPresent {
			matched = true
			continue
		}
		if c.Account == "" || c.Account == payer.account || c.ConnectionID == payer.connection {
			return d.ErrUnavailable
		}
	}
	if !matched {
		return d.ErrNeedsConfiguration
	}
	legacy, _, err := s.read(ctx, payer.connection)
	if err != nil && !errors.Is(err, d.ErrNotFound) || err == nil && (len(legacy.Organizations) != 0 || len(legacy.TextModels) != 0) {
		return d.ErrUnavailable
	}
	if payer.provider == credential.BailianResponsesProvider {
		// The image planning publication has its own scope. A connection
		// without legacy text models can still send vision outside this gate.
		r, err := s.CurrentProductImagePlanningDefault(ctx)
		if err != nil && !errors.Is(err, d.ErrNotFound) {
			return err
		}
		if err == nil && r.Payload.PlatformProductImagePlanningDefault.Enabled &&
			r.Payload.PlatformProductImagePlanningDefault.ConnectionID == payer.connection {
			return d.ErrNeedsConfiguration
		}
	}
	return nil
}

func (s *PlatformChannels) publishedPlatformTariff(ctx context.Context, expected d.PublishedModelPrice) (aicapability.OfficialModelTariff, error) {
	publication, err := s.Catalog.Prices.Current(ctx)
	if err != nil {
		return aicapability.OfficialModelTariff{}, err
	}
	prices := publication.Payload.PlatformPrices
	now := s.Catalog.now()
	if !slices.ContainsFunc(prices.Prices, func(p d.PublishedModelPrice) bool {
		return p.ID == expected.ID && p.Model == expected.Model && p.Provider == expected.Provider &&
			p.PlatformConnectionID == expected.PlatformConnectionID && p.Channel == expected.Channel && p.Region == expected.Region &&
			p.UsageVersion == expected.UsageVersion && !now.Before(p.EffectiveFrom) && now.Before(p.EffectiveUntil)
	}) {
		return aicapability.OfficialModelTariff{}, d.ErrNeedsConfiguration
	}
	tariff, err := prices.Resolve(expected.ID, expected.Model, expected.Channel, now)
	if err != nil || tariff.UsageVersion != expected.UsageVersion || expected.Version != "" && tariff.PriceVersion != expected.Version {
		return aicapability.OfficialModelTariff{}, d.ErrNeedsConfiguration
	}
	return tariff, nil
}
