package routeconfigstore

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
)

var (
	routeTestOwnerSetup sync.Mutex
	sharedRoutePostgres *tcpostgres.PostgresContainer
	sharedRouteDSN      = sync.OnceValues(func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var err error
		sharedRoutePostgres, err = startRoutePostgres(ctx)
		if err != nil {
			return "", err
		}
		return sharedRoutePostgres.ConnectionString(ctx, "sslmode=disable")
	})
)

func TestMain(m *testing.M) {
	code := m.Run()
	if err := terminateRoutePostgres(sharedRoutePostgres); err != nil {
		fmt.Fprintln(os.Stderr, "clean up shared route configuration PostgreSQL:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func fixture(t *testing.T) (*gorm.DB, *Store) {
	t.Helper()
	return routeFixture(t, sharedRouteDSN)
}

// Keep tests that change cluster-wide roles or inspect cluster-wide locks on
// the original per-test container path. Both paths honor the explicit test DSN.
func clusterFixture(t *testing.T) (*gorm.DB, *Store) {
	t.Helper()
	return routeFixture(t, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		container, err := startRoutePostgres(ctx)
		t.Cleanup(func() {
			if err := terminateRoutePostgres(container); err != nil {
				t.Errorf("clean up route configuration PostgreSQL: %v", err)
			}
		})
		if err != nil {
			return "", err
		}
		return container.ConnectionString(ctx, "sslmode=disable")
	})
}

func routeFixture(t *testing.T, containerDSN func() (string, error)) (*gorm.DB, *Store) {
	t.Helper()
	dsn := os.Getenv("ISSUE830_TEST_DSN")
	if dsn == "" {
		if os.Getenv("CI") == "" {
			t.Skip("requires task-isolated PostgreSQL ISSUE830_TEST_DSN; CI uses an owned testcontainer")
		}
		var err error
		dsn, err = containerDSN()
		require.NoError(t, err)
	}

	address, err := url.Parse(dsn)
	require.NoError(t, err)
	if address.Hostname() == "localhost" {
		address.Host = "127.0.0.1:" + address.Port()
	}
	require.Equal(t, "127.0.0.1", address.Hostname())
	root := openRouteFixturePool(t, address.String())

	require.NoError(t, ensureRouteTestOwner(root))
	name := "route830_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, root.Exec("CREATE DATABASE "+name+" OWNER product_agent_owner").Error)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := root.WithContext(ctx).Exec("DROP DATABASE " + name + " WITH (FORCE)").Error; err != nil {
			t.Errorf("drop route configuration test database %s: %v", name, err)
		}
	})

	address.Path = "/" + name
	db := openRouteFixturePool(t, address.String())
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		return channelstore.EnsureSchema(context.Background(), tx)
	}))
	require.NoError(t, InstallSchema(context.Background(), db))
	store, err := New(db)
	require.NoError(t, err)
	return db, store
}

func ensureRouteTestOwner(root *gorm.DB) error {
	routeTestOwnerSetup.Lock()
	defer routeTestOwnerSetup.Unlock()
	return root.Exec("DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='product_agent_owner') THEN CREATE ROLE product_agent_owner NOLOGIN; END IF; END $$").Error
}

func openRouteFixturePool(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Errorf("close route configuration test database: %v", err)
		}
	})
	return db
}

func startRoutePostgres(ctx context.Context) (*tcpostgres.PostgresContainer, error) {
	return tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("postgres"),
		tcpostgres.WithUsername("postgres"), tcpostgres.WithPassword("fixture830"), tcpostgres.BasicWaitStrategies())
}

func terminateRoutePostgres(container *tcpostgres.PostgresContainer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return testcontainers.TerminateContainer(container, testcontainers.StopContext(ctx))
}
