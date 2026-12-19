package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	tcpg "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestProviderPresetRoutesStoreOnlyInIsolatedPostgres(t *testing.T) {
	if os.Getenv("SHUOMI_PROVIDER_PRESETS_TEST_POSTGRES") != "1" {
		t.Skip("requires task-owned Postgres testcontainer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pg, err := tcpg.Run(ctx, "postgres:17-alpine", tcpg.WithDatabase("provider_presets_fixture"), tcpg.WithUsername("installer"), tcpg.WithPassword("synthetic-installer"), tcpg.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	open := func(role, password string) *gorm.DB {
		copy := *u
		copy.User = url.UserPassword(role, password)
		db, err := gorm.Open(postgres.Open(copy.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		sql, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, sql.Close()) })
		return db
	}
	install := open("installer", "synthetic-installer")
	require.NoError(t, install.Exec(`
  CREATE ROLE product_agent_owner LOGIN PASSWORD 'synthetic-owner' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
  CREATE ROLE title_credential_writer LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-writer';
  CREATE ROLE product_agent_runtime LOGIN PASSWORD 'synthetic-reader';
  CREATE ROLE model_route_config_writer LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-route-writer';
  CREATE ROLE ai_channel_secret_reader LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-unused';
  ALTER DATABASE provider_presets_fixture OWNER TO product_agent_owner;
  REVOKE ALL ON DATABASE provider_presets_fixture FROM PUBLIC;
  REVOKE ALL ON SCHEMA public FROM PUBLIC;
  GRANT CONNECT ON DATABASE provider_presets_fixture TO title_credential_writer,product_agent_runtime,model_route_config_writer;
  GRANT USAGE ON SCHEMA public TO title_credential_writer,product_agent_runtime,model_route_config_writer;
 `).Error)
	owner := open("product_agent_owner", "synthetic-owner")
	require.NoError(t, channelstore.InstallSchema(ctx, owner))
	require.NoError(t, routestore.InstallSchema(ctx, owner))
	require.NoError(t, owner.Exec(`
  GRANT SELECT ON public.ai_channel_credential_bindings TO product_agent_runtime,model_route_config_writer;
  GRANT SELECT,INSERT ON public.ai_channel_connections TO title_credential_writer;
  GRANT UPDATE(revision,enabled,protection_key_id,secret_ciphertext) ON public.ai_channel_connections TO title_credential_writer;
  GRANT SELECT,INSERT ON public.ai_channel_connection_receipts TO title_credential_writer;
  GRANT SELECT ON public.ai_route_config_current,public.ai_route_config_revisions TO product_agent_runtime;
  GRANT SELECT,INSERT ON public.ai_route_config_current,public.ai_route_config_revisions TO model_route_config_writer;
  GRANT UPDATE(revision_id) ON public.ai_route_config_current TO model_route_config_writer;
 `).Error)
	require.NoError(t, routestore.InstallManagedChannels(ctx, owner))
	reader := open("product_agent_runtime", "synthetic-reader")
	writer := open("title_credential_writer", "synthetic-writer")
	routeWriter := open("model_route_config_writer", "synthetic-route-writer")
	require.NoError(t, channelstore.VerifyMetadataProjection(ctx, reader))
	require.NoError(t, channelstore.VerifyManagementWriter(ctx, writer))
	require.True(t, routestore.VerifyManagedChannelAccess(ctx, reader, false))
	require.True(t, routestore.VerifyManagedChannelAccess(ctx, routeWriter, true))
	protection, err := channelstore.NewProtection("synthetic-key", []byte(strings.Repeat("a", 32)))
	require.NoError(t, err)
	data, err := channelstore.New(reader, nil)
	require.NoError(t, err)
	changes, err := channelstore.New(writer, protection)
	require.NoError(t, err)
	base, err := credential.NewManagement(data, changes, nil)
	require.NoError(t, err)
	base = base.WithRegistrations(data, changes)
	persisted, err := routestore.New(routeWriter)
	require.NoError(t, err)
	catalog, err := qualified.NewCatalog(nil)
	require.NoError(t, err)
	shared := &qualified.SharedCatalog{Catalog: catalog, Managed: &qualified.ManagedDefinitions{Catalog: catalog, Bindings: persisted, Metadata: data, Registrations: data}}
	service := &qualified.PlatformChannels{Catalog: shared, Management: base, Reader: persisted, Writer: persisted}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	mod := modelRoutePricingModule{authorizer: auth, services: ModelRoutePricingDependencies{Credentials: base, Shared: &d.SharedModelService{Catalog: shared, Repository: persisted}, PlatformChannels: &PlatformModelChannels{Service: service, MaintainerOrganization: "maintainer-fixture", ProjectID: "fixture-project"}}}
	var org, actor, member, role string
	org, actor, member, role = "enterprise-fixture", "fixture-actor", "fixture-member", "listingkit_admin"
	handle := func() *gin.Engine {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			id := authidentity.AuthenticatedIdentity{UserID: actor, TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: []string{role}, TokenExpiresAt: time.Now().Add(time.Minute),
				OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: member, OrganizationID: org, ProjectID: "fixture-project", Roles: []string{role}}}}
			c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
		})
		for _, r := range mod.routes() {
			router.Handle(r.Method, r.Path, r.Handler)
		}
		return router
	}
	router := handle()
	request := func(method, path, key string, body any) *httptest.ResponseRecorder {
		var text string
		if body != nil {
			raw, err := json.Marshal(body)
			require.NoError(t, err)
			text = string(raw)
		}
		req := httptest.NewRequest(method, modelRouteBase+path, strings.NewReader(text))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.NotContains(t, out.Body.String(), "synthetic-provider-test-key")
		require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
		return out
	}
	const first = "deepseek-official-chat-v1"
	addr := "/managed-channels"
	legacy := request(http.MethodGet, addr, "", nil)
	require.Equal(t, http.StatusOK, legacy.Code, legacy.Body.String())
	require.NotContains(t, legacy.Body.String(), "presetRegistrationTemplates")
	checkBody := map[string]any{"expectedMemberId": member, "input": credential.RegistrationInput{Template: first, Name: "fixture", APIKey: "synthetic-provider-test-key"}}
	require.NotEqual(t, http.StatusOK, request(http.MethodPost, addr+"/create", "not-installed", checkBody).Code)

	prepared, err := productagentruntime.PrepareProviderPresetRegistration(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, "UPDATED", prepared.Outcome)
	repeated, err := productagentruntime.PrepareProviderPresetRegistration(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, "VERIFIED", repeated.Outcome)
	scopes := []credential.PresetRegistrationScope{{OrganizationID: credential.PlatformOwner, Template: first}}
	for _, id := range providerpreset.Templates() {
		scopes = append(scopes, credential.PresetRegistrationScope{OrganizationID: org, Template: id})
	}
	manager, err := base.WithPresetRegistrationScopes(channelstore.ProviderPresetRegistrationEnabled(ctx, reader), scopes)
	require.NoError(t, err)
	mod.services.Credentials, service.Management = manager, manager
	router = handle()
	current := request(http.MethodGet, addr, "", nil)
	require.Equal(t, http.StatusOK, current.Code, current.Body.String())
	for i, template := range providerpreset.Templates() {
		require.Contains(t, current.Body.String(), template)
		in := credential.RegistrationInput{Template: template, Name: template, APIKey: "synthetic-provider-test-key"}
		body := map[string]any{"expectedMemberId": member, "input": in}
		key := fmt.Sprintf("save-%d", i)
		saved := request(http.MethodPost, addr+"/create", key, body)
		require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
		require.JSONEq(t, saved.Body.String(), request(http.MethodGet, addr+"/create/receipts/"+key, "", nil).Body.String())
		require.JSONEq(t, saved.Body.String(), request(http.MethodPost, addr+"/create", key, body).Body.String())
	}
	fresh := request(http.MethodGet, addr, "", nil)
	var got struct {
		Channels         []credential.ManagedConnection
		BindingTemplates []string
	}
	require.NoError(t, json.Unmarshal(fresh.Body.Bytes(), &got))
	require.Len(t, got.Channels, 9)
	require.Empty(t, got.BindingTemplates)
	for _, c := range got.Channels {
		require.Empty(t, c.Models)
		require.Equal(t, c.Channel, c.Registration.Template)
	}

	org = "another-enterprise"
	noScope := request(http.MethodGet, addr, "", nil)
	require.Equal(t, http.StatusOK, noScope.Code, noScope.Body.String())
	require.NotContains(t, noScope.Body.String(), "presetRegistrationTemplates")
	require.NotEqual(t, http.StatusOK, request(http.MethodPost, addr+"/create", "cross-scope", checkBody).Code)
	require.Equal(t, http.StatusNotFound, request(http.MethodGet, addr+"/create/receipts/save-0", "", nil).Code)

	org, role = "maintainer-fixture", "platform_admin"
	path := "/platform-channels"
	platform := request(http.MethodGet, path, "", nil)
	require.Equal(t, http.StatusOK, platform.Code, platform.Body.String())
	require.Contains(t, platform.Body.String(), first)
	require.NotContains(t, platform.Body.String(), "anthropic-official-messages-v1")
	saved := request(http.MethodPost, path+"/create", "platform-original", map[string]any{"expectedMemberId": member, "template": first, "name": "platform", "apiKey": "synthetic-provider-test-key"})
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	require.JSONEq(t, saved.Body.String(), request(http.MethodGet, path+"/create/receipts/platform-original", "", nil).Body.String())
	var platformSaved struct{ Result credential.RegistrationResult }
	require.NoError(t, json.Unmarshal(saved.Body.Bytes(), &platformSaved))
	require.Equal(t, credential.PlatformOwner, platformSaved.Result.Connection.OrganizationID)
	connection := platformSaved.Result.Connection.ConnectionID
	blank := request(http.MethodPost, path+"/"+connection+"/publish", "platform-empty-publication", map[string]any{"expectedMemberId": member, "expectedRevision": "NONE", "channel": map[string]any{"connectionId": connection, "priceId": "", "organizations": []string{}}})
	require.NotEqual(t, http.StatusOK, blank.Code, blank.Body.String())
	_, err = persisted.Current(ctx, d.PlatformChannelScope(connection))
	require.ErrorIs(t, err, d.ErrNotFound)
	refetched := request(http.MethodGet, path, "", nil)
	var state struct {
		Channels []qualified.PlatformChannelView
	}
	require.NoError(t, json.Unmarshal(refetched.Body.Bytes(), &state))
	require.Len(t, state.Channels, 1)
	require.Nil(t, state.Channels[0].Publication)
	require.Empty(t, state.Channels[0].Connection.Models)
	role = "listingkit_admin"
	require.Equal(t, http.StatusForbidden, request(http.MethodGet, path, "", nil).Code)
	// Optional real-browser continuation. The only accepted token and organizations
	// are synthetic, and the fixture listens on a random loopback port.
	if os.Getenv("SHUOMI_PROVIDER_PRESETS_BROWSER") == "1" {
		browserFixture := gin.New()
		browserFixture.Use(func(c *gin.Context) {
			workspace := c.GetHeader("X-Requested-Organization-ID")
			if c.GetHeader("Authorization") != "Bearer provider-preset-browser-fixture" ||
				workspace != "enterprise-fixture" && workspace != "maintainer-fixture" {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN"})
				return
			}
			role := "listingkit_admin"
			if workspace == "maintainer-fixture" {
				role = "platform_admin"
			}
			id := authidentity.AuthenticatedIdentity{UserID: "fixture-actor", TenantID: workspace, HomeOrganizationID: workspace, EffectiveOrganizationID: workspace, EffectiveMemberID: "fixture-member",
				Roles: []string{role}, TokenExpiresAt: time.Now().Add(time.Minute),
				OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "fixture-member", OrganizationID: workspace, ProjectID: "fixture-project", Roles: []string{role}}},
			}
			c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
		})
		for _, r := range mod.routes() {
			browserFixture.Handle(r.Method, r.Path, r.Handler)
		}
		upstream := httptest.NewServer(browserFixture)
		defer upstream.Close()
		runner := exec.CommandContext(ctx, "node", "node_modules/@playwright/test/cli.js", "test", "--config", "e2e/provider-preset.fixture.config.ts", "e2e/provider-preset-save-isolated.spec.ts", "--workers=1")
		runner.Dir = filepath.Join("..", "..", "..", "web", "listingkit-ui")
		runner.Env = append(os.Environ(), "LISTINGKIT_SERVICE_API_BASE="+upstream.URL+"/api/v1",
			"LISTINGKIT_PUBLIC_BASE_URL=http://127.0.0.1:3237", "LISTINGKIT_AGENT_CONFIGURATION_ENABLED=true",
			"AUTH_URL=http://127.0.0.1:3237", "AUTH_SECRET=codex-chat-compose-synthetic-ui-only", "ZITADEL_ISSUER_URL=https://chat-compose.invalid",
			"ZITADEL_CLIENT_ID=chat-compose-fixture", "NEXT_TELEMETRY_DISABLED=1")
		output, err := runner.CombinedOutput()
		require.NoError(t, err, string(output))
		t.Logf("Browser result:\n%s", output)
		enterprise, err := base.RegisteredConnections(ctx, "enterprise-fixture")
		require.NoError(t, err)
		require.Len(t, enterprise, 11)
		platform, err := base.RegisteredConnections(ctx, credential.PlatformOwner)
		require.NoError(t, err)
		require.Len(t, platform, 3)
	}

}
