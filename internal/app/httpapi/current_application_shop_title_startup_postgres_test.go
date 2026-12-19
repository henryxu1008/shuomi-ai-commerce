//go:build integration

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	registrySchema "github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/sourceaccountregistry"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	commercialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/commercialbilling"
	notificationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/notificationcenter"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	reportstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/reportcenter"
	capacitystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	tmstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/toolmarket"
	reporthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter/httpapi"
	tmhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/toolmarket/httpapi"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The only database endpoint this test can use is the disposable loopback
// cluster it owns. NewCurrentApplicationWithOptions uses all real factories.
func TestCurrentApplicationShopTitleReceiptNativeStartup(t *testing.T) {
	cluster, conn := commercialPostgres(t)
	require.NoError(t, cluster.Exec("CREATE ROLE issue398_owner LOGIN SUPERUSER PASSWORD 'fixture-route-owner'").Error)
	dsn := fmt.Sprintf("host=127.0.0.1 port=%d user=issue398_owner password=fixture-route-owner dbname=issue347 sslmode=disable", conn.Port)
	t.Setenv("ISSUE398_TEST_DSN", dsn)
	testProductAgentOwnersWithFixtures(t, "content flow chat", nil, nil, &productContentHTTPFixture{
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				t.Error("production composition must not dispatch a model")
				return nil, errors.New("fixture blocks provider requests")
			})
		},
		nativeStartup: func(t *testing.T, f *acquisitionHTTPFixture, agent ProductAgentDependencies, chat AIWorkbenchDependencies) {
			verifyShopTitleNativeStartup(t, cluster, dsn, f, agent, chat)
		},
	})
}

func verifyShopTitleNativeStartup(t *testing.T, owner *gorm.DB, dsn string, f *acquisitionHTTPFixture, agent ProductAgentDependencies, chat AIWorkbenchDependencies) {
	t.Helper()
	ctx := context.Background()
	open := func(database, role string) *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn+" dbname="+database+" user="+role+" password=fixture-route-owner"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(2)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	makeDB := func(database, role string, setup func(*gorm.DB) error) *gorm.DB {
		require.NoError(t, owner.Exec("CREATE DATABASE "+database).Error)
		require.NoError(t, owner.Exec("CREATE ROLE "+role+" LOGIN PASSWORD 'fixture-route-owner' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
		root := open(database, "issue398_owner")
		require.NoError(t, root.Exec("REVOKE ALL ON DATABASE "+database+" FROM PUBLIC; REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT CONNECT ON DATABASE "+database+" TO "+role+"; GRANT USAGE ON SCHEMA public TO "+role).Error)
		require.NoError(t, setup(root))
		return open(database, role)
	}
	src := makeDB("receipt_source", "source_account_runtime", func(db *gorm.DB) error {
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
	commercial := makeDB("receipt_commercial", resourceadapter.RuntimeRole, func(db *gorm.DB) error {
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
	notices := makeDB("notification_center", "notification_center_runtime", func(db *gorm.DB) error {
		if err := notificationstore.InstallSchema(db); err != nil {
			return err
		}
		return notificationstore.GrantRuntime(db, "notification_center_runtime")
	})
	reports := makeDB("reports", "report_center_runtime", func(db *gorm.DB) error {
		if err := reportstore.InstallSchema(db); err != nil {
			return err
		}
		return reportstore.GrantRuntime(db, "report_center_runtime")
	})
	market := makeDB("tool_market", "tool_market_runtime", func(db *gorm.DB) error {
		if err := tmstore.InstallSchema(db); err != nil {
			return err
		}
		return db.Exec("REVOKE ALL ON SCHEMA public FROM PUBLIC, tool_market_runtime; " +
			"GRANT USAGE ON SCHEMA tool_market TO tool_market_runtime; " +
			"GRANT SELECT,INSERT,UPDATE ON tool_market.activations,tool_market.requests,tool_market.commands TO tool_market_runtime; " +
			"GRANT SELECT,INSERT ON tool_market.events,tool_market.attachments TO tool_market_runtime").Error
	})
	require.NoError(t, acquisitionstore.GrantRuntimePermissions(ctx, f.owner, acquisitionstore.RuntimeCapabilities{Collections: true}))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected identity request on anonymous startup test: %s", r.URL.Path)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer upstream.Close()
	cfg := currentApplicationTestConfig()
	cfg.ListingKit.Zitadel.IssuerURL = upstream.URL
	cfg.ListingKit.Zitadel.AuthorizationAPIURL = upstream.URL
	cfg.ListingKit.Zitadel.TenantDirectoryToken = "fixture-directory"
	appLog := logrus.New()
	appLog.SetOutput(io.Discard)
	// Product fixture setup publishes one synthetic source before native startup.
	fixtureFetches := f.fetches.Load()
	flags := []bool{false, true}
	for _, modules := range flags {
		counts := [2][2]int{}
		for i, receipts := range flags {
			for j, tools := range flags {
				t.Run(fmt.Sprintf("report-notice=%t_receipts=%t_tools=%t", modules, receipts, tools), func(t *testing.T) {
					life, cancel := context.WithCancel(ctx)
					t.Cleanup(cancel)
					var stop func()
					chat.ShopTitleReceipts = receipts
					opts := []CurrentApplicationOption{WithRuntimeContext(life), WithResourceConsumerRecoveryStop(&stop), WithCommercialOwnerDatabase(commercial),
						WithProductAcquisition(f.db), WithBrowserCapture(), WithProductCollections(), WithProductAgent(agent), WithAIWorkbench(chat),
						WithModelRoutePricing(ModelRoutePricingDependencies{})}
					if modules {
						opts = append(opts, WithNotificationCenter(notices), WithReportCenter(reports))
					}
					if tools {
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
					t.Logf("production constructor mounted %d routes", mounted)
					require.NoError(t, err)
					counts[i][j] = mounted
					if stop != nil {
						t.Cleanup(stop)
					}
					read := func(path string, enabled bool) {
						w := httptest.NewRecorder()
						server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
						want := http.StatusNotFound
						if enabled {
							want = http.StatusUnauthorized
						}
						require.Equal(t, want, w.Code, "%s: %s", path, w.Body.String())
					}
					const key = "7507c023-d42c-4e0e-b35b-940e591a654d"
					read(workbenchChatBase+"/"+key+"/title-receipts", receipts)
					read(workbenchChatBase+"/"+key+"/title-receipts/"+key, receipts)
					read(reporthttp.Base, modules)
					read("/api/v1/workbench/notifications", modules)
					read(tmhttp.Base+"/market", tools)
					read(tmhttp.AdminBase+"/requests", tools)
					read(productAcquisitionBase+"/"+key, true)
					read(browserCaptureBase+"/by-key/"+key, true)
					conn := "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1"
					precheck := modelRouteBase + "/platform-channels/" + conn + "/openai-responses-precheck"
					read(precheck, true)
					read(modelRouteBase+"/platform-channels/"+conn+"/openai-text-probe/receipts/"+key, true)
					w := httptest.NewRecorder()
					server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, precheck, nil))
					require.Equal(t, http.StatusNotFound, w.Code, "precheck must not mount a write")
				})
			}
		}
		require.Positive(t, counts[0][0])
		require.Equal(t, counts[0][0]+2, counts[1][0], "Shopify title receipts must add exactly two reads")
		require.Equal(t, counts[0][1]+2, counts[1][1], "Shopify receipt route contract must survive Tool Market")
		require.Equal(t, counts[0][0]+12, counts[0][1], "Tool Market off/on keeps precheck and disabled title receipts")
		require.Equal(t, counts[1][0]+12, counts[1][1], "Tool Market off/on keeps precheck and enabled title receipts")
		t.Logf("combined_native report-notice=%t title_off_tools_off=%d title_on_tools_off=%d title_off_tools_on=%d title_on_tools_on=%d", modules, counts[0][0], counts[1][0], counts[0][1], counts[1][1])
	}
	var facts int64
	require.NoError(t, market.Raw("SELECT (SELECT count(*) FROM tool_market.activations)+(SELECT count(*) FROM tool_market.requests)+(SELECT count(*) FROM tool_market.commands)+(SELECT count(*) FROM tool_market.attachments)+(SELECT count(*) FROM tool_market.events)").Scan(&facts).Error)
	require.Zero(t, facts, "startup and anonymous reads do not make market facts")
	require.Equal(t, fixtureFetches, f.fetches.Load(), "startup must not reach even the synthetic acquisition provider")
	t.Log("combined_native startup_acquisition_dispatches=0 marketplace_facts=0")
}

func TestPlatformResponsesPrecheckFrozenRouteDescriptor(t *testing.T) {
	const template = modelRouteBase + "/platform-channels/:id/openai-responses-precheck"
	names := map[string]int{}
	for _, r := range (modelRoutePricingModule{}).routes() {
		if r.Path == template {
			names[r.Method]++
			require.NoError(t, validateModelRouteDescriptor(r))
			require.Equal(t, httproute.AuthPolicyCurrentIdentity, r.AuthPolicy)
			require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, r.OrganizationAccessPolicy)
			require.Equal(t, authz.PermissionListingKitPlatformAdm, r.Permission)
			require.True(t, r.RejectUnreadRequestBody)
			r.Permission = authz.PermissionWorkbenchAgentConfigure
			require.Error(t, validateModelRouteDescriptor(r), "platform-only permission cannot be bypassed")
		}
	}
	require.Equal(t, map[string]int{http.MethodGet: 1}, names)
}
