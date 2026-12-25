package podapp

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSupplierBindingPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, e := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("podcatalog_binding_fixture"), tcpostgres.WithUsername("pod_catalog_owner"), tcpostgres.WithPassword("isolated-catalog-test"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
	dsn, e := c.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, e)
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, e)
	pool, e := db.DB()
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, podstore.InstallSupplierBindingSchema(db))
	repo, e := podstore.NewSupplierBindingRepository(ctx, db)
	require.NoError(t, e)
	svc, _, auth, sends := newTestBinding(t)
	svc.store = repo
	cmd := pod.SupplierBindingCommand{Provider: "printify", ExpectedRevision: "0", OperationID: uuid.NewString(), Action: "save", Token: "fixture-printify-secret"}
	b, e := svc.Configure(ctx, cmd)
	require.NoError(t, e)
	require.Zero(t, *sends)
	read, e := repo.ReadBinding(ctx, auth.scope.OrganizationID, b.Provider, false)
	require.NoError(t, e)
	require.Empty(t, read.Ciphertext)
	require.Empty(t, read.KeyID)
	sealed, e := repo.ReadBinding(ctx, auth.scope.OrganizationID, b.Provider, true)
	require.NoError(t, e)
	require.NotEmpty(t, sealed.Ciphertext)
	require.NotContains(t, sealed.Ciphertext, cmd.Token)
	// A restart reuses the same sealed current row with no startup egress.
	key := uuid.NewString()
	sel := CatalogAccountSelection{b.Provider, b.AccountID, b.Revision}
	v, e := svc.Verify(ctx, sel, key, "0")
	require.NoError(t, e)
	require.True(t, v.Binding.Verified)
	require.Equal(t, 1, *sends)
	same, e := svc.Verify(ctx, sel, key, "0")
	require.NoError(t, e)
	require.Nil(t, same.Page)
	require.Equal(t, 1, *sends)
	m, e := repo.ReadBinding(ctx, auth.scope.OrganizationID, b.Provider, true)
	require.NoError(t, e)
	require.Equal(t, sealed.Ciphertext, m.Ciphertext, "test claim and completion never replace sealed credential")
	// A second explicit test at same revision advances generation; earlier keys
	// cannot become new tests even when the original binding revision is unchanged.
	_, e = svc.Verify(ctx, sel, uuid.NewString(), "1")
	require.NoError(t, e)
	require.Equal(t, 2, *sends)
	_, e = svc.Verify(ctx, sel, key, "0")
	require.ErrorIs(t, e, pod.ErrConflict)
	require.Equal(t, 2, *sends)
	// Two same-key verifiers share the original claim before the supplier response.
	var simultaneous atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	two, e := NewSupplierBindings(auth, repo, svc.protection, transportFuncCatalog(func(r *http.Request) (*http.Response, error) {
		if simultaneous.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, pod.ErrUnavailable
		}
		return catalogReply(`[{"id":6,"title":"Tee"}]`), nil
	}), time.Now)
	require.NoError(t, e)
	testKey := uuid.NewString()
	result := make(chan error, 1)
	go func() { _, err := two.Verify(ctx, sel, testKey, "2"); result <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("fixture did not reach dispatch")
	}
	uncertain, e := two.Verify(ctx, sel, testKey, "2")
	require.NoError(t, e)
	require.Equal(t, "checking", uncertain.Binding.TestState)
	require.Nil(t, uncertain.Page)
	require.EqualValues(t, 1, simultaneous.Load())
	close(release)
	require.NoError(t, <-result)
	// a sealed record copied under a different AAD cannot decrypt.
	other := m
	other.OrganizationID = "another-org"
	_, e = svc.open(other)
	require.Error(t, e)
	require.NoError(t, db.Exec("ALTER TABLE public.product_pod_supplier_connections DROP CONSTRAINT pod_supplier_proof, ADD CONSTRAINT pod_supplier_proof CHECK (true)").Error)
	require.Error(t, podstore.VerifySupplierBindingSchema(ctx, db), "same name is not the original check contract")
}
