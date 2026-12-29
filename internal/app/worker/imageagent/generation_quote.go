package imageagentworker

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

type imageGenerationQuoteReader struct{ factory generationProviderFactory }

type manualProductImagePreferenceReader interface {
	ManualProductImagePreference(context.Context, string) (d.ModelBindingReference, error)
}

func NewImageGenerationQuoteReader(price config.ImageAgentGenerationConfig, current d.SharedCategoryReader, stopReaders ...imageagent.PlatformProductImageStopReader) (imageagent.ImageSetQuoteReader, error) {
	if current == nil || !price.Configured() || len(stopReaders) > 1 {
		return nil, imageagent.ErrBudgetQuoteUnavailable
	}
	var platformStop imageagent.PlatformProductImageStopReader
	if len(stopReaders) == 1 {
		platformStop = stopReaders[0]
	}
	if price.PlatformDefaultProductImage && platformStop == nil {
		return nil, imageagent.ErrBudgetQuoteUnavailable
	}
	return imageGenerationQuoteReader{factory: generationProviderFactory{current: current, price: price, platformStop: platformStop}}, nil
}

func (r imageGenerationQuoteReader) ReadImageGenerationQuote(ctx context.Context, identity imageagent.ExecutionIdentity, selection *imageagent.ImageRouteSelection) (imageagent.ImageGenerationQuote, error) {
	if ctx == nil {
		return imageagent.ImageGenerationQuote{}, imageagent.ErrIdentityRequired
	}
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if ctx == nil || !ok || identity.ScopeProtocol != imageagent.OrganizationScopeProtocol || identity.TenantID == "" || identity.UserID == "" || identity.MemberID == "" || verified.TenantID != identity.TenantID || verified.EffectiveOrganizationID != identity.TenantID || verified.UserID != identity.UserID || verified.EffectiveMemberID != identity.MemberID {
		return imageagent.ImageGenerationQuote{}, imageagent.ErrIdentityRequired
	}
	ctx = aiidentity.WithIdentity(ctx, aiidentity.Identity{TenantID: identity.TenantID, UserID: identity.UserID, BusinessTaskID: identity.BusinessTaskID, AgentRunID: identity.RunID, TraceID: identity.TraceID})
	_, metadata, err := r.factory.resolve(ctx, selection)
	if err != nil {
		return imageagent.ImageGenerationQuote{}, err
	}
	return metadata.ImageQuote(), nil
}

func (r imageGenerationQuoteReader) ReadImageGenerationOptions(ctx context.Context, identity imageagent.ExecutionIdentity) ([]imageagent.ImageGenerationOption, error) {
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.ScopeProtocol != imageagent.OrganizationScopeProtocol || identity.TenantID == "" ||
		verified.TenantID != identity.TenantID || verified.EffectiveOrganizationID != identity.TenantID ||
		identity.UserID == "" || verified.UserID != identity.UserID || identity.MemberID == "" || verified.EffectiveMemberID != identity.MemberID {
		return nil, imageagent.ErrIdentityRequired
	}
	q, e := r.ReadImageGenerationQuote(ctx, identity, nil)
	project := func(route *imageagent.ImageRouteSelection, q imageagent.ImageGenerationQuote) imageagent.ImageGenerationOption {
		unit := "ai-micropoint-v1"
		if q.UsesProviderUsage() {
			unit = agentconfig.ProviderImageUsageUnit
		}
		row := imageagent.ImageGenerationOption{ReferencePriceVersion: q.Billing.OfficialTariff.ReferencePriceVersion(), UnitVersion: unit, Route: route, Model: q.Model, Quality: q.Quality, Resolution: q.Resolution, Points: q.Points}
		if q.UsesProviderUsage() {
			row.Provider = q.Provider
		}
		if maximum := q.ProductImageReferenceLimit(); maximum > 1 {
			row.MaximumReferences = maximum
		}
		return row
	}
	rows := make([]imageagent.ImageGenerationOption, 0)
	var platformStopped error
	if reader, ok := r.factory.current.(d.ProductImageDefaultReader); ok && r.factory.price.PlatformDefaultProductImage {
		platform, digest, err := reader.ReadProductImageDefault(ctx, identity.TenantID)
		if err == nil && platform.Ready && digest != "" {
			route := imageagent.ImageRouteSelection{BindingID: d.PlatformProductImageDefaultBinding, RevisionID: digest}
			quote, err := r.ReadImageGenerationQuote(ctx, identity, &route)
			if err == nil {
				row := project(&route, quote)
				row.ChannelName = platform.ChannelName
				rows = append(rows, row)
			} else if errors.Is(err, imageagent.ErrReferenceImageBindingStopped) {
				platformStopped = err
			}
		}
	}
	if reader, ok := r.factory.current.(d.PlatformGRSaiProductImageReader); ok && r.factory.price.PlatformDefaultProductImage {
		platform, digest, err := reader.ReadPlatformGRSaiProductImage(ctx, identity.TenantID)
		if err == nil && platform.Ready && digest != "" {
			route := imageagent.ImageRouteSelection{BindingID: d.PlatformGRSaiProductImageBinding, RevisionID: digest}
			quote, err := r.ReadImageGenerationQuote(ctx, identity, &route)
			if err == nil {
				row := project(&route, quote)
				row.ChannelName = platform.ChannelName
				rows = append(rows, row)
			}
		}
	}
	if e == nil {
		rows = append(rows, project(nil, q))
	}
	owned, err := r.factory.ownedProductImageOptions(ctx, identity.TenantID)
	if err != nil {
		return nil, err
	}
	// Resolve public ability prices before reading the local preference. It
	// may highlight only the exact route that still passes execution checks.
	abilities, readErr := r.factory.abilityOptions(ctx, identity.TenantID)
	var preferred d.ModelBindingReference
	var preferenceErr error
	if reader, ok := r.factory.current.(manualProductImagePreferenceReader); ok && r.factory.price.OwnedOpenAIOrganization == identity.TenantID {
		preferred, preferenceErr = reader.ManualProductImagePreference(ctx, identity.TenantID)
	}
	matched := false
	preselect := func(route *imageagent.ImageRouteSelection) bool {
		if preferenceErr != nil || preferred.ID == "" || preferred.ID != route.BindingID || preferred.Version != route.RevisionID {
			return false
		}
		matched = true
		return true
	}
	for _, option := range owned {
		route := imageagent.ImageRouteSelection{BindingID: option.BindingID, RevisionID: option.RevisionID}
		quote := ownedProductImageMetadata(option).ImageQuote()
		if !quote.Valid() {
			return nil, imageagent.ErrBudgetQuoteUnavailable
		}
		row := project(&route, quote)
		row.ChannelName = option.ChannelName
		row.RecommendedForPlan = quote.UsesOwnedFlare() && preselect(&route)
		rows = append(rows, row)
	}
	if readErr != nil && len(rows) == 0 {
		return nil, readErr
	}
	if readErr == nil {
		for _, option := range abilities {
			meta, ok := r.factory.abilityMetadata(identity.TenantID, option)
			if !ok {
				continue
			}
			route := &imageagent.ImageRouteSelection{BindingID: option.BindingID, RevisionID: option.RevisionID}
			row := project(route, meta.ImageQuote())
			row.ChannelName, row.Ability, row.Provider = option.ChannelName, option.Ability, meta.Provider
			row.RecommendedForPlan = option.Ability == "editing" && preselect(route)
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 && e != nil {
		if platformStopped != nil {
			return nil, platformStopped
		}
		return nil, e
	}
	// A stale choice must not trigger automatic use of a different payer.
	// Keep the independent routes available for an explicit choice.
	if preferenceErr != nil || preferred.ID != "" && !matched {
		for i := range rows {
			if rows[i].Ability != "generation" {
				rows[i].EditingDefaultUnavailable = true
			}
		}
	}
	return rows, nil
}
