//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	imageworker "github.com/henryxu1008/shuomi-ai-commerce/internal/app/worker/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type grsaiProbeImageStop struct{}

func (grsaiProbeImageStop) PlatformProductImageDispatchStopped(context.Context, imageagent.GenerationIntent) (bool, error) {
	return false, nil
}

func isolatedFlarePostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("CHAIN1_LAUNCH_TEST_DATABASE")
	if dsn == "" {
		db, _ := commercialPostgres(t, "postgres:17-alpine")
		return db
	}
	address, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", address.Hostname())
	require.Equal(t, "/postgres", address.Path)
	require.NotNil(t, address.User)
	require.Equal(t, "launch_1908", address.User.Username())
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return db
}

func TestFlareAdminPublicationIsolatesAutomaticAndManualConnections(t *testing.T) {
	ctx := t.Context()
	db := isolatedFlarePostgres(t)
	require.NoError(t, installHTTPChannelFixture(db))
	require.NoError(t, routestore.InstallSchema(ctx, db))
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := channelstore.InstallRegistrations(ctx, tx); err != nil {
			return err
		}
		if _, err := channelstore.EnablePlatformGRSaiImageRegistration(ctx, tx); err != nil {
			return err
		}
		_, err := channelstore.EnableBailianResponsesRegistration(ctx, tx)
		return err
	}))
	repository, err := routestore.New(db)
	require.NoError(t, err)
	writer := newHTTPChannelFixture(db).owner
	metadata, err := channelstore.New(db, nil)
	require.NoError(t, err)
	management, err := credential.NewManagement(metadata, writer, nil)
	require.NoError(t, err)
	management = management.WithRegistrations(metadata, writer)
	catalog, err := qualified.NewCatalog(nil)
	require.NoError(t, err)
	prices := &d.PlatformPricesService{Repository: repository}
	sharedCatalog := &qualified.SharedCatalog{
		Catalog: catalog, Credentials: repository, Prices: prices,
		Managed: &qualified.ManagedDefinitions{Metadata: metadata, Registrations: metadata, Catalog: catalog},
		ImagePurposeAccess: func(_ context.Context, org string, _, _ d.ModelBindingReference) error {
			if org != "fixture-product-org" {
				return d.ErrNeedsConfiguration
			}
			return nil
		},
	}
	const maintainer = "fixture-platform-admin-org"
	const project = "fixture-project"
	const member = "fixture-maintainer-member"
	platform := &qualified.PlatformChannels{
		Reader: repository, Writer: repository, Catalog: sharedCatalog, Management: management,
		MaintainerOrganization: maintainer, ProductImageMaximumMicropoints: 20_000_000,
		PlatformGRSaiImageRegistration: true, BailianResponsesRegistration: true,
	}
	sharedCatalog.Platform = platform
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	module := modelRoutePricingModule{authorizer: authorizer, services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{
		Service: platform, MaintainerOrganization: maintainer, ProjectID: project,
	}}}
	router := gin.New()
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	maintainerIdentity := authidentity.AuthenticatedIdentity{
		UserID: "fixture-maintainer", TenantID: maintainer, HomeOrganizationID: maintainer, EffectiveOrganizationID: maintainer,
		EffectiveMemberID: member, Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Hour),
		OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: member, OrganizationID: maintainer, ProjectID: project, Roles: []string{"platform_admin"}}},
	}
	httpCall := func(method, path, key string, payload []byte) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, modelRouteBase+path, bytes.NewReader(payload))
		request = request.WithContext(authidentity.WithAuthenticatedIdentity(ctx, maintainerIdentity))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", key)
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, request)
		return reply
	}
	toJSON := func(input any) []byte {
		t.Helper()
		body, err := json.Marshal(input)
		require.NoError(t, err)
		return body
	}
	register := func(key, template, label, baseURL string) credential.Metadata {
		t.Helper()
		input := map[string]string{"expectedMemberId": member, "template": template, "name": label, "apiKey": "synthetic-" + key}
		if baseURL != "" {
			input["baseUrl"] = baseURL
		}
		reply := httpCall(http.MethodPost, "/platform-channels/create", key, toJSON(input))
		require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
		var response struct{ Result credential.RegistrationResult }
		require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &response))
		observed, err := metadata.Metadata(ctx, credential.PlatformOwner, response.Result.Connection.ConnectionID)
		require.NoError(t, err)
		return observed
	}
	shared := register("shared-flare", credential.PlatformGRSaiImageTemplate, "Fixture Flare A", "")
	manualControl := register("manual-flare", credential.PlatformGRSaiImageTemplate, "Fixture Flare B", "")
	vision := register("fixture-vision", credential.BailianResponsesTemplate, "Fixture vision", "https://fixture.cn-beijing.maas.aliyuncs.com")
	now := time.Now().UTC().Truncate(time.Second)
	imagePrice := func(id, connection string) d.PublishedModelPrice {
		return d.PublishedModelPrice{
			ID: id, PlatformConnectionID: connection, Provider: "grsai", Model: aicapability.GRSaiFlareProductImageModel,
			Channel: aicapability.GRSaiPlatformImageChannel, Region: "cn", ServiceType: "image-async", Currency: "CNY",
			UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000},
			Image:     &d.OfficialImagePriceScope{Width: 1024, Height: 1024, Quality: "auto"},
			SourceURL: "https://grsai.ai/models", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
		}
	}
	_, err = prices.Publish(ctx, maintainerIdentity.UserID, "fixture-prices", d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{
		imagePrice("shared-flare-price", shared.ConnectionID),
		imagePrice("manual-flare-price", manualControl.ConnectionID),
		{ID: "fixture-vision-price", PlatformConnectionID: vision.ConnectionID, Provider: "qwen", Model: aicapability.BailianProductVisionModel,
			Channel: aicapability.BailianProductVisionChannel, Region: credential.BailianResponsesRegion, ServiceType: "standard-sync",
			Currency: "CNY", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000},
			SourceURL: "https://help.aliyun.com/zh/model-studio/qwen3-8-flash", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)},
	}})
	require.NoError(t, err)
	publishBody := func(parent, connection, price string) []byte {
		return toJSON(struct {
			ExpectedMemberID string                        `json:"expectedMemberId"`
			ExpectedRevision string                        `json:"expectedRevision"`
			Default          d.PlatformProductImageDefault `json:"default"`
		}{member, parent, d.PlatformProductImageDefault{Enabled: true, ConnectionID: connection, PriceID: price, DeadlineSeconds: 55}})
	}
	type publicationResponse struct {
		Revision string
		Result   d.PlatformProductImageDefault
	}
	readPublication := func(reply *httptest.ResponseRecorder) publicationResponse {
		t.Helper()
		require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
		var response publicationResponse
		require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &response))
		require.NotEmpty(t, response.Revision)
		return response
	}
	const manualPath = "/platform-product-image-grsai"
	const autoPath = "/platform-product-image-grsai-auto-fill"
	_ = readPublication(httpCall(http.MethodPost, "/platform-product-image-planning-default/publish", "fixture-vision-default",
		publishBody(d.NoRevision, vision.ConnectionID, "fixture-vision-price")))
	control := readPublication(httpCall(http.MethodPost, manualPath+"/publish", "fixture-manual-control",
		publishBody(d.NoRevision, manualControl.ConnectionID, "manual-flare-price")))
	require.Equal(t, manualControl.ConnectionID, control.Result.ConnectionID)
	require.Equal(t, control, readPublication(httpCall(http.MethodGet, manualPath+"/receipts/fixture-manual-control", "", nil)))

	generic := httpCall(http.MethodPost, "/platform-channels/"+shared.ConnectionID+"/publish", "fixture-generic-alias", toJSON(struct {
		qualified.PlatformPublishInput
		ExpectedMemberID string `json:"expectedMemberId"`
	}{qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: shared.ConnectionID}}, member}))
	require.Equal(t, http.StatusBadRequest, generic.Code, generic.Body.String())
	published := readPublication(httpCall(http.MethodPost, manualPath+"/publish", "fixture-shared-grsai",
		publishBody(control.Revision, shared.ConnectionID, "shared-flare-price")))
	require.Equal(t, shared.ConnectionID, published.Result.ConnectionID)
	dedicatedBody := publishBody(d.NoRevision, shared.ConnectionID, "shared-flare-price")
	require.Equal(t, http.StatusConflict, httpCall(http.MethodPost, autoPath+"/publish", "auto-disabled", dedicatedBody).Code)
	configured, err := sharedCatalog.HasDedicatedGRSaiAutoFill(ctx)
	require.NoError(t, err)
	require.False(t, configured)
	platform.PlatformGRSaiAutoFillConnection = shared.ConnectionID
	require.Equal(t, http.StatusConflict, httpCall(http.MethodPost, autoPath+"/publish", "auto-conflicts-with-existing-manual", dedicatedBody).Code)
	manual := readPublication(httpCall(http.MethodPost, manualPath+"/publish", "restore-independent-manual",
		publishBody(published.Revision, manualControl.ConnectionID, "manual-flare-price")))
	auto := readPublication(httpCall(http.MethodPost, autoPath+"/publish", "auto-initial", dedicatedBody))
	require.Equal(t, http.StatusConflict, httpCall(http.MethodPost, manualPath+"/publish", "manual-alias-conflict",
		publishBody(manual.Revision, shared.ConnectionID, "shared-flare-price")).Code)

	const enterprise = "fixture-product-org"
	imagePolicies := productImagePolicies{
		SharedCategoryReader:      &d.SharedModelService{Repository: repository, Catalog: sharedCatalog},
		ProductImageDefaultReader: platform, PlatformGRSaiProductImageReader: platform, autoFill: platform,
	}
	quotes, err := imageworker.NewImageGenerationQuoteReader(config.ImageAgentGenerationConfig{
		Enabled: true, PlatformDefaultProductImage: true, PlatformImageActualUsageDebit: true,
		UnitVersion: aicapability.AIPointMicrounitV1, MaximumMicropoints: 20_000_000,
	}, imagePolicies, grsaiProbeImageStop{})
	require.NoError(t, err)
	optionReader, ok := quotes.(imageagent.ImageGenerationOptionsReader)
	require.True(t, ok)
	productIdentity := imageagent.ExecutionIdentity{TenantID: enterprise, UserID: "fixture-editor", MemberID: "fixture-member", ScopeProtocol: imageagent.OrganizationScopeProtocol}
	productContext := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{
		TenantID: enterprise, EffectiveOrganizationID: enterprise, UserID: productIdentity.UserID, EffectiveMemberID: productIdentity.MemberID,
		TokenExpiresAt: time.Now().Add(time.Hour),
	})
	assertManualAndAutomatic := func(automatic, manualCredential credential.Metadata, expectedPublication string) imageagent.ImageRouteSelection {
		t.Helper()
		pair, err := sharedCatalog.QualifiedImagePurposePair(ctx, enterprise)
		require.NoError(t, err)
		options, err := optionReader.ReadImageGenerationOptions(productContext, productIdentity)
		require.NoError(t, err)
		require.Len(t, options, 1)
		require.NotNil(t, options[0].Route)
		manualQuote, err := quotes.ReadImageGenerationQuote(productContext, productIdentity, options[0].Route)
		require.NoError(t, err)
		require.Equal(t, expectedPublication, pair.SingleFill.Reference.Version)
		require.Equal(t, d.PlatformGRSaiAutoFillBinding, pair.SingleFill.Reference.ID)
		require.Equal(t, d.PlatformGRSaiProductImageBinding, options[0].Route.BindingID)
		require.Equal(t, automatic.ConnectionID, pair.SingleFill.Image.ConnectionID)
		require.Equal(t, manualCredential.ConnectionID, manualQuote.ConnectionID)
		require.Equal(t, automatic.Reference, pair.SingleFill.Image.CredentialReference)
		require.Equal(t, manualCredential.Reference, manualQuote.CredentialReference)
		autoRoute := imageagent.ImageRouteSelection{BindingID: pair.SingleFill.Reference.ID, RevisionID: pair.SingleFill.ProfileVersion}
		autoQuote, err := quotes.ReadImageGenerationQuote(productContext, productIdentity, &autoRoute)
		require.NoError(t, err)
		require.Equal(t, automatic.Reference, autoQuote.CredentialReference)
		return autoRoute
	}
	originalAuto := assertManualAndAutomatic(shared, manualControl, auto.Revision)

	lockTx := db.Begin()
	require.NoError(t, lockTx.Error)
	t.Cleanup(func() { _ = lockTx.Rollback().Error })
	lockingWriter, err := routestore.New(lockTx)
	require.NoError(t, err)
	require.NoError(t, lockingWriter.LockPlatformSelection(ctx, shared.ConnectionID))
	var blocker int
	require.NoError(t, lockTx.Raw("SELECT pg_backend_pid()").Scan(&blocker).Error)
	rotateBody := func(revision int64, fixtureKey string) []byte {
		return toJSON(credential.ManagementInput{ExpectedMemberID: member, Action: "set-key", ExpectedRevision: revision, APIKey: fixtureKey})
	}
	rotatePath := func(connection string) string { return "/platform-channels/" + connection + "/credentials" }
	rotateSharedPayload := rotateBody(shared.Revision, "synthetic-new-shared")
	republishPayload := publishBody(auto.Revision, shared.ConnectionID, "shared-flare-price")
	rotation, republish := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rotation <- httpCall(http.MethodPost, rotatePath(shared.ConnectionID), "fixture-rotate-shared", rotateSharedPayload)
	}()
	assertWaiting := func(want int) {
		t.Helper()
		require.Eventually(t, func() bool {
			var waiting int
			return db.Raw("SELECT count(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid)) AND wait_event_type='Lock' AND wait_event='advisory'", blocker).Scan(&waiting).Error == nil && waiting == want
		}, 2*time.Second, 20*time.Millisecond)
	}
	assertWaiting(1)
	go func() {
		republish <- httpCall(http.MethodPost, autoPath+"/publish", "fixture-republish-auto", republishPayload)
	}()
	assertWaiting(2)
	otherRotation := httpCall(http.MethodPost, rotatePath(manualControl.ConnectionID), "fixture-rotate-manual-control",
		rotateBody(manualControl.Revision, "synthetic-new-manual"))
	require.Equal(t, http.StatusOK, otherRotation.Code, otherRotation.Body.String())
	assertWaiting(2)
	require.NoError(t, lockTx.Commit().Error)
	rotatedHTTP := <-rotation
	require.Equal(t, http.StatusOK, rotatedHTTP.Code, rotatedHTTP.Body.String())
	republished := readPublication(<-republish)
	require.NotEqual(t, auto.Revision, republished.Revision)
	rotated, err := metadata.Metadata(ctx, credential.PlatformOwner, shared.ConnectionID)
	require.NoError(t, err)
	require.Equal(t, shared.ConnectionID, rotated.ConnectionID)
	require.Equal(t, shared.Revision+1, rotated.Revision)
	require.NotEqual(t, shared.Reference, rotated.Reference)
	manualRotated, err := metadata.Metadata(ctx, credential.PlatformOwner, manualControl.ConnectionID)
	require.NoError(t, err)
	assertManualAndAutomatic(rotated, manualRotated, republished.Revision)
	_, err = quotes.ReadImageGenerationQuote(productContext, productIdentity, &originalAuto)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Equal(t, auto, readPublication(httpCall(http.MethodGet, autoPath+"/receipts/auto-initial", "", nil)))
	require.Equal(t, published, readPublication(httpCall(http.MethodGet, manualPath+"/receipts/fixture-shared-grsai", "", nil)))
	t.Log("Normal publish and credential rotation both waited on the same connection lock. Rotation of a separate manual connection succeeded while that lock was held.")

	withdrawn := readPublication(httpCall(http.MethodPost, autoPath+"/publish", "withdraw-auto", toJSON(map[string]any{
		"expectedMemberId": member, "expectedRevision": republished.Revision, "default": map[string]bool{"enabled": false},
	})))
	require.False(t, withdrawn.Result.Enabled)
	require.Equal(t, shared.ConnectionID, withdrawn.Result.ConnectionID)
	require.Equal(t, withdrawn, readPublication(httpCall(http.MethodGet, autoPath+"/receipts/withdraw-auto", "", nil)))
	_, err = sharedCatalog.QualifiedImagePurposePair(ctx, enterprise)
	require.ErrorIs(t, err, d.ErrNotFound)
	require.Equal(t, http.StatusConflict, httpCall(http.MethodPost, manualPath+"/publish", "withdrawn-auto-stays-protected",
		publishBody(manual.Revision, shared.ConnectionID, "shared-flare-price")).Code)
	require.Equal(t, manual, readPublication(httpCall(http.MethodGet, manualPath, "", nil)))

	t.Run("withdrawn connection stays protected without runtime composition", func(t *testing.T) {
		platform.PlatformGRSaiAutoFillConnection = ""
		configured, err := sharedCatalog.HasDedicatedGRSaiAutoFill(ctx)
		require.NoError(t, err)
		require.True(t, configured)
		require.Equal(t, http.StatusConflict, httpCall(http.MethodPost, manualPath+"/publish", "missing-runtime-anchor",
			publishBody(manual.Revision, shared.ConnectionID, "shared-flare-price")).Code)
		require.Equal(t, manual, readPublication(httpCall(http.MethodGet, manualPath, "", nil)))
		_, err = sharedCatalog.QualifiedImagePurposePair(ctx, enterprise)
		require.ErrorIs(t, err, d.ErrNeedsConfiguration)
		options, err := optionReader.ReadImageGenerationOptions(productContext, productIdentity)
		require.NoError(t, err)
		require.Len(t, options, 1)
		quote, err := quotes.ReadImageGenerationQuote(productContext, productIdentity, options[0].Route)
		require.NoError(t, err)
		require.Equal(t, manualControl.ConnectionID, quote.ConnectionID)
	})
}
