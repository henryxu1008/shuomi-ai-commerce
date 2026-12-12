package orgresourceadapter

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routeconfigstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func prepareRecoveryCommandRoles(t *testing.T, resource, native *gorm.DB) (map[string]any, map[string]any) {
	t.Helper()
	for _, role := range []string{"product_agent_owner", "product_agent_runtime", "commercial_owner_runtime"} {
		require.NoError(t, native.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='"+role+"') THEN CREATE ROLE "+role+" LOGIN PASSWORD 'synthetic-native-role' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$").Error)
	}
	var connections []map[string]any
	for n, db := range []*gorm.DB{native, resource} {
		cfg, err := pgx.ParseConfig(db.Dialector.(*postgres.Dialector).DSN)
		require.NoError(t, err)
		role := "product_agent_runtime"
		if n == 1 {
			role = "commercial_owner_runtime"
		}
		require.NoError(t, db.Exec("REVOKE ALL ON DATABASE "+pgx.Identifier{cfg.Database}.Sanitize()+" FROM PUBLIC").Error)
		require.NoError(t, db.Exec("GRANT CONNECT ON DATABASE "+pgx.Identifier{cfg.Database}.Sanitize()+" TO "+role).Error)
		require.NoError(t, db.Exec("REVOKE ALL ON SCHEMA public FROM PUBLIC").Error)
		require.NoError(t, db.Exec("GRANT USAGE ON SCHEMA public TO "+role).Error)
		connections = append(connections, map[string]any{"host": "127.0.0.1", "port": cfg.Port, "user": role, "password": "synthetic-native-role", "database": cfg.Database})
	}
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations OWNER TO product_agent_owner").Error)
	require.NoError(t, native.Exec("GRANT SELECT,INSERT ON ai_invocations TO product_agent_runtime").Error)
	var columns []string
	require.NoError(t, native.Raw("SELECT attname FROM pg_attribute WHERE attrelid='public.ai_invocations'::regclass AND attnum>0 AND NOT attisdropped AND attname <> 'billing_mode' ORDER BY attnum").Scan(&columns).Error)
	var quoted []string
	for _, column := range columns {
		quoted = append(quoted, pgx.Identifier{column}.Sanitize())
	}
	require.NoError(t, native.Exec("GRANT UPDATE("+strings.Join(quoted, ",")+") ON ai_invocations TO product_agent_runtime").Error)
	require.NoError(t, native.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='account_audit_product_reader') THEN CREATE ROLE account_audit_product_reader NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$; GRANT SELECT ON ai_invocations TO account_audit_product_reader").Error)
	require.NoError(t, native.Exec("GRANT USAGE,CREATE ON SCHEMA public TO product_agent_owner").Error)
	require.NoError(t, native.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := channelstore.EnsureSchema(context.Background(), tx); err != nil {
			return err
		}
		if err := tx.Exec(routeconfigstore.SchemaSQL).Error; err != nil {
			return err
		}
		return tx.Exec(routeconfigstore.GrantSQL("product_agent_runtime", false)).Error
	}))
	for _, table := range []string{"saas_organization_resource_buckets", "saas_organization_resource_operations", "saas_organization_resource_reservations", "saas_organization_resource_debts", "saas_member_ai_point_limits", "saas_member_ai_point_months", "saas_member_resource_positions"} {
		require.NoError(t, resource.Exec("GRANT SELECT,INSERT,UPDATE ON "+table+" TO commercial_owner_runtime").Error)
	}
	for _, table := range []string{"saas_organization_resource_source_claims", "saas_organization_resource_events", "saas_organization_resource_audit_logs"} {
		require.NoError(t, resource.Exec("GRANT SELECT,INSERT ON "+table+" TO commercial_owner_runtime").Error)
	}
	require.NoError(t, resource.Exec("GRANT USAGE,SELECT ON SEQUENCE saas_organization_resource_audit_logs_id_seq TO commercial_owner_runtime").Error)
	require.NoError(t, GrantEstimatedTextRiskRuntimePermissions(resource))
	return connections[0], connections[1]
}

func recoveryCommandBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("OWN_INTAKE_RECOVERY_BINARY")
	if binary == "" {
		t.Skip("requires this candidate's built native recovery command")
	}
	return binary
}

func recoveryCommandProbe(t *testing.T, binary string, cfg map[string]any) func(action string, wantSuccess bool) map[string]any {
	t.Helper()
	path := filepath.Join(t.TempDir(), "recovery.json")
	return func(action string, wantSuccess bool) map[string]any {
		t.Helper()
		raw, err := json.Marshal(cfg)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, raw, 0600))
		if runtime.GOOS == "windows" {
			current, err := user.Current()
			require.NoError(t, err)
			output, err := exec.Command("icacls", path, "/inheritance:r", "/grant:r", "*"+current.Uid+":F", "*S-1-5-18:F", "*S-1-5-32-544:F").CombinedOutput()
			require.NoError(t, err, "%s", output)
		}
		output, err := exec.Command(binary, "-config", path, "-action", action).CombinedOutput()
		if !wantSuccess {
			require.Error(t, err)
			return nil
		}
		require.NoError(t, err, "%s", output)
		var result map[string]any
		require.NoError(t, json.Unmarshal(output, &result))
		return result
	}
}

func TestProviderRejectionCommandInspectAndResolve(t *testing.T) {
	binary := recoveryCommandBinary(t)
	resource, native := rejectionPostgresDatabases(t)
	recorder, _, fact := rejectedInvocationFixture(t, resource, native)
	invocationDB, resourceDB := prepareRecoveryCommandRoles(t, resource, native)
	p := fact.ProviderRejectionProof
	cfg := recoveryCommandConfig(fact, invocationDB, resourceDB)
	invoke := recoveryCommandProbe(t, binary, cfg)
	inspected := invoke("inspect", true)
	require.Equal(t, true, inspected["proofReady"])
	missingReceipt := p.Evidence
	missingReceipt.NoChargeReceiptHash = ""
	cfg["evidence"] = missingReceipt
	require.Equal(t, false, invoke("inspect", true)["proofReady"])
	cfg["resolveEnabled"] = true
	cfg["expectedProofDigest"] = inspected["proofDigest"]
	invoke("resolve", false)
	cfg["evidence"] = p.Evidence
	cfg["resolveEnabled"] = false
	invoke("resolve", false)
	var count int64
	require.NoError(t, resource.Model(&organizationResourceEventRow{}).Count(&count).Error)
	require.EqualValues(t, 1, count, "inspect and a disabled resolve must not change the ledger")
	cfg["resolveEnabled"] = true
	cfg["expectedProofDigest"] = inspected["proofDigest"]
	for range 3 {
		result := invoke("resolve", true)
		require.Equal(t, true, result["settled"])
		require.EqualValues(t, 0, result["settledMicropoints"])
		require.Equal(t, "failed", result["outcome"])
	}
	assertRejectedReservationSettledOnce(t, resource)
	stored, found, err := recorder.FindInvocation(context.Background(), "org", "member", fact.InvocationID, "input")
	require.NoError(t, err)
	require.True(t, found)
	require.False(t, stored.UsageKnown)
	require.Equal(t, aicapability.ProviderRejectedUnbilledCode, stored.ErrorCode)
	badEvidence := p.Evidence
	badEvidence.NoChargeReceiptHash = ""
	cfg["evidence"] = badEvidence
	invoke("resolve", false)
	assertRejectedReservationSettledOnce(t, resource)
}

func recoveryCommandConfig(fact aicapability.InvocationRecord, invocationDB, resourceDB map[string]any) map[string]any {
	p := fact.ProviderRejectionProof
	return map[string]any{
		"organizationId": fact.TenantID, "memberId": fact.MemberID, "invocationId": fact.InvocationID, "reservationId": p.ReservationID,
		"expectedDispatchFingerprint": p.DispatchFingerprint, "expectedProofDigest": "", "operatorId": p.OperatorID, "approvalEvidenceId": p.ApprovalEvidenceID,
		"observedAt": p.ObservedAt, "evidence": p.Evidence, "resolveEnabled": false, "invocationDatabase": invocationDB, "resourceDatabase": resourceDB,
	}
}

func TestBailianVisionRecoveryCommandInspectAndResolve(t *testing.T) {
	binary := recoveryCommandBinary(t)
	resource, native := rejectionPostgresDatabases(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, recorder, repo, _, seed := modelPointFixtureWithDatabases(t, resource, native, now, aicapability.OperationProductImagePlanning)
	fact := bailianVisionUnbilledRejectionFixture(t, resource, recorder, repo, seed)
	invocationDB, resourceDB := prepareRecoveryCommandRoles(t, resource, native)
	cfg := recoveryCommandConfig(fact, invocationDB, resourceDB)
	invoke := recoveryCommandProbe(t, binary, cfg)
	p := fact.ProviderRejectionProof
	cfg["kind"] = p.Version
	cfg["actorId"] = fact.UserID
	cfg["taskId"] = fact.BusinessTaskID
	inspected := invoke("inspect", true)
	require.Equal(t, true, inspected["proofReady"])
	require.Equal(t, false, inspected["settled"])
	require.Equal(t, p.Digest, inspected["proofDigest"])
	cfg["expectedProofDigest"] = inspected["proofDigest"]
	invoke("resolve", false)

	cfg["resolveEnabled"] = true
	cfg["taskId"] = "other-task"
	invoke("resolve", false)
	cfg["taskId"] = fact.BusinessTaskID
	incomplete := p.Evidence
	detail := *incomplete.BailianVision
	detail.ModelScopedZeroCharge = false
	incomplete.BailianVision = &detail
	cfg["evidence"] = incomplete
	require.Equal(t, false, invoke("inspect", true)["proofReady"])
	invoke("resolve", false)

	var bucket organizationResourceBucketRow
	require.NoError(t, resource.Take(&bucket).Error)
	require.EqualValues(t, p.ReservedMicropoints, bucket.Reserved)
	require.Zero(t, bucket.Consumed)

	cfg["evidence"] = p.Evidence
	for _, action := range []string{"resolve", "resolve", "inspect"} {
		result := invoke(action, true)
		require.Equal(t, "failed", result["outcome"])
		require.Equal(t, p.Digest, result["proofDigest"])
		require.Equal(t, true, result["settled"])
		require.EqualValues(t, 0, result["settledMicropoints"])
	}
	stored, found, err := recorder.FindInvocation(t.Context(), fact.TenantID, fact.MemberID, fact.InvocationID, fact.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.NotNil(t, stored.ProviderRejectionProof)
	require.Equal(t, p.Digest, stored.ProviderRejectionProof.Digest)
	require.NoError(t, resource.Take(&bucket).Error)
	require.EqualValues(t, 2_000_000, bucket.Available)
	require.Zero(t, bucket.Reserved)
	require.Zero(t, bucket.Consumed)
	var events []organizationResourceEventRow
	require.NoError(t, resource.Where("reserved_delta < 0").Find(&events).Error)
	require.Len(t, events, 1)
	require.EqualValues(t, p.ReservedMicropoints, -events[0].ReservedDelta)
}
