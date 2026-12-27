package currentapplication

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestModuleInspectionDoesNotStartRuntimeOrOpenMissingOwners(t *testing.T) {
	calls := 0
	got := InspectModules(context.Background(), &Config{}, func(context.Context, DatabaseConfig) (*gorm.DB, func(), error) {
		calls++
		t.Fatal("missing owner must not be opened")
		return nil, nil, nil
	})
	raw, e := json.Marshal(got)
	require.NoError(t, e)
	require.Contains(t, string(raw), "aiWorkbench")
	require.Zero(t, calls)
	for _, m := range got {
		require.False(t, m.Ready)
		require.NotEqual(t, "verified", m.Installed)
	}
}
func TestProductInspectionConsumesCurrentPermissionOwnerAndRejectsBroadGrants(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	cfg := &Config{ProductCollections: true, ProductAcquisitionDatabase: &DatabaseConfig{}, SupplyChain: &SupplyChainConfig{}}
	opens, closes := 0, 0
	open := func(context.Context, DatabaseConfig) (*gorm.DB, func(), error) {
		opens++
		return db, func() { closes++ }, nil
	}
	for round := 1; round <= 2; round++ {
		mock.ExpectQuery("(?s).*has_table_privilege.*").WillReturnRows(sqlmock.NewRows([]string{"current_user", "required", "forbidden"}).AddRow("source_acquisition_runtime", true, true))
		rows := InspectModules(context.Background(), cfg, open)
		require.Equal(t, round, opens)
		require.Equal(t, opens, closes)
		for _, id := range []string{"productCollections", "acquisitionPlans", "supplyCompletionDrafts", "supplyChain"} {
			m := inspectedModule(t, rows, id)
			require.Equal(t, id == "productCollections" || id == "supplyChain", m.Enabled)
			require.Equal(t, "rejected", m.CheckStatus)
			require.Equal(t, "unverified", m.Installed)
			require.False(t, m.Ready)
		}
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func inspectedModule(t *testing.T, rows []ModuleInspection, id string) ModuleInspection {
	t.Helper()
	for _, m := range rows {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("missing module %q", id)
	return ModuleInspection{}
}

func TestResearchInspectionReportsMissingOwnersWithoutOpeningResearch(t *testing.T) {
	cfg := &Config{MarketResearch: &ResearchConfig{Database: DatabaseConfig{
		Host: "127.0.0.1", Port: 15432, User: "product_research_runtime", Password: "fixture-only", Database: "product", MaxConnections: 1,
	}}}
	rows := InspectModules(context.Background(), cfg, func(context.Context, DatabaseConfig) (*gorm.DB, func(), error) {
		t.Fatal("missing dependencies must not open the research pool")
		return nil, nil, nil
	})
	m := inspectedModule(t, rows, "marketResearch")
	require.True(t, m.Configured)
	require.True(t, m.Enabled)
	require.False(t, m.Ready)
	require.Equal(t, "unverified", m.Installed)
	require.Equal(t, "unavailable", m.CheckStatus)
	for _, id := range []string{"projectCenter", "productCollections", "dataServices"} {
		require.Contains(t, m.Note, inspectedModule(t, rows, id).Label)
	}
	require.NotContains(t, m.Note, cfg.MarketResearch.Database.Password)
}
