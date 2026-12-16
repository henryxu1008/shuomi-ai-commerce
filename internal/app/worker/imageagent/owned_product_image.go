package imageagentworker

import (
	"context"
	"errors"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/grsai"
	openai "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/toapis"
)

func (f generationProviderFactory) ownedProductImageOptions(ctx context.Context, org string) ([]d.OwnedProductImageOption, error) {
	manual := org != "" && f.price.OwnedOpenAIOrganization == org
	if (!manual && !f.price.OwnedGRSaiProductImage && !f.price.OwnedToAPIsProductImage) || !f.price.Configured() {
		return nil, nil
	}
	reader, ok := f.current.(d.OwnedProductImageReader)
	if !ok {
		return nil, nil
	}
	options, err := reader.ReadOwnedProductImages(ctx, org)
	if err != nil {
		return nil, err
	}
	var enabled []d.OwnedProductImageOption
	for _, option := range options {
		if manual && option.BaseURL == credential.OfficialOpenAIBaseURL && option.Channel == credential.OfficialOpenAIChannel && option.Region == "global" && ownedProductImageMetadata(option).ImageQuote().UsesOwnedFlare() && ownedProductImageMetadata(option).ImageQuote().Valid() {
			enabled = append(enabled, option)
		}
		if option.Provider == "grsai" && f.price.OwnedGRSaiProductImage || option.Provider == aicapability.ToAPIsProductImageProvider && f.price.OwnedToAPIsProductImage {
			enabled = append(enabled, option)
		}
	}
	return enabled, nil
}

func (f generationProviderFactory) resolveOwnedProductImage(ctx context.Context, selection imageagent.ImageRouteSelection, send bool) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	reject := func() (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
		return nil, imageagent.GenerationProviderMetadata{}, imageagent.ErrImageRouteChanged
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.TenantID == "" || identity.EffectiveOrganizationID != identity.TenantID || !selection.Valid() {
		return reject()
	}
	options, err := f.ownedProductImageOptions(ctx, identity.TenantID)
	if err != nil {
		return reject()
	}
	for _, option := range options {
		if option.BindingID != selection.BindingID || option.RevisionID != selection.RevisionID {
			continue
		}
		config := &openai.ClientConfig{Model: option.Model, APIStyle: option.Provider, BaseURL: option.BaseURL, Timeout: 25 * time.Second}
		meta := ownedProductImageMetadata(option)
		if meta.ImageQuote().UsesOwnedFlare() {
			config.Timeout = time.Duration(aicapability.ManualFlareProfile(option.ConfiguredMaximumReferences).DeadlineSeconds) * time.Second
		}
		if !send {
			return config, meta, nil
		}
		key, err := f.ownedProductImageKey(ctx, identity.TenantID, option)
		if err != nil {
			return reject()
		}
		config.APIKey = key
		return config, meta, nil
	}
	return reject()
}

func (f generationProviderFactory) ownedProductImageKey(ctx context.Context, tenant string, option d.OwnedProductImageOption) (string, error) {
	if f.credentials == nil {
		return "", imageagent.ErrImageRouteChanged
	}
	secret, err := f.credentials.Resolve(ctx, tenant, option.ConnectionID, option.CredentialVersion)
	m := secret.Metadata
	if err != nil || secret.APIKey == "" || !m.Enabled || m.OrganizationID != tenant ||
		m.ConnectionID != option.ConnectionID || m.Reference != option.CredentialVersion || m.EndpointDigest != option.EndpointDigest ||
		m.BaseURL != option.BaseURL || m.Provider != option.Provider || m.Channel != option.Channel || m.Region != option.Region {
		return "", imageagent.ErrImageRouteChanged
	}
	return secret.APIKey, nil
}

// Read only the original accepted ID, including when its configured model is
// absent from today's options. The approved connection and Key must still match.
func (f generationProviderFactory) readAcceptedGRSaiImage(ctx context.Context, intent imageagent.GenerationIntent, taskID string) (imageagent.ProviderUsageImageResult, error) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	tenant := intent.Identity.TenantID
	if !ok || tenant == "" || identity.TenantID != tenant || identity.EffectiveOrganizationID != tenant ||
		identity.UserID != intent.Identity.OwnerUserID || identity.EffectiveMemberID != intent.MemberID ||
		!intent.UsesAsyncProductImage() || intent.Provider != "grsai" || intent.Protocol != aicapability.GRSaiProductImageProtocol ||
		intent.ConfiguredMaximumReferences == 0 || !aicapability.ValidProductImageTaskID(taskID) {
		return imageagent.ProviderUsageImageResult{}, imageagent.ErrImageRouteChanged
	}
	if intent.UsesPlatformGRSaiProductImage() {
		if !f.price.PlatformDefaultProductImage {
			return imageagent.ProviderUsageImageResult{}, imageagent.ErrImageRouteChanged
		}
		key, err := f.platformGRSaiProductImageKey(ctx, intent.ConnectionID, intent.CredentialReference)
		if err != nil {
			return imageagent.ProviderUsageImageResult{}, err
		}
		cfg := &openai.ClientConfig{Model: intent.Model, APIKey: key, BaseURL: aicapability.GRSaiProductImageChinaBaseURL, Timeout: 25 * time.Second}
		return (ownedProductImageTasks{Client: f.grsaiClient(cfg, true, intent.ConfiguredMaximumReferences)}).LookupProductImage(ctx, taskID)
	}
	options, err := f.ownedProductImageOptions(ctx, tenant)
	if err != nil {
		return imageagent.ProviderUsageImageResult{}, err
	}
	for _, option := range options {
		if option.Provider != intent.Provider || option.Protocol != intent.Protocol ||
			option.ConnectionID != intent.ConnectionID || option.CredentialVersion != intent.CredentialReference {
			continue
		}
		key, err := f.ownedProductImageKey(ctx, tenant, option)
		if err != nil {
			return imageagent.ProviderUsageImageResult{}, err
		}
		config := &openai.ClientConfig{Model: intent.Model, APIKey: key, BaseURL: option.BaseURL, Timeout: 25 * time.Second}
		client := f.grsaiClient(config, true, intent.ConfiguredMaximumReferences)
		result, err := client.ReadProductImageResult(ctx, taskID)
		if err != nil {
			return imageagent.ProviderUsageImageResult{}, imageagent.ErrProviderContractViolation
		}
		return imageagent.ProviderUsageImageResult{TaskID: result.TaskID, Status: string(result.State), ResultURL: result.ResultURL, Digest: result.ResultDigest}, nil
	}
	return imageagent.ProviderUsageImageResult{}, imageagent.ErrImageRouteChanged
}

func ownedProductImageMetadata(option d.OwnedProductImageOption) imageagent.GenerationProviderMetadata {
	return imageagent.GenerationProviderMetadata{Provider: option.Provider, Model: option.Model,
		Protocol: option.Protocol, RouteReference: option.BindingID,
		CredentialReference: option.CredentialVersion, ConfigurationVersion: option.RevisionID, PromptVersion: imageagent.ImageSetSchema,
		ConnectionID: option.ConnectionID, BillingMode: aicapability.ModelUsageOnly, ConfiguredMaximumReferences: option.ConfiguredMaximumReferences}
}

type toapisProductImageTasks struct {
	client    *toapis.Client
	reference string
}

func (p toapisProductImageTasks) StartProductImage(ctx context.Context, prompt string, _ ...[]byte) (string, error) {
	id, err := p.client.Start(ctx, prompt, p.reference)
	if errors.Is(err, toapis.ErrPreflight) {
		return "", &imageagent.ProviderDispatchError{State: imageagent.ProviderRejectedBeforeEffect, Err: err}
	}
	return id, err
}

func (p toapisProductImageTasks) LookupProductImage(ctx context.Context, id string) (imageagent.ProviderUsageImageResult, error) {
	result, err := p.client.Lookup(ctx, id)
	return imageagent.ProviderUsageImageResult{TaskID: result.TaskID, Status: result.Status, ResultURL: result.URL, Digest: result.Digest}, err
}

type ownedProductImageTasks struct {
	*grsai.Client
	logger      *logrus.Entry
	startClient func(context.Context) (*grsai.Client, error)
	beforeStart func(context.Context) error
}

func (p ownedProductImageTasks) StartProductImage(ctx context.Context, prompt string, sources ...[]byte) (string, error) {
	client := p.Client
	if p.startClient != nil {
		var err error
		client, err = p.startClient(ctx)
		if err != nil {
			return "", &imageagent.ProviderDispatchError{State: imageagent.ProviderRejectedBeforeEffect, Err: err}
		}
	}
	var authorize func(context.Context) error
	if p.beforeStart != nil {
		authorize = func(ctx context.Context) error {
			if err := p.beforeStart(ctx); err != nil {
				return &imageagent.ProviderDispatchError{State: imageagent.ProviderRejectedBeforeEffect, Err: err}
			}
			return nil
		}
	}
	id, err := client.StartAuthorizedProductImage(ctx, authorize, prompt, sources...)
	if errors.Is(err, grsai.ErrProductImagePreflight) {
		return "", &imageagent.ProviderDispatchError{State: imageagent.ProviderRejectedBeforeEffect, Err: err}
	}
	var diagnostic *grsai.ProductImageDispatchDiagnostic
	if p.logger != nil && errors.As(err, &diagnostic) {
		p.logger.WithFields(logrus.Fields{
			"stage": diagnostic.Stage, "reason": diagnostic.Reason,
			"http_status": diagnostic.HTTPStatus, "provider_request_id": diagnostic.RequestID,
		}).Warn("GRSai product image submission outcome unknown")
	}
	return id, err
}

func (p ownedProductImageTasks) LookupProductImage(ctx context.Context, id string) (imageagent.ProviderUsageImageResult, error) {
	if p.Client == nil {
		return imageagent.ProviderUsageImageResult{}, imageagent.ErrCommandBlocked
	}
	result, err := p.Client.ReadProductImageResult(ctx, id)
	return imageagent.ProviderUsageImageResult{TaskID: result.TaskID, Status: string(result.State), ResultURL: result.ResultURL, Digest: result.ResultDigest}, err
}
