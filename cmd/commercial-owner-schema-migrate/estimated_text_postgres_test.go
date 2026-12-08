//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresEstimatedTextSchemaAndRuntimeGrantsCommitTogether(t *testing.T) {
	if runtime.GOOS == "windows" && os.Getenv("DOCKER_HOST") == "" {
		t.Setenv("DOCKER_HOST", "npipe:////./pipe/dockerDesktopLinuxEngine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("commercial"), tcpostgres.WithUsername("commercial_test_owner"), tcpostgres.WithPassword("schema-preparation-fixture"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	owner, err := gorm.Open(postgres.Open(dsn))
	require.NoError(t, err)
	pool, err := owner.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, owner.Exec("CREATE DATABASE money").Error)
	require.NoError(t, owner.Exec("CREATE ROLE referral_runtime NOLOGIN").Error)
	require.NoError(t, owner.Exec("CREATE ROLE money_owner_runtime NOLOGIN").Error)

	endpoint, err := url.Parse(dsn)
	require.NoError(t, err)
	port, err := strconv.Atoi(endpoint.Port())
	require.NoError(t, err)
	dir := t.TempDir()
	writeManifest := func(database string) string {
		password, _ := endpoint.User.Password()
		body, err := json.Marshal(schemaOwnerManifest{Host: endpoint.Hostname(), Port: port, User: endpoint.User.Username(), Password: password, Database: database, MaxConnections: 2, MaxIdleConnections: 1})
		require.NoError(t, err)
		path := filepath.Join(dir, database+".json")
		require.NoError(t, os.WriteFile(path, body, 0600))
		return path
	}
	commercialManifest, moneyManifest := writeManifest("commercial"), writeManifest("money")

	require.ErrorContains(t, run(commercialManifest, moneyManifest), "grant commercial runtime table access")
	require.False(t, owner.Migrator().HasTable("saas_model_text_risk_controls"))
	require.False(t, owner.Migrator().HasTable("saas_model_text_risk_holds"))

	require.NoError(t, owner.Exec("CREATE ROLE commercial_owner_runtime LOGIN PASSWORD 'estimated-runtime-fixture'").Error)
	require.NoError(t, run(commercialManifest, moneyManifest))
	endpoint.User = url.UserPassword("commercial_owner_runtime", "estimated-runtime-fixture")
	limited, err := gorm.Open(postgres.Open(endpoint.String()))
	require.NoError(t, err)
	limitedPool, err := limited.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = limitedPool.Close() })
	require.NoError(t, orgresourceadapter.VerifyRuntimePermissions(ctx, limited))
	require.NoError(t, run(commercialManifest, moneyManifest))
}
