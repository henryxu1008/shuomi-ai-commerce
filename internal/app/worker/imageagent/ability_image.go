package imageagentworker

import (
	"context"
	"net/http"
	"strings"
	"time"

	ac "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/bailian"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
)

type abilitySecretReader interface {
	ResolveAbilityImage(context.Context, cred.Metadata) (cred.Secret, error)
}

func (r organizationCredentialAdmission) ResolveAbilityImage(ctx context.Context, m cred.Metadata) (cred.Secret, error) {
	actor := aiidentity.FromContext(ctx)
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	reader, capable := r.resolver.(abilitySecretReader)
	if !ok || !capable || actor.TenantID == "" || actor.TenantID == cred.PlatformOwner || verified.EffectiveOrganizationID != actor.TenantID ||
		verified.TenantID != actor.TenantID || actor.UserID == "" || verified.UserID != actor.UserID || verified.EffectiveMemberID == "" ||
		m.OrganizationID != actor.TenantID && m.OrganizationID != cred.PlatformOwner {
		return cred.Secret{}, cred.ErrUnavailable
	}
	return reader.ResolveAbilityImage(ctx, m)
}

func (f generationProviderFactory) abilityOptions(ctx context.Context, org string) ([]d.AbilityImageOption, error) {
	reader, ok := f.current.(d.AbilityImageReader)
	if !ok || !f.price.Configured() || (f.price.OwnedOpenAIOrganization != "" && f.price.OwnedOpenAIOrganization != org) {
		return nil, nil
	}
	return reader.ReadAbilityImages(ctx, org)
}

func (f generationProviderFactory) abilityMetadata(org string, row d.AbilityImageOption) (imageagent.GenerationProviderMetadata, bool) {
	var empty imageagent.GenerationProviderMetadata
	m, p := row.Credential, row.Profile
	if org == "" || org == cred.PlatformOwner || row.CredentialOwner != m.OrganizationID || m != m.WithIdentity() || m.Revision < 1 || !m.Enabled || !m.KeyPresent ||
		p.Provider != m.Provider || p.EndpointDigest != m.EndpointDigest ||
		p.ConnectionID != m.ConnectionID || p.CredentialReference != m.Reference || row.RevisionID != p.ConfigurationVersion || p.DeadlineSeconds < 1 || p.DeadlineSeconds > 300 ||
		row.BindingID != d.AbilityImageBinding(row.Ability, m.OrganizationID, m.ConnectionID, p.Model) || row.BaseURL == "" ||
		!(imageagent.ImageRouteSelection{BindingID: row.BindingID, RevisionID: row.RevisionID}).Valid() {
		return empty, false
	}
	platform := m.OrganizationID == cred.PlatformOwner
	if !platform && m.OrganizationID != org {
		return empty, false
	}
	switch p.Protocol {
	case d.OpenAIAbilityImageProtocol:
		if f.price.OwnedOpenAIOrganization != org || m.Provider != "openai" || m.Channel != cred.OfficialOpenAIChannel || m.Region != "global" ||
			m.BaseURL != cred.OfficialOpenAIBaseURL || m.BaseURL != row.BaseURL || !platform && !m.OwnedTextAccount() {
			return empty, false
		}
	case d.PresetImageProtocol:
		if f.price.OwnedOpenAIOrganization != org || !validPresetImageAccount(row) {
			return empty, false
		}
	case d.AbilityImageProtocol:
		if m.Provider != "bailian" || m.Region != "cn-beijing" || cred.BailianResponsesBaseURL(row.BaseURL) != row.BaseURL ||
			platform && (m.Channel != providerpreset.PlatformBailianTextSetup || m.BaseURL != row.BaseURL) ||
			!platform && (!m.EnterpriseBailianCatalogAccount() || cred.EnterpriseBailianInferenceBase(m.BaseURL) != row.BaseURL) {
			return empty, false
		}
	default:
		return empty, false
	}
	meta := imageagent.GenerationProviderMetadata{Provider: p.Provider, Model: p.Model, Protocol: p.Protocol, RouteReference: row.BindingID,
		CredentialReference: p.CredentialReference, ConfigurationVersion: row.RevisionID, PromptVersion: imageagent.ImageSetSchema,
		ConnectionID: p.ConnectionID, PriceVersion: p.PriceVersion, Points: p.Points, Billing: p.Billing}
	if row.Ability == "generation" {
		meta.PromptVersion = imageagent.ArtworkSchema
	}
	if platform {
		if p.Points <= 0 || p.Points > f.price.AbilityMaximumMicropoints {
			return empty, false
		}
		meta.BillingMode = ac.ModelPlatformPoints
	} else {
		meta.BillingMode = ac.ModelUsageOnly
	}
	return meta, meta.ImageQuote().Valid()
}

func (f generationProviderFactory) resolveAbilityImage(ctx context.Context, selection imageagent.ImageRouteSelection, send bool) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	invalid := func() (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
		return nil, imageagent.GenerationProviderMetadata{}, imageagent.ErrImageRouteChanged
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.TenantID == "" || identity.EffectiveOrganizationID != identity.TenantID || identity.UserID == "" || identity.EffectiveMemberID == "" || !selection.Valid() {
		return invalid()
	}
	rows, err := f.abilityOptions(ctx, identity.TenantID)
	if err != nil {
		return invalid()
	}
	var selected *d.AbilityImageOption
	for i := range rows {
		if rows[i].BindingID == selection.BindingID {
			if selected != nil || rows[i].RevisionID != selection.RevisionID {
				return invalid()
			}
			selected = &rows[i]
		}
	}
	if selected == nil {
		return invalid()
	}
	meta, ok := f.abilityMetadata(identity.TenantID, *selected)
	if !ok {
		return invalid()
	}
	cfg := &openai.ClientConfig{Model: meta.Model, APIStyle: "dashscope", BaseURL: strings.TrimSuffix(selected.BaseURL, "/compatible-mode/v1"), Timeout: time.Duration(selected.Profile.DeadlineSeconds) * time.Second}
	if d.SynchronousImage(meta.Protocol) {
		cfg.APIStyle, cfg.BaseURL = meta.Provider, selected.BaseURL
	}
	if send {
		reader, ok := f.credentials.(abilitySecretReader)
		if !ok {
			return invalid()
		}
		secret, err := reader.ResolveAbilityImage(ctx, selected.Credential)
		if err != nil || secret.Metadata != selected.Credential || secret.APIKey == "" {
			return invalid()
		}
		cfg.APIKey = secret.APIKey
	}
	return cfg, meta, nil
}

// Resolving a quote never opens a credential. The single dispatch winner
// rechecks the frozen selection before opening it and again before the POST.
type abilityImageClient struct {
	factory   generationProviderFactory
	meta      imageagent.GenerationProviderMetadata
	input     imageagent.SlotExecutionInput
	selection imageagent.ImageRouteSelection
	observe   func(context.Context, imageagent.GenerationSuccess) error
}

type abilityClient interface {
	imagecontract.RouteBoundImageEditor
	GenerateImageWithRoute(context.Context, *imagecontract.ImageGenerateRequest, imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error)
}

func (a abilityImageClient) BindsPresetEdit(provider, model string) bool {
	return a.meta.Protocol == d.PresetImageProtocol && a.meta.Provider == provider && a.meta.Model == model && d.ImageBindingAbility(a.selection.BindingID) == "editing" &&
		a.meta.Billing.ImageTerms(provider, "editing").Matches(provider, model, "editing")
}

func (a abilityImageClient) refusal() error {
	if a.meta.Protocol == d.PresetImageProtocol {
		return errPresetImagePreflight
	}
	if a.meta.Protocol == d.OpenAIAbilityImageProtocol {
		return &openai.FlareImagePreflightError{Digest: generationConfigDigest(a.meta)}
	}
	return bailian.ErrAbilityChanged
}

func (a abilityImageClient) client(ctx context.Context, ability string) (abilityClient, error) {
	if d.ImageBindingAbility(a.selection.BindingID) != ability || a.observe == nil {
		return nil, a.refusal()
	}
	cfg, meta, err := a.factory.resolveForSend(ctx, &a.selection)
	if err != nil || meta != a.meta {
		return nil, a.refusal()
	}
	transport := a.factory.providerHTTPClient
	if transport == nil {
		transport = &http.Client{Transport: governed.NewRegisteredChannelTransport()}
	}
	gate := func(c context.Context) bool {
		if d.SynchronousImage(meta.Protocol) {
			identity, ok := authidentity.AuthenticatedIdentityFromContext(c)
			if !ok || identity.TenantID == "" || identity.EffectiveOrganizationID != identity.TenantID || identity.UserID == "" || identity.EffectiveMemberID == "" {
				return false
			}
			reader, ok := a.factory.current.(d.ImageDispatchReader)
			if !ok {
				return false
			}
			option, err := reader.ReadImageDispatch(c, identity.TenantID, a.selection.BindingID)
			if err != nil || option.BindingID != a.selection.BindingID || option.RevisionID != a.selection.RevisionID {
				return false
			}
			current, ok := a.factory.abilityMetadata(identity.TenantID, option)
			return ok && current == meta && c.Err() == nil
		}
		_, current, err := a.factory.resolve(c, &a.selection)
		return err == nil && current == meta && c.Err() == nil
	}
	if meta.Protocol == d.PresetImageProtocol {
		reader, ok := a.factory.current.(interface {
			PresetImageTransport(bool, string) http.RoundTripper
		})
		if !ok {
			return nil, a.refusal()
		}
		tr := reader.PresetImageTransport(meta.ImageQuote().UsesProviderUsage(), meta.Provider)
		if tr == nil {
			return nil, a.refusal()
		}
		return presetAbilityClient{owner: a, cfg: cfg, gate: gate, tr: tr}, nil
	}
	if meta.Protocol == d.OpenAIAbilityImageProtocol {
		client, err := openai.NewLowImageClient(openai.FlareImageConfig{APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Model: meta.Model, CredentialReference: meta.CredentialReference,
			ConfigurationVersion: meta.ConfigurationVersion, Timeout: cfg.Timeout, HTTPClient: transport}, meta.Billing.OfficialTariff.WireModel, gate, func(c context.Context, o openai.FlareImageObservation) error {
			return a.factory.observeFlare(c, a.input, o, a.observe)
		})
		if err != nil {
			return nil, a.refusal()
		}
		return client, nil
	}
	return bailian.NewAbilityClient(bailian.Config{APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Model: meta.Model, CredentialReference: meta.CredentialReference,
		ConfigurationVersion: meta.ConfigurationVersion, Timeout: cfg.Timeout, HTTPClient: transport}, ability, gate, func(c context.Context, o bailian.Observation) error {
		return a.observe(c, imageagent.GenerationSuccess{ResponseID: o.RequestID, RequestID: o.RequestID, ResultDigest: o.ResultDigest, BillableUsage: o.BillableUsage}.WithResultLocator(o.ResultURL, ""))
	})
}

func (a abilityImageClient) generate(ctx context.Context, input *imagecontract.ImageGenerateRequest) (*imagecontract.ImageResponse, error) {
	c, err := a.client(ctx, "generation")
	if err != nil {
		return nil, err
	}
	return c.GenerateImageWithRoute(ctx, input, imagecontract.ImageRouteSelection{CredentialReference: a.meta.CredentialReference, ConfigurationVersion: a.meta.ConfigurationVersion})
}

func (a abilityImageClient) EditImageWithRoute(ctx context.Context, input *imagecontract.ImageEditRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if route.CredentialReference != a.meta.CredentialReference || route.ConfigurationVersion != a.meta.ConfigurationVersion {
		return nil, a.refusal()
	}
	c, err := a.client(ctx, "editing")
	if err != nil {
		return nil, err
	}
	return c.EditImageWithRoute(ctx, input, route)
}
