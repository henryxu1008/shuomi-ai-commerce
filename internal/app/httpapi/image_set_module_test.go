package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestProviderUsageCountsEachCurrentImageOnceEvenWhenAnOutputIsUnavailable(t *testing.T) {
	ctx := context.Background()
	digest := strings.Repeat("a", 64)
	run := imageagent.Run{ID: "run", TenantID: "org", UserID: "actor", MemberID: "member", Status: imageagent.RunStatusExecuting}
	p := imageagent.RunProjection{Run: run, Plan: imageagent.Plan{Revision: 1}}
	p.AssetCatalog.Manifest.Hash = "catalog-v2:" + digest
	metadata := imageagent.GenerationProviderMetadata{Provider: "grsai", Model: aicapability.GRSaiProductImageModel,
		Protocol: aicapability.GRSaiProductImageProtocol, RouteReference: "route", CredentialReference: "credential",
		ConfigurationVersion: "config", PromptVersion: imageagent.ImageSetSchema, BillingMode: aicapability.ModelUsageOnly,
		ConnectionID: "connection"}
	quote := metadata.ImageQuote()
	refs := []imageagent.ImageSourceObservation{{AssetID: "source", SHA256: digest}}
	recipe := &imageagent.ImageSlotRecipe{Quote: quote, References: refs}
	main := imageagent.Slot{ID: "main", Recipe: recipe}
	detail := imageagent.Slot{ID: "detail", Recipe: recipe, Status: imageagent.SlotStatusPending}
	mainProjection := imageagent.SlotProjection{Slot: main, Attempt: 1, Closure: &imageagent.ImageSlotClosure{Kind: "provider_usage"}}
	detailProjection := imageagent.SlotProjection{Slot: detail}
	id := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.ScopeForRun(run), PlanRevision: 1, SlotID: detail.ID, Attempt: 1}
	fact, err := imageagent.NewGenerationFact(imageagent.GenerationIntent{
		Identity: id, MemberID: run.MemberID, CatalogHash: p.AssetCatalog.Manifest.Hash, SourceDigest: imageagent.ImageSourceBundleDigest(refs),
		PromptVersion: metadata.PromptVersion, RouteReference: quote.RouteReference, CredentialReference: quote.CredentialReference,
		ConfigurationVersion: quote.ConfigurationVersion, Provider: quote.Provider, Model: quote.Model, Protocol: quote.Protocol,
		Resolution: quote.Resolution, Quality: quote.Quality, InputProtocol: imageagent.ImageSetSchema, InputDigest: digest,
		BillingMode: quote.BillingMode, ConnectionID: quote.ConnectionID,
	})
	require.NoError(t, err)
	fact, won, err := fact.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	const task = "14-detail"
	fact, err = fact.RecordProviderTask(task, time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	fact, err = fact.MarkUnknown()
	require.NoError(t, err)
	a := &fullImageApplication{generationFacts: imageReleaseFactReader(func(_ context.Context, actual imageagent.SlotExternalEffectIdentity) (imageagent.GenerationFact, error) {
		require.Equal(t, id, actual, "only read the unclosed slot's current attempt")
		return fact, nil
	})}
	mainCount, accepted, err := a.providerUsageSlotObservation(ctx, p, main, mainProjection)
	require.NoError(t, err)
	require.False(t, accepted)
	detailCount, accepted, err := a.providerUsageSlotObservation(ctx, p, detail, detailProjection)
	require.NoError(t, err)
	require.True(t, accepted)
	require.EqualValues(t, 1, mainCount+detailCount)
	detailProjection.Attempt = 1
	detailProjection.Slot.Status = imageagent.SlotStatusBlocked
	_, accepted, err = a.providerUsageSlotObservation(ctx, p, detail, detailProjection)
	require.NoError(t, err)
	require.False(t, accepted)

	fact, err = fact.RecordSuccess(imageagent.GenerationSuccess{ResponseID: task, ResultDigest: digest, ProviderImageCount: 1,
		ResultUnavailable: "invalid_result"})
	require.NoError(t, err)
	detailCount, accepted, err = a.providerUsageSlotObservation(ctx, p, detail, detailProjection)
	require.NoError(t, err)
	require.False(t, accepted)
	require.EqualValues(t, 2, mainCount+detailCount)
	detailProjection.Attempt = 2
	a.generationFacts = imageReleaseFactReader(func(context.Context, imageagent.SlotExternalEffectIdentity) (imageagent.GenerationFact, error) {
		return fact, nil
	})
	_, _, err = a.providerUsageSlotObservation(ctx, p, detail, detailProjection)
	require.ErrorIs(t, err, imageagent.ErrRevisionConflict)
}

type imageSetRequestCapabilitySource struct {
	calls       int
	privateOnly bool
}

func (s *imageSetRequestCapabilitySource) ReadImageSetSource(ctx context.Context, id imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	s.calls++
	capability, ok := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
	if !ok || capability.bearerToken != "controlled-request-token" || capability.actorID != id.UserID || capability.effectiveOrganizationID != id.TenantID || input.ContextID != id.BusinessTaskID {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	if s.privateOnly && (!input.ListManagedOriginals || !input.DescribeOriginalSource) {
		return imageagent.ImageSetPreparation{}, imageagent.ErrValidation
	}
	return imageagent.ImageSetPreparation{Source: imageagent.ImageSourceBinding{OperationID: input.ContextID}, OwnProduct: s.privateOnly}, nil
}

type generationOnlyQuote struct{ ownedImageReadinessQuote }

func (generationOnlyQuote) ReadImageGenerationOptions(context.Context, imageagent.ExecutionIdentity) ([]imageagent.ImageGenerationOption, error) {
	return []imageagent.ImageGenerationOption{{Ability: "generation"}}, nil
}
func TestImageModelOptionsIncludeAProductWithOnlyPrivateOriginals(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	source := &imageSetRequestCapabilitySource{privateOnly: true}
	service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	module := fullImageModule{application: &fullImageApplication{service: service, readSources: source, quotes: platformDefaultReadinessQuote{}},
		bind: (productReviewCapabilityBinder{now: time.Now}).Bind}
	router := gin.New()
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/supply-preparations/sources/"+sourceID+"/images/model-options", nil)
	request.Header.Set("Authorization", "Bearer controlled-request-token")
	request = request.WithContext(authidentity.WithAuthenticatedIdentity(request.Context(), authidentity.AuthenticatedIdentity{
		TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour),
	}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "platform-product-image-default")
	require.Equal(t, 1, source.calls)
	module.application.quotes = generationOnlyQuote{}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "IMAGE_UNAVAILABLE")
}

func TestFullImageHTTPBindsActualRequestCredentialAndRejectsInvalidSessions(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	now := time.Now()
	for _, test := range []struct {
		name, authorization string
		expires             time.Time
		status, calls       int
	}{
		{"valid", "Bearer controlled-request-token", now.Add(time.Hour), 200, 1},
		{"scoped disabled", "Bearer controlled-request-token", now.Add(time.Hour), 200, 1},
		{"missing", "", now.Add(time.Hour), 403, 0},
		{"expired", "Bearer controlled-request-token", now, 403, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := &imageSetRequestCapabilitySource{}
			service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
			require.NoError(t, err)
			module := fullImageModule{application: &fullImageApplication{service: service, readSources: source}, bind: (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind}
			if test.name == "scoped disabled" {
				module.application.restrictedOrganization = "org"
				module.application.executionDisabled = true
			}
			router := gin.New()
			for _, route := range module.routes() {
				router.Handle(route.Method, route.Path, route.Handler)
			}
			request := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/sourcing/1688/acquisitions/"+sourceID+"/images/sources", nil)
			request.Header.Set("Authorization", test.authorization)
			request = request.WithContext(authidentity.WithAuthenticatedIdentity(request.Context(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: test.expires}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code, response.Body.String())
			if test.name == "scoped disabled" {
				for _, action := range []string{"model-options", "prepare", "confirm", "approve"} {
					w := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(w)
					c.Request = request.Clone(request.Context())
					if action != "model-options" {
						c.Request.Method = http.MethodPost
					}
					module.handle(c, "", sourceID, action)
					require.GreaterOrEqual(t, w.Code, 400)
				}
			}
			require.Equal(t, test.calls, source.calls)
		})
	}
}

func TestFullImageReadOnlyGrantCanReadRequirementsButCannotMutate(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	for _, base := range []string{
		"/api/v1/workbench/sourcing/1688/acquisitions/" + sourceID + "/images/",
		"/api/v1/workbench/supply-preparations/sources/" + sourceID + "/images/",
	} {
		t.Run(base, func(t *testing.T) {
			source := &imageSetRequestCapabilitySource{}
			service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
			require.NoError(t, err)
			module := fullImageModule{application: &fullImageApplication{service: service, readSources: source}, bind: (productReviewCapabilityBinder{now: time.Now}).Bind}
			events := []string{}
			server := buildCurrentApplicationHTTPServer(module.routes(), routeAuthDependencies{
				workbenchVerifier:    mountedVerifierStub{identity: authidentity.AuthenticatedIdentity{UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour)}},
				organizationResolver: mountedOrganizationResolverStub{events: &events},
				// Model a read-only permission grant at the existing policy boundary.
				// The enterprise menu currently grants read and write together.
				roleMiddleware: func(route httproute.Descriptor) gin.HandlerFunc {
					return func(c *gin.Context) {
						if route.Permission != authz.PermissionImageAgentRead {
							c.AbortWithStatus(http.StatusForbidden)
							return
						}
						c.Next()
					}
				},
			})
			call := func(method, suffix string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, base+suffix, strings.NewReader(`{"target":{"Platform":"product"},"effectiveCatalogVersion":"1"}`))
				if method == http.MethodGet {
					r.Body = http.NoBody
					r.ContentLength = 0
				}
				r.Header.Set("Authorization", "Bearer controlled-request-token")
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				server.Handler.ServeHTTP(w, r)
				return w
			}
			w := call(http.MethodGet, "sources")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			w = call(http.MethodPost, "requirements")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, 2, source.calls)
			for _, suffix := range []string{"prepare", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/confirm", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/regenerate", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/restart", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/preview", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/approve", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/cancel", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/recover", "runs/30d26689-30b6-4358-b0f5-c310d7ab2e58/resume"} {
				w = call(http.MethodPost, suffix)
				require.Equal(t, http.StatusForbidden, w.Code, suffix)
				require.Equal(t, 2, source.calls, suffix)
			}
			require.Len(t, events, 11)
		})
	}
}

func TestFullImageRequirementsReadPermissionIsRequiredByAdmission(t *testing.T) {
	routes := []httproute.Descriptor{}
	for _, route := range currentWorkbenchApplicationRoutes {
		routes = append(routes, httproute.Descriptor{Method: route.Method, Path: route.Path})
	}
	full := fullImageModule{}.routes()
	for _, route := range full {
		if route.Method == http.MethodPost && strings.HasSuffix(route.Path, "/requirements") {
			require.Equal(t, authz.PermissionImageAgentRead, route.Permission)
		}
	}
	routes = append(routes, full...)
	require.NoError(t, validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{FullImageSet: true}))
	for i := range full {
		changed := append([]httproute.Descriptor(nil), routes...)
		if full[i].Permission == authz.PermissionImageAgentRead {
			changed[len(currentWorkbenchApplicationRoutes)+i].Permission = authz.PermissionImageAgentWrite
		} else {
			changed[len(currentWorkbenchApplicationRoutes)+i].Permission = authz.PermissionImageAgentRead
		}
		require.Error(t, validateCurrentApplicationRoutesInternal(changed, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{FullImageSet: true}), full[i].Path)
	}
}

func TestFullImageTemplateReferenceUsesTheOriginalScopedSnapshot(t *testing.T) {
	snapshot := agentconfig.ImageConfigurationSnapshot{ID: "33333333-3333-4333-8333-333333333333", Digest: strings.Repeat("a", 64), Scope: agent.Scope{OrganizationID: "org", ActorID: "actor"}, MemberID: "member", RunID: "run", ContextID: "source", Template: agentconfig.TemplateRef{TemplateID: "55555555-5555-4555-8555-555555555555", Revision: "2"}}
	p := imageagent.RunProjection{Run: imageagent.Run{ID: "run", TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: "source"}, Plan: imageagent.Plan{Set: &imageagent.ImageSetPlan{Configuration: snapshot.Ref()}}}
	ref, err := imageSetTemplateReference(p, snapshot)
	require.NoError(t, err)
	require.Equal(t, snapshot.Template, ref)
	for _, alter := range []func(*agentconfig.ImageConfigurationSnapshot){
		func(s *agentconfig.ImageConfigurationSnapshot) { s.Scope.OrganizationID = "other" },
		func(s *agentconfig.ImageConfigurationSnapshot) { s.Scope.ActorID = "other" },
		func(s *agentconfig.ImageConfigurationSnapshot) { s.MemberID = "other" },
		func(s *agentconfig.ImageConfigurationSnapshot) { s.RunID = "other" },
		func(s *agentconfig.ImageConfigurationSnapshot) { s.ContextID = "other" },
		func(s *agentconfig.ImageConfigurationSnapshot) { s.Digest = strings.Repeat("b", 64) },
	} {
		changed := snapshot
		alter(&changed)
		_, err = imageSetTemplateReference(p, changed)
		require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	}
}

func TestFullImageMemberTemplateSerializesEmptyGroupsAsArrays(t *testing.T) {
	mainTask := agentconfig.ContentTask{ID: "scene", Purpose: "usage_scene"}
	detailTask := agentconfig.ContentTask{ID: "detail", Purpose: "detail_closeup"}
	for _, tt := range []struct {
		name             string
		carousel, detail []agentconfig.ContentTask
	}{
		{name: "carousel only", carousel: []agentconfig.ContentTask{mainTask}},
		{name: "detail only", detail: []agentconfig.ContentTask{detailTask}},
		{name: "both groups", carousel: []agentconfig.ContentTask{mainTask}, detail: []agentconfig.ContentTask{detailTask}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			frozen := agentconfig.SetTemplate{
				Schema: agentconfig.ImageConfigurationSchema, Mode: "standard", Background: "Workshop", Language: "en",
				Carousel: tt.carousel, Detail: tt.detail,
			}
			require.NoError(t, frozen.Validate())
			original, err := json.Marshal(frozen)
			require.NoError(t, err)
			encoded, err := json.Marshal(fullImageMemberTemplate(frozen))
			require.NoError(t, err)
			var response agentconfig.SetTemplate
			require.NoError(t, json.Unmarshal(encoded, &response))
			// A JSON null unmarshals to nil, while [] keeps an empty slice.
			expected := frozen
			expected.Carousel = append([]agentconfig.ContentTask{}, tt.carousel...)
			expected.Detail = append([]agentconfig.ContentTask{}, tt.detail...)
			require.Equal(t, expected, response)
			unchanged, err := json.Marshal(frozen)
			require.NoError(t, err)
			require.Equal(t, original, unchanged)
		})
	}
}

func TestFullImageRunRequiresOriginalMemberAndExplicitSourceOwner(t *testing.T) {
	identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
	p := imageagent.RunProjection{Run: imageagent.Run{ScopeProtocol: imageagent.OrganizationScopeProtocol, ID: "run", TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: "context"}, Plan: imageagent.Plan{Set: &imageagent.ImageSetPlan{Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceAcquisition, OperationID: "context"}}}}
	require.NoError(t, validateFullImageRun(identity, imageagent.ImageSourceAcquisition, "context", "run", p))
	require.Error(t, validateFullImageRun(identity, imageagent.ImageSourceListing, "context", "run", p))
	identity.EffectiveMemberID = "replacement"
	require.Error(t, validateFullImageRun(identity, imageagent.ImageSourceAcquisition, "context", "run", p))
}

func TestFullImageSelectionBodyRejectsProviderURLsAndDuplicateActions(t *testing.T) {
	for _, body := range []string{`{"actionId":"a","url":"https://example.com/a.png"}`, `{"actionId":"a","actionId":"b"}`, `{"actionId":"a","choices":[{"kind":"generated","url":"https://example.com/a.png"}]}`} {
		request := httptest.NewRequest("POST", "/", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		var input fullImageSelectionBody
		require.ErrorIs(t, readFullImageJSON(request, &input), imageagent.ErrValidation)
	}
}

func TestFullImageManualPermissionDenialIsKnownAndNeverAnUnknownMutation(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeFullImageError(c, asset.ErrSourceApprovalForbidden, true)
	require.Equal(t, 403, w.Code)
	require.JSONEq(t, `{"code":"FORBIDDEN"}`, w.Body.String())
}

type imageSetHTTPRepository struct {
	imageagent.Repository
	projection imageagent.RunProjection
}

func (r imageSetHTTPRepository) GetProjection(_ context.Context, s imageagent.RunScope) (imageagent.RunProjection, error) {
	if s != imageagent.ScopeForRun(r.projection.Run) {
		return imageagent.RunProjection{}, imageagent.ErrRunNotFound
	}
	return r.projection, nil
}

type imageSetHTTPSource struct {
	binding   imageagent.ImageSourceBinding
	owned     bool
	err       error
	input     imageagent.PrepareImageSetInput
	catalog   imageagent.AssetCatalog
	positions map[string]int
}

func (r *imageSetHTTPSource) ReadImageSetSource(_ context.Context, _ imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	r.input = input
	if r.err != nil {
		return imageagent.ImageSetPreparation{}, r.err
	}
	return imageagent.ImageSetPreparation{Source: r.binding, OwnProduct: r.owned, Catalog: r.catalog, OriginalPositions: r.positions}, nil
}

func TestImageSetSourcesUseGalleryPositionsWithoutReorderingCatalog(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	sources := &imageSetHTTPSource{
		binding: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, OperationID: sourceID, OriginalVersion: 1, EffectiveVersion: 1},
		owned:   true, positions: map[string]int{"a": 5, "b": 1, "c": 3, "d": 2, "e": 4, "f": 6},
	}
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		sources.catalog.Assets = append(sources.catalog.Assets, imageagent.AuthorizedAsset{ID: id, URL: "https://images.example.org/" + id + ".png"})
	}
	service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	module := fullImageModule{application: &fullImageApplication{service: service, readSources: sources}, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
	router := gin.New()
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/supply-preparations/sources/"+sourceID+"/images/sources", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request.WithContext(authidentity.WithAuthenticatedIdentity(request.Context(), identity)))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Originals []struct {
			ID       string `json:"id"`
			Position int    `json:"originalPosition"`
		} `json:"originals"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.Originals, 6)
	for index, id := range []string{"b", "d", "c", "e", "a", "f"} {
		require.Equal(t, id, body.Originals[index].ID)
		require.Equal(t, index+1, body.Originals[index].Position)
	}
	require.Equal(t, "a", sources.catalog.Assets[0].ID)
}

func TestOwnedImageConfirmationChecksCurrentProductOwnership(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	const runID = "30d26689-30b6-4358-b0f5-c310d7ab2e58"
	binding := imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, ProductID: "product", OperationID: sourceID, OriginalVersion: 2, EffectiveVersion: 2}
	sources := &imageSetHTTPSource{binding: binding, owned: true}
	binding.OwnProduct = true
	repo := imageSetHTTPRepository{projection: imageagent.RunProjection{
		Run:  imageagent.Run{ID: runID, TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: sourceID, ScopeProtocol: imageagent.OrganizationScopeProtocol},
		Plan: imageagent.Plan{Set: &imageagent.ImageSetPlan{Source: binding, Target: imageagent.ImageTarget{Platform: "product"}}},
	}}
	service, err := imageagent.NewService(repo, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	module := fullImageModule{application: &fullImageApplication{service: service, readSources: sources}, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
	router := gin.New()
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	call := func() *httptest.ResponseRecorder {
		identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/supply-preparations/sources/"+sourceID+"/images/runs/"+runID+"/confirm", strings.NewReader("invalid JSON"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), identity)))
		return w
	}
	// A valid owned source reaches command validation; a revoked one does not.
	response := call()
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	sources.owned = false
	response = call()
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	require.JSONEq(t, `{"code":"IMAGE_CONFLICT"}`, response.Body.String())
}

func TestFullImageCatalogVersionsRemainExactAcrossHTTP(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	const version = uint64(9223372036854775807)
	sources := &imageSetHTTPSource{binding: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceAcquisition, OperationID: sourceID, OriginalVersion: version - 1, EffectiveVersion: version}}
	service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	module := fullImageModule{application: &fullImageApplication{service: service, readSources: sources}, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
	router := gin.New()
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
	call := func(method, suffix, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/workbench/sourcing/1688/acquisitions/"+sourceID+"/images/"+suffix, strings.NewReader(body))
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), id)))
		return w
	}
	w := call(http.MethodGet, "sources?effectiveCatalogVersion=9223372036854775807", "")
	require.Equal(t, 200, w.Code, w.Body.String())
	var payload struct {
		Source struct{ OriginalVersion, EffectiveVersion string }
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Equal(t, "9223372036854775806", payload.Source.OriginalVersion)
	require.Equal(t, "9223372036854775807", payload.Source.EffectiveVersion)
	require.Equal(t, version, sources.input.EffectiveCatalogVersion)
	w = call(http.MethodPost, "requirements", `{"target":{"Platform":"product"},"effectiveCatalogVersion":"9223372036854775807"}`)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, version, sources.input.EffectiveCatalogVersion)
	for _, invalid := range []string{`9223372036854775807`, `"01"`, `"0"`, `"+1"`, `"9223372036854775808"`} {
		w = call(http.MethodPost, "requirements", `{"target":{"Platform":"product"},"effectiveCatalogVersion":`+invalid+`}`)
		require.Equal(t, 400, w.Code, w.Body.String())
	}
	for _, invalid := range []string{"01", "0", "9223372036854775808"} {
		require.Equal(t, 400, call(http.MethodGet, "sources?effectiveCatalogVersion="+invalid, "").Code)
	}
}
func TestFullImageHTTPReadsOriginalApprovalWithoutASecondMutation(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		mode := "enabled"
		if disabled {
			mode = "disabled"
		}
		t.Run(mode, func(t *testing.T) {

			const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
			const runID = "30d26689-30b6-4358-b0f5-c310d7ab2e58"
			const actionID = "b912e7d4-df80-44a5-8510-3cdf91d5b8dd"
			binding := imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceAcquisition, ProductID: "product", OperationID: sourceID, OriginalPublicationID: "publication", OriginalVersion: 1, EffectiveVersion: 2, ApplyReceiptID: actionID}
			projection := imageagent.RunProjection{Run: imageagent.Run{ID: runID, TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: sourceID, ScopeProtocol: imageagent.OrganizationScopeProtocol}, Plan: imageagent.Plan{Set: &imageagent.ImageSetPlan{Source: binding, Target: imageagent.ImageTarget{Platform: "product"}}}}
			service, err := imageagent.NewService(imageSetHTTPRepository{projection: projection}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
			require.NoError(t, err)
			sources := &imageSetHTTPSource{binding: binding}
			approvals := &acquisitionImageApprovalReaderSpy{commit: asset.ApprovalCommit{TenantID: "org", ProductKey: "product", TargetPlatform: "product", ActionID: actionID, SourceSnapshotVersion: 2, ImageSet: &asset.ImageSetSelection{Digest: strings.Repeat("a", 64), Source: asset.SourceSelectionRequest{ContextKind: "acquisition", ItemID: sourceID, OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 2, ApplyReceiptID: actionID, TargetPlatform: "product"}}, Assets: []asset.ApprovedAsset{{ID: "selected", Role: asset.RoleMain, URL: "https://images.test/1.png"}}}}
			application := &fullImageApplication{service: service, readSources: sources, approvals: approvals}
			if disabled {
				application.history, err = imageagent.NewRunReader(imageSetHTTPRepository{projection: projection})
				require.NoError(t, err)
				application.service, application.executionDisabled = nil, true
			}
			module := fullImageModule{application: application, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
			router := gin.New()
			for _, route := range module.routes() {
				router.Handle(route.Method, route.Path, route.Handler)
			}
			id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
			call := func(identity authidentity.AuthenticatedIdentity) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/sourcing/1688/acquisitions/"+sourceID+"/images/runs/"+runID+"/approvals/"+actionID, nil)
				r = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), identity))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			w := call(id)
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), actionID)
			require.Equal(t, 1, approvals.calls)
			approvals.commit.ImageSet.Source.ApplyReceiptID = "other"
			w = call(id)
			require.Equal(t, 409, w.Code)
			approvals.commit.ImageSet.Source.ApplyReceiptID = actionID
			changed := id
			changed.EffectiveMemberID = "replacement"
			w = call(changed)
			require.Equal(t, 403, w.Code)
			changed = id
			changed.EffectiveOrganizationID = "other"
			w = call(changed)
			require.Equal(t, 403, w.Code)

		})
	}
}

func TestFullImageRoutesHaveExactLiveOrganizationAdmission(t *testing.T) {
	routes := []httproute.Descriptor{}
	for _, r := range currentWorkbenchApplicationRoutes {
		routes = append(routes, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	full := fullImageModule{}.routes()
	routes = append(routes, full...)
	require.NoError(t, validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{FullImageSet: true}))
	for i := range full {
		changed := append([]httproute.Descriptor(nil), routes...)
		changed[len(currentWorkbenchApplicationRoutes)+i].OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
		require.Error(t, validateCurrentApplicationRoutesInternal(changed, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{FullImageSet: true}))
	}
}

type imageSetHTTPWorkflow struct{ imageagent.WorkflowClient }

func TestFullImageRestartRejectsChangedPlanSourceAndMemberBeforeWorkflowStart(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	const runID = "30d26689-30b6-4358-b0f5-c310d7ab2e58"
	hash := strings.Repeat("a", 64)
	binding := imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceAcquisition, ProductID: "product", OperationID: sourceID, OriginalPublicationID: "publication", OriginalVersion: 1, EffectiveVersion: 1, CatalogHash: "catalog-v2:" + hash}
	plan := imageagent.Plan{Revision: 1, IdempotencyKey: "original-plan", SourceAssetIDs: []string{"source-1"}, CreatedBy: "actor", Set: &imageagent.ImageSetPlan{Schema: imageagent.ImageSetSchema, Text: &imageagent.ImageTextBinding{PolicyVersion: imageagent.ImageTextPolicyVersion, Mode: "none", Language: "en"}, Source: binding, Target: imageagent.ImageTarget{Platform: "product"}, Configuration: agent.ConfigurationSnapshotRef{Kind: "agent-configuration-v1", ID: sourceID, Digest: hash}, ConfigurationEpoch: "1", ParametersDigest: hash, InputDigest: hash, MaxPoints: 20}, Slots: []imageagent.Slot{{ID: "overview", Role: imageagent.SlotRoleDetail, Status: imageagent.SlotStatusPending, IdempotencyKey: "original-overview", SourceAssetIDs: []string{"source-1"}, Recipe: &imageagent.ImageSlotRecipe{Purpose: "product_overview", Background: "white", Language: "en", Placement: imageagent.ImagePlacement{Group: "detail", Order: 1}, PromptVersion: imageagent.ImageSetSchema, Prompt: "Use the original product image", References: []imageagent.ImageSourceObservation{{AssetID: "source-1", SHA256: hash, MediaType: "image/png", Bytes: 10, Width: 1024, Height: 1024}}, Quote: imageagent.ImageGenerationQuote{Billing: syntheticImageBilling("gpt-image-2.5", "price", 20), Provider: "grsai", Model: "gpt-image-2.5", Protocol: "grsai-json-sync-v1", Resolution: "1024x1024", Quality: "auto", PriceVersion: "price", Points: 20, RouteReference: "route", CredentialReference: "credential", ConfigurationVersion: "config"}}}}}
	var err error
	plan.Set.QuoteDigest, err = imageagent.ImageSetQuoteDigest(plan)
	require.NoError(t, err)
	digest, err := imageagent.ImageSetPlanDigest(plan)
	require.NoError(t, err)
	projection := imageagent.RunProjection{Run: imageagent.Run{ID: runID, TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: sourceID, ScopeProtocol: imageagent.OrganizationScopeProtocol, Status: imageagent.RunStatusFailed}, Plan: plan}
	service, err := imageagent.NewService(imageSetHTTPRepository{projection: projection}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	sources := &imageSetHTTPSource{binding: binding}
	module := fullImageModule{application: &fullImageApplication{service: service, readSources: sources}, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
	router := gin.New()
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	for _, kind := range []string{"changed_revision", "unknown_field", "changed_source", "changed_member", "other_organization"} {
		t.Run(kind, func(t *testing.T) {
			id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
			sources.binding = binding
			body := `{"planRevision":2,"planDigest":"` + digest + `","quoteDigest":"` + plan.Set.QuoteDigest + `"}`
			status := http.StatusConflict
			switch kind {
			case "unknown_field":
				body = strings.TrimSuffix(body, "}") + `,"deadline":"later"}`
				status = http.StatusBadRequest
			case "changed_source":
				sources.binding.OriginalVersion++
			case "changed_member":
				id.EffectiveMemberID = "replacement"
				status = http.StatusForbidden
			case "other_organization":
				id.EffectiveOrganizationID = "other"
				status = http.StatusForbidden
			}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/sourcing/1688/acquisitions/"+sourceID+"/images/runs/"+runID+"/restart", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), id))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			require.Equal(t, status, w.Code, w.Body.String())
		})
	}
}

func TestFullImageJSONKeepsCurrentStrictBoundary(t *testing.T) {
	const limit = 131072
	prefix, suffix := `{"value":"`, `"}`
	exact := prefix + strings.Repeat("x", limit-len(prefix)-len(suffix)) + suffix
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"exact limit", exact, true},
		{"hidden overflow", `{"value":"ok"}` + strings.Repeat(" ", limit), false},
		{"one over limit", prefix + strings.Repeat("x", limit-len(prefix)-len(suffix)+1) + suffix, false},
		{"owner field", `{"value":"ok","tenant_id":"other"}`, false},
		{"duplicate field", `{"value":"a","value":"b"}`, false},
		{"invalid utf8", prefix + string([]byte{0xff}) + suffix, false},
		{"trailing json", `{"value":"ok"}{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			var target struct {
				Value string `json:"value"`
			}
			err := readFullImageJSON(r, &target)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, imageagent.ErrValidation)
			}
		})
	}
}

func TestFullImageCurrentRouteRejectsRetiredControlsBeforeSourceRead(t *testing.T) {
	const operationID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	for _, tc := range []struct {
		name, query, body string
		invalidIdentity   bool
		status            int
	}{
		{"owner field", "", `{"target":{"Platform":"product"},"tenant_id":"other"}`, false, 400},
		{"old mode", "", `{"target":{"Platform":"product"},"mode":"manual"}`, false, 400},
		{"duplicate target", "", `{"target":{"Platform":"product"},"target":{"Platform":"product"}}`, false, 400},
		{"query owner", "?tenant_id=other", `{"target":{"Platform":"product"}}`, false, 400},
		{"missing original member", "", `{"target":{"Platform":"product"}}`, true, 403},
		{"current input", "", `{"target":{"Platform":"product"}}`, false, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
			require.NoError(t, err)
			sources := &imageSetHTTPSource{}
			module := fullImageModule{application: &fullImageApplication{service: service, readSources: sources}, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
			router := gin.New()
			for _, route := range module.routes() {
				router.Handle(route.Method, route.Path, route.Handler)
			}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/sourcing/1688/acquisitions/"+operationID+"/images/requirements"+tc.query, strings.NewReader(tc.body))
			id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
			if tc.invalidIdentity {
				id.EffectiveMemberID = ""
			}
			r = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), id))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status != 200 {
				require.Empty(t, sources.input.ContextID)
			} else {
				require.Equal(t, operationID, sources.input.ContextID)
			}
		})
	}
}

func TestRestrictedImageScope(t *testing.T) {
	entries, err := (productAgentCatalog{contentOnly: true, imageOrganization: "org"}).ReadCatalog(authidentity.WithAuthenticatedIdentity(t.Context(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}))
	require.NoError(t, err)
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.Definition.ID)
	}
	require.ElementsMatch(t, []string{agentconfig.ContentAgentID, agentconfig.ImageAgentID}, ids)
	for _, disabled := range []bool{true, false} {
		m := fullImageModule{application: &fullImageApplication{restrictedOrganization: "org", executionDisabled: disabled}}
		for _, route := range m.routes() {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(route.Method, "/", nil)
			c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), authidentity.AuthenticatedIdentity{TenantID: "other", EffectiveOrganizationID: "other", UserID: "actor", EffectiveMemberID: "member"}))
			route.Handler(c)
			require.Equal(t, 403, w.Code, route.Path)
		}
	}
}

func TestOwnedFlareProjectsOnlyOriginalUsageIncludingExplicitZero(t *testing.T) {
	ctx := context.Background()
	digest := strings.Repeat("a", 64)
	run := imageagent.Run{ID: "run", TenantID: "org", UserID: "actor", MemberID: "member", Status: imageagent.RunStatusExecuting}
	p := imageagent.RunProjection{Run: run, Plan: imageagent.Plan{Revision: 1}}
	p.AssetCatalog.Manifest.Hash = "catalog-v2:" + digest
	metadata := imageagent.GenerationProviderMetadata{Provider: "openai", Model: aicapability.FlareImageModel,
		Protocol: aicapability.FlareImageProtocol, RouteReference: digest, CredentialReference: "credential",
		ConfigurationVersion: digest, PromptVersion: imageagent.ImageSetSchema, BillingMode: aicapability.ModelUsageOnly,
		ConfiguredMaximumReferences: 3, ConnectionID: aicapability.ScopedCommandID("uc-", "create-channel-v1", "org", "editor", "key")}
	quote := metadata.ImageQuote()
	refs := []imageagent.ImageSourceObservation{{AssetID: "source", SHA256: digest}}
	recipe := &imageagent.ImageSlotRecipe{Quote: quote, References: refs}
	detail := imageagent.Slot{ID: "detail", Recipe: recipe, Status: imageagent.SlotStatusPending}
	detailProjection := imageagent.SlotProjection{Slot: detail}
	id := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.ScopeForRun(run), PlanRevision: 1, SlotID: detail.ID, Attempt: 1}
	fact, err := imageagent.NewGenerationFact(imageagent.GenerationIntent{
		Identity: id, MemberID: run.MemberID, CatalogHash: p.AssetCatalog.Manifest.Hash, SourceDigest: imageagent.ImageSourceBundleDigest(refs),
		PromptVersion: metadata.PromptVersion, RouteReference: quote.RouteReference, CredentialReference: quote.CredentialReference,
		ConfigurationVersion: quote.ConfigurationVersion, Provider: quote.Provider, Model: quote.Model, Protocol: quote.Protocol,
		Resolution: quote.Resolution, Quality: quote.Quality, InputProtocol: imageagent.ImageSetSchema, InputDigest: digest,
		BillingMode: quote.BillingMode, ConnectionID: quote.ConnectionID, ConfiguredMaximumReferences: 3,
	})
	require.NoError(t, err)
	fact, won, err := fact.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)

	a := &fullImageApplication{generationFacts: imageReleaseFactReader(func(_ context.Context, actual imageagent.SlotExternalEffectIdentity) (imageagent.GenerationFact, error) {
		require.Equal(t, id, actual)
		return fact, nil
	})}
	fact, err = fact.MarkUnknown()
	require.NoError(t, err)
	observed, err := a.ownedFlareObservation(ctx, p, detail, detailProjection)
	require.NoError(t, err)
	require.Equal(t, false, observed["known"])
	require.NotContains(t, observed, "total")
	fact, err = fact.RecordSuccess(imageagent.GenerationSuccess{UsageKnown: true, ResponseID: "response", RequestID: "request", ResultDigest: digest, ResultUnavailable: "invalid_result",
		BillableUsage: aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceImagesTotalsV1, Complete: true, ReferenceImageTotals: aicapability.ReferenceImageTotals{Known: true}}})
	require.NoError(t, err)
	detailProjection.Attempt = 1
	detailProjection.Closure, err = imageagent.ImageGenerationClosure(fact)
	require.NoError(t, err)
	observed, err = a.ownedFlareObservation(ctx, p, detail, detailProjection)
	require.NoError(t, err)
	require.Equal(t, true, observed["known"])
	require.Equal(t, false, observed["imageReturned"])
	require.EqualValues(t, 0, observed["total"])
	require.Equal(t, "request", observed["requestId"])
	p.Run.MemberID = "other"
	_, err = a.ownedFlareObservation(ctx, p, detail, detailProjection)
	require.Error(t, err)
}
