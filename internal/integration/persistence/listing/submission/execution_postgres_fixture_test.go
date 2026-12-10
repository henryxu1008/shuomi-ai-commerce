package submissionpersistence

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	sharedExecutionPostgres *tcpostgres.PostgresContainer
	executionDatabaseID     atomic.Uint64
	executionPostgresDSN    = sync.OnceValues(func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		container, err := startExecutionPostgres(ctx)
		sharedExecutionPostgres = container
		if err != nil {
			return "", err
		}
		return container.ConnectionString(ctx, "sslmode=disable")
	})
)

func TestMain(m *testing.M) {
	code := m.Run()
	if err := terminateExecutionPostgres(sharedExecutionPostgres); err != nil {
		fmt.Fprintln(os.Stderr, "clean up shared execution PostgreSQL:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

// openExecutionTestDatabase shares the server only. Each caller starts with a
// fresh database and pool. Tests that mutate cluster state or need a dedicated
// server use openExecutionPostgres.
func openExecutionTestDatabase(t *testing.T, ctx context.Context) *gorm.DB {
	t.Helper()
	adminDSN, err := executionPostgresDSN()
	require.NoError(t, err)

	admin := openExecutionDatabase(t, adminDSN)
	name := fmt.Sprintf("submission_kernel_%d", executionDatabaseID.Add(1))
	require.NoError(t, admin.WithContext(ctx).Exec("CREATE DATABASE "+name).Error)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := admin.WithContext(ctx).Exec("DROP DATABASE " + name).Error; err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})

	dsn, err := url.Parse(adminDSN)
	require.NoError(t, err)
	dsn.Path = "/" + name
	return openExecutionDatabase(t, dsn.String())
}

func openExecutionPostgres(t *testing.T, ctx context.Context) *gorm.DB {
	t.Helper()
	container, err := startExecutionPostgres(ctx)
	t.Cleanup(func() {
		if err := terminateExecutionPostgres(container); err != nil {
			t.Errorf("clean up execution PostgreSQL: %v", err)
		}
	})
	require.NoError(t, err)
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	return openExecutionDatabase(t, dsn)
}

func startExecutionPostgres(ctx context.Context) (*tcpostgres.PostgresContainer, error) {
	return tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("submission_kernel"),
		tcpostgres.WithUsername("submission_kernel"),
		tcpostgres.WithPassword("submission_kernel"),
		tcpostgres.BasicWaitStrategies(),
	)
}

func terminateExecutionPostgres(container *tcpostgres.PostgresContainer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return testcontainers.TerminateContainer(container, testcontainers.StopContext(ctx))
}

func openExecutionDatabase(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(8)
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close execution database: %v", err)
		}
	})
	return db
}
