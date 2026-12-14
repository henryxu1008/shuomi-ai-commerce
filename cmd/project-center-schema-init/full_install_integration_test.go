//go:build integration

package main

import (
	"context"
	"net/url"
	"testing"
	"time"

	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFullInstallRequiresExactEmptyTarget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, "postgres:17.2-alpine", tcpostgres.WithDatabase("projects_fixture"), tcpostgres.WithUsername("fixture_owner"), tcpostgres.WithPassword("fixture-only"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	raw, err := admin.DB()
	require.NoError(t, err)
	defer raw.Close()
	require.NoError(t, admin.Exec("CREATE ROLE ai_projects_owner LOGIN PASSWORD 'fixture'; ALTER DATABASE projects_fixture OWNER TO ai_projects_owner").Error)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.User = url.UserPassword("ai_projects_owner", "fixture")
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	require.NoError(t, admin.Exec("CREATE ROLE ai_projects_runtime LOGIN PASSWORD 'fixture' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; REVOKE ALL ON DATABASE projects_fixture FROM PUBLIC; GRANT CONNECT ON DATABASE projects_fixture TO ai_projects_runtime").Error)
	var addr string
	var port int
	require.NoError(t, db.Raw("SELECT host(inet_server_addr()), inet_server_port()").Row().Scan(&addr, &port))
	target := fullInstallTarget{database: "projects_fixture", address: addr, port: port, owner: "ai_projects_owner"}
	wrong := target
	wrong.database = "other_database"
	require.Error(t, installFull(ctx, db, wrong))
	wrong = target
	wrong.owner = "other_owner"
	require.Error(t, installFull(ctx, db, wrong))
	wrong = target
	wrong.port++
	require.Error(t, installFull(ctx, db, wrong))
	require.NoError(t, admin.Exec("ALTER ROLE ai_projects_runtime CREATEDB").Error)
	require.Error(t, installFull(ctx, db, target))
	require.NoError(t, admin.Exec("ALTER ROLE ai_projects_runtime NOCREATEDB").Error)
	var exists bool
	require.NoError(t, db.Raw("SELECT to_regnamespace('ai_workbench_projects') IS NOT NULL").Scan(&exists).Error)
	require.False(t, exists)
	require.NoError(t, db.Exec("CREATE TABLE public.existing_fact(id integer)").Error)
	require.Error(t, installFull(ctx, db, target))
	require.NoError(t, db.Raw("SELECT to_regnamespace('ai_workbench_projects') IS NOT NULL").Scan(&exists).Error)
	require.False(t, exists)
	require.NoError(t, db.Exec("DROP TABLE public.existing_fact").Error)
	require.NoError(t, installFull(ctx, db, target))
	u.User = url.UserPassword(store.RuntimeRole, "fixture")
	runtimeDB, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	require.NoError(t, err)
	conn, err := runtimeDB.DB()
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, store.VerifySchema(ctx, runtimeDB))
	require.Error(t, installFull(ctx, db, target), "full installation must never silently repair an existing database")
}
