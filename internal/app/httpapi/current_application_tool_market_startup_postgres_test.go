//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	registrySchema "github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/sourceaccountregistry"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	commercialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/commercialbilling"
	capacitystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	tmstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/toolmarket"
	tm "github.com/henryxu1008/shuomi-ai-commerce/internal/toolmarket"
	tmhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/toolmarket/httpapi"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCurrentApplicationToolMarketNativeStartup(t *testing.T) {
	// No ambient DSN or provider is used. The only peers are synthetic auth and
	// collector endpoints on loopback and a disposable PostgreSQL cluster.
	cluster, conn := commercialPostgres(t)
	require.NoError(t, cluster.Exec("CREATE ROLE issue398_owner LOGIN SUPERUSER PASSWORD 'native-tool-fixture'").Error)
	dsn := fmt.Sprintf("host=127.0.0.1 port=%d user=issue398_owner password=native-tool-fixture dbname=issue347 sslmode=disable", conn.Port)
	t.Setenv("ISSUE398_TEST_DSN", dsn)
	ctx := context.Background()
	open := func(database, role string) *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn+" dbname="+database+" user="+role+" password=native-tool-fixture"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(2)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	makeDB := func(database, role string, setup func(*gorm.DB) error) *gorm.DB {
		require.NoError(t, cluster.Exec("CREATE ROLE "+role+" LOGIN PASSWORD 'native-tool-fixture' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
		require.NoError(t, cluster.Exec("CREATE DATABASE "+database+" TEMPLATE template0 ALLOW_CONNECTIONS false").Error)
		require.NoError(t, cluster.Exec("REVOKE ALL ON DATABASE "+database+" FROM PUBLIC; GRANT CONNECT ON DATABASE "+database+" TO "+role+"; ALTER DATABASE "+database+" ALLOW_CONNECTIONS true").Error)
		root := open(database, "issue398_owner")
		require.NoError(t, root.Exec("REVOKE ALL ON SCHEMA public FROM PUBLIC").Error)
		if role != "tool_market_runtime" {
			require.NoError(t, root.Exec("GRANT USAGE ON SCHEMA public TO "+role).Error)
		}
		require.NoError(t, setup(root))
		return open(database, role)
	}
	src := makeDB("tool_test_source", "source_account_runtime", func(db *gorm.DB) error {
		if err := registrySchema.Migrate(ctx, db); err != nil {
			return err
		}
		for table, privileges := range run1AllowedPrivileges["source_account_runtime"] {
			if err := db.Exec("GRANT " + strings.Join(privileges, ",") + " ON public." + table + " TO source_account_runtime").Error; err != nil {
				return err
			}
		}
		return db.Exec("GRANT USAGE,SELECT ON SEQUENCE public.account_business_profile_audit_events_id_seq TO source_account_runtime").Error
	})
	commercial := makeDB("tool_test_commercial", resourceadapter.RuntimeRole, func(db *gorm.DB) error {
		for _, install := range []func(*gorm.DB) error{commercialstore.AutoMigrate, capacitystore.AutoMigrate, resourceadapter.AutoMigrate} {
			if err := install(db); err != nil {
				return err
			}
		}
		mutable := "saas_organization_resource_buckets,saas_organization_resource_operations,saas_organization_resource_reservations,saas_organization_resource_debts,saas_member_ai_point_limits,saas_member_ai_point_months,saas_member_resource_positions"
		if err := db.Exec("GRANT SELECT ON ALL TABLES IN SCHEMA public TO commercial_owner_runtime; " +
			"GRANT SELECT,USAGE ON ALL SEQUENCES IN SCHEMA public TO commercial_owner_runtime; " +
			"GRANT INSERT,UPDATE ON " + mutable + " TO commercial_owner_runtime; " +
			"GRANT INSERT ON saas_organization_resource_source_claims,saas_organization_resource_events,saas_organization_resource_audit_logs TO commercial_owner_runtime;").Error; err != nil {
			return err
		}
		return resourceadapter.GrantEstimatedTextRiskRuntimePermissions(db)
	})
	require.NoError(t, cluster.Exec("CREATE ROLE tool_market_owner NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	market := makeDB("tool_market", "tool_market_runtime", func(db *gorm.DB) error {
		if err := db.Exec("ALTER DATABASE tool_market OWNER TO tool_market_owner").Error; err != nil {
			return err
		}
		if err := tmstore.InstallSchema(db); err != nil {
			return err
		}
		return db.Exec("ALTER ROLE tool_market_runtime SET statement_timeout='10s'; GRANT USAGE ON SCHEMA tool_market TO tool_market_runtime; " +
			"GRANT SELECT,INSERT,UPDATE ON tool_market.activations,tool_market.requests,tool_market.commands TO tool_market_runtime; " +
			"GRANT SELECT,INSERT ON tool_market.events,tool_market.attachments TO tool_market_runtime").Error
	})
	require.NoError(t, tmstore.VerifySchema(ctx, market))
	var count int
	var safe bool
	require.NoError(t, market.Raw("SELECT current_database()='tool_market' AND current_user='tool_market_runtime' AND inet_client_addr() IS NOT NULL AND NOT pg_has_role('tool_market_owner','MEMBER') AND NOT has_schema_privilege('tool_market','CREATE')").Scan(&safe).Error)
	require.True(t, safe)
	require.NoError(t, market.Raw("SELECT count(*) FROM information_schema.tables WHERE table_schema='tool_market'").Scan(&count).Error)
	require.Equal(t, 5, count)
	require.Error(t, market.Exec("CREATE TABLE tool_market.not_permitted (id INT)").Error)
	require.Error(t, market.Exec("DELETE FROM tool_market.attachments WHERE FALSE").Error)

	identity := newAccountProviderFixture(t, "", nil)
	identity.role.Store("listingkit_admin")
	product := newAcquisitionHTTPFixture(t)
	var external atomic.Int32
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		external.Add(1)
		http.Error(w, "not for execution", http.StatusForbidden)
	}))
	defer collector.Close()
	appLog := logrus.New()
	appLog.SetOutput(io.Discard)
	matrix := []struct {
		name                              string
		tool, product, receiver, dispatch bool
	}{
		{name: "default-off", product: true, receiver: true},
		{name: "existing-browser-and-history-no-online", tool: true, product: true, receiver: true},
		{name: "directory-and-customization-only", tool: true},
		{name: "explicit-synthetic-provider-is-configured", tool: true, product: true, receiver: true, dispatch: true},
	}
	var mountedWithoutTool int
	for _, tc := range matrix {
		t.Run(tc.name, func(t *testing.T) {
			life, cancel := context.WithCancel(ctx)
			defer cancel()
			cfg := currentApplicationTestConfig()
			cfg.ListingKit.Zitadel.IssuerURL = identity.provider.URL
			cfg.ListingKit.Zitadel.AuthorizationAPIURL = identity.provider.URL
			cfg.ListingKit.PlatformAdminUsers = []string{"native-specialist"}
			if tc.dispatch {
				cfg.BrowserCollector = config.BrowserCollectorConfig{Endpoint: collector.URL, Credential: "synthetic-collector"}
			}
			var stop func()
			opts := []CurrentApplicationOption{WithRuntimeContext(life), WithResourceConsumerRecoveryStop(&stop), WithCommercialOwnerDatabase(commercial)}
			if tc.product {
				opts = append(opts, WithProductAcquisition(product.db))
			}
			if tc.receiver {
				opts = append(opts, WithBrowserCapture())
			}
			if tc.tool {
				opts = append(opts, WithToolMarket(ToolMarketDependencies{DB: market}))
			}
			var mounted int
			server, err := func() (*http.Server, error) {
				mode, output, printRoute := gin.Mode(), gin.DefaultWriter, gin.DebugPrintRouteFunc
				defer func() {
					gin.SetMode(mode)
					gin.DefaultWriter, gin.DebugPrintRouteFunc = output, printRoute
				}()
				gin.SetMode(gin.DebugMode)
				gin.DefaultWriter = io.Discard
				gin.DebugPrintRouteFunc = func(string, string, string, int) { mounted++ }
				return NewCurrentApplicationWithOptions(life, src, cfg, appLog, opts...)
			}()
			require.NoError(t, err)
			if stop != nil {
				t.Cleanup(stop)
			}
			request := func(method, path, actor, org, body string, want int) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				if actor != "" {
					r.Header.Set("Authorization", "Bearer "+actor)
				}
				if org != "" {
					r.Header.Set("X-Requested-Organization-ID", org)
				}
				if body != "" {
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set("Idempotency-Key", uuid.NewString())
					r.Header.Set("If-None-Match", "*")
				}
				w := httptest.NewRecorder()
				server.Handler.ServeHTTP(w, r)
				require.Equal(t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
				return w
			}
			if tc.product {
				request(http.MethodGet, productAcquisitionBase+"/7507c023-d42c-4e0e-b35b-940e591a654d", "", "", "", 401)
			}
			if tc.receiver {
				request(http.MethodGet, browserCaptureBase+"/by-key/7507c023-d42c-4e0e-b35b-940e591a654d", "", "", "", 401)
			}
			if !tc.tool {
				mountedWithoutTool = mounted
				request(http.MethodGet, tmhttp.Base+"/market", "", "", "", 404)
				request(http.MethodGet, tmhttp.AdminBase+"/requests", "", "", "", 404)
				return
			}
			if tc.product {
				require.Equal(t, mountedWithoutTool+12, mounted)
			}
			request(http.MethodGet, tmhttp.Base+"/market", "", "", "", 401)
			request(http.MethodGet, tmhttp.AdminBase+"/requests", "", "", "", 401)
			out := request(http.MethodGet, tmhttp.Base+"/market", "native-admin", "B", "", 200)
			var marketReply struct {
				Tools        []tm.Tool
				CanCustomize bool
			}
			require.NoError(t, json.Unmarshal(out.Body.Bytes(), &marketReply))
			require.Len(t, marketReply.Tools, 8)
			require.True(t, marketReply.CanCustomize)
			acq := marketReply.Tools[0]
			require.Equal(t, tm.AcquisitionID, acq.ID)
			require.Equal(t, tc.receiver, acq.LocalCapture)
			require.Equal(t, tc.dispatch, acq.OnlineCapture)
			require.False(t, acq.Download)
			request(http.MethodGet, tmhttp.Base+"/plugin", "native-admin", "B", "", 503)
			if !tc.product {
				require.Equal(t, "UNAVAILABLE", acq.Status)
				request(http.MethodPut, tmhttp.Base+"/activations/"+tm.AcquisitionID, "native-admin", "B", "{\"enabled\":true}", 503)
				before := request(http.MethodGet, tmhttp.Base+"/requests", "native-admin", "B", "", 200)
				require.JSONEq(t, "{\"items\":[],\"nextCursor\":\"\"}", before.Body.String())
				const demand = "{\"kind\":\"DATA\",\"title\":\"Synthetic demand\",\"description\":\"Fixture only\",\"scenario\":\"Local catalog\",\"contactName\":\"Fixture\",\"contactMethod\":\"synthetic-contact\",\"consent\":true}"
				reply := request(http.MethodPost, tmhttp.Base+"/requests", "native-admin", "B", demand, 200)
				var receipt tm.Receipt
				require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &receipt))
				require.NotEmpty(t, receipt.ID)
				item := "/requests/" + receipt.ID
				request(http.MethodGet, tmhttp.Base+item, "native-admin", "B", "", 200)
				request(http.MethodGet, tmhttp.Base+item, "native-admin", "C", "", 404)
				request(http.MethodGet, tmhttp.AdminBase+item, "native-admin", "", "", 403)
				request(http.MethodGet, tmhttp.AdminBase+item, "native-specialist", "", "", 200)
			}
			t.Logf("mounted=%d localReceiver=%t onlineConfigured=%t package=%t", mounted, acq.LocalCapture, acq.OnlineCapture, acq.Download)
		})
	}
	require.Zero(t, external.Load())
	require.NoError(t, market.Raw("SELECT count(*) FROM tool_market.activations").Scan(&count).Error)
	require.Zero(t, count)
}
