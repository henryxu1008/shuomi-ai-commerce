package imageagentworker

import (
	"bytes"
	"context"
	"encoding/json"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/grsai"
	openai "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
	"github.com/stretchr/testify/require"
)

type ownedRouteQuoteFixture struct {
	*sharedImageFixture
	options []d.OwnedProductImageOption
}

func (f ownedRouteQuoteFixture) ReadOwnedProductImages(_ context.Context, org string) ([]d.OwnedProductImageOption, error) {
	if org != "org-1" {
		return nil, nil
	}
	return f.options, nil
}

func TestImageSetFlareOptionResolvesToTheEnterpriseWorkerAdapter(t *testing.T) {
	const flareModel = aicapability.GRSaiFlareProductImageModel
	resolver := &generationConfigTestResolver{resolved: &generationFixtureConfig{CacheKey: "enterprise-grsai",
		Config: &openai.ClientConfig{APIKey: "fixture-only", APIStyle: "grsai", Model: aicapability.GRSaiProductImageModel,
			BaseURL: grsai.ProductImageChinaBaseURL, Timeout: time.Second}}}
	m := resolver.metadata("org-1")
	original := d.OwnedProductImageOption{BindingID: strings.Repeat("a", 64), RevisionID: strings.Repeat("b", 64),
		ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, EndpointDigest: m.EndpointDigest, ChannelName: "GRSai",
		Provider: m.Provider, Model: aicapability.GRSaiProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
		BaseURL: m.BaseURL, Channel: m.Channel, Region: m.Region}
	flare := original
	flare.BindingID, flare.RevisionID, flare.Model = strings.Repeat("c", 64), strings.Repeat("d", 64), flareModel
	options := ownedRouteQuoteFixture{syntheticFactoryCurrent(resolver, 1), []d.OwnedProductImageOption{original, flare}}
	var requests int
	transport := qwenFactoryTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		require.Equal(t, http.MethodPost, req.Method)
		require.Equal(t, "Bearer fixture-only", req.Header.Get("Authorization"))
		var body struct {
			Model  string   `json:"model"`
			Images []string `json:"images"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, flareModel, body.Model)
		require.Equal(t, []string{"data:image/jpeg;base64,/9j/Aw==", "data:image/jpeg;base64,/9j/AQ==", "data:image/jpeg;base64,/9j/Ag=="}, body.Images)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"flare-task","status":"running"}`))}, nil
	})
	factory := generationProviderFactory{credentials: resolver, current: options, profile: synchronousEditProfile{},
		price:              config.ImageAgentGenerationConfig{Enabled: true, OwnedGRSaiProductImage: true, UnitVersion: aicapability.AIPointMicrounitV1, MaximumMicropoints: 1},
		providerHTTPClient: &http.Client{Transport: transport}}
	ctx := syntheticGenerationContext()
	id := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org-1", UserID: "actor", MemberID: "member"}
	reader := imageGenerationQuoteReader{factory: factory}
	rows, err := reader.ReadImageGenerationOptions(ctx, id)
	require.NoError(t, err)
	var selected *imageagent.ImageRouteSelection
	for _, row := range rows {
		if row.UnitVersion != agentconfig.ProviderImageUsageUnit {
			continue
		}
		switch row.Model {
		case aicapability.GRSaiProductImageModel:
			require.Zero(t, row.MaximumReferences)
		case flareModel:
			require.Equal(t, 3, row.MaximumReferences)
			require.Zero(t, row.Points)
			selected = row.Route
		}
	}
	require.NotNil(t, selected)
	quote, err := reader.ReadImageGenerationQuote(ctx, id, selected)
	require.NoError(t, err)
	require.Equal(t, flareModel, quote.Model)
	pinned := imageagent.SlotExecutionInput{TargetPlatform: "product", ImageSet: &imageagent.ImageSetPlan{
		Route: selected, Source: imageagent.ImageSourceBinding{OwnProduct: true, ContextKind: imageagent.ImageSourceListing},
	}}
	observe := func(context.Context, imageagent.GenerationSuccess) error { return nil }
	stale := pinned
	stalePlan := *pinned.ImageSet
	stalePlan.Route = &imageagent.ImageRouteSelection{BindingID: selected.BindingID, RevisionID: original.RevisionID}
	stale.ImageSet = &stalePlan
	_, err = factory.prepare(ctx, stale, observe)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	prepared, err := factory.prepare(ctx, pinned, observe)
	require.NoError(t, err)
	require.Zero(t, requests)
	task, err := prepared.ProviderUsage.StartProductImage(ctx, "preserve the product",
		[]byte{255, 216, 255, 3}, []byte{255, 216, 255, 1}, []byte{255, 216, 255, 2})
	require.NoError(t, err)
	require.Equal(t, "flare-task", task)
	require.Equal(t, 1, requests)
}

func TestConfiguredGRSaiImageUsesExactLimitAndRecoversWithItsOriginalConnection(t *testing.T) {
	const model = "configured-image-v3"
	resolver := &generationConfigTestResolver{resolved: &generationFixtureConfig{CacheKey: "enterprise-grsai",
		Config: &openai.ClientConfig{APIKey: "fixture-only", APIStyle: "grsai", Model: aicapability.GRSaiProductImageModel,
			BaseURL: grsai.ProductImageChinaBaseURL, Timeout: time.Second}}}
	m := resolver.metadata("org-1")
	original := d.OwnedProductImageOption{BindingID: strings.Repeat("a", 64), RevisionID: strings.Repeat("b", 64),
		ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, EndpointDigest: m.EndpointDigest, ChannelName: "GRSai",
		Provider: m.Provider, Model: aicapability.GRSaiProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
		BaseURL: m.BaseURL, Channel: m.Channel, Region: m.Region}
	configured := original
	configured.BindingID, configured.RevisionID = strings.Repeat("c", 64), strings.Repeat("d", 64)
	configured.Model, configured.ConfiguredMaximumReferences = model, 2
	options := &ownedRouteQuoteFixture{syntheticFactoryCurrent(resolver, 1), []d.OwnedProductImageOption{original, configured}}
	var post, lookup int
	transport := qwenFactoryTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "Bearer fixture-only", req.Header.Get("Authorization"))
		if req.Method == http.MethodGet {
			lookup++
			require.Equal(t, "/v1/api/result?id=configured-task", req.URL.RequestURI())
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"configured-task","status":"running"}`))}, nil
		}
		require.Equal(t, http.MethodPost, req.Method)
		post++
		var body struct {
			Model  string   `json:"model"`
			Images []string `json:"images"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, model, body.Model)
		require.Equal(t, []string{"data:image/jpeg;base64,/9j/Ag==", "data:image/jpeg;base64,/9j/AQ=="}, body.Images)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"configured-task","status":"running"}`))}, nil
	})
	factory := generationProviderFactory{credentials: resolver, current: options, profile: synchronousEditProfile{},
		price:              config.ImageAgentGenerationConfig{Enabled: true, OwnedGRSaiProductImage: true, UnitVersion: aicapability.AIPointMicrounitV1, MaximumMicropoints: 1},
		providerHTTPClient: &http.Client{Transport: transport}}
	ctx := syntheticGenerationContext()
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org-1", UserID: "actor", MemberID: "member"}
	reader := imageGenerationQuoteReader{factory: factory}
	rows, err := reader.ReadImageGenerationOptions(ctx, identity)
	require.NoError(t, err)
	require.Equal(t, model, rows[len(rows)-1].Model)
	require.Equal(t, 2, rows[len(rows)-1].MaximumReferences)
	selected := rows[len(rows)-1].Route
	quote, err := reader.ReadImageGenerationQuote(ctx, identity, selected)
	require.NoError(t, err)
	require.True(t, quote.Valid())
	input := imageagent.SlotExecutionInput{TargetPlatform: "product", ImageSet: &imageagent.ImageSetPlan{
		Route: selected, Source: imageagent.ImageSourceBinding{OwnProduct: true, ContextKind: imageagent.ImageSourceListing},
	}}
	observe := func(context.Context, imageagent.GenerationSuccess) error { return nil }
	provider, err := factory.prepare(ctx, input, observe)
	require.NoError(t, err)
	first, second := []byte{255, 216, 255, 1}, []byte{255, 216, 255, 2}
	_, err = provider.ProviderUsage.StartProductImage(ctx, "preserve the product", second, first, first)
	require.Error(t, err)
	require.Zero(t, post)
	task, err := provider.ProviderUsage.StartProductImage(ctx, "preserve the product", second, first)
	require.NoError(t, err)

	options.options = []d.OwnedProductImageOption{original}
	_, err = factory.prepare(ctx, input, observe)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	intent := imageagent.GenerationIntent{Identity: imageagent.SlotExternalEffectIdentity{RunScope: imageagent.RunScope{TenantID: "org-1", OwnerUserID: "actor"}}, MemberID: "member",
		Provider: quote.Provider, Protocol: quote.Protocol, Model: quote.Model, ConnectionID: quote.ConnectionID,
		CredentialReference: quote.CredentialReference, BillingMode: quote.BillingMode, ConfiguredMaximumReferences: quote.ConfiguredMaximumReferences}
	result, err := factory.readAcceptedGRSaiImage(ctx, intent, task)
	require.NoError(t, err)
	require.Equal(t, task, result.TaskID)
	stale := intent
	stale.CredentialReference = "old-key-version"
	_, err = factory.readAcceptedGRSaiImage(ctx, stale, task)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	otherMember := intent
	otherMember.MemberID = "different-member"
	_, err = factory.readAcceptedGRSaiImage(ctx, otherMember, task)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	factory.price.OwnedGRSaiProductImage = false
	_, err = factory.readAcceptedGRSaiImage(ctx, intent, task)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Equal(t, 1, post)
	require.Equal(t, 1, lookup)
}

func TestImageSetQuoteUsesOriginalProviderResolutionWithoutCallingProvider(t *testing.T) {
	for _, route := range []struct{ model, quality string }{{"gpt-image-2.5", "auto"}, {"gpt-image-2-vip", "medium"}} {
		t.Run(route.model, func(t *testing.T) {

			requests := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
			defer server.Close()
			resolver := &generationConfigTestResolver{resolved: &generationFixtureConfig{CacheKey: "db:1:1:image_gpt_image_2", Config: &openai.ClientConfig{APIKey: "controlled-only", APIStyle: "grsai", Model: route.model, BaseURL: server.URL, Timeout: time.Minute}}}
			reader := imageGenerationQuoteReader{factory: generationProviderFactory{credentials: resolver, current: syntheticFactoryCurrent(resolver, 12), price: config.ImageAgentGenerationConfig{Enabled: true, UnitVersion: "ai-micropoint-v1", MaximumMicropoints: 12}}}
			identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: "source"}
			ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"})
			quote, err := reader.ReadImageGenerationQuote(ctx, identity, nil)
			require.NoError(t, err)
			require.True(t, quote.Valid())
			require.Equal(t, route.quality, quote.Quality)
			require.Equal(t, route.model, quote.Model)
			require.EqualValues(t, 12, quote.Points)
			_, metadata, err := reader.factory.resolve(ctx)
			require.NoError(t, err)
			require.Equal(t, metadata.ConfigurationVersion, quote.ConfigurationVersion)
			require.Equal(t, metadata.CredentialReference, quote.CredentialReference)
			identity.MemberID = "another-member"
			_, err = reader.ReadImageGenerationQuote(ctx, identity, nil)
			require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
			_, err = reader.ReadImageGenerationQuote(context.Background(), identity, nil)
			require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
			require.Zero(t, requests)
			_, err = NewImageGenerationQuoteReader(reader.factory.price, nil, nil)
			require.Error(t, err)
		})
	}
}

func TestImageSetQuoteAdmitsExplicitBeijingQwenRouteWithoutDispatch(t *testing.T) {
	resolver := &generationConfigTestResolver{resolved: &generationFixtureConfig{CacheKey: "db:1:1:image_gpt_image_2", Config: &openai.ClientConfig{APIKey: "fixture-only", APIStyle: "dashscope", Model: "qwen-image-3.0", BaseURL: "https://workspace.cn-beijing.maas.aliyuncs.com", Timeout: time.Minute}}}
	reader := imageGenerationQuoteReader{factory: generationProviderFactory{credentials: resolver, current: syntheticFactoryCurrent(resolver, 1), price: config.ImageAgentGenerationConfig{Enabled: true, UnitVersion: "ai-micropoint-v1", MaximumMicropoints: 1}}}
	id := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org", UserID: "actor", MemberID: "member"}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"})
	q, err := reader.ReadImageGenerationQuote(ctx, id, nil)
	require.NoError(t, err)
	require.True(t, q.Valid())
	require.Equal(t, "bailian", q.Provider)
	require.Equal(t, "qwen-image-3.0", q.Model)
	require.Equal(t, "dashscope-image-sync-v1", q.Protocol)
	reader.factory.current.(*sharedImageFixture).q.Ready = false // current metadata qualification rejects an unadmitted origin
	_, err = reader.ReadImageGenerationQuote(ctx, id, nil)
	require.Error(t, err)
}

type ownedFlareSecret struct {
	meta  credential.Metadata
	reads int
}

type manualImagePreferenceFixture struct {
	ownedRouteQuoteFixture
	preference d.ModelBindingReference
	err        error
	reads      []string
}

func (f *manualImagePreferenceFixture) ManualProductImagePreference(_ context.Context, org string) (d.ModelBindingReference, error) {
	f.reads = append(f.reads, org)
	return f.preference, f.err
}

func TestManualImagePreferenceOnlyMarksAnExactCurrentOpenAICandidate(t *testing.T) {
	ctx := syntheticGenerationContext()
	id := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org-1", UserID: "actor", MemberID: "member"}
	first := d.OwnedProductImageOption{
		BindingID: strings.Repeat("a", 64), RevisionID: strings.Repeat("b", 64), ChannelName: "original",
		ConnectionID: aicapability.ScopedCommandID("uc-", "create-channel-v1", id.TenantID, "editor", "first"), CredentialVersion: "first-version",
		Provider: "openai", Model: aicapability.FlareImageModel, Protocol: aicapability.FlareImageProtocol,
		BaseURL: credential.OfficialOpenAIBaseURL, Channel: credential.OfficialOpenAIChannel, Region: "global", ConfiguredMaximumReferences: 3,
	}
	second := first
	second.ConnectionID = aicapability.ScopedCommandID("uc-", "create-channel-v1", id.TenantID, "editor", "second")
	second.BindingID, second.RevisionID, second.ChannelName = strings.Repeat("c", 64), strings.Repeat("d", 64), "preferred"
	unapproved := first
	unapproved.BindingID, unapproved.BaseURL = strings.Repeat("e", 64), "https://invalid.test"
	source := &manualImagePreferenceFixture{ownedRouteQuoteFixture: ownedRouteQuoteFixture{options: []d.OwnedProductImageOption{first, second, unapproved}}}
	reader := imageGenerationQuoteReader{factory: generationProviderFactory{current: source, price: config.ImageAgentGenerationConfig{
		Enabled: true, UnitVersion: agentconfig.ProviderImageUsageUnit, OwnedOpenAIOrganization: id.TenantID,
	}}}
	exact := d.ModelBindingReference{ID: second.BindingID, Version: second.RevisionID}
	for _, tc := range []struct {
		name string
		ref  d.ModelBindingReference
		err  error
		want bool
	}{
		{"selected", exact, nil, true},
		{"empty", d.ModelBindingReference{}, nil, false},
		{"changed", d.ModelBindingReference{ID: second.BindingID, Version: first.RevisionID}, nil, false},
		{"unapproved", d.ModelBindingReference{ID: unapproved.BindingID, Version: unapproved.RevisionID}, nil, false},
		{"unavailable", exact, d.ErrUnavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source.preference, source.err, source.reads = tc.ref, tc.err, nil
			rows, err := reader.ReadImageGenerationOptions(ctx, id)
			require.NoError(t, err)
			require.Len(t, rows, 2)
			require.Equal(t, first.BindingID, rows[0].Route.BindingID)
			require.Equal(t, second.BindingID, rows[1].Route.BindingID)
			wire, err := json.Marshal(rows)
			require.NoError(t, err)
			var options []map[string]any
			require.NoError(t, json.Unmarshal(wire, &options))
			require.NotContains(t, options[0], "recommendedForPlan")
			for _, row := range rows {
				require.Equal(t, !tc.want && tc.ref.ID != "", row.EditingDefaultUnavailable)
			}
			if tc.want {
				require.Equal(t, true, options[1]["recommendedForPlan"])
			} else {
				require.NotContains(t, options[1], "recommendedForPlan")
			}
			_, err = reader.ReadImageGenerationQuote(ctx, id, rows[0].Route)
			require.NoError(t, err)
			require.Equal(t, []string{id.TenantID}, source.reads)
		})
	}
	source.reads = nil
	wrong := id
	wrong.MemberID = "other"
	_, err := reader.ReadImageGenerationOptions(ctx, wrong)
	require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
	reader.factory.price.OwnedOpenAIOrganization = "other"
	_, err = reader.ReadImageGenerationOptions(ctx, id)
	require.Error(t, err)
	require.Empty(t, source.reads)
}

func (r *ownedFlareSecret) Resolve(_ context.Context, org, id, ref string) (credential.Secret, error) {
	r.reads++
	if org != r.meta.OrganizationID || id != r.meta.ConnectionID || ref != r.meta.Reference {
		return credential.Secret{}, credential.ErrChanged
	}
	return credential.Secret{Metadata: r.meta, APIKey: "synthetic-only"}, nil
}

func TestManualOpenAIMetadataOnlyUntilDispatch(t *testing.T) {
	ctx := syntheticGenerationContext()
	id := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "org-1", UserID: "actor", MemberID: "member"}
	m := (credential.Metadata{OrganizationID: id.TenantID, ConnectionID: aicapability.ScopedCommandID("uc-", "create-channel-v1", id.TenantID, "editor", "key"), Provider: "openai", Channel: credential.OfficialOpenAIChannel, Region: "global", BaseURL: credential.OfficialOpenAIBaseURL, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	o := d.OwnedProductImageOption{BindingID: strings.Repeat("a", 64), RevisionID: strings.Repeat("b", 64), ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, EndpointDigest: m.EndpointDigest, ChannelName: "existing text connection", Provider: m.Provider, Model: aicapability.FlareImageModel, Protocol: aicapability.FlareImageProtocol, BaseURL: m.BaseURL, Channel: m.Channel, Region: m.Region, ConfiguredMaximumReferences: 3}
	source := &ownedRouteQuoteFixture{options: []d.OwnedProductImageOption{o}}
	secrets := &ownedFlareSecret{meta: m}
	calls := 0
	f := generationProviderFactory{current: source, credentials: secrets, profile: synchronousEditProfile{}, price: config.ImageAgentGenerationConfig{Enabled: true, UnitVersion: agentconfig.ProviderImageUsageUnit, OwnedOpenAIOrganization: id.TenantID}, facts: flareReadFact{}, artifacts: flareArtifactFault{},
		providerHTTPClient: &http.Client{Transport: qwenFactoryTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "https://api.openai.com/v1/images/edits", r.URL.String())
			require.Equal(t, "Bearer synthetic-only", r.Header.Get("Authorization"))
			return nil, context.DeadlineExceeded
		})}}
	rows, err := (imageGenerationQuoteReader{factory: f}).ReadImageGenerationOptions(ctx, id)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 3, rows[0].MaximumReferences)
	require.Zero(t, rows[0].Points)
	route := rows[0].Route
	_, _, err = f.resolve(ctx, nil)
	require.Error(t, err)
	wrong := f
	wrong.price.OwnedOpenAIOrganization = "other"
	_, _, err = wrong.resolve(ctx, route)
	require.Error(t, err)
	wrong.price = f.price
	wrong.price.Enabled = false
	_, _, err = wrong.resolve(ctx, route)
	require.Error(t, err)
	meta := ownedProductImageMetadata(o)
	input := imageagent.SlotExecutionInput{TenantID: id.TenantID, UserID: id.UserID, TargetPlatform: "product", ImageSet: &imageagent.ImageSetPlan{Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, OwnProduct: true}, Target: imageagent.ImageTarget{Platform: "product"}, Route: route}, Slot: imageagent.Slot{Recipe: &imageagent.ImageSlotRecipe{Quote: meta.ImageQuote()}}}
	observe := func(context.Context, imageagent.GenerationSuccess) error {
		t.Fatal("timeout cannot prove success")
		return nil
	}
	_, err = f.prepare(ctx, input, observe)
	require.NoError(t, err)
	require.NoError(t, f.revalidate(ctx, input, meta))
	input.ImageSet.Autonomous = &imageagent.AutonomousImageGrant{}
	_, err = f.prepare(ctx, input, observe)
	require.Error(t, err)
	input.ImageSet.Autonomous = nil
	require.Zero(t, secrets.reads)
	require.Zero(t, calls)
	editor := manualFlareEditor{factory: f, input: input, metadata: meta, observe: observe}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 64))))
	req := &imagecontract.ImageEditRequest{Image: b.Bytes(), ImageContentType: "image/png", Model: o.Model, Prompt: "keep the product", N: 1}
	selection := imagecontract.ImageRouteSelection{CredentialReference: m.Reference, ConfigurationVersion: o.RevisionID}
	source.options = nil
	_, err = editor.EditImageWithRoute(ctx, req, selection)
	require.Error(t, err)
	require.Zero(t, secrets.reads)
	require.Zero(t, calls)
	source.options = []d.OwnedProductImageOption{o}
	_, err = editor.EditImageWithRoute(ctx, req, selection)
	require.Error(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, 1, secrets.reads)
}
