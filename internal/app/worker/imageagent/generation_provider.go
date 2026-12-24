package imageagentworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imageagenttemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/tools"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/bailian"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/grsai"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	openai "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/toapis"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"
)

// This factory binds an admitted synchronous image consumer explicitly. It
// never asks the OpenAI manager to guess a provider from a compatible URL.
type generationProviderFactory struct {
	current           d.SharedCategoryReader
	credentials       credential.SecretReader
	price             config.ImageAgentGenerationConfig
	profile           ProfileResolver
	logger            *logrus.Entry
	facts             imageagent.GenerationFactRepository
	platformStop      imageagent.PlatformProductImageStopReader
	artifacts         imageagenttemporal.DurableArtifactStore
	authorizeAutoFill func(context.Context, imageagent.SlotExecutionInput) error
	// Explicit in-process test transports only; production leaves these nil.
	providerHTTPClient *http.Client
	generatedFetcher   func(context.Context, string) ([]byte, error)
}

func (f generationProviderFactory) prepare(ctx context.Context, input imageagent.SlotExecutionInput, observe func(context.Context, imageagent.GenerationSuccess) error) (imageagent.PreparedGenerationProvider, error) {
	if observe == nil || f.profile == nil {
		return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
	}
	selection := selectedImageRoute(input)
	if !platformProductImagePurpose(input, selection) {
		return imageagent.PreparedGenerationProvider{}, imageagent.ErrImageRouteChanged
	}
	autoFill := selection != nil && selection.BindingID == d.PlatformGRSaiAutoFillBinding
	var cfg *openai.ClientConfig
	var metadata imageagent.GenerationProviderMetadata
	var err error
	if selection != nil && d.ImageBindingAbility(selection.BindingID) != "" {
		cfg, metadata, err = f.resolve(ctx, selection)
		if err == nil && !metadata.ImageQuote().ValidAbilityInput(input) {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrImageRouteChanged
		}
	} else if f.price.OwnedOpenAIOrganization != "" {
		cfg, metadata, err = f.resolve(ctx, selection)
		if err == nil && !manualFlareInput(input, metadata) {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrImageRouteChanged
		}
	} else if autoFill {
		cfg, metadata, err = f.resolve(ctx, selection)
		if err == nil {
			err = f.checkAutoFill(ctx, input, metadata)
		}
	} else {
		cfg, metadata, err = f.resolveForSend(ctx, selection)
	}
	if err != nil {
		return imageagent.PreparedGenerationProvider{}, err
	}
	if metadata.ImageQuote().UsesAsyncProductImage() {
		if input.ImageSet == nil || input.Artwork != nil || !input.ImageSet.Source.OwnProduct || input.TargetPlatform != "product" {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrImageRouteChanged
		}
		if metadata.Provider == aicapability.ToAPIsProductImageProvider {
			if len(input.Slot.SourceAssetIDs) != 1 {
				return imageagent.PreparedGenerationProvider{}, imageagent.ErrValidation
			}
			source, err := imageagent.ToAPIsImageSetSource(input.AssetCatalog, input.Slot.SourceAssetIDs[0])
			if err != nil {
				return imageagent.PreparedGenerationProvider{}, err
			}
			return imageagent.PreparedGenerationProvider{Metadata: metadata, ProviderUsage: toapisProductImageTasks{toapis.NewClient(cfg.APIKey, f.providerHTTPClient), source}}, nil
		}
		maximumReferences := metadata.ImageQuote().ProductImageReferenceLimit()
		var tasks ownedProductImageTasks
		if autoFill {
			tasks.beforeStart = func(ctx context.Context) error { return f.checkClaimedAutoFill(ctx, input, metadata) }
			tasks.startClient = func(ctx context.Context) (*grsai.Client, error) {
				if err := f.checkClaimedAutoFill(ctx, input, metadata); err != nil {
					return nil, err
				}
				key, err := f.platformGRSaiProductImageKey(ctx, metadata.ConnectionID, metadata.CredentialReference)
				if err != nil {
					return nil, err
				}
				authenticated := *cfg
				authenticated.APIKey = key
				return f.grsaiClient(&authenticated, true, maximumReferences), nil
			}
		} else {
			tasks.Client = f.grsaiClient(cfg, true, maximumReferences)
		}
		if f.logger != nil {
			node := "global"
			if cfg.BaseURL == grsai.ProductImageChinaBaseURL {
				node = "china"
			}
			tasks.logger = f.logger.WithFields(logrus.Fields{
				"run_id": input.RunID, "plan_revision": input.PlanRevision,
				"slot_id": input.Slot.ID, "attempt": input.Attempt,
				"provider": metadata.Provider, "model": metadata.Model, "node": node,
			})
		}
		return imageagent.PreparedGenerationProvider{Metadata: metadata, ProviderUsage: tasks}, nil
	}
	build := func(bound imagecontract.RouteBoundImageEditor) (*openai.SourceImageAdapter, error) {
		c := openai.SourceImageAdapterConfig{OwnedFlare: metadata.ImageQuote().UsesOwnedFlare(), ImageClient: bound, Provider: metadata.Provider, ImageModel: cfg.Model, RouteReference: metadata.RouteReference, CredentialReference: metadata.CredentialReference, ConfigurationVersion: metadata.ConfigurationVersion, PricingVersion: metadata.PriceVersion, GeneratedImageFetcher: f.generatedFetcher, DiagnoseOutputDimensions: imageDimensionsDiagnostic(f.logger, metadata.Provider, cfg.Model)}
		if metadata.Protocol == d.AbilityImageProtocol {
			c.BailianEdit = true
			c.OwnedBailianEdit = metadata.ImageQuote().UsesProviderUsage()
		}
		c.OpenAILowEdit = metadata.Protocol == d.OpenAIAbilityImageProtocol
		c.PresetImageEdit = metadata.Protocol == d.PresetImageProtocol
		if metadata.ImageQuote().UsesEstimatedImageCost() {
			c.ReferenceEstimate = openai.SourceImageReferenceQuote{PriceVersion: metadata.PriceVersion, ProfileDigest: generationConfigDigest(metadata.Billing), MaximumCostMicros: aicapability.ReferenceImageCNYMicros(metadata.Points)}
		}
		return openai.NewSourceImageAdapter(c)
	}
	var provider synchronousImageProvider
	var generate func(context.Context, *imagecontract.ImageGenerateRequest) (*imagecontract.ImageResponse, error)
	if metadata.ImageQuote().UsesAbilityImage() {
		if d.SynchronousImage(metadata.Protocol) && (f.facts == nil || f.artifacts == nil) {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
		}
		client := abilityImageClient{factory: f, selection: *selection, meta: metadata, input: input, observe: observe}
		if input.Artwork != nil {
			executor := tools.NewArtworkSlotExecutor(artworkCreator{generate: client.generate, model: cfg.Model, quality: metadata.ImageQuote().Quality, fetch: f.generatedFetcher})
			return imageagent.PreparedGenerationProvider{Metadata: metadata, Executor: executor, Rejection: providerRejection(metadata)}, nil
		}
		provider, err = build(client)
	} else if metadata.ImageQuote().UsesOwnedFlare() {
		if f.facts == nil || f.artifacts == nil {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
		}
		provider, err = build(manualFlareEditor{factory: f, input: input, metadata: metadata, observe: observe})
	} else if metadata.Provider == "openai" {
		if f.facts == nil || f.artifacts == nil {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
		}
		client, clientErr := openai.NewFlareImageClient(openai.FlareImageConfig{APIKey: cfg.APIKey, Model: cfg.Model, BaseURL: cfg.BaseURL, CredentialReference: metadata.CredentialReference, ConfigurationVersion: metadata.ConfigurationVersion, Timeout: cfg.Timeout, Estimate: flareInputLimits(metadata.Billing.ReferenceEstimate), HTTPClient: f.providerHTTPClient}, func(ctx context.Context, observation openai.FlareImageObservation) error {
			return f.observeFlare(ctx, input, observation, observe)
		})
		if clientErr != nil {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
		}
		provider, err = build(client)
		generate = func(ctx context.Context, req *imagecontract.ImageGenerateRequest) (*imagecontract.ImageResponse, error) {
			return client.GenerateImageWithRoute(ctx, req, imagecontract.ImageRouteSelection{CredentialReference: metadata.CredentialReference, ConfigurationVersion: metadata.ConfigurationVersion})
		}
	} else if metadata.Provider == "bailian" {
		client, clientErr := bailian.NewClient(bailian.Config{Model: cfg.Model, APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Timeout: cfg.Timeout, CredentialReference: metadata.CredentialReference, ConfigurationVersion: metadata.ConfigurationVersion, HTTPClient: f.providerHTTPClient, Diagnose: func(d bailian.Diagnostic) {
			if f.logger != nil {
				f.logger.WithFields(logrus.Fields{"provider": metadata.Provider, "model": metadata.Model, "stage": d.Stage, "reason": d.Reason, "http_status": d.HTTPStatus, "provider_code": d.ProviderCode, "request_id": d.RequestID}).Warn("Bailian image outcome diagnostic")
			}
		}}, func(ctx context.Context, observation bailian.Observation) error {
			return observe(ctx, imageagent.GenerationSuccess{BillableUsage: observation.BillableUsage, ResponseID: observation.RequestID, RequestID: observation.RequestID, ResultDigest: observation.ResultDigest}.WithResultLocator(observation.ResultURL, ""))
		})
		if clientErr != nil {
			return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
		}
		provider, err = build(client)
		generate = func(ctx context.Context, req *imagecontract.ImageGenerateRequest) (*imagecontract.ImageResponse, error) {
			return client.GenerateImageWithRoute(ctx, req, imagecontract.ImageRouteSelection{CredentialReference: metadata.CredentialReference, ConfigurationVersion: metadata.ConfigurationVersion})
		}
	} else {
		client := f.grsaiClient(cfg, false, 0)
		observer := func(ctx context.Context, observation grsai.GenerationObservation) error {
			proof := imageagent.GenerationSuccess{ResponseID: observation.ResponseID, RequestID: observation.RequestID, ResultDigest: observation.ResultDigest, UsageKnown: observation.UsageKnown, InputTokens: int64(observation.Usage.PromptTokens), OutputTokens: int64(observation.Usage.CompletionTokens), TotalTokens: int64(observation.Usage.TotalTokens)}
			return observe(ctx, proof.WithResultLocator(observation.ResultURL, observation.ResultUnavailable))
		}
		provider, err = grsai.NewSynchronousSourceImageAdapter(grsai.SourceImageAdapterConfig{
			Client: client, ImageModel: cfg.Model, RouteReference: metadata.RouteReference, CredentialReference: metadata.CredentialReference, ConfigurationVersion: metadata.ConfigurationVersion,
			Build: func(bound imagecontract.RouteBoundImageEditor) (grsai.SourceImageProvider, error) {
				return build(bound)
			},
		}, observer)
		generate = func(ctx context.Context, req *imagecontract.ImageGenerateRequest) (*imagecontract.ImageResponse, error) {
			return client.GenerateImageOnce(ctx, req, observer)
		}
	}
	if err != nil {
		return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
	}
	white, err := productimage.NewSourceWhiteBackgroundCapability(provider)
	if err != nil {
		return imageagent.PreparedGenerationProvider{}, err
	}
	editProvider, ok := provider.(productimage.SourceEditor)
	if !ok {
		return imageagent.PreparedGenerationProvider{}, imageagent.ErrBudgetQuoteUnavailable
	}
	editor, err := productimage.NewSourceEditCapability(editProvider)
	if err != nil {
		return imageagent.PreparedGenerationProvider{}, err
	}
	executor := tools.NewSourceGenerationExecutor(tools.SourceGenerationDependencies{SourceEditor: editor, WhiteBackground: white, UsageQuoter: provider, ProfileResolver: f.profile})
	return imageagent.PreparedGenerationProvider{Metadata: metadata, Executor: scopedGenerationExecutor{product: executor, artwork: tools.NewArtworkSlotExecutor(artworkCreator{generate: generate, model: cfg.Model, quality: imageagent.GenerationRouteQuality(metadata.Provider, metadata.Model, metadata.Protocol), fetch: f.generatedFetcher})}, Rejection: providerRejection(metadata)}, nil
}
func providerRejection(metadata imageagent.GenerationProviderMetadata) func(error) (imageagent.GenerationRejection, bool) {
	return func(err error) (imageagent.GenerationRejection, bool) {
		if metadata.Protocol == d.PresetImageProtocol && errors.Is(err, errPresetImagePreflight) {
			return imageagent.GenerationRejection{Kind: "preset_image_preflight", Digest: generationConfigDigest(metadata)}, true
		}
		if metadata.Protocol == d.AbilityImageProtocol && errors.Is(err, bailian.ErrAbilityChanged) {
			return imageagent.GenerationRejection{Kind: "bailian_ability_preflight", Digest: generationConfigDigest(metadata)}, true
		}
		var quota *bailian.QuotaRejection
		if metadata.Provider == "bailian" && errors.As(err, &quota) {
			return imageagent.GenerationRejection{Kind: "bailian_free_tier", Digest: quota.ResponseDigest, RequestID: quota.RequestID, HTTPStatus: 403, ProviderCode: "AllocationQuota.FreeTierOnly"}, true
		}
		var preflight *productimage.SourceEditPreflightError
		var flarePreflight *openai.FlareImagePreflightError
		if metadata.Provider == "openai" && errors.As(err, &flarePreflight) {
			if metadata.Protocol == d.OpenAIAbilityImageProtocol {
				return imageagent.GenerationRejection{Kind: "openai_ability_preflight", Digest: flarePreflight.Digest}, true
			}
			return imageagent.GenerationRejection{Kind: "openai_flare_preflight", Digest: flarePreflight.Digest}, true
		}
		if errors.As(err, &preflight) {
			return imageagent.GenerationRejection{Kind: "source_edit_preflight", Digest: preflight.Digest}, true
		}
		return imageagent.GenerationRejection{}, false
	}
}

func (f generationProviderFactory) grsaiClient(cfg *openai.ClientConfig, publicOnly bool, maximumProductImageReferences int) *grsai.Client {
	transport := f.providerHTTPClient
	if transport == nil && publicOnly {
		transport = httpimage.NewPublicImageHTTPClient()
	}
	return grsai.NewClient(grsai.Config{APIKey: cfg.APIKey, Model: cfg.Model, SubmitURL: cfg.BaseURL, Timeout: cfg.Timeout, HTTPClient: transport,
		MaximumProductImageReferences: maximumProductImageReferences})
}

type synchronousImageProvider interface {
	productimage.SourceWhiteBackground
	productimage.UsageQuoter
}

func selectedImageRoute(input imageagent.SlotExecutionInput) *imageagent.ImageRouteSelection {
	if input.Artwork != nil {
		return input.Artwork.Quote.ArtworkRoute()
	}
	if input.ImageSet == nil {
		return nil
	}
	return input.ImageSet.Route
}

func (f generationProviderFactory) revalidate(ctx context.Context, input imageagent.SlotExecutionInput, expected imageagent.GenerationProviderMetadata) error {
	selection := selectedImageRoute(input)
	if !platformProductImagePurpose(input, selection) {
		return imageagent.ErrImageRouteChanged
	}
	if selection != nil && selection.BindingID == d.PlatformGRSaiAutoFillBinding {
		return f.checkAutoFill(ctx, input, expected)
	}
	resolve := f.resolveForSend
	if expected.ImageQuote().UsesAbilityImage() {
		if !expected.ImageQuote().ValidAbilityInput(input) {
			return imageagent.ErrImageRouteChanged
		}
		resolve = f.resolve
	}
	if expected.ImageQuote().UsesOwnedFlare() {
		if !manualFlareInput(input, expected) {
			return imageagent.ErrImageRouteChanged
		}
		resolve = f.resolve
	}
	_, current, err := resolve(ctx, selection)
	if err != nil {
		return err
	}
	if current != expected {
		return imageagent.ErrRevisionConflict
	}
	return nil
}

func (f generationProviderFactory) resolve(ctx context.Context, choices ...*imageagent.ImageRouteSelection) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	return f.resolveChannel(ctx, false, choices...)
}

func (f generationProviderFactory) resolveForSend(ctx context.Context, choices ...*imageagent.ImageRouteSelection) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	return f.resolveChannel(ctx, true, choices...)
}

func (f generationProviderFactory) resolveChannel(ctx context.Context, send bool, choices ...*imageagent.ImageRouteSelection) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	invalid := func() (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
		return nil, imageagent.GenerationProviderMetadata{}, imageagent.ErrBudgetQuoteUnavailable
	}
	if f.current == nil || !f.price.Configured() || len(choices) > 1 {
		return invalid()
	}
	if f.price.OwnedOpenAIOrganization != "" && (len(choices) != 1 || choices[0] == nil || d.IsPlatformProductImageBinding(choices[0].BindingID)) {
		return invalid()
	}
	if len(choices) == 1 && choices[0] != nil {
		if d.ImageBindingAbility(choices[0].BindingID) != "" {
			return f.resolveAbilityImage(ctx, *choices[0], send)
		}
		if d.IsPlatformGRSaiImageBinding(choices[0].BindingID) {
			return f.resolvePlatformGRSaiProductImage(ctx, *choices[0], send)
		}
		if choices[0].BindingID == d.PlatformProductImageDefaultBinding {
			return f.resolvePlatformProductImage(ctx, *choices[0], send)
		}
		return f.resolveOwnedProductImage(ctx, *choices[0], send)
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.TenantID == "" || identity.EffectiveOrganizationID != identity.TenantID {
		return invalid()
	}
	q, digest, err := f.current.ReadCategory(ctx, identity.TenantID, d.ModelCategoryImage)
	if err != nil || !q.Ready || q.Image == nil || q.OrganizationID != identity.TenantID || q.Category != d.ModelCategoryImage {
		return invalid()
	}
	p := q.Image
	if !credential.ValidID(p.ConnectionID) || p.Points <= 0 || p.Points > f.price.MaximumMicropoints || p.DeadlineSeconds < 1 || p.DeadlineSeconds > 300 || p.PriceVersion == "" || digest == "" || p.Billing.OfficialTariff != q.Price {
		return invalid()
	}
	cfg := &openai.ClientConfig{Model: p.Model, Timeout: time.Duration(p.DeadlineSeconds) * time.Second}
	switch {
	case p.Provider == "openai" && p.Protocol == aicapability.FlareImageProtocol && p.Model == aicapability.FlareImageModel && p.Billing.OfficialTariff.IsReferenceImageEstimate():
		cfg.APIStyle = "openai"
	case p.Provider == "bailian" && p.Protocol == bailian.Protocol && bailian.SupportsModel(p.Model):
		cfg.APIStyle = "dashscope"
	case p.Provider == "grsai" && p.Protocol == "grsai-json-sync-v1" && (p.Model == "gpt-image-2.5" || p.Model == "gpt-image-2-vip"):
		cfg.APIStyle = "grsai"
	default:
		return invalid()
	}
	metadata := imageagent.GenerationProviderMetadata{Provider: p.Provider, Model: p.Model, Protocol: p.Protocol, RouteReference: "channel-image-v1:" + p.EndpointDigest, CredentialReference: p.CredentialReference, ConfigurationVersion: digest, PromptVersion: openai.SourceImagePromptVersion, PriceVersion: p.PriceVersion, Points: p.Points, Billing: p.Billing}
	if !send {
		return cfg, metadata, nil
	}
	if f.credentials == nil {
		return invalid()
	}
	secret, err := f.credentials.Resolve(ctx, identity.TenantID, p.ConnectionID, p.CredentialReference)
	if err != nil || secret.APIKey == "" || secret.Metadata.OrganizationID != identity.TenantID || secret.Metadata.ConnectionID != p.ConnectionID || secret.Metadata.Reference != p.CredentialReference || secret.Metadata.EndpointDigest != p.EndpointDigest || !secret.Metadata.Enabled {
		return invalid()
	}
	cfg.APIKey, cfg.BaseURL = secret.APIKey, secret.Metadata.BaseURL
	if !governed.ValidAdapterEndpoint(governed.AdapterOpenAICompatible, cfg.BaseURL) {
		return invalid()
	}
	if p.Provider == "openai" {
		if _, e := openai.FlareImageEndpoint(cfg.BaseURL); e != nil {
			return invalid()
		}
	}
	if p.Provider == "bailian" {
		if _, e := bailian.Endpoint(cfg.BaseURL); e != nil {
			return invalid()
		}
	}
	return cfg, metadata, nil
}

func generationConfigDigest(value any) string {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func manualFlareInput(input imageagent.SlotExecutionInput, m imageagent.GenerationProviderMetadata) bool {
	q := m.ImageQuote()
	s := input.ImageSet
	return q.UsesOwnedFlare() && q.Valid() && input.Artwork == nil && s != nil && s.Autonomous == nil && s.Source.OwnProduct && s.Source.ContextKind == imageagent.ImageSourceListing &&
		s.Target.Platform == "product" && input.TargetPlatform == "product" && s.Route != nil && s.Route.BindingID == m.RouteReference && s.Route.RevisionID == m.ConfigurationVersion &&
		input.Slot.Recipe != nil && input.Slot.Recipe.Quote == q
}

// The worker also builds this editor during quotation. Only the dispatch
// winner executing the frozen source edit can resolve the enterprise secret.
type manualFlareEditor struct {
	factory  generationProviderFactory
	input    imageagent.SlotExecutionInput
	metadata imageagent.GenerationProviderMetadata
	observe  func(context.Context, imageagent.GenerationSuccess) error
}

func (e manualFlareEditor) EditImageWithRoute(ctx context.Context, in *imagecontract.ImageEditRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	m := e.metadata
	reject := func() (*imagecontract.ImageResponse, error) {
		return nil, &openai.FlareImagePreflightError{Digest: generationConfigDigest(m)}
	}
	if ctx.Err() != nil || !manualFlareInput(e.input, m) || route.CredentialReference != m.CredentialReference || route.ConfigurationVersion != m.ConfigurationVersion {
		return reject()
	}
	cfg, current, err := e.factory.resolveForSend(ctx, e.input.ImageSet.Route)
	if err != nil || current != m {
		return reject()
	}
	p := aicapability.ManualFlareProfile(m.ConfiguredMaximumReferences)
	limits := openai.FlareImageInputLimits{Size: p.Size, Quality: p.Quality, AllowAutoSize: true, MaximumPromptBytes: p.MaximumPromptBytes, MaximumReferenceImages: p.MaximumReferences, MaximumReferenceBytes: int64(p.MaximumBytes), MaximumReferencePixels: int64(p.MaximumPixels)}
	client, err := openai.NewFlareImageClient(openai.FlareImageConfig{APIKey: cfg.APIKey, Model: cfg.Model, BaseURL: cfg.BaseURL, CredentialReference: m.CredentialReference, ConfigurationVersion: m.ConfigurationVersion, Timeout: cfg.Timeout, Estimate: limits, HTTPClient: e.factory.providerHTTPClient}, func(ctx context.Context, o openai.FlareImageObservation) error {
		return e.factory.observeFlare(ctx, e.input, o, e.observe)
	})
	if err != nil {
		return reject()
	}
	return client.EditImageWithRoute(ctx, in, route)
}
