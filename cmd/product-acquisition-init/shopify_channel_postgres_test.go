package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const channelBootstrap = "issue1842_bootstrap"
const channelAdmin = "issue1842_admin"

func TestRetainedShopifyChannelMaintenanceCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dsn := os.Getenv("ISSUE1842_ISOLATED_POSTGRES_URL")
	if dsn == "" {
		testcontainers.SkipIfProviderIsNotHealthy(t)
		container, err := tcpostgres.Run(ctx, "postgres:17.2-alpine",
			tcpostgres.WithDatabase(channelBootstrap), tcpostgres.WithUsername(channelAdmin),
			tcpostgres.WithPassword("isolated-admin"), tcpostgres.BasicWaitStrategies())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
		dsn, err = container.ConnectionString(ctx, "sslmode=disable")
		require.NoError(t, err)
	}
	address, err := url.Parse(dsn)
	require.NoError(t, err)
	require.NotNil(t, address.User)
	require.Equal(t, channelAdmin, address.User.Username())
	require.Equal(t, "/"+channelBootstrap, address.Path)
	require.Contains(t, []string{"127.0.0.1", "localhost"}, address.Hostname())
	admin := openChannelFixture(t, dsn)
	var identity string
	require.NoError(t, admin.Raw("SELECT current_database()||'/'||session_user").Row().Scan(&identity))
	require.Equal(t, channelBootstrap+"/"+channelAdmin, identity)
	require.NoError(t, admin.Exec(`CREATE ROLE issue1842_owner LOGIN PASSWORD 'isolated-owner' NOSUPERUSER NOCREATEDB NOCREATEROLE;
		CREATE ROLE source_acquisition_runtime LOGIN PASSWORD 'isolated-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE;
		CREATE ROLE data_services_runtime LOGIN PASSWORD 'isolated-data' NOSUPERUSER NOCREATEDB NOCREATEROLE`).Error)
	binary := buildProductAcquisitionInit(t, ctx)
	caps := acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true, SupplyMarket: true, ShopifyChannelTrial: true}
	newFixture := func(t *testing.T) (*gorm.DB, *url.URL, string) {
		t.Helper()
		name := "fixture_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		require.NoError(t, admin.Exec("CREATE DATABASE "+name+" OWNER issue1842_owner").Error)
		ownerURL := *address
		ownerURL.Path, ownerURL.User = "/"+name, url.UserPassword("issue1842_owner", "isolated-owner")
		owner := openChannelFixture(t, ownerURL.String())
		initial := writeChannelCLIManifest(t, &ownerURL, false)
		output, err := exec.CommandContext(ctx, binary, "--config", initial, "--confirm-empty-database", name).CombinedOutput()
		require.NoError(t, err, "%s", output)
		seedChannelCLIFacts(t, owner)
		return owner, &ownerURL, writeChannelCLIManifest(t, &ownerURL, true)
	}
	run := func(ownerURL *url.URL, manifest string) (string, error) {
		out, err := exec.CommandContext(ctx, binary, "--config", manifest, "--confirm-database", ownerURL.Path[1:], "--enable-shopify-channel-trial").CombinedOutput()
		return string(out), err
	}

	t.Run("two owners prepare once and keep original facts and grants", func(t *testing.T) {
		owner, ownerURL, manifest := newFixture(t)
		seedChannelCLIAttempt(t, owner, "shein", "publish_product")
		require.NoError(t, owner.Exec(`UPDATE listing_submission_execution_attempts
			SET status='succeeded', evidence_kind='provider_response', evidence_outcome='succeeded',
			evidence_reference='fixture-provider-receipt', evidence_fingerprint=repeat('3',64),
			evidence_observed_at=now(), updated_at=now(), finished_at=now()`).Error)
		require.NoError(t, owner.Exec(`INSERT INTO listing_submission_official_receipts
			(organization_id,actor_id,member_id,attempt_id,intent_key,store_id,subject_id,kind,body_hash,body_json)
			VALUES ('org','actor','member','01910000-0000-7000-8000-000000000001','intent',
			'44444444-4444-4444-8444-444444444444','receipt','publish',repeat('6',64),'{"kind":"publish","target":{"Platform":"shein"}}')`).Error)
		// Start the delay only after the second CLI is queued behind this
		// installer. Startup skew must not turn this into two serial invocations.
		control := *ownerURL
		control.User = address.User
		fault := openChannelFixture(t, control.String())
		require.NoError(t, fault.Exec(`CREATE FUNCTION fixture_slow_channel_install() RETURNS event_trigger
		LANGUAGE plpgsql AS $$ BEGIN
			IF to_regclass('public.listing_shopify_dispatches_open') IS NOT NULL THEN
				FOR i IN 1..200 LOOP
					IF EXISTS (SELECT FROM pg_locks WHERE locktype='advisory'
						AND NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid))) THEN
						PERFORM pg_sleep(6);
						RETURN;
					END IF;
					PERFORM pg_sleep(0.025);
				END LOOP;
				RAISE EXCEPTION 'second maintainer did not queue';
			END IF;
		END $$;
		CREATE EVENT TRIGGER fixture_slow_install ON ddl_command_end
		WHEN TAG IN ('CREATE INDEX') EXECUTE FUNCTION fixture_slow_channel_install()`).Error)
		before := channelFixtureSnapshot(t, owner, true)
		results := make(chan string, 2)
		var jobs sync.WaitGroup
		for range 2 {
			jobs.Go(func() {
				out, err := run(ownerURL, manifest)
				results <- fmt.Sprintf("%v %s", err, strings.TrimSpace(out))
			})
		}
		jobs.Wait()
		close(results)
		var outcomes []string
		for result := range results {
			outcomes = append(outcomes, result)
		}
		require.ElementsMatch(t, []string{"<nil> Shopify channel protection prepared", "<nil> Existing Shopify channel protection verified"}, outcomes)
		require.Equal(t, before, channelFixtureSnapshot(t, owner, true))
		installed := channelFixtureSnapshot(t, owner, false)
		out, err := run(ownerURL, manifest)
		require.NoError(t, err, "%s", out)
		require.Contains(t, out, "Existing Shopify channel protection verified")
		require.Equal(t, installed, channelFixtureSnapshot(t, owner, false))
		runtimeURL := *ownerURL
		runtimeURL.User = url.UserPassword(acquisitionstore.RuntimeRole, "isolated-runtime")
		runtime := openChannelFixture(t, runtimeURL.String())
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, runtime, caps))
		require.NoError(t, officialstore.VerifyShopifyChannelSchema(ctx, runtime))
		t.Run("delivery cancellation while queued leaves the channel unchanged", func(t *testing.T) {
			lock := owner.Begin()
			require.NoError(t, lock.Error)
			defer lock.Rollback()
			require.NoError(t, lock.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error)
			wait, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := productsourcing.PrepareShopifyChannelTrial(wait, manifest, ownerURL.Path[1:], true)
				done <- err
			}()
			require.Eventually(t, func() bool {
				var queued bool
				return lock.Raw(`SELECT EXISTS (SELECT FROM pg_locks WHERE locktype='advisory'
					AND NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Row().Scan(&queued) == nil && queued
			}, 5*time.Second, 25*time.Millisecond)
			cancel()
			select {
			case err := <-done:
				require.ErrorContains(t, err, "Product maintenance lock unavailable")
			case <-time.After(2 * time.Second):
				t.Fatal("delivery ignored caller cancellation while waiting for the Product lock")
			}
			require.Equal(t, installed, channelFixtureSnapshot(t, owner, false))
		})
		for i := 0; i < 2; i++ {
			result, err := exec.CommandContext(ctx, binary, "--config", manifest, "--confirm-database", ownerURL.Path[1:], "--enable-shopify-delivery-trial").CombinedOutput()
			require.NoError(t, err, "%s", result)
			require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, runtime, caps))
			require.NoError(t, officialstore.VerifyShopifyChannelSchema(ctx, runtime))
			require.Equal(t, before, channelFixtureSnapshot(t, owner, true))
		}
		require.NoError(t, runtime.Exec("UPDATE listing_shopify_dispatches SET delivery_response_v1=NULL WHERE false").Error)
		require.Error(t, runtime.Exec("UPDATE listing_shopify_dispatches SET generation=1 WHERE false").Error)
	})

	for _, scenario := range []struct {
		name, sql, reason string
	}{
		{"partial", `CREATE TABLE listing_shopify_frozen_generations (id uuid PRIMARY KEY)`, "layout is partial or has drifted"},
		{"default grants", `ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO PUBLIC`, "unexpected grants or defaults"},
		{"runtime drift", `GRANT CREATE ON SCHEMA public TO source_acquisition_runtime`, "runtime permissions do not match"},
		{"ambiguous intent", `UPDATE listing_submission_official_intents SET body_json='{}'`, "ambiguous history"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			owner, target, manifest := newFixture(t)
			require.NoError(t, owner.Exec(scenario.sql).Error)
			before := channelFixtureSnapshot(t, owner, false)
			out, err := run(target, manifest)
			require.Error(t, err)
			require.Contains(t, out, scenario.reason)
			require.Equal(t, before, channelFixtureSnapshot(t, owner, false))
		})
	}

	t.Run("old Shopify attempt and live intent writer", func(t *testing.T) {
		owner, target, manifest := newFixture(t)
		writer := owner.Begin()
		require.NoError(t, writer.Error)
		require.NoError(t, writer.Exec("LOCK TABLE listing_submission_official_intents IN ROW EXCLUSIVE MODE").Error)
		out, err := run(target, manifest)
		require.NoError(t, writer.Rollback().Error)
		require.Error(t, err)
		require.Contains(t, out, "active Listing writes")
		seedChannelCLIAttempt(t, owner, "shopify", "create_shopify_draft")
		before := channelFixtureSnapshot(t, owner, false)
		out, err = run(target, manifest)
		require.Error(t, err)
		require.Contains(t, out, "existing Shopify history")
		require.Equal(t, before, channelFixtureSnapshot(t, owner, false))
	})

	t.Run("exact target and original owner", func(t *testing.T) {
		owner, target, manifest := newFixture(t)
		before := channelFixtureSnapshot(t, owner, false)
		wrong := *target
		wrong.Path = "/wrong_fixture_product"
		out, err := run(&wrong, manifest)
		require.Error(t, err)
		require.Contains(t, out, "exact existing Product target")
		wrong = *target
		wrong.User = address.User
		out, err = run(&wrong, writeChannelCLIManifest(t, &wrong, true))
		require.Error(t, err)
		require.Contains(t, out, "ownership mismatch")
		require.Equal(t, before, channelFixtureSnapshot(t, owner, false))
	})

	t.Run("failed final verification rolls back DDL and ACL", func(t *testing.T) {
		owner, target, manifest := newFixture(t)
		faultTarget := *target
		faultTarget.User = address.User
		fault := openChannelFixture(t, faultTarget.String())
		require.NoError(t, fault.Exec(`CREATE FUNCTION fixture_disallow_unsafe_final_state() RETURNS event_trigger
		LANGUAGE plpgsql AS $$ BEGIN
			IF to_regclass('public.listing_shopify_dispatches_open') IS NOT NULL THEN
				GRANT DELETE ON public.listing_shopify_dispatches TO PUBLIC;
			END IF;
		END $$;
		CREATE EVENT TRIGGER fixture_inject_grant ON ddl_command_end
		WHEN TAG IN ('CREATE INDEX') EXECUTE FUNCTION fixture_disallow_unsafe_final_state()`).Error)
		before := channelFixtureSnapshot(t, owner, false)
		out, err := run(target, manifest)
		require.Error(t, err)
		require.Contains(t, out, "installed Shopify protection did not verify")
		require.Equal(t, before, channelFixtureSnapshot(t, owner, false))
	})

	t.Run("same three names with a wrong index or key are rejected", func(t *testing.T) {
		for _, change := range []string{
			`DROP INDEX listing_shopify_dispatches_open; CREATE INDEX listing_shopify_dispatches_open
				ON listing_shopify_dispatches(organization_id,shop_key,generation) WHERE response_observed`,
			`ALTER TABLE listing_shopify_dispatches DROP CONSTRAINT listing_shopify_dispatches_pkey`,
		} {
			owner, target, manifest := newFixture(t)
			out, err := run(target, manifest)
			require.NoError(t, err, "%s", out)
			require.NoError(t, owner.Exec(change).Error)
			require.Error(t, officialstore.VerifyShopifyChannelSchema(ctx, owner))
			before := channelFixtureSnapshot(t, owner, false)
			out, err = run(target, manifest)
			require.Error(t, err)
			require.Contains(t, out, "layout is partial or has drifted")
			require.Equal(t, before, channelFixtureSnapshot(t, owner, false))
		}
	})
}

func openChannelFixture(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	handle, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := handle.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return handle
}

func writeChannelCLIManifest(t *testing.T, target *url.URL, shopify bool) string {
	t.Helper()
	password, _ := target.User.Password()
	raw, err := json.Marshal(map[string]any{
		"schemaVersion": 1, "collections": true, "supplyCompletionDrafts": true, "supplyChain": true,
		"supplyMarket": true, "dataServices": true, "shopifyChannelTrial": shopify,
		"database": map[string]any{"host": "127.0.0.1", "port": json.Number(target.Port()),
			"user": target.User.Username(), "password": password, "database": target.Path[1:]},
	})
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "product-owner.json")
	require.NoError(t, os.WriteFile(path, raw, 0600))
	return path
}

func channelFixtureSnapshot(t *testing.T, db *gorm.DB, originalOnly bool) string {
	t.Helper()
	var result string
	require.NoError(t, db.Raw(`SELECT md5(concat_ws('|',
		(SELECT string_agg(c.oid::text||':'||c.relname||':'||c.relowner::text||':'||coalesce(c.relacl::text,'')||':'||
			coalesce((SELECT string_agg(coalesce(a.attacl::text,''),',' ORDER BY a.attnum) FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0),''),',' ORDER BY c.oid)
			FROM pg_class c WHERE c.relnamespace='public'::regnamespace AND c.relkind IN ('r','i')
			AND (NOT ? OR NOT starts_with(c.relname,'listing_shopify_'))),
		(SELECT string_agg(xmin::text||':'||row_to_json(r)::text,',' ORDER BY product_key) FROM product_snapshot_versions r),
		(SELECT string_agg(xmin::text||':'||row_to_json(r)::text,',' ORDER BY intent_key) FROM listing_submission_official_intents r),
		(SELECT string_agg(xmin::text||':'||row_to_json(r)::text,',' ORDER BY attempt_id) FROM listing_submission_official_receipts r),
		(SELECT string_agg(xmin::text||':'||row_to_json(r)::text,',' ORDER BY attempt_id) FROM listing_submission_execution_attempts r)))`, originalOnly).Row().Scan(&result))
	require.NotEmpty(t, result)
	return result
}

func seedChannelCLIFacts(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`INSERT INTO product_snapshot_versions VALUES ('org','product',1,'publication',repeat('1',64),'{"title":"retained synthetic product"}');
		INSERT INTO product_collection_batches VALUES ('org','actor','member','11111111-1111-4111-8111-111111111111','retained','own',1,now(),NULL);
		INSERT INTO product_collection_items VALUES ('org','actor','member','22222222-2222-4222-8222-222222222222','11111111-1111-4111-8111-111111111111','product','publication',1,'own','operation',1,now(),NULL);
		INSERT INTO listing_preparations VALUES ('org','actor','member','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444',repeat('2',64),'{}','11111111-1111-4111-8111-111111111111',1,'retained',1,1,now());
		INSERT INTO listing_preparation_sources VALUES ('org','actor','member','55555555-5555-4555-8555-555555555555','33333333-3333-4333-8333-333333333333','22222222-2222-4222-8222-222222222222',1,'product','publication',1,'own','operation');
		INSERT INTO listing_target_records (organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,revision,input_hash,body_hash,body_json,created_at)
			VALUES ('org','actor','member','66666666-6666-4666-8666-666666666666','77777777-7777-4777-8777-777777777777','55555555-5555-4555-8555-555555555555',
			'44444444-4444-4444-8444-444444444444','shein-us',1,repeat('4',64),repeat('5',64),'{}',now());
		INSERT INTO listing_submission_official_intents VALUES ('org','actor','member','intent','66666666-6666-4666-8666-666666666666','publish',repeat('4',64),repeat('6',64),'{"kind":"publish","target":{"Platform":"shein"}}')`).Error)
}

func seedChannelCLIAttempt(t *testing.T, db *gorm.DB, platform, action string) {
	t.Helper()
	require.NoError(t, db.Exec(`INSERT INTO listing_submission_execution_attempts
		(organization_id,attempt_id,intent_key,platform,store_id,subject_id,action,payload_fingerprint,provider_execution_key,status,
		fence_epoch,claim_token_hash,claim_owner_id,lease_expires_at,created_at,updated_at)
		VALUES ('org','01910000-0000-7000-8000-000000000001','intent',?,'store','product',?,repeat('1',64),
		'subk1_v1_' || encode(sha256(int8send(octet_length('task-processor/submission/provider-execution/v1')::bigint) ||
			convert_to('task-processor/submission/provider-execution/v1','UTF8') || int8send(3) || convert_to('org','UTF8') ||
			int8send(6) || convert_to('intent','UTF8')),'hex'),
		'claimed',1,repeat('2',64),'worker',now()+interval '1 minute',now(),now())`, platform, action).Error)
}
