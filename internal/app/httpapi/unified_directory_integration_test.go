//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUnifiedDirectoryPlatformHTTP(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member, user = "fixture-maintainer-org", "fixture-maintainer-project", "fixture-maintainer-member", "fixture-maintainer-user"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	ledger := fixturePlatformTestLedger(t, &f)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		_, err := channelstore.EnableProviderPresetRegistration(ctx, tx)
		return err
	}))
	const template = "anthropic-official-messages-v1"
	active, err := f.management.WithPresetRegistrationScopes(true, []cred.PresetRegistrationScope{{OrganizationID: cred.PlatformOwner, Template: template}})
	require.NoError(t, err)
	f.platform.Management = active
	add := func(label string) cred.ManagedConnection {
		acc, e := active.CreateRegistration(ctx, cred.PlatformOwner, user, uuid.NewString(), cred.RegistrationInput{Name: label, Template: template, APIKey: "synthetic-private-marker"})
		require.NoError(t, e)
		return acc.Connection
	}
	one, two := add("First"), add("Second")
	const anchor = "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1"
	f.platform.FixedMiniPurposes = &qualified.FixedMiniPurposes{ConnectionID: anchor, OrganizationID: "org-a", CredentialRevision: 1, PriceID: "price"}
	now := time.Now().UTC()
	deployment := qualified.TextTestConfig{Version: "test-prices-1", From: now.Add(-time.Minute), Until: now.Add(time.Hour), Source: "official-public-v1", EnterpriseRates: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, UnifiedText: true, Accounts: []qualified.TextTestAccount{{ConnectionID: anchor, Provider: "openai", CredentialRevision: 1}}}
	deployment.Operator = qualified.PlatformOpenAITextProbeOperator{Organization: org, Project: project, Member: member, Actor: user}
	var calls, public int
	transport := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "https://api.anthropic.com/v1/models?limit=100", r.URL.String())
		require.Equal(t, "synthetic-private-marker", r.Header.Get("x-api-key"))
		require.Empty(t, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":[{"type":"model","id":"future-example"}],"has_more":false}`))}, nil
	})
	docs := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
		public++
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, providerpreset.OfficialTextPriceURL("anthropic"), r.URL.String())
		require.Empty(t, r.Header.Get("x-api-key"))
		require.Empty(t, r.Header.Get("Authorization"))
		return nil, context.DeadlineExceeded
	})
	f.platform.TextTests, err = qualified.NewTextTests(deployment, ledger, f.channels, transport, docs)
	require.NoError(t, err)
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	loader := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	m := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(loader, project, "v1", nil), services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	viewer := authidentity.AuthenticatedIdentity{UserID: user, TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: now.Add(time.Hour)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
			c.AbortWithStatus(401)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
	})
	for _, r := range m.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}

	hit := func(method, path, key string, body any, code int) string {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, modelRouteBase+path, bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Expected-Member-ID", member)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.NotContains(t, rr.Body.String(), "synthetic-private-marker")
		require.Equal(t, code, rr.Code, rr.Body.String())
		return rr.Body.String()
	}
	path := "/platform-channels/" + one.ConnectionID
	read := map[string]string{"expectedMemberId": member, "expectedRevision": strconv.FormatInt(one.Revision, 10)}
	publish := func(c cred.ManagedConnection, model string, key string, code int) string {
		input := struct {
			qualified.PlatformPublishInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{ExpectedMemberID: member, PlatformPublishInput: qualified.PlatformPublishInput{
			RegisteredText: true, ModelAction: "register", CapabilityProfile: providerpreset.PresetTextPolicy, ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: c.Revision,
			Channel: d.PlatformChannel{ConnectionID: c.ConnectionID}, TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}},
		}}
		return hit("POST", "/platform-channels/"+c.ConnectionID+"/publish", key, input, code)
	}
	require.Contains(t, hit("GET", "/platform-channels", "", nil, 200), `"textProvider"`)
	publish(one, "future-example", uuid.NewString(), 409)
	require.Zero(t, calls)
	loader.grants = nil
	hit("POST", path+"/text-directory", "", read, 403)
	require.Zero(t, calls)
	loader.grants = []authidentity.OrganizationGrant{grant}
	result := hit("POST", path+"/text-directory", "", read, 200)
	require.Contains(t, result, `"model":"future-example"`)
	require.NotContains(t, result, `"rate":`)
	require.Equal(t, 1, calls)
	require.Equal(t, 1, public)
	publish(two, "future-example", uuid.NewString(), 409)
	publish(one, "invented", uuid.NewString(), 409)
	key := uuid.NewString()
	saved := publish(one, "future-example", key, 200)
	require.JSONEq(t, saved, publish(one, "future-example", key, 200))
	require.Contains(t, hit("GET", "/platform-channels", "", nil, 200), "future-example")
	require.Equal(t, 1, calls)
	_, err = active.Publish(ctx, cred.PlatformOwner, user, one.ConnectionID, uuid.NewString(), cred.ManagementInput{Action: "set-key", ExpectedRevision: one.Revision, APIKey: "second-synthetic-key"})
	require.NoError(t, err)
	hit("POST", path+"/text-directory", "", read, 409)
	require.Equal(t, 1, calls)
}
