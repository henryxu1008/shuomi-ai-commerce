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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type httpImagePurposeCatalog struct {
	httpSharedCatalogFixture
}

func (httpImagePurposeCatalog) ImagePurposeChoiceEnabled() bool { return true }

func (httpImagePurposeCatalog) QualifiedImagePurposePair(_ context.Context, org string) (d.ImagePurposePair, error) {
	if org != "org-a" {
		return d.ImagePurposePair{}, d.ErrNeedsConfiguration
	}
	return d.ImagePurposePair{
		Planning: d.ModelQualification{OrganizationID: org, Ready: true, Model: "vision-fixture", ProfileVersion: "vision-qualified",
			Reference: d.ModelBindingReference{ID: d.PlatformProductImagePlanningDefaultBinding, Version: "vision-v1"},
			Text:      &aicapability.ModelProfile{ConnectionID: aicapability.ScopedCommandID("uc-", "purpose-test", "platform", "actor", "vision")}},
		SingleFill: d.ModelQualification{OrganizationID: org, Ready: true, Model: "fill-fixture", ProfileVersion: "fill-qualified",
			Reference: d.ModelBindingReference{ID: d.PlatformGRSaiProductImageBinding, Version: "fill-v1"},
			Image:     &d.ImageProfile{ConnectionID: aicapability.ScopedCommandID("uc-", "purpose-test", "platform", "actor", "fill")}},
	}, nil
}

func TestImagePurposeHTTPUsesOriginalCASAndScopedReceipts(t *testing.T) {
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

	a, err := authz.NewListingKitAuthorizer([]string{"maintainer"}, nil)
	require.NoError(t, err)
	module := modelRoutePricingModule{authorizer: a, services: ModelRoutePricingDependencies{
		Shared: &d.SharedModelService{Repository: repo, Catalog: httpImagePurposeCatalog{}},
	}}
	router := gin.New()
	for _, desc := range module.selectionRoutes() {
		router.Handle(desc.Method, desc.Path, desc.Handler)
	}
	request := func(method, path, org, key, body string) *httptest.ResponseRecorder {
		id := authidentity.AuthenticatedIdentity{UserID: "maintainer", TenantID: org, EffectiveOrganizationID: org, EffectiveMemberID: "member-a", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
		r := httptest.NewRequest(method, modelRouteBase+path, strings.NewReader(body))
		r = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), id))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}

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
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-b", "tenant-b", vision).Code)
	require.Equal(t, 409, request(http.MethodPost, base+"/select", "org-a", "member-changed", strings.Replace(vision, "member-a", "old-member", 1)).Code)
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
	clear := `{"purpose":"product.image.planning","expectedRevision":"` + opened.View.Revision + `","expectedMemberId":"member-a"`
	require.Equal(t, 400, request(http.MethodPost, base+"/select", "org-a", "implicit-clear", clear+"}").Code)
	cleared := request(http.MethodPost, base+"/select", "org-a", "clear-vision", clear+`,"clear":true,"reference":null}`)
	require.Equal(t, 200, cleared.Code, cleared.Body.String())
	require.Contains(t, cleared.Body.String(), `"reference":null`)
	opened.View = d.ImagePurposeChoiceView{}
	require.NoError(t, json.Unmarshal(request(http.MethodGet, base, "org-a", "", "").Body.Bytes(), &opened))
	require.Nil(t, opened.View.Choices[0].Selected)
	require.NotNil(t, opened.View.Choices[1].Selected)
}
