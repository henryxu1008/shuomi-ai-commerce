package routeconfiguration

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func (s *PlatformChannels) ReadPlatformGRSaiProductImage(ctx context.Context, org string) (d.ModelQualification, string, error) {
	if !d.ValidFact(org, 128) || org == credential.PlatformOwner {
		return d.ModelQualification{}, "", d.ErrInvalid
	}
	publication, err := s.CurrentPlatformGRSaiProductImage(ctx)
	if err != nil {
		return d.ModelQualification{}, "", err
	}
	selection := publication.Payload.PlatformGRSaiProductImage
	if !selection.Enabled {
		return d.ModelQualification{}, "", d.ErrNotFound
	}
	if err := s.checkManualGRSaiConnection(ctx, s.Reader, selection.ConnectionID); err != nil {
		return d.ModelQualification{}, "", err
	}
	q, err := s.qualifyManualGRSaiImagePublication(ctx, org, publication.ID, *selection)
	return q, q.ProfileVersion, err
}

func storedGRSaiAutoFillConnection(ctx context.Context, reader d.CurrentReader) (string, error) {
	r, err := currentProductImage(ctx, reader, d.PlatformGRSaiAutoFillScope())
	if errors.Is(err, d.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return r.Payload.PlatformGRSaiAutoFill.ConnectionID, nil
}

func (s *PlatformChannels) checkManualGRSaiConnection(ctx context.Context, reader d.CurrentReader, connection string) error {
	if connection == s.PlatformGRSaiAutoFillConnection {
		return d.ErrConflict
	}
	protected, err := storedGRSaiAutoFillConnection(ctx, reader)
	if err != nil {
		return err
	}
	if connection == protected {
		return d.ErrConflict
	}
	return nil
}

func (s *PlatformChannels) qualifyManualGRSaiImagePublication(ctx context.Context, org, revision string, selection d.PlatformProductImageDefault) (d.ModelQualification, error) {
	return s.qualifyGRSaiImagePublication(ctx, org, revision, selection, d.PlatformGRSaiProductImageBinding)
}

func (s *PlatformChannels) ReadPlatformGRSaiAutoFill(ctx context.Context, org string) (d.ModelQualification, string, error) {
	if s == nil || !credential.IsRegisteredConnection(s.PlatformGRSaiAutoFillConnection) ||
		!d.ValidFact(org, 128) || org == credential.PlatformOwner {
		return d.ModelQualification{}, "", d.ErrNeedsConfiguration
	}
	publication, err := s.CurrentPlatformGRSaiAutoFill(ctx)
	if err != nil {
		return d.ModelQualification{}, "", err
	}
	selection := publication.Payload.PlatformGRSaiAutoFill
	if !selection.Enabled {
		return d.ModelQualification{}, "", d.ErrNotFound
	}
	q, err := s.qualifyPlatformGRSaiAutoFill(ctx, org, publication.ID, *selection)
	return q, q.ProfileVersion, err
}

func (s *PlatformChannels) qualifyPlatformGRSaiAutoFill(ctx context.Context, org, revision string, selection d.PlatformProductImageDefault) (d.ModelQualification, error) {
	if !credential.IsRegisteredConnection(s.PlatformGRSaiAutoFillConnection) || selection.ConnectionID != s.PlatformGRSaiAutoFillConnection {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	return s.qualifyGRSaiImagePublication(ctx, org, revision, selection, d.PlatformGRSaiAutoFillBinding)
}

func (s *PlatformChannels) qualifyGRSaiImagePublication(ctx context.Context, org, revision string, selection d.PlatformProductImageDefault, binding string) (d.ModelQualification, error) {
	if !s.PlatformGRSaiImageRegistration || s.Catalog == nil || s.Catalog.Managed == nil ||
		s.Catalog.Managed.Registrations == nil || s.Catalog.Managed.Metadata == nil || s.Catalog.Prices == nil ||
		s.ProductImageMaximumMicropoints <= 0 {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	registration, err := s.Catalog.Managed.Registrations.Registration(ctx, credential.PlatformOwner, selection.ConnectionID)
	if err != nil || registration.OrganizationID != credential.PlatformOwner ||
		registration.ConnectionID != selection.ConnectionID || registration.Template != credential.PlatformGRSaiImageTemplate {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	metadata, err := s.Catalog.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, selection.ConnectionID)
	if err != nil || !metadata.Enabled || !metadata.KeyPresent ||
		metadata.OrganizationID != credential.PlatformOwner || metadata.ConnectionID != selection.ConnectionID ||
		metadata.Channel != aicapability.GRSaiPlatformImageChannel || metadata.Provider != "grsai" ||
		metadata.Region != "cn" || metadata.BaseURL != aicapability.GRSaiProductImageChinaBaseURL ||
		!credential.ValidID(metadata.Reference) || !d.ValidFact(metadata.EndpointDigest, 64) {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	published, err := s.Catalog.Prices.Current(ctx)
	if err != nil {
		return d.ModelQualification{}, err
	}
	priceSnapshot := published.Payload.PlatformPrices
	now := s.Catalog.now()
	const model = aicapability.GRSaiFlareProductImageModel
	const channel = aicapability.GRSaiPlatformImageChannel
	var matched bool
	for _, entry := range priceSnapshot.Prices {
		if entry.ID == selection.PriceID && entry.PlatformConnectionID == selection.ConnectionID &&
			entry.Model == model && entry.Channel == channel && entry.UsageVersion == aicapability.GRSaiImageCountV1 &&
			!now.Before(entry.EffectiveFrom) && now.Before(entry.EffectiveUntil) {
			matched = true
			break
		}
	}
	if !matched {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	tariff, err := priceSnapshot.Resolve(selection.PriceID, model, channel, now)
	if err != nil {
		return d.ModelQualification{}, err
	}
	billing := aicapability.OfficialModelBilling{
		OfficialTariff:       tariff,
		BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol,
		UsageBound:           aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1},
	}
	points, err := billing.ReservationMicropoints(model)
	if err != nil || points <= 0 || points > s.ProductImageMaximumMicropoints {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	version := ownedProductImageDigest(revision, selection.ConnectionID, metadata.Reference, metadata.EndpointDigest, tariff.PriceVersion)
	return d.ModelQualification{
		Ready: true, OrganizationID: org, CredentialOwner: credential.PlatformOwner, Category: d.ModelCategoryImage,
		ChannelName: registration.Name, Channel: channel, Model: model, Price: tariff, ProfileVersion: version,
		Reference: d.ModelBindingReference{ID: binding, Version: revision},
		Image: &d.ImageProfile{
			ConnectionID: selection.ConnectionID, DeadlineSeconds: selection.DeadlineSeconds, Provider: "grsai",
			Model: model, Protocol: aicapability.GRSaiProductImageProtocol, EndpointDigest: metadata.EndpointDigest,
			CredentialReference: metadata.Reference, ConfigurationVersion: version, PriceVersion: tariff.PriceVersion,
			Points: points, Billing: billing,
		},
	}, nil
}
