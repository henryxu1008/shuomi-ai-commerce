package main

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	storeschema "github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/storecenter"
	observationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storeobservations"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	o "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/observations"
	"github.com/stretchr/testify/require"
	pg "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// A disposable fixture reproduces the retained SELECT-only read boundary;
// no serving constructor installs a schema, changes roles or grants writes.
func TestRetainedObservationHistoryReadOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	c, err := pg.Run(ctx, "postgres:17.2-alpine", pg.WithDatabase("isolated_history_tests"), pg.WithUsername("test_admin"), pg.WithPassword("isolated-admin"), pg.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	admin := openCoreAlignmentDB(t, dsn)
	require.NoError(t, admin.Exec(`CREATE ROLE store_center_owner LOGIN PASSWORD 'isolated-owner' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE store_center_runtime LOGIN PASSWORD 'isolated-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	name := "store_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, admin.Exec("CREATE DATABASE "+name+" OWNER store_center_owner").Error)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	setup := openCoreAlignmentDB(t, u.String())
	require.NoError(t, setup.Exec("REVOKE ALL ON DATABASE "+name+" FROM PUBLIC; REVOKE ALL ON SCHEMA public FROM PUBLIC").Error)
	u.User = url.UserPassword("store_center_owner", "isolated-owner")
	owner := openCoreAlignmentDB(t, u.String())
	require.NoError(t, storeschema.Migrate(ctx, owner))
	require.NoError(t, grantStoreRuntime(ctx, owner))
	require.NoError(t, installShopifyStoreSchema(ctx, owner))
	require.NoError(t, storeschema.InstallOperationsCockpit(ctx, owner))
	require.NoError(t, observationstore.Install(ctx, owner))
	require.NoError(t, owner.Exec(`GRANT USAGE ON SCHEMA store_observations TO store_center_runtime;
GRANT SELECT ON store_observations.commands,store_observations.syncs,store_observations.records,store_observations.heads TO store_center_runtime`).Error)
	u.User = url.UserPassword("store_center_runtime", "isolated-runtime")
	serving := openCoreAlignmentDB(t, u.String())
	history := storecenter.RetainedShopifyObservationHistoryCapabilities()
	full := history
	full.ObservationHistory = false
	full.Observations = true
	base := history
	base.ObservationHistory = false
	check := func() {
		require.NoError(t, storecenter.VerifyCurrentSchemaForCapabilities(ctx, serving, history))
		require.NoError(t, storecenter.VerifyRuntimePermissionsForCapabilities(ctx, serving, history))
		require.Error(t, storecenter.VerifyRuntimePermissionsForCapabilities(ctx, serving, base))
		require.Error(t, storecenter.VerifyRuntimePermissionsForCapabilities(ctx, serving, full))
		require.Error(t, observationstore.VerifyRuntime(ctx, serving))
		repo, err := observationstore.NewHistoryRepository(ctx, serving)
		require.NoError(t, err)
		read, err := repo.List(ctx, "org", o.Query{Kind: o.Products, Limit: 20, Sources: map[string]string{}})
		require.NoError(t, err)
		require.Empty(t, read.Items)
		for _, table := range []string{"commands", "syncs", "records", "heads"} {
			require.NoError(t, serving.Exec("SELECT * FROM store_observations."+table).Error)
			require.Error(t, serving.Exec("DELETE FROM store_observations."+table).Error)
			require.Error(t, serving.Exec("UPDATE store_observations."+table+" SET organization_id='changed'").Error)
		}
	}
	check()
	for _, drift := range []struct{ change, undo string }{
		{"GRANT INSERT ON store_observations.commands TO store_center_runtime", "REVOKE INSERT ON store_observations.commands FROM store_center_runtime"},
		{"GRANT SELECT(actor_id) ON store_observations.commands TO test_admin", "REVOKE SELECT(actor_id) ON store_observations.commands FROM test_admin"},
		{"REVOKE SELECT ON store_observations.commands FROM store_center_runtime", "GRANT SELECT ON store_observations.commands TO store_center_runtime"},
		{"ALTER TABLE store_observations.syncs ADD COLUMN unexpected integer", "ALTER TABLE store_observations.syncs DROP COLUMN unexpected"},
	} {
		require.NoError(t, owner.Exec(drift.change).Error)
		require.Error(t, storecenter.VerifyRuntimePermissionsForCapabilities(ctx, serving, history), drift.change)
		require.NoError(t, owner.Exec(drift.undo).Error)
	}
	check()
	require.NoError(t, owner.Exec(`INSERT INTO store_observations.commands VALUES ('org','00000000-0000-4000-8000-000000000001','actor','member','00000000-0000-4000-8000-000000000002',repeat('a',64),'{}',now());
INSERT INTO store_observations.syncs(organization_id,store_id,id,command_id,actor_id,member_id,command_key,kind,generation,revision,status,binding,progress,created_at)
VALUES ('org','00000000-0000-4000-8000-000000000003','00000000-0000-4000-8000-000000000004','00000000-0000-4000-8000-000000000001','actor','member',repeat('a',64),'products',1,1,'completed','{}','{}',now());`).Error)
	check()
	for _, status := range []string{"pending", "running"} {
		require.NoError(t, owner.Exec("UPDATE store_observations.syncs SET status=?", status).Error)
		require.Error(t, storecenter.VerifyRuntimePermissionsForCapabilities(ctx, serving, history))
	}
	require.NoError(t, owner.Exec("UPDATE store_observations.syncs SET status='completed'").Error)
	check()
}
