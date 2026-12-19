//go:build integration

package httpapi

import (
	"bytes"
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
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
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

type countedEnterpriseBailianResolver struct {
	store   *channelstore.Store
	decrypt atomic.Int64
}

func (r *countedEnterpriseBailianResolver) ResolveEnterpriseBailianDirectory(ctx context.Context, m credential.Metadata) (credential.Secret, error) {
	r.decrypt.Add(1)
	return r.store.ResolveEnterpriseBailianDirectory(ctx, m)
}

type enterpriseFixtureTransport func(*http.Request) (*http.Response, error)

func (f enterpriseFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEnterpriseBailianNativeCatalogUsesOwnKeyAndDraftOnly(t *testing.T) {
	ctx := t.Context()
	const orgA, orgB, actor, memberA, memberB, project = "org-a", "org-b", "fixture-operator", "member-org-a", "member-org-b", "fixture-project"
	const hostA = "llm-synthetic01.cn-beijing.maas.aliyuncs.com"
	const fakeA = "synthetic-enterprise-key-A"
	db, cfg := commercialPostgres(t)
	require.NoError(t, installHTTPChannelFixture(db))

	require.NoError(t, routestore.InstallSchema(ctx, db))
	require.NoError(t, db.Exec("CREATE ROLE product_agent_runtime NOLOGIN; CREATE ROLE model_route_config_writer NOLOGIN; CREATE ROLE title_credential_writer NOLOGIN").Error)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := routestore.InstallManagedChannels(ctx, tx); err != nil {
			return err
		}
		_, err := channelstore.EnableBailianResponsesRegistration(ctx, tx)
		return err
	}))
	owner := newHTTPChannelFixture(db).owner
	priorManager, err := credential.NewManagement(owner, owner, nil)
	require.NoError(t, err)

	priorManager = priorManager.WithRegistrations(owner, owner)
	const legacyOpenAIName = "Existing enterprise OpenAI"
	openKey, platformKey := uuid.NewString(), uuid.NewString()
	oldOpenAI, err := priorManager.CreateRegistration(ctx, orgA, actor, openKey, credential.RegistrationInput{
		Template: credential.OfficialMiniTemplate, Name: legacyOpenAIName, APIKey: "synthetic-openai-before-pilot",
	})
	require.NoError(t, err)
	oldBailian, err := priorManager.CreateRegistration(ctx, credential.PlatformOwner, actor, platformKey, credential.RegistrationInput{
		Template: credential.BailianResponsesTemplate, Name: "Existing platform Beijing account",
		BaseURL: "https://legacy-beijing.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", APIKey: "synthetic-platform-before-pilot",
	})
	require.NoError(t, err)
	require.False(t, channelstore.EnterpriseBailianCatalogRegistrationEnabled(ctx, db))
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; e != nil {
			return e
		}
		updated, e := channelstore.EnableEnterpriseBailianCatalogRegistration(ctx, tx)
		require.True(t, updated)
		return e
	}))
	require.True(t, channelstore.EnterpriseBailianCatalogRegistrationEnabled(ctx, db))
	management, e := priorManager.WithEnterpriseBailianCatalogOwner(true, orgA)
	require.NoError(t, e)
	require.NoError(t, db.Exec(`ALTER ROLE product_agent_runtime LOGIN PASSWORD 'synthetic-meta';
 ALTER ROLE model_route_config_writer LOGIN PASSWORD 'synthetic-meta';
 CREATE ROLE ai_channel_secret_reader LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-private-reader';
 REVOKE TEMP ON DATABASE issue347 FROM PUBLIC;
 GRANT USAGE ON SCHEMA public TO ai_channel_secret_reader,product_agent_runtime,model_route_config_writer;
 GRANT SELECT ON public.ai_channel_connections TO ai_channel_secret_reader;
 GRANT SELECT ON public.ai_channel_registrations,public.ai_channel_credential_bindings TO product_agent_runtime,model_route_config_writer;`).Error)
	require.NoError(t, db.Exec(routestore.GrantSQL("product_agent_runtime", false)+routestore.GrantSQL("model_route_config_writer", true)).Error)
	open := func(role, password string) *gorm.DB {
		db, e := gorm.Open(postgres.Open(fmt.Sprintf("host=127.0.0.1 port=%d user=%s password=%s dbname=issue347 sslmode=disable", cfg.Port, role, password)), &gorm.Config{Logger: logger.Discard})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	ro := open("product_agent_runtime", "synthetic-meta")
	routeWriter := open("model_route_config_writer", "synthetic-meta")
	secretRole := open("ai_channel_secret_reader", "synthetic-private-reader")
	require.NoError(t, channelstore.VerifySecretReader(ctx, secretRole))
	require.ErrorContains(t, ro.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	require.ErrorContains(t, routeWriter.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections WHERE false").Error, "permission denied")
	require.ErrorContains(t, secretRole.Exec("UPDATE public.ai_channel_connections SET enabled=false WHERE false").Error, "permission denied")
	data, e := channelstore.New(ro, nil)
	require.NoError(t, e)
	reader := &countedEnterpriseBailianResolver{store: newHTTPChannelFixture(secretRole).owner}
	repo, e := routestore.New(routeWriter)
	require.NoError(t, e)
	cat, e := qualified.NewCatalog(nil)
	require.NoError(t, e)
	definitions := &qualified.ManagedDefinitions{Catalog: cat, Bindings: repo, Registrations: data, Metadata: data}
	service := &d.SharedModelService{Repository: repo, Catalog: &qualified.SharedCatalog{Catalog: cat, Credentials: repo, Managed: definitions}}
	query := definitions.LocalProviderCheck()
	var first atomic.Int64
	var forbiddenProvider atomic.Bool
	localTLS := func(host, key string, hit *atomic.Int64) *http.Transport {
		transport, stop := enterpriseBailianFixtureTLS(t, host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hit.Add(1)
			if r.TLS == nil || r.TLS.ServerName != host || r.Host != host || r.Method != "GET" || r.URL.Path != "/api/v1/models" || r.Header.Get("Authorization") != "Bearer "+key ||
				r.URL.Query().Get("capabilities") != "TG" || r.URL.Query().Get("page_no") != "1" || r.URL.Query().Get("page_size") != "20" {
				t.Error("synthetic provider received an unexpected identity or operation")
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if forbiddenProvider.Load() {
				w.WriteHeader(403)
				return
			}
			w.WriteHeader(200)
			fmt.Fprint(w, `{"success":true,"output":{"page_no":1,"page_size":20,"total":1,"models":[{"model":"synthetic-text-draft","capabilities":["TG"],"prices":[{"tag":"private-test-rate"}]}]}}`)
		}))
		t.Cleanup(stop)
		return transport
	}
	aTransport := localTLS(hostA, fakeA, &first)
	require.NoError(t, query.SetEnterpriseBailianDirectory(orgA, reader, enterpriseFixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != hostA {
			return nil, fmt.Errorf("fixture forbids outbound")
		}
		return aTransport.RoundTrip(r)
	})))

	grants := []authidentity.OrganizationGrant{
		{AuthorizationID: memberA, OrganizationID: orgA, ProjectID: project, Roles: []string{"listingkit_admin"}},
		{AuthorizationID: memberB, OrganizationID: orgB, ProjectID: project, Roles: []string{"listingkit_admin"}},
	}
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	m := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(&mountedGrantLoader{grants: grants}, project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: service, Credentials: management, ModelQuery: query}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		org := c.GetHeader("X-Synthetic-Org")
		if org == "" {
			org = c.GetHeader("X-Requested-Organization-ID")
		}
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" || (org != orgA && org != orgB) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		g := grants[0]
		if org == orgB {
			g = grants[1]
		}
		id := authidentity.AuthenticatedIdentity{UserID: actor, HomeOrganizationID: org, EffectiveOrganizationID: org, TenantID: org,
			EffectiveMemberID: g.AuthorizationID, Roles: g.Roles, OrganizationGrants: grants, TokenExpiresAt: time.Now().Add(time.Hour)}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, r := range m.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	const base = modelRouteBase + "/managed-channels"
	send := func(org, method, path, key string, data any) (int, string) {
		var raw []byte
		if data != nil {
			raw, e = json.Marshal(data)
			require.NoError(t, e)
		}
		req := httptest.NewRequest(method, base+path, bytes.NewReader(raw))
		req.Header.Set("X-Synthetic-Org", org)
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		req.Header.Set("X-Requested-Organization-ID", org)
		if data != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	create := func(org, member, workspace, key string) credential.RegistrationResult {
		status, raw := send(org, "POST", "/create", uuid.NewString(), map[string]any{"expectedMemberId": member,
			"input": map[string]any{"template": credential.EnterpriseBailianCatalog, "name": "Same Bailian display name", "workspace": workspace, "apiKey": key}})
		require.Equal(t, 200, status, raw)
		require.NotContains(t, raw, key)
		var envelope struct{ Result credential.RegistrationResult }
		require.NoError(t, json.Unmarshal([]byte(raw), &envelope))
		return envelope.Result
	}
	a := create(orgA, memberA, "llm-synthetic01", fakeA)
	aid := a.Connection.ConnectionID
	require.Equal(t, "https://"+hostA+"/api/v1", a.Connection.BaseURL)
	for _, invalid := range []string{"trial", "public", "dashscope", "unverified", "llm-synthetic01.cn-singapore"} {
		bad, raw := send(orgA, "POST", "/create", uuid.NewString(), map[string]any{"expectedMemberId": memberA,
			"input": map[string]any{"template": credential.EnterpriseBailianCatalog, "name": "Forged", "workspace": invalid, "apiKey": fakeA}})
		require.Equal(t, 400, bad, raw)
	}
	meta, e := data.Metadata(ctx, orgA, aid)
	require.NoError(t, e)
	_, e = reader.store.Resolve(ctx, orgA, aid, meta.Reference)
	require.ErrorIs(t, e, credential.ErrChanged)
	read := func(org, member, id, rev string) (int, string) {
		return send(org, "POST", "/"+id+"/bailian-model-directory", "", map[string]any{
			"expectedMemberId": member, "expectedRevision": rev, "page": 1,
		})
	}
	status, raw := read(orgB, memberB, aid, "1")
	require.True(t, status == 404 || status == 403 || status == 409, raw)
	status, raw = read(orgA, memberA, aid, "2")
	require.Equal(t, 409, status, raw)
	require.Zero(t, reader.decrypt.Load())
	require.Zero(t, first.Load())
	status, raw = read(orgA, memberA, aid, "1")
	require.Equal(t, 200, status, raw)
	require.Contains(t, raw, "synthetic-text-draft")
	require.NotContains(t, raw, "private-test-rate")
	forbiddenProvider.Store(true)
	status, raw = read(orgA, memberA, aid, "1")
	forbiddenProvider.Store(false)
	require.Equal(t, 200, status, raw)
	require.Contains(t, raw, "permission-denied")
	require.EqualValues(t, 2, first.Load())
	require.EqualValues(t, 2, reader.decrypt.Load())
	post := map[string]any{"model": "synthetic-text-draft", "expectedMemberId": memberA, "expectedRevision": "NONE", "expectedCredentialRevision": "1"}
	key := uuid.NewString()
	status, _ = send(orgA, "POST", "/"+aid+"/bailian-drafts", key, post)
	require.GreaterOrEqual(t, status, 400, "a denied refresh invalidates the previous page")
	status, raw = read(orgA, memberA, aid, "1")
	require.Equal(t, 200, status, raw)
	require.Contains(t, raw, "synthetic-text-draft")
	post["model"] = "synthetic-not-listed"
	status, _ = send(orgA, "POST", "/"+aid+"/bailian-drafts", key, post)
	require.GreaterOrEqual(t, status, 400, "a crafted ID must not become a draft")
	post["model"] = "synthetic-text-draft"
	status, saved := send(orgA, "POST", "/"+aid+"/bailian-drafts", key, post)
	require.Equal(t, 200, status, saved)
	status, raw = send(orgA, "GET", "/"+aid+"/bailian-drafts/receipts/"+key, "", nil)
	require.Equal(t, 200, status, raw)
	require.JSONEq(t, saved, raw)
	status, raw = send(orgA, "POST", "/"+aid+"/bailian-drafts", key, post)
	require.Equal(t, 200, status, raw)
	require.JSONEq(t, saved, raw)
	status, raw = send(orgB, "GET", "/"+aid+"/bailian-drafts/receipts/"+key, "", nil)
	require.True(t, status == 404 || status == 403, raw)
	status, raw = send(orgA, "GET", "", "", nil)
	require.Equal(t, 200, status, raw)
	require.Contains(t, raw, "synthetic-text-draft")
	status, raw = send(orgB, "GET", "", "", nil)
	require.Equal(t, 200, status, raw)
	require.NotContains(t, raw, "synthetic-text-draft")
	bindings, e := repo.ManagedBindings(ctx, orgA)
	require.NoError(t, e)
	require.Empty(t, bindings, "draft must not activate a model")
	require.EqualValues(t, 3, reader.decrypt.Load())
	m.services.Credentials = priorManager
	m.services.ModelQuery = nil
	compat := gin.New()
	compat.Use(router.Handlers[0])
	for _, r := range m.routes() {
		compat.Handle(r.Method, r.Path, r.Handler)
	}
	original := router
	router = compat
	status, raw = send(orgA, "GET", "", "", nil)
	require.Equal(t, 200, status, raw)
	require.Contains(t, raw, "synthetic-text-draft")
	require.NotContains(t, raw, "bailianAccountAvailable")

	require.NotContains(t, raw, "bailianDirectoryTargets")
	require.Contains(t, raw, legacyOpenAIName)
	require.NotContains(t, raw, oldBailian.Connection.ConnectionID)
	openReceipt, err := priorManager.RegistrationReceipt(ctx, orgA, actor, openKey)
	require.NoError(t, err)
	require.Equal(t, oldOpenAI.Registration, openReceipt.Registration)
	platformReceipt, err := priorManager.RegistrationReceipt(ctx, credential.PlatformOwner, actor, platformKey)
	require.NoError(t, err)
	require.Equal(t, oldBailian.Registration, platformReceipt.Registration)
	status, raw = send(orgA, "GET", "/"+aid+"/bailian-drafts/receipts/"+key, "", nil)
	require.Equal(t, 200, status, raw)
	require.JSONEq(t, saved, raw)
	status, _ = read(orgA, memberA, aid, "1")
	require.GreaterOrEqual(t, status, 400)
	require.EqualValues(t, 3, first.Load())
	router = original
	if os.Getenv("RUN_ENTERPRISE_BAILIAN_CATALOG_BROWSER") == "1" {
		server := httptest.NewServer(router)
		defer server.Close()
		runEnterpriseBailianBrowser(t, server.URL)
		require.EqualValues(t, 4, first.Load())
	}
}
func enterpriseBailianFixtureTLS(t *testing.T, host string, handler http.Handler) (*http.Transport, func()) {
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
func runEnterpriseBailianBrowser(t *testing.T, backend string) {
	t.Helper()
	const config = "enterprise-bailian-catalog.fixture.config.ts"
	const prefix = "ENTERPRISE_BAILIAN"
	web, err := filepath.Abs("../../../web/listingkit-ui")
	require.NoError(t, err)
	local, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := local.Addr().(*net.TCPAddr).Port
	require.NoError(t, local.Close())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, node, filepath.Join("node_modules", "@playwright", "test", "cli.js"),
		"test", "--config", "e2e/"+config)
	cmd.Dir = web
	// Never pass unrelated model credentials from a developer's environment to
	// a frontend fixture process. These are only OS and browser-launch settings.
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR", "ComSpec", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PLAYWRIGHT_BROWSERS_PATH", "NUMBER_OF_PROCESSORS"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Env = append(cmd.Env, prefix+"_BROWSER_FIXTURE=1", prefix+"_FIXTURE_BACKEND="+backend,
		prefix+"_FIXTURE_WEB_PORT="+strconv.Itoa(port))
	cmd.Env = append(cmd.Env, "ENTERPRISE_BAILIAN_BROWSER_WIDTH="+os.Getenv("ENTERPRISE_BAILIAN_BROWSER_WIDTH"))
	out, e := cmd.CombinedOutput()
	t.Logf("%s", out)
	require.NoError(t, e, fmt.Sprintf("isolated synthetic Playwright on loopback port %d", port))
}
