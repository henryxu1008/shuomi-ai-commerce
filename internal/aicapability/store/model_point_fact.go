package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// HasInvocationID is an authoritative, unfiltered existence check on the
// owner primary. It returns no cross-tenant data and never locks or writes.
func (r *GormInvocationRecorder) HasInvocationID(ctx context.Context, id string) (bool, error) {
	if r == nil || r.db == nil || ctx == nil || strings.TrimSpace(id) == "" {
		return false, fmt.Errorf("invalid invocation identity")
	}
	var count int64
	if r.db.Dialector.Name() != "postgres" {
		if err := r.db.WithContext(ctx).Model(&invocationRow{}).Where("invocation_id = ?", id).Count(&count).Error; err != nil {
			return false, err
		}
		return count != 0, nil
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		return tx.Model(&invocationRow{}).Where("invocation_id = ?", id).Count(&count).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	if err != nil {
		return false, err
	}
	return count != 0, nil
}

func authoritativeInvocationPrimary(tx *gorm.DB) error {
	var authoritative bool
	if err := tx.Raw(`SELECT NOT pg_is_in_recovery() AND current_schema()='public' AND NOT c.relrowsecurity AND c.relkind='r' AND has_table_privilege(current_user,c.oid,'SELECT') FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname='ai_invocations'`).Scan(&authoritative).Error; err != nil {
		return err
	}
	if !authoritative {
		return fmt.Errorf("invocation primary visibility is not authoritative")
	}
	return nil
}

// ReadModelInvocation reads admitted priced-text operations from the
// existing AI invocation owner, never caller-supplied usage.
func (r *GormInvocationRecorder) ReadModelInvocation(ctx context.Context, org, id string) (aicapability.InvocationRecord, error) {
	if r == nil || r.db == nil || strings.TrimSpace(org) == "" || strings.TrimSpace(id) == "" {
		return aicapability.InvocationRecord{}, fmt.Errorf("invalid model fact identity")
	}
	var row invocationRow
	db := r.InvocationTerminalDB(ctx, org, id, r.db)
	if err := db.WithContext(ctx).Where("tenant_id = ? AND invocation_id = ? AND operation IN ?", org, id,
		[]aicapability.Operation{aicapability.OperationCommerceGoalDecision, aicapability.OperationProductAgentDecision, aicapability.OperationProductContentDecision, aicapability.OperationListingMaterialsDecision, aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision, aicapability.OperationShopDiagnosisDecision, aicapability.OperationProductImageAnalysis, aicapability.OperationProductImagePlanning, aicapability.OperationOwnProductIntake, aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchStoreRoute, aicapability.OperationAIWorkbenchChatIntent, aicapability.OperationAIWorkbenchSkillAuthoring, aicapability.OperationAIWorkbenchProjectPlan, aicapability.OperationAIWorkbenchChatImages}).Take(&row).Error; err != nil {
		return aicapability.InvocationRecord{}, err
	}
	return validateModelFact(row)
}

// ReadProductContentRunInvocations recovers the original provider calls when
// the durable Run fence exists but the last ADK checkpoint did not commit.
// Its caller verifies current access and the original task-to-run binding.
// An empty read does not establish that the Run is safe to retry.
func (r *GormInvocationRecorder) ReadProductContentRunInvocations(ctx context.Context, org, actor, member, task, run string) ([]aicapability.InvocationRecord, error) {
	if r == nil || r.db == nil || ctx == nil || !r.sharedPlatformDispatch {
		return nil, fmt.Errorf("shared product content invocation lookup is unavailable")
	}
	for _, id := range []string{org, actor, member, task, run} {
		if id == "" || len(id) > 128 || strings.TrimSpace(id) != id {
			return nil, fmt.Errorf("invalid product content run identity")
		}
	}
	const maxCalls = 50
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var rows []invocationRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		return tx.Where("business_task_id = ? AND agent_run_id = ? AND tenant_id = ? AND user_id = ? AND member_id = ?",
			task, run, org, actor, member).
			Where("operation = ? AND billing_mode = ? AND shared_dispatch_account IS NOT NULL",
				aicapability.OperationProductContentDecision, aicapability.ModelPlatformPoints).
			Order("started_at, invocation_id").Limit(maxCalls + 1).Find(&rows).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	if len(rows) > maxCalls {
		return nil, fmt.Errorf("original product content invocation lookup is incomplete")
	}
	facts := make([]aicapability.InvocationRecord, 0, len(rows))
	for _, row := range rows {
		fact, err := validateModelFact(row)
		if err != nil {
			return nil, err
		}
		if fact.SettlementVersion != aicapability.InvocationDirectSettlementV1 {
			return nil, fmt.Errorf("invalid product content settlement version")
		}
		facts = append(facts, fact)
	}
	return facts, nil
}

// ReadProductDecisionRunInvocations reads ordinary Eino decisions. These
// dispatches bind the Run directly, unlike native content calls which also
// require a business task ID. The caller must verify the frozen task and Run.
func (r *GormInvocationRecorder) ReadProductDecisionRunInvocations(ctx context.Context, org, actor, member, run string, op aicapability.Operation) ([]aicapability.InvocationRecord, error) {
	return r.productDecisionFacts(ctx, org, actor, member, run, op, 50, aicapability.ModelPlatformPoints)
}

// ReadAcquisitionTitleRunInvocation returns the only decision of a managed
// acquisition title. The original Run and member remain authoritative even
// when the final checkpoint did not commit. Ambiguous reads fail closed.
func (r *GormInvocationRecorder) ReadAcquisitionTitleRunInvocation(ctx context.Context, org, actor, member, run string) (aicapability.InvocationRecord, bool, error) {
	facts, err := r.productDecisionFacts(ctx, org, actor, member, run, aicapability.OperationProductAgentDecision, 1, aicapability.ModelPlatformPoints, aicapability.ModelUsageOnly)
	if err != nil || len(facts) == 0 {
		return aicapability.InvocationRecord{}, false, err
	}
	return facts[0], true, nil
}

func (r *GormInvocationRecorder) productDecisionFacts(ctx context.Context, org, actor, member, run string, op aicapability.Operation, maxCalls int, modes ...aicapability.ModelBillingMode) ([]aicapability.InvocationRecord, error) {
	if r == nil || r.db == nil || ctx == nil || (op != aicapability.OperationProductContentDecision && op != aicapability.OperationProductAgentDecision) {
		return nil, fmt.Errorf("product decision lookup unavailable")
	}
	for _, id := range []string{org, actor, member, run} {
		if id == "" || len(id) > 128 || strings.TrimSpace(id) != id {
			return nil, fmt.Errorf("invalid product decision identity")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var rows []invocationRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		return tx.Where("agent_run_id = ? AND tenant_id = ? AND user_id = ? AND member_id = ?", run, org, actor, member).
			Where("operation = ? AND business_task_id = '' AND billing_mode IN ?", op, modes).
			Order("started_at, invocation_id").Limit(maxCalls + 1).Find(&rows).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	if len(rows) > maxCalls {
		return nil, fmt.Errorf("incomplete product decision lookup")
	}
	facts := make([]aicapability.InvocationRecord, 0, len(rows))
	for _, row := range rows {
		fact, err := validateModelFact(row)
		if err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, nil
}

// ReadModelPurposeInvocations reads the exact in-scope facts needed for one
// page of usage. Unknown operations and unverified facts have no projection.
func (r *GormInvocationRecorder) ReadModelPurposeInvocations(ctx context.Context, org, actor, member string, ids []string) ([]aicapability.InvocationRecord, error) {
	if r == nil || r.db == nil || ctx == nil || len(ids) == 0 || len(ids) > 50 {
		return nil, fmt.Errorf("invalid model purpose lookup")
	}
	for _, id := range append([]string{org, actor, member}, ids...) {
		if id == "" || len(id) > 128 || strings.TrimSpace(id) != id {
			return nil, fmt.Errorf("invalid model purpose identity")
		}
	}
	operations := []aicapability.Operation{
		aicapability.OperationAIWorkbenchChatPlan,
		aicapability.OperationCommerceGoalDecision,
		aicapability.OperationAIWorkbenchChatIntent,
		aicapability.OperationProductImageAnalysis,
		aicapability.OperationOwnProductIntake,
		aicapability.OperationAIWorkbenchSkillAuthoring,
		aicapability.OperationAIWorkbenchProjectPlan,
		aicapability.OperationAIWorkbenchChatImages,
	}
	var rows []invocationRow
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND member_id = ? AND invocation_id IN ? AND operation IN ?", org, actor, member, ids, operations).
		Limit(len(ids)).Find(&rows).Error; err != nil {
		return nil, err
	}
	facts := make([]aicapability.InvocationRecord, 0, len(rows))
	for _, row := range rows {
		if fact, err := validateModelFact(row); err == nil {
			facts = append(facts, fact)
		}
	}
	return facts, nil
}

func validateModelFact(row invocationRow) (aicapability.InvocationRecord, error) {
	fact, err := invocationRecordFromRow(row)
	if err != nil {
		return aicapability.InvocationRecord{}, err
	}
	if fact.Operation == aicapability.OperationOwnedTextVerification {
		return fact, validateTextTestUsage(fact)
	}
	if fact.BillingMode == aicapability.ModelUsageOnly {
		if fact.Operation == aicapability.OperationCommerceGoalDecision {
			return fact, validateUsage(fact)
		}
		return fact, nil
	}
	if fact.BillingMode == aicapability.ModelPlatformVerification {
		return fact, validatePlatformProbeUsage(fact)
	}
	if !fact.OfficialTariff.Valid() || !fact.OfficialTariff.MatchesWireModel(fact.ModelID) || !fact.ValidPointInvocationCapacity() || fact.StartedAt.IsZero() || fact.UserID == "" || fact.MemberID == "" || fact.InputHash == "" || !validPricedTextOperationIdentity(fact) {
		return aicapability.InvocationRecord{}, fmt.Errorf("invalid priced model fact")
	}
	if err := validateUsage(fact); err != nil {
		return aicapability.InvocationRecord{}, err
	}
	return fact, nil
}

const (
	InvocationBillingModeConstraint                = "ai_invocations_billing_mode_check"
	InvocationBillingModeCheck                     = "CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text])))"
	InvocationPlatformVerificationBillingModeCheck = "CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text, 'platform_verification'::text])))"
	InvocationSettlementDueColumn                  = "settlement_due_at"
	InvocationSettlementDueIndex                   = "idx_ai_invocations_settlement_due"
)

// Startup verifies a freshly installed schema. It never alters an old ledger.
func VerifyModelPointInvocationSchema(ctx context.Context, db *gorm.DB) error {
	return verifyModelPointInvocationColumns(ctx, db, false)
}

// VerifyModelPointInvocationStartupSchema accepts the current ledger and its
// prepared direct-settlement extension. Neither shape enables new sends.
func VerifyModelPointInvocationStartupSchema(ctx context.Context, db *gorm.DB) error {
	return verifyModelPointInvocationColumns(ctx, db, true)
}

func verifyModelPointInvocationColumns(ctx context.Context, db *gorm.DB, allowDirect bool) error {
	if db == nil {
		return fmt.Errorf("model invocation database is required")
	}
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(&invocationRow{}); err != nil {
		return err
	}
	columns, err := db.WithContext(ctx).Migrator().ColumnTypes(&invocationRow{})
	if err != nil {
		return err
	}
	present := make(map[string]bool, len(columns))
	for _, column := range columns {
		present[column.Name()] = true
	}
	direct := present[InvocationSettlementDueColumn]
	expected := len(stmt.Schema.DBNames)
	if allowDirect && direct && db.Dialector.Name() == "postgres" {
		expected++
		if err := verifyInvocationSettlementDue(ctx, db); err != nil {
			return err
		}
	}
	if present[SharedDispatchAccountColumn] || present[SharedUsageObservedColumn] {
		if !allowDirect || !direct || db.Dialector.Name() != "postgres" {
			return fmt.Errorf("shared model dispatch requires the prepared direct settlement schema")
		}
		if err := verifySharedPlatformDispatch(ctx, db); err != nil {
			return err
		}
		expected += 2
	}
	if len(columns) != expected {
		return fmt.Errorf("current model invocation schema has unexpected columns; verify invocation schema preparation")
	}
	for _, name := range stmt.Schema.DBNames {
		if !present[name] {
			return fmt.Errorf("current model invocation schema is missing %s; verify invocation schema preparation", name)
		}
	}
	if db.Dialector.Name() == "postgres" {
		check, err := readInvocationBillingCheck(db.WithContext(ctx))
		if err != nil {
			return err
		}
		if check != InvocationBillingModeCheck && !(allowDirect && present[SharedDispatchAccountColumn] && check == InvocationPlatformVerificationBillingModeCheck) {
			return fmt.Errorf("current invocation billing constraint differs")
		}
	}
	return nil
}

// ReadInvocationBillingConstraint is catalog-only; schema preparation uses
// it to reject a missing, drifting or unvalidated constraint.
func ReadInvocationBillingConstraint(ctx context.Context, db *gorm.DB) (string, error) {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return "", fmt.Errorf("invocation billing constraint is unavailable")
	}
	return readInvocationBillingCheck(db.WithContext(ctx))
}

func readInvocationBillingCheck(db *gorm.DB) (string, error) {
	var check string
	err := db.Raw("SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='public.ai_invocations'::regclass AND conname=? AND contype='c' AND convalidated", InvocationBillingModeConstraint).Scan(&check).Error
	return check, err
}

func verifyInvocationSettlementDue(ctx context.Context, db *gorm.DB) error {
	var prepared bool
	err := db.WithContext(ctx).Raw(`
SELECT EXISTS (
    SELECT 1
    FROM pg_catalog.pg_attribute a
    JOIN pg_catalog.pg_index i ON i.indrelid = a.attrelid
    JOIN pg_catalog.pg_class c ON c.oid = i.indexrelid
    JOIN pg_catalog.pg_am am ON am.oid = c.relam
    WHERE a.attrelid = pg_catalog.to_regclass('public.ai_invocations')
      AND a.attname = ? AND a.attnum > 0 AND NOT a.attisdropped
      AND a.atttypid = 'pg_catalog.timestamptz'::regtype AND a.atttypmod = -1
      AND NOT a.attnotnull AND NOT a.atthasdef AND a.attidentity = '' AND a.attgenerated = ''
      AND c.relname = ? AND am.amname = 'btree' AND i.indisvalid AND i.indisready
      AND NOT i.indisunique AND NOT i.indisexclusion AND NOT i.indnullsnotdistinct
      AND i.indnatts = 2 AND i.indnkeyatts = 2
      AND pg_catalog.pg_get_indexdef(i.indexrelid,1,true) = 'settlement_due_at'
      AND pg_catalog.pg_get_indexdef(i.indexrelid,2,true) = 'invocation_id'
      AND pg_catalog.pg_get_expr(i.indpred,i.indrelid) = '(settlement_due_at IS NOT NULL)'
)`, InvocationSettlementDueColumn, InvocationSettlementDueIndex).Scan(&prepared).Error
	if err != nil {
		return err
	}
	if !prepared {
		return fmt.Errorf("prepared direct model settlement schema differs")
	}
	return nil
}

func (r *GormInvocationRecorder) ListOwnedModelUsage(ctx context.Context, org, actor, member string, at time.Time, id string, limit int) ([]aicapability.InvocationRecord, error) {
	if r == nil || r.db == nil || ctx == nil || org == "" || actor == "" || member == "" ||
		len(org) > 128 || len(actor) > 128 || len(member) > 128 || len(id) > 128 || (id == "") != at.IsZero() || limit < 1 || limit > 50 {
		return nil, fmt.Errorf("invalid owned model usage lookup")
	}
	query := r.db.WithContext(ctx).Where("tenant_id = ? AND user_id = ? AND member_id = ? AND billing_mode = ? AND operation IS DISTINCT FROM ?", org, actor, member, aicapability.ModelUsageOnly, aicapability.OperationOwnedTextVerification)
	if !at.IsZero() {
		query = query.Where("(started_at < ? OR (started_at = ? AND invocation_id < ?))", at, at, id)
	}
	var rows []invocationRow
	if err := query.Order("started_at DESC, invocation_id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	facts := make([]aicapability.InvocationRecord, 0, len(rows))
	for _, row := range rows {
		fact, err := validateModelFact(row)
		if err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, nil
}
