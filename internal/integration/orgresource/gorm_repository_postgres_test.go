//go:build integration

package orgresourceadapter

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

func TestPostgresWelcomeGrantConcurrentSourceReplayMintsOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx,
		"postgres:16-alpine",
		tcpostgres.WithDatabase("orgresource"),
		tcpostgres.WithUsername("orgresource"),
		tcpostgres.WithPassword("orgresource"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	repository, err := NewGormRepository(db, TransactionConfig{
		LockTimeout:        time.Second,
		StatementTimeout:   3 * time.Second,
		TransactionTimeout: 5 * time.Second,
		TotalRetryBudget:   20 * time.Second,
		MaxAttempts:        12,
	})
	if err != nil {
		t.Fatal(err)
	}
	service, err := orgresource.NewService(repository, &mutableEligibilityVerifier{approval: orgresource.WelcomeGrantApproval{
		OrganizationID: "org-postgres",
		EvidenceID:     "bootstrap:org-postgres:v1",
		ApprovedAt:     time.Date(2026, 9, 4, 1, 2, 3, 0, time.UTC),
	}}, allowWelcomeGrantAuthorizer{})
	if err != nil {
		t.Fatal(err)
	}
	principal := orgresource.Principal{ID: "onboarding-worker", Kind: orgresource.PrincipalTrustedProvisioning}

	const callers = 12
	results := make(chan orgresource.WelcomeGrantResult, callers)
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for index := 0; index < callers; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			result, callErr := service.GrantWelcomeStoreRenewalPeriod(ctx, orgresource.GrantWelcomeStoreRenewalPeriodInput{
				OrganizationID: "org-postgres",
				OperationID:    fmt.Sprintf("operation-%02d", index),
				Principal:      principal,
			})
			results <- result
			errs <- callErr
		}(index)
	}
	wg.Wait()
	close(results)
	close(errs)
	for callErr := range errs {
		if callErr != nil {
			t.Fatalf("concurrent welcome grant: %v", callErr)
		}
	}
	fresh := 0
	for result := range results {
		if !result.Replayed {
			fresh++
		}
		if result.Snapshot.BalanceAfter != "1" || result.Snapshot.Quantity != "1" {
			t.Fatalf("result = %#v", result)
		}
	}
	if fresh != 1 {
		t.Fatalf("fresh grants = %d, want 1", fresh)
	}
	assertTableCount(t, db, "saas_organization_resource_operations", 1)
	assertTableCount(t, db, "saas_organization_resource_source_claims", 1)
	assertTableCount(t, db, "saas_organization_resource_events", 1)
	assertTableCount(t, db, "saas_organization_resource_audit_logs", 1)
	var available int64
	if err := db.Table("saas_organization_resource_buckets").Select("available").
		Where("organization_id = ? AND resource_type = ?", "org-postgres", orgresource.ResourceStoreRenewalPeriod).
		Scan(&available).Error; err != nil {
		t.Fatal(err)
	}
	if available != 1 {
		t.Fatalf("available = %d, want 1", available)
	}

}

func init() {
	if runtime.GOOS == "windows" && os.Getenv("DOCKER_HOST") == "" {
		_ = os.Setenv("DOCKER_HOST", "npipe:////./pipe/dockerDesktopLinuxEngine")
	}
}

func TestPostgresResourceRuntimeMonthlyLimitPermissions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("orgresource"), tcpostgres.WithUsername("orgresource"), tcpostgres.WithPassword("orgresource"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	owner, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := owner.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, AutoMigrate(owner))
	require.NoError(t, VerifyQuantitySchema(ctx, owner))
	require.Error(t, owner.Exec(`INSERT INTO saas_organization_resource_buckets (organization_id,resource_type,available,created_at,updated_at) VALUES ('missing-unit','ai_point',100,now(),now())`).Error, "a raw writer cannot omit the AI quantity unit")
	require.Error(t, owner.Exec(`INSERT INTO saas_organization_resource_buckets (organization_id,resource_type,quantity_unit,available,created_at,updated_at) VALUES ('old-unit','ai_point','point',100,now(),now())`).Error, "a raw writer cannot mix whole points into this schema")

	// This role exists only in this test's dedicated, disposable cluster.
	require.NoError(t, owner.Exec(`CREATE ROLE commercial_owner_runtime LOGIN PASSWORD 'controlled-test-only'`).Error)
	for _, statement := range []string{
		`REVOKE CREATE ON SCHEMA public FROM PUBLIC`,
		`GRANT USAGE ON SCHEMA public TO commercial_owner_runtime`,
		`GRANT SELECT,INSERT,UPDATE ON saas_organization_resource_buckets,saas_organization_resource_operations,saas_organization_resource_reservations,saas_organization_resource_debts,saas_member_ai_point_limits,saas_member_ai_point_months,saas_member_resource_positions TO commercial_owner_runtime`,
		`GRANT SELECT,INSERT ON saas_organization_resource_source_claims,saas_organization_resource_events,saas_organization_resource_audit_logs TO commercial_owner_runtime`,
		`GRANT USAGE,SELECT ON SEQUENCE saas_organization_resource_audit_logs_id_seq TO commercial_owner_runtime`,
	} {
		require.NoError(t, owner.Exec(statement).Error)
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.User = url.UserPassword(RuntimeRole, "controlled-test-only")
	runtimeDB, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	runtimePool, err := runtimeDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = runtimePool.Close() })
	require.Error(t, VerifyRuntimePermissions(ctx, runtimeDB), "a prepared estimate schema requires its scoped grants")
	for _, statement := range []string{
		`GRANT SELECT ON TABLE saas_model_text_risk_controls TO commercial_owner_runtime`,
		`GRANT UPDATE (tripped) ON TABLE saas_model_text_risk_controls TO commercial_owner_runtime`,
		`GRANT SELECT, INSERT ON TABLE saas_model_text_risk_holds TO commercial_owner_runtime`,
		`GRANT UPDATE (closed_at, platform_micropoints) ON TABLE saas_model_text_risk_holds TO commercial_owner_runtime`,
	} {
		require.NoError(t, owner.Exec(statement).Error)
	}
	require.NoError(t, VerifyRuntimePermissions(ctx, runtimeDB))
	t.Run("estimated_text_reservation_and_settlement", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Microsecond)
		_, recorder, _, authorizer, fact := modelPointFixtureWithDatabases(t, owner, owner, now, aicapability.OperationProductContentDecision)
		fact = estimatedModelInvocationFixture(t, owner, fact, 86400)
		repo, err := NewGormModelInvocationRepository(runtimeDB, TransactionConfig{}, recorder, authorizer)
		require.NoError(t, err)
		recorder.SetUsageSettler(repo)
		acquired, err := recorder.ClaimInvocation(ctx, fact)
		require.NoError(t, err)
		require.True(t, acquired)
		require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 10, fact.StartedAt))
		require.NoError(t, repo.AuthorizeEstimatedTextSend(ctx, fact))

		fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationSucceeded, true, time.Now().UTC().Truncate(time.Microsecond)
		fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 14, 1, 15
		fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: 14, OutputText: 1}
		require.NoError(t, recorder.RecordInvocation(ctx, fact))
		require.NoError(t, repo.ConfirmModelInvocationSettlement(ctx, fact.TenantID, fact.InvocationID, fact.AgentRunID))
		var hold modelTextRiskHoldRow
		require.NoError(t, runtimeDB.Take(&hold).Error)
		require.EqualValues(t, 5_000_000, hold.PlatformMicropoints)
		require.NotNil(t, hold.ClosedAt)
		var control modelTextRiskControlRow
		require.NoError(t, runtimeDB.Take(&control).Error)
		require.True(t, control.Tripped)
	})
	require.Error(t, runtimeDB.Model(&modelTextRiskControlRow{}).Where("id = ?", modelTextRiskControlID).Update("enabled", true).Error)
	require.Error(t, runtimeDB.Exec("DELETE FROM saas_model_text_risk_controls WHERE id = ?", modelTextRiskControlID).Error)
	require.NoError(t, owner.Exec("GRANT UPDATE (enabled) ON TABLE saas_model_text_risk_controls TO commercial_owner_runtime").Error)
	require.Error(t, VerifyRuntimePermissions(ctx, runtimeDB), "the runtime cannot publish a policy")
	require.NoError(t, owner.Exec("REVOKE UPDATE (enabled) ON TABLE saas_model_text_risk_controls FROM commercial_owner_runtime").Error)
	require.NoError(t, VerifyRuntimePermissions(ctx, runtimeDB))
	require.Error(t, VerifyRuntimePermissions(ctx, owner), "schema owner cannot run the application")
	require.NoError(t, owner.Exec(`INSERT INTO saas_organization_resource_buckets (organization_id,resource_type,available,allocated,reserved,consumed,created_at,updated_at) VALUES ('org-member','data_row',10,0,0,0,now(),now())`).Error)
	memberAllocations, err := NewGormMemberAllocationRepository(runtimeDB, TransactionConfig{})
	require.NoError(t, err)
	allocated, err := memberAllocations.Transfer(ctx, orgresource.MemberResourceTransfer{OrganizationID: "org-member", MemberID: "membership", ActorID: "admin", OperationID: "allocate-member", ResourceType: orgresource.ResourceDataRow, Action: orgresource.MemberResourceAllocate, Quantity: 10})
	require.NoError(t, err)
	require.Equal(t, int64(10), allocated.Position.Free)
	memberAuditRepository, err := NewGormRepository(runtimeDB, TransactionConfig{})
	require.NoError(t, err)
	memberLimits, err := NewGormMemberLimitRepository(runtimeDB, TransactionConfig{})
	require.NoError(t, err)
	_, err = memberLimits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: "ai-micropoint-v1", OrganizationID: "org-member", MemberID: "membership", ActorID: "admin", OperationID: "member-limit", Target: 1000})
	require.NoError(t, err)
	memberAudit, err := memberAuditRepository.ListMemberAudit(ctx, "org-member", 1, "admin", "", nil)
	require.NoError(t, err)
	require.Len(t, memberAudit.Items, 1)
	require.Equal(t, "set_member_ai_point_limit", memberAudit.Items[0].Action)
	require.Equal(t, int64(1000), memberAudit.Items[0].Quantity)
	require.NotNil(t, memberAudit.Next)
	memberAudit, err = memberAuditRepository.ListMemberAudit(ctx, "org-member", 1, "admin", "", memberAudit.Next)
	require.NoError(t, err)
	require.Len(t, memberAudit.Items, 1)
	require.Equal(t, int64(10), memberAudit.Items[0].Quantity)
	require.Equal(t, "allocate_member_resource", memberAudit.Items[0].Action)
	require.Nil(t, memberAudit.Next)
	memberAudit, err = memberAuditRepository.ListMemberAudit(ctx, "other-org", 10, "admin", "", nil)
	require.NoError(t, err)
	require.Empty(t, memberAudit.Items)
	consumerCharges, err := NewGormConsumerChargeRepository(runtimeDB, TransactionConfig{})
	require.NoError(t, err)
	intent := chargeTestIntent("postgreSQL-acquisition", orgresource.FundingMember)
	intent.Identity.OrganizationID, intent.MemberID = "org-member", "membership"
	reserved, err := consumerCharges.Reserve(ctx, intent)
	require.NoError(t, err)
	committed, err := consumerCharges.Settle(ctx, reserved, orgresource.ConsumerChargeProof{Intent: intent, ReservationID: reserved.ReservationID, State: orgresource.ConsumerEffectSucceeded, EvidenceID: "catalog:original-result"})
	require.NoError(t, err)
	require.Equal(t, orgresource.ReservationCommitted, committed.State)
	require.Error(t, runtimeDB.Exec(`DELETE FROM saas_member_resource_positions WHERE organization_id='org-member'`).Error)
	require.NoError(t, owner.Exec(`REVOKE UPDATE ON saas_member_resource_positions FROM commercial_owner_runtime`).Error)
	require.Error(t, VerifyRuntimePermissions(ctx, runtimeDB))
	require.NoError(t, owner.Exec(`GRANT UPDATE ON saas_member_resource_positions TO commercial_owner_runtime`).Error)
	repository, err := NewGormRepository(runtimeDB, TransactionConfig{})
	require.NoError(t, err)
	absent, err := repository.ReadBalances(ctx, "org-read")
	require.NoError(t, err)
	require.Len(t, absent.Resources, 3)
	require.Equal(t, "not_recorded", absent.Resources[1].State)
	require.NoError(t, owner.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1','org-read','ai_point',0,9007199254740993,4,now(),now()),('ai-micropoint-v1','org-other','ai_point',5,0,0,now(),now())").Error)
	require.NoError(t, owner.Exec("INSERT INTO saas_organization_resource_debts (quantity_unit,organization_id,resource_type,amount,created_at,updated_at) VALUES ('ai-micropoint-v1','org-read','ai_point',7,now(),now())").Error)
	balances, err := repository.ReadBalances(ctx, "org-read")
	require.NoError(t, err)
	require.Equal(t, "0", *balances.Resources[1].Available)
	require.Equal(t, "9007199254.740993", *balances.Resources[1].Reserved)
	require.Equal(t, "0.000007", *balances.Resources[1].Debt)
	require.Equal(t, "not_recorded", balances.Resources[2].State)
	var readEvents int64
	require.NoError(t, owner.Model(&organizationResourceEventRow{}).Where("organization_id = ?", "org-read").Count(&readEvents).Error)
	require.Zero(t, readEvents, "balance reads must not mutate the requested organization")
	require.NoError(t, owner.Exec(`REVOKE UPDATE ON saas_member_ai_point_months FROM commercial_owner_runtime`).Error)
	require.Error(t, VerifyRuntimePermissions(ctx, runtimeDB))
	require.NoError(t, owner.Exec(`GRANT UPDATE ON saas_member_ai_point_months TO commercial_owner_runtime`).Error)
	require.NoError(t, owner.Exec(`GRANT DELETE ON saas_member_ai_point_limits TO commercial_owner_runtime`).Error)
	require.Error(t, VerifyRuntimePermissions(ctx, runtimeDB))
	require.NoError(t, owner.Exec(`REVOKE DELETE ON saas_member_ai_point_limits FROM commercial_owner_runtime`).Error)
	require.NoError(t, VerifyRuntimePermissions(ctx, runtimeDB))
	require.NoError(t, runtimeDB.Exec("INSERT INTO saas_member_ai_point_limits (quantity_unit,organization_id,member_id,monthly_limit,version,updated_by,updated_at) VALUES ('ai-micropoint-v1','org-1','member-1',25,1,'admin-1',now())").Error)
	require.NoError(t, runtimeDB.Exec(`UPDATE saas_member_ai_point_limits SET monthly_limit=30 WHERE organization_id='org-1' AND member_id='member-1'`).Error)
	require.Error(t, runtimeDB.Exec(`DELETE FROM saas_member_ai_point_limits WHERE organization_id='org-1' AND member_id='member-1'`).Error)
	require.Error(t, runtimeDB.Exec(`CREATE TABLE forbidden_ddl(id integer)`).Error)
}
