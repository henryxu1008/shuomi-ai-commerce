//go:build integration

package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type bailianDirectoryCountingSecrets struct {
	store *channelstore.Store
	hits  atomic.Int64
}

func (s *bailianDirectoryCountingSecrets) ResolvePlatformBailianDirectory(ctx context.Context, row credential.Metadata) (credential.Secret, error) {
	s.hits.Add(1)
	return s.store.ResolvePlatformBailianDirectory(ctx, row)
}

func bailianNativeCatalogTLS(t *testing.T, host string, handler http.Handler) (*http.Transport, func()) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	template := x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{host},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, public, private)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: private}}}
	server.StartTLS()
	transport := &http.Transport{DisableKeepAlives: true, DisableCompression: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != host+":443" {
				return nil, fmt.Errorf("synthetic test does not allow this address")
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}}
	return transport, func() { transport.CloseIdleConnections(); server.Close() }
}

func TestPlatformBailianNativeDirectoryBrowser(t *testing.T) {
	if os.Getenv("RUN_BAILIAN_NATIVE_DIRECTORY_BROWSER") != "1" {
		t.Skip("isolated browser fixture only")
	}
	const org, project, member, user = "bailian-dir-fixture-org", "bailian-dir-fixture-project", "bailian-dir-fixture-member", "bailian-dir-fixture-admin"
	const host = "same-synthetic-workspace.cn-beijing.maas.aliyuncs.com"
	const setup = providerpreset.PlatformBailianTextSetup
	const fakeKey = "synthetic-exact-workspace-key"
	ctx := t.Context()
	f := newResponsesFixture(t)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; e != nil {
			return e
		}
		_, e := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
		return e
	}))
	management, e := f.management.WithPlatformTextSetupScopes(true, []string{setup})
	require.NoError(t, e)
	f.platform.Management = management
	create := func(name, base, key string) credential.RegistrationResult {
		c, e := management.CreateRegistration(ctx, credential.PlatformOwner, user, uuid.NewString(), credential.RegistrationInput{
			Template: setup, Name: name, BaseURL: base, APIKey: key})
		require.NoError(t, e)
		return c
	}
	a := create("已有百炼账号", "https://"+host, fakeKey)
	b := create("另一个百炼账号", "https://second-synthetic-workspace.cn-beijing.maas.aliyuncs.com", "synthetic-second-key")
	require.NoError(t, f.db.Exec(`
  ALTER ROLE product_agent_runtime LOGIN PASSWORD 'synthetic-metadata';
  ALTER ROLE model_route_config_writer LOGIN PASSWORD 'synthetic-metadata';
  CREATE ROLE ai_channel_secret_reader LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-directory-reader';
  REVOKE TEMP ON DATABASE issue347 FROM PUBLIC;
  GRANT USAGE ON SCHEMA public TO ai_channel_secret_reader,product_agent_runtime,model_route_config_writer;
  GRANT SELECT ON public.ai_channel_connections TO ai_channel_secret_reader;
  GRANT SELECT ON public.ai_channel_registrations,public.ai_channel_credential_bindings TO product_agent_runtime,model_route_config_writer;
 `).Error)
	require.NoError(t, f.db.Exec(routestore.GrantSQL("product_agent_runtime", false)+routestore.GrantSQL("model_route_config_writer", true)).Error)
	open := func(role, password string) *gorm.DB {
		db, e := gorm.Open(postgres.Open(fmt.Sprintf("host=127.0.0.1 port=%d user=%s password=%s dbname=issue347 sslmode=disable", f.postgresPort, role, password)), &gorm.Config{Logger: logger.Discard})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	metadata := open("product_agent_runtime", "synthetic-metadata")
	writer := open("model_route_config_writer", "synthetic-metadata")
	owner := open("ai_channel_secret_reader", "synthetic-directory-reader")
	require.NoError(t, channelstore.VerifySecretReader(ctx, owner))
	require.ErrorContains(t, metadata.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	require.ErrorContains(t, writer.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	require.ErrorContains(t, owner.Exec("UPDATE public.ai_channel_connections SET enabled=false WHERE false").Error, "permission denied")
	require.ErrorContains(t, owner.Exec("SELECT * FROM public.ai_channel_registrations WHERE false").Error, "permission denied")
	data, e := channelstore.New(metadata, nil)
	require.NoError(t, e)
	protected := newHTTPChannelFixture(owner).owner
	meta, e := data.Metadata(ctx, credential.PlatformOwner, a.Connection.ConnectionID)
	require.NoError(t, e)
	_, e = protected.Resolve(ctx, credential.PlatformOwner, meta.ConnectionID, meta.Reference)
	require.ErrorIs(t, e, credential.ErrChanged, "generic execution credentials must still reject setup-only accounts")
	f.platform.Reader, e = routestore.New(metadata)
	require.NoError(t, e)
	f.platform.Writer, e = routestore.New(writer)
	require.NoError(t, e)
	f.platform.Catalog.Managed.Metadata, f.platform.Catalog.Managed.Registrations = data, data
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	secrets := &bailianDirectoryCountingSecrets{store: protected}
	var outbound atomic.Int64
	transport, stop := bailianNativeCatalogTLS(t, host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := outbound.Add(1)
		q := r.URL.Query()
		if r.TLS == nil || r.TLS.ServerName != host || r.Host != host || r.Method != "GET" || r.URL.Path != "/api/v1/models" ||
			len(q) != 3 || q.Get("capabilities") != "TG" || q.Get("page_size") != "20" || r.Header.Get("Authorization") != "Bearer "+fakeKey {
			t.Error("request left the approved synthetic workspace catalog contract")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch count {
		case 1:
			if q.Get("page_no") != "1" {
				t.Error("first page was not explicit page 1")
			}
			fmt.Fprint(w, `{"success":true,"code":null,"output":{"page_no":1,"page_size":20,"total":21,"models":[
    {"model":"text-candidate-one","name":"ignored upstream name","capabilities":["TG"],"prices":[{"tag":"NOT-A-PLATFORM-TARIFF"}]},
    {"model":"image-only-candidate","capabilities":["IG"]}]}}`)
		case 2:
			if q.Get("page_no") != "2" {
				t.Error("next page was not explicit page 2")
			}
			fmt.Fprint(w, `{"success":true,"output":{"page_no":2,"page_size":20,"total":21,"models":[
    {"model":"text-candidate-two","capabilities":["TG","VU"]}]}}`)
		case 3:
			if q.Get("page_no") != "1" {
				t.Error("fresh dialog should start at page 1")
			}
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"code":"synthetic-forbidden","message":"UPSTREAM-BODY-NOT-FOR-UI"}`)
		default:
			t.Error("unexpected extra upstream request")
			w.WriteHeader(500)
		}
	}))
	defer stop()
	query := f.platform.Catalog.Managed.LocalProviderCheck()
	grant := qualified.PlatformBailianDirectoryGrant{OrganizationID: org, ConnectionID: a.Connection.ConnectionID, Revision: 1}
	require.NoError(t, query.SetPlatformBailianDirectory(grant, secrets, transport))
	allowed := func(context.Context) bool { return true }
	_, e = query.ListPlatformBailianDirectory(ctx, org, b.Connection.ConnectionID, 1, 1, allowed)
	require.ErrorIs(t, e, qualified.ErrModelQueryForbidden)
	_, e = query.ListPlatformBailianDirectory(ctx, org, a.Connection.ConnectionID, 1, 1, func(context.Context) bool { return false })
	require.ErrorIs(t, e, qualified.ErrModelQueryForbidden)
	_, e = query.ListPlatformBailianDirectory(ctx, "other-tenant", a.Connection.ConnectionID, 1, 1, allowed)
	require.ErrorIs(t, e, qualified.ErrModelQueryForbidden)
	_, e = query.ListPlatformBailianDirectory(ctx, org, a.Connection.ConnectionID, 2, 1, allowed)
	require.ErrorIs(t, e, credential.ErrConflict)
	require.Zero(t, secrets.hits.Load())
	require.Zero(t, outbound.Load())
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	memberGrant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	load := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{memberGrant}}
	module := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(load, project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, ModelQuery: query,
			PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	viewer := authidentity.AuthenticatedIdentity{UserID: user, HomeOrganizationID: org, EffectiveOrganizationID: org, TenantID: org, EffectiveMemberID: member,
		Roles: memberGrant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{memberGrant}, TokenExpiresAt: time.Now().Add(time.Hour)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
	})
	for _, r := range module.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	server := httptest.NewServer(router)
	defer server.Close()
	width := "1300"
	if os.Getenv("BAILIAN_NATIVE_DIRECTORY_BROWSER_MOBILE") == "1" {
		width = "390"
	}
	runModelSettingsBrowserFixture(t, server.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS", "PLATFORM_MODELS_FIXTURE_BAILIAN_DIRECTORY=1", "PLATFORM_MODELS_FIXTURE_ACCOUNT_WIDTH="+width)
	renamed, e := data.Registration(ctx, credential.PlatformOwner, a.Connection.ConnectionID)
	require.NoError(t, e)
	require.Equal(t, "百炼 · 店铺运营", renamed.Name)
	require.EqualValues(t, 2, renamed.Revision)
	aCredential, e := data.Metadata(ctx, credential.PlatformOwner, a.Connection.ConnectionID)
	require.NoError(t, e)
	require.Equal(t, meta, aCredential, "changing the display name leaves the credential, its directory grant, and execution identity unchanged")
	require.EqualValues(t, 3, outbound.Load())
	require.EqualValues(t, 3, secrets.hits.Load())
	var scope string
	require.NoError(t, f.db.Raw("SELECT capability FROM public.ai_route_config_current").Scan(&scope).Error)
	require.Contains(t, scope, "ai.models.platform-bailian-chat-drafts.")
	var rows int64
	require.NoError(t, f.db.Table("public.ai_route_config_current").Count(&rows).Error)
	require.EqualValues(t, 1, rows)
	result, e := f.platform.List(ctx)
	require.NoError(t, e)
	for _, row := range result {
		require.Nil(t, row.Publication)
		require.Nil(t, row.RegisteredText)
		require.False(t, row.PlainChatVerificationAvailable)
		if row.Connection.ConnectionID == a.Connection.ConnectionID {
			raw, _ := json.Marshal(row.BailianChatDrafts)
			require.Contains(t, string(raw), "text-candidate-two")
			require.NotContains(t, string(raw), "NOT-A-PLATFORM-TARIFF")
		}
	}
	_, e = management.Publish(ctx, credential.PlatformOwner, user, a.Connection.ConnectionID, uuid.NewString(), credential.ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: "synthetic-rotated-key"})
	require.NoError(t, e)
	fresh, e := data.Metadata(ctx, credential.PlatformOwner, a.Connection.ConnectionID)
	require.NoError(t, e)
	require.EqualValues(t, 2, fresh.Revision)
	_, e = query.ListPlatformBailianDirectory(ctx, org, a.Connection.ConnectionID, 1, 1, allowed)
	require.ErrorIs(t, e, credential.ErrConflict)
	_, e = query.ListPlatformBailianDirectory(ctx, org, a.Connection.ConnectionID, 2, 1, allowed)
	require.ErrorIs(t, e, credential.ErrConflict)
	require.EqualValues(t, 3, outbound.Load(), "rotation must not send using the old approval")
	require.EqualValues(t, 3, secrets.hits.Load(), "rotation must stop before access to ciphertext")
	require.NoError(t, owner.Exec("SELECT 1").Error)
}
