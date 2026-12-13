package routeconfiguration

import (
	"context"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// QualifyBailianAcquisitionTitle rereads only the existing RouteConfig,
// credential metadata and active price. The caller resolves the original
// channel separately, including its runtime secret when needed.
func (s *PlatformChannels) QualifyBailianAcquisitionTitle(ctx context.Context, binding d.BailianAcquisitionTitleBinding,
	org string, profile aicapability.ModelProfile,
) (aicapability.SharedPlatformSendPolicy, error) {
	var stopped aicapability.SharedPlatformSendPolicy
	if s == nil || s.Reader == nil || s.Catalog == nil || s.Catalog.Prices == nil || s.Management == nil ||
		!binding.Valid() || binding.OrganizationID != org || !agentconfig.BailianNativeTitleProfile(profile) {
		return stopped, d.ErrUnavailable
	}
	scope := d.BailianAcquisitionTitleScope()
	rev, err := s.Reader.Current(ctx, scope)
	if err != nil {
		return stopped, err
	}
	approval := rev.Payload.BailianAcquisitionTitleApproval
	if rev.Scope != scope || rev.SchemaVersion != 1 || rev.ID != binding.Revision ||
		!matchesBailianAcquisitionTitleApproval(approval, org, profile) || !s.Catalog.now().Before(approval.ValidUntil) {
		return stopped, d.ErrUnavailable
	}
	connections, err := s.Management.RegisteredConnections(ctx, credential.PlatformOwner)
	if err != nil {
		return stopped, err
	}
	if !slices.ContainsFunc(connections, func(c credential.ManagedConnection) bool {
		return c.OrganizationID == credential.PlatformOwner && c.ConnectionID == profile.ConnectionID &&
			c.Provider == profile.ProviderID && c.Channel == credential.BailianResponsesChannel &&
			c.Region == credential.BailianResponsesRegion && c.Account == approval.Policy.Account && c.Enabled && c.KeyPresent &&
			governed.EndpointIdentityDigest(c.BaseURL) == profile.EndpointIdentityDigest
	}) {
		return stopped, d.ErrUnavailable
	}
	tariff, err := s.bailianAcquisitionTitleTariff(ctx, approval.PriceID, profile)
	if err != nil || tariff != profile.OfficialTariff {
		return stopped, d.ErrUnavailable
	}
	return approval.Policy, nil
}

func (s *PlatformChannels) bailianAcquisitionTitleTariff(ctx context.Context, priceID string, profile aicapability.ModelProfile) (aicapability.OfficialModelTariff, error) {
	// The published tariff uses the manufacturer, while the connection uses the channel provider.
	return s.publishedPlatformTariff(ctx, d.PublishedModelPrice{
		ID: priceID, Version: profile.OfficialTariff.PriceVersion, Model: profile.ModelID, Provider: "qwen",
		PlatformConnectionID: profile.ConnectionID, Channel: credential.BailianResponsesChannel,
		Region: credential.BailianResponsesRegion, UsageVersion: profile.OfficialTariff.UsageVersion,
	})
}

func matchesBailianAcquisitionTitleApproval(a *d.BailianAcquisitionTitleApproval, org string, profile aicapability.ModelProfile) bool {
	return a != nil && a.Enabled && a.OrganizationID == org && a.Operation == aicapability.OperationProductContentDecision &&
		a.ContextKind == "acquisition" && a.TargetLanguage == "en-US" && a.TitleOnly && a.Profile == profile &&
		d.ValidFact(a.PriceID, 64) && a.Policy.Valid() && a.Policy.MaxInFlight == 1
}
