//go:build integration

package main

import (
	"context"
	"testing"
	"time"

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
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	require.NoError(t, db.Exec("CREATE ROLE ai_projects_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; REVOKE ALL ON DATABASE projects_fixture FROM PUBLIC; GRANT CONNECT ON DATABASE projects_fixture TO ai_projects_runtime").Error)
	var addr string
	var port int
	require.NoError(t, db.Raw("SELECT host(inet_server_addr()), inet_server_port()").Row().Scan(&addr, &port))
	target := fullInstallTarget{database: "projects_fixture", address: addr, port: port, owner: "fixture_owner"}
	wrong := target
	wrong.database = "other_database"
	require.Error(t, installFull(ctx, db, wrong))
	wrong = target
	wrong.owner = "other_owner"
	require.Error(t, installFull(ctx, db, wrong))
	wrong = target
	wrong.port++
	require.Error(t, installFull(ctx, db, wrong))
	require.NoError(t, db.Exec("ALTER ROLE ai_projects_runtime CREATEDB").Error)
	require.Error(t, installFull(ctx, db, target))
	require.NoError(t, db.Exec("ALTER ROLE ai_projects_runtime NOCREATEDB").Error)
	var exists bool
	require.NoError(t, db.Raw("SELECT to_regnamespace('ai_workbench_projects') IS NOT NULL").Scan(&exists).Error)
	require.False(t, exists)
	require.NoError(t, db.Exec("CREATE TABLE public.existing_fact(id integer)").Error)
	require.Error(t, installFull(ctx, db, target))
	require.NoError(t, db.Raw("SELECT to_regnamespace('ai_workbench_projects') IS NOT NULL").Scan(&exists).Error)
	require.False(t, exists)
	require.NoError(t, db.Exec("DROP TABLE public.existing_fact").Error)
	require.NoError(t, installFull(ctx, db, target))
	require.Error(t, installFull(ctx, db, target), "full installation must never silently repair an existing database")
}
