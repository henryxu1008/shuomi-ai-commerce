package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	zitadelruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type imagePurposeLiveResolver struct {
	revoked bool
}

func (r *imagePurposeLiveResolver) Resolve(_ context.Context, policy httproute.OrganizationAccessPolicy, input workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	if r.revoked || policy != httproute.OrganizationAccessPolicyLiveWrite || input.BearerToken != "synthetic-p1-a1-grant" ||
		input.RequestedOrganizationID != input.Identity.EffectiveOrganizationID {
		return authidentity.AuthenticatedIdentity{}, workbenchcontext.ErrOrganizationAccessRevoked
	}
	return input.Identity, nil
}

type httpImagePurposeCatalog struct {
	httpSharedCatalogFixture
	visionPublication string
}

func (httpImagePurposeCatalog) ImagePurposeChoiceEnabled() bool { return true }

func (f *httpImagePurposeCatalog) QualifiedImagePurposePair(_ context.Context, org string) (d.ImagePurposePair, error) {
	if org != "org-a" && org != "org-b" {
		return d.ImagePurposePair{}, d.ErrNeedsConfiguration
	}
	return d.ImagePurposePair{
		Planning: d.ModelQualification{OrganizationID: org, Ready: true, Model: "vision-fixture", ProfileVersion: "vision-qualified",
			Reference: d.ModelBindingReference{ID: d.PlatformProductImagePlanningDefaultBinding, Version: f.visionPublication},
			Text:      &aicapability.ModelProfile{ConnectionID: aicapability.ScopedCommandID("uc-", "purpose-test", "platform", "actor", "vision")}},
		SingleFill: d.ModelQualification{OrganizationID: org, Ready: true, Model: "fill-fixture", ProfileVersion: "fill-qualified",
			Reference: d.ModelBindingReference{ID: d.PlatformGRSaiProductImageBinding, Version: "fill-v1"},
			Image:     &d.ImageProfile{ConnectionID: aicapability.ScopedCommandID("uc-", "purpose-test", "platform", "actor", "fill")}},
	}, nil
}

func (f *httpImagePurposeCatalog) ModelOperations(string) []aicapability.Operation {
	return []aicapability.Operation{aicapability.OperationProductContentDecision}
}
func (f *httpImagePurposeCatalog) QualifyModel(ctx context.Context, org string, cat d.ModelCategory, ref d.ModelBindingReference) (d.ModelQualification, error) {
	q, err := f.httpSharedCatalogFixture.QualifyModel(ctx, org, cat, ref)
	if q.Text != nil {
		q.TextProfiles = map[string]aicapability.ModelProfile{string(aicapability.OperationProductContentDecision): *q.Text}
		q.ChannelName = "Synthetic"
	}
	return q, err
}
func setupPurposeHTTP(t *testing.T) (func(string, string, string, string, string) *httptest.ResponseRecorder, *imagePurposeLiveResolver, *httpImagePurposeCatalog, *d.SharedModelService) {
	t.Helper()
	dsn := os.Getenv("ISSUE830_TEST_DSN")
	if dsn == "" {
		t.Skip("requires task-owned isolated PostgreSQL")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	name := "route_purpose_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, root.Exec("CREATE DATABASE "+name).Error)
	t.Cleanup(func() {
		require.NoError(t, root.Exec("DROP DATABASE "+name+" WITH (FORCE)").Error)
		conn, err := root.DB()
		require.NoError(t, err)
		require.NoError(t, conn.Close())
	})
	u.Path = "/" + name
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, installHTTPChannelFixture(db))
	require.NoError(t, store.InstallSchema(t.Context(), db))
	repo, err := store.New(db)
	require.NoError(t, err)

	catalog := &httpImagePurposeCatalog{visionPublication: "vision-v1"}
	catalog.selection.Text = d.ModelBindingReference{ID: "mini", Version: "binding-v1"}
	shared := &d.SharedModelService{Repository: repo, Catalog: catalog}
	live := &imagePurposeLiveResolver{}
	return newPurposeHTTPClient(t, shared, live), live, catalog, shared
}

func newPurposeHTTPClient(t *testing.T, shared *d.SharedModelService, live *imagePurposeLiveResolver) func(string, string, string, string, string) *httptest.ResponseRecorder {
	t.Helper()
	a, err := authz.NewListingKitAuthorizer([]string{"maintainer"}, nil)
	require.NoError(t, err)
	module := modelRoutePricingModule{authorizer: a, organizationResolver: live, services: ModelRoutePricingDependencies{Shared: shared}}
	router := gin.New()
	for _, desc := range module.routes() {
		router.Handle(desc.Method, desc.Path, desc.Handler)
	}
	return func(method, path, org, key, body string) *httptest.ResponseRecorder {
		id := authidentity.AuthenticatedIdentity{UserID: "maintainer", TenantID: org, EffectiveOrganizationID: org, EffectiveMemberID: "member-a", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
		r := httptest.NewRequest(method, modelRouteBase+path, strings.NewReader(body))
		r = r.WithContext(zitadelruntime.WithBearerToken(authidentity.WithAuthenticatedIdentity(r.Context(), id), "synthetic-p1-a1-grant"))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
}

func TestModelPurposeHTTP(t *testing.T) {
	request, live, _, shared := setupPurposeHTTP(t)
	const base = "/enterprise/model-purposes"
	get := func(path string) *httptest.ResponseRecorder { return request("GET", path, "org-a", "", "") }
	require.Equal(t, 404, get(base+"/options/product.content.decision").Code)
	require.Equal(t, 400, get(base+"?org=org-b").Code)
	var opened struct{ View d.ModelPurposeView }
	read := get(base)
	require.Equal(t, 200, read.Code, read.Body.String())
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &opened))
	require.Len(t, opened.View.Rows, 5)
	require.Empty(t, opened.View.Options)
	require.Equal(t, 404, get(base+"/options/"+aicapability.ContentCombined).Code)
	options := get(base + "/options/product.content.default")
	require.Equal(t, 200, options.Code, options.Body.String())
	require.NoError(t, json.Unmarshal(options.Body.Bytes(), &opened))
	require.Len(t, opened.View.Rows, 1)
	require.Len(t, opened.View.Options, 1)
	opt := opened.View.Options[0]
	body := func(in d.ModelPurposeInput) string {
		b, err := json.Marshal(struct {
			d.ModelPurposeInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{in, "member-a"})
		require.NoError(t, err)
		return string(b)
	}
	pin := body(d.ModelPurposeInput{ExpectedRevision: opened.View.Revision, Purpose: "product.content.default", Reference: &opt.Reference, Quote: opt.Quote})
	post := func(key, b string) *httptest.ResponseRecorder {
		return request("POST", base+"/select", "org-a", key, b)
	}
	require.Equal(t, 409, request("POST", base+"/select", "org-b", "copied", pin).Code)
	require.Equal(t, 409, post("member", strings.Replace(pin, "member-a", "old-member", 1)).Code)
	live.revoked = true
	require.Equal(t, 403, post("revoked", pin).Code)
	live.revoked = false
	saved := post("pin", pin)
	require.Equal(t, 200, saved.Code, saved.Body.String())
	require.JSONEq(t, saved.Body.String(), post("pin", pin).Body.String())
	require.Equal(t, 409, post("stale", pin).Code)
	require.JSONEq(t, saved.Body.String(), get(base+"/receipts/pin").Body.String())
	require.Equal(t, 404, request("GET", base+"/receipts/pin", "org-b", "", "").Code)
	for _, family := range []string{"/enterprise", "/enterprise/image-purpose-choices", "/enterprise/text-choice"} {
		require.Equal(t, 404, get(family+"/receipts/pin").Code, family)
	}
	q, _, err := shared.ReadModelPurpose(t.Context(), "org-a", aicapability.OperationProductContentDecision, aicapability.ContentCombined)
	require.NoError(t, err)
	require.Equal(t, opt.Reference, q.Reference)
	q, _, err = shared.ReadModelPurpose(t.Context(), "org-a", aicapability.OperationProductContentDecision, aicapability.ContentTitle)
	require.NoError(t, err)
	require.Equal(t, opt.Reference, q.Reference)
	var receipt struct{ Revision string }
	require.NoError(t, json.Unmarshal(saved.Body.Bytes(), &receipt))
	clear := body(d.ModelPurposeInput{Purpose: "product.content.default", Clear: true, ExpectedRevision: receipt.Revision})
	require.Equal(t, 409, post("pin", clear).Code)
	restored := post("clear", clear)
	require.Equal(t, 200, restored.Code, restored.Body.String())
	require.Contains(t, restored.Body.String(), `"reference":null`)
	require.JSONEq(t, saved.Body.String(), get(base+"/receipts/pin").Body.String())
	_, _, err = shared.ReadModelPurpose(t.Context(), "org-a", aicapability.OperationProductContentDecision, aicapability.ContentTitle)
	require.ErrorIs(t, err, d.ErrNotFound, "no enterprise default remains after clearing the agent")
	_, _, err = shared.ReadModelPurpose(t.Context(), "org-a", aicapability.OperationProductContentDecision, aicapability.ContentCombined)
	require.ErrorIs(t, err, d.ErrNotFound)
}

func TestImagePurposeReceiptsPreserveFullSelection(t *testing.T) {
	request, _, catalog, shared := setupPurposeHTTP(t)
	catalog.selection = d.SharedModelSelection{SchemaVersion: 1, UnitVersion: aicapability.AIPointMicrounitV1, DefaultChannel: "synthetic-channel",
		Text: d.ModelBindingReference{ID: "mini", Version: "binding-v1"}, Image: d.ModelBindingReference{ID: "image", Version: "binding-v1"}, Multimodal: d.ModelBindingReference{ID: "vision", Version: "binding-v1"}}
	prior, err := shared.Publish(t.Context(), "org-a", "maintainer", "initial", d.SharedModelInput{ExpectedRevision: d.NoRevision, Selection: catalog.selection})
	require.NoError(t, err)
	const base = "/enterprise/image-purpose-choices"
	var opened struct{ View d.ImagePurposeChoiceView }
	require.NoError(t, json.Unmarshal(request("GET", base, "org-a", "", "").Body.Bytes(), &opened))
	row := opened.View.Choices[0]
	raw, err := json.Marshal(map[string]any{"purpose": row.Purpose, "expectedRevision": prior.ID, "reference": row.Option.Reference, "qualification": row.Qualification, "expectedMemberId": "member-a"})
	require.NoError(t, err)
	saved := request("POST", base+"/select", "org-a", "vision", string(raw))
	require.Equal(t, 200, saved.Code, saved.Body.String())
	require.JSONEq(t, saved.Body.String(), request("GET", base+"/receipts/vision", "org-a", "", "").Body.String())
	require.Equal(t, 404, request("GET", "/enterprise/model-purposes/receipts/vision", "org-a", "", "").Code)
	current, _, err := shared.Current(t.Context(), "org-a")
	require.NoError(t, err)
	require.Equal(t, 1, current.Payload.SharedModels.SchemaVersion)
	require.Contains(t, current.Payload.SharedModels.ImagePurposes, row.Purpose)
}

func TestImagePurposeHTTPUsesOriginalCASAndScopedReceipts(t *testing.T) {
	request, live, catalog, shared := setupPurposeHTTP(t)
	repo := shared.Repository
	var err error
	const base = "/enterprise/image-purpose-choices"
	read := request(http.MethodGet, base, "org-a", "", "")
	require.Equal(t, 200, read.Code, read.Body.String())
	var opened struct{ View d.ImagePurposeChoiceView }
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &opened))
	require.Equal(t, d.NoRevision, opened.View.Revision)
	require.Len(t, opened.View.Choices, 2)
	inputFor := func(row d.ImagePurposeChoice, expected string) string {
		require.NotNil(t, row.Option)
		raw, err := json.Marshal(struct {
			d.ImagePurposeChoiceInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{d.ImagePurposeChoiceInput{Purpose: row.Purpose, ExpectedRevision: expected, Reference: &row.Option.Reference, Qualification: row.Qualification}, "member-a"})
		require.NoError(t, err)
		return string(raw)
	}
	vision := inputFor(opened.View.Choices[0], opened.View.Revision)
	fill := inputFor(opened.View.Choices[1], opened.View.Revision)
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-b", "copied-qualification", vision).Code)
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-without-access", "ineligible-org", vision).Code)
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-a", "member-changed", strings.Replace(vision, "member-a", "old-member", 1)).Code)
	// The handler already received an authenticated grant, but a live re-read
	// at write admission discovers that it was revoked before storage.
	live.revoked = true
	require.Equal(t, 403, request(http.MethodPost, base+"/select", "org-a", "revoked-before-write", vision).Code)
	_, err = repo.Current(t.Context(), d.Scope{OrganizationID: "org-a", Capability: d.SharedModelCapability})
	require.ErrorIs(t, err, d.ErrNotFound)
	live.revoked = false
	first := request(http.MethodPost, base+"/select", "org-a", "choose-vision", vision)
	require.Equal(t, 200, first.Code, first.Body.String())
	replay := request(http.MethodPost, base+"/select", "org-a", "choose-vision", vision)
	require.Equal(t, 200, replay.Code, replay.Body.String())
	require.JSONEq(t, first.Body.String(), replay.Body.String())
	require.JSONEq(t, first.Body.String(), request(http.MethodGet, base+"/receipts/choose-vision", "org-a", "", "").Body.String())
	require.Equal(t, 404, request(http.MethodGet, base+"/receipts/choose-vision", "org-b", "", "").Code)
	require.Equal(t, 404, request(http.MethodGet, "/enterprise/text-choice/receipts/choose-vision", "org-a", "", "").Code)
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-a", "choose-vision", fill).Code)
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-a", "choose-fill-stale", fill).Code)

	opened.View = d.ImagePurposeChoiceView{}
	require.NoError(t, json.Unmarshal(request(http.MethodGet, base, "org-a", "", "").Body.Bytes(), &opened))
	fill = inputFor(opened.View.Choices[1], opened.View.Revision)
	second := request(http.MethodPost, base+"/select", "org-a", "choose-fill", fill)
	require.Equal(t, 200, second.Code, second.Body.String())
	opened.View = d.ImagePurposeChoiceView{}
	require.NoError(t, json.Unmarshal(request(http.MethodGet, base, "org-a", "", "").Body.Bytes(), &opened))
	require.NotNil(t, opened.View.Choices[0].Selected)
	require.NotNil(t, opened.View.Choices[1].Selected)

	// Both tenants are eligible for the same current publication. Only A
	// explicitly selected it. A replacement invalidates A's selected binding
	// without pinning B or leaking A's saved choice into B's view.
	for _, org := range []string{"org-a", "org-b"} {
		pair, err := shared.ResolveImagePurposePair(t.Context(), org)
		require.NoError(t, err)
		require.Equal(t, org, pair.Planning.OrganizationID)
		require.Equal(t, "vision-v1", pair.Planning.Reference.Version)
	}
	catalog.visionPublication = "vision-v2"
	_, err = shared.ResolveImagePurposePair(t.Context(), "org-a")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	defaultPair, err := shared.ResolveImagePurposePair(t.Context(), "org-b")
	require.NoError(t, err)
	require.Equal(t, "org-b", defaultPair.Planning.OrganizationID)
	require.Equal(t, "vision-v2", defaultPair.Planning.Reference.Version)
	other := request(http.MethodGet, base, "org-b", "", "")
	require.Equal(t, 200, other.Code, other.Body.String())
	var defaults struct{ View d.ImagePurposeChoiceView }
	require.NoError(t, json.Unmarshal(other.Body.Bytes(), &defaults))
	require.Equal(t, d.NoRevision, defaults.View.Revision)
	require.Len(t, defaults.View.Choices, 2)
	require.Nil(t, defaults.View.Choices[0].Selected)
	require.Nil(t, defaults.View.Choices[1].Selected)
	require.Equal(t, "vision-v2", defaults.View.Choices[0].Option.Reference.Version)

	clear := `{"purpose":"product.image.planning","expectedRevision":"` + opened.View.Revision + `","expectedMemberId":"member-a"`
	require.Equal(t, 400, request(http.MethodPost, base+"/select", "org-a", "implicit-clear", clear+"}").Code)
	live.revoked = true
	require.Equal(t, 403, request(http.MethodPost, base+"/select", "org-a", "revoked-clear", clear+`,"clear":true,"reference":null}`).Code)
	prior, err := repo.Current(t.Context(), d.Scope{OrganizationID: "org-a", Capability: d.SharedModelCapability})
	require.NoError(t, err)
	require.Equal(t, opened.View.Revision, prior.ID)
	live.revoked = false
	cleared := request(http.MethodPost, base+"/select", "org-a", "clear-vision", clear+`,"clear":true,"reference":null}`)
	require.Equal(t, 200, cleared.Code, cleared.Body.String())
	require.Contains(t, cleared.Body.String(), `"reference":null`)
	opened.View = d.ImagePurposeChoiceView{}
	require.NoError(t, json.Unmarshal(request(http.MethodGet, base, "org-a", "", "").Body.Bytes(), &opened))
	require.Nil(t, opened.View.Choices[0].Selected)
	require.NotNil(t, opened.View.Choices[1].Selected)
	clearedPair, err := shared.ResolveImagePurposePair(t.Context(), "org-a")
	require.NoError(t, err)
	require.Equal(t, "vision-v2", clearedPair.Planning.Reference.Version)
	require.Equal(t, "fill-v1", clearedPair.SingleFill.Reference.Version)
}

type imagePurposeQueueFixture struct{ productImagePlanningQueue }

type imagePurposeConsumerFixture struct {
	*d.SharedModelService
	authorize func(string, d.ModelBindingReference, d.ModelBindingReference) error
}

func (f imagePurposeConsumerFixture) AuthorizeCurrentImagePurposePair(_ context.Context, org string, planning, fill d.ModelBindingReference) error {
	return f.authorize(org, planning, fill)
}

func TestImagePurposeAccessAssemblyKeepsUnreadyConsumerClosed(t *testing.T) {
	catalog := &qualified.SharedCatalog{Platform: &qualified.PlatformChannels{}}
	service := &d.SharedModelService{Catalog: catalog}
	module := &modelRoutePricingModule{
		services:             ModelRoutePricingDependencies{Shared: service},
		organizationResolver: &imagePurposeLiveResolver{},
	}
	app := &fullImageApplication{
		service:                  &imageagent.Service{},
		delivery:                 &asset.ImageDeliveryService{BatchEnabled: true},
		deliveryTaskStartEnabled: true,
		platformDefaultEnabled:   true,
		imageTasks: &aiWorkbenchApplication{
			agent: &productAgentApplication{points: &orgresourceadapter.GormModelInvocationRepository{}},
			plan:  &workbenchPlanner{},
		},
	}
	app.autonomous = &autonomousImageRuntime{
		app:                     app,
		authorizeDirectPlanning: func(context.Context, aicapability.InvocationRecord) error { return nil },
		authorizePlanningWorker: func(context.Context, collection.Scope) error { return nil },
		planningWorkerQueue:     &imagePurposeQueueFixture{},
	}
	vision := d.ModelBindingReference{ID: d.PlatformProductImagePlanningDefaultBinding, Version: "vision-v1"}
	fill := d.ModelBindingReference{ID: d.PlatformGRSaiProductImageBinding, Version: "fill-v1"}
	consumer := imagePurposeConsumerFixture{SharedModelService: service,
		authorize: func(org string, actualVision, actualFill d.ModelBindingReference) error {
			if org == "org-a" && actualVision == vision && actualFill == fill {
				return nil
			}
			return d.ErrNeedsConfiguration
		},
	}

	require.NoError(t, module.attachImagePurposeAccess(app, service))
	require.Same(t, service, module.services.Shared)
	require.False(t, catalog.ImagePurposeChoiceEnabled())
	require.Same(t, service, app.autonomous.imagePurposes)
	require.False(t, app.autonomous.imagePurposeConsumer)

	app.deliveryTaskStartEnabled = false
	require.ErrorIs(t, module.attachImagePurposeAccess(app, consumer), aiworkbench.ErrUnavailable)
	require.Same(t, service, module.services.Shared)
	app.deliveryTaskStartEnabled = true

	queue := app.autonomous.planningWorkerQueue
	app.autonomous.planningWorkerQueue = nil
	require.ErrorIs(t, module.attachImagePurposeAccess(app, consumer), aiworkbench.ErrUnavailable)
	require.Same(t, service, module.services.Shared)
	app.autonomous.planningWorkerQueue = queue

	require.ErrorIs(t, module.attachImagePurposeAccess(app, consumer), aiworkbench.ErrUnavailable)
	require.Same(t, service, app.autonomous.imagePurposes)
	require.False(t, app.autonomous.imagePurposeConsumer)
	app.autonomous.sharedImagePlanningPolicy = func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
		return aicapability.SharedPlatformSendPolicy{}, nil
	}
	require.NoError(t, module.attachImagePurposeAccess(app, consumer))
	require.NotSame(t, service, module.services.Shared)
	require.Same(t, module.services.Shared, app.autonomous.imagePurposes)
	require.True(t, app.autonomous.imagePurposeConsumer)
	configured := module.services.Shared.Catalog.(*qualified.SharedCatalog)
	require.True(t, configured.ImagePurposeChoiceEnabled())
	require.False(t, catalog.ImagePurposeChoiceEnabled())
	require.NoError(t, configured.ImagePurposeAccess(t.Context(), "org-a", vision, fill))
	require.ErrorIs(t, configured.ImagePurposeAccess(t.Context(), "org-b", vision, fill), d.ErrNeedsConfiguration)
	stale := d.ModelBindingReference{ID: vision.ID, Version: "vision-old"}
	require.ErrorIs(t, configured.ImagePurposeAccess(t.Context(), "org-a", stale, fill), d.ErrNeedsConfiguration)
}
