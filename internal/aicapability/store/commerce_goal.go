package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
)

const commerceTaskPriceVersion = "commerce-goal-budget-v1"
const maxCommerceRounds = 8

type commerceTaskPricing struct {
	Version           string                            `json:"version"`
	Tariff            aicapability.OfficialModelTariff  `json:"tariff"`
	Budget            aicapability.InvocationTaskBudget `json:"budget"`
	ReserveBeforeSend bool                              `json:"reserveBeforeSend,omitempty"`
}

func commerceRun(tx *gorm.DB, org, actor, member, run string) *gorm.DB {
	return tx.Where("tenant_id=? AND user_id=? AND member_id=? AND agent_run_id=? AND operation=?", org, actor, member, run, aicapability.OperationCommerceGoalDecision)
}

// The first immutable claim pins the run grant, not the caller of a later
// round. Serialize first-claim races even when no invocation row exists.
func (r *GormInvocationRecorder) ClaimCommerceGoalInvocation(ctx context.Context, f aicapability.InvocationRecord, grant aicapability.InvocationTaskBudget) (bool, error) {
	if r == nil || r.db == nil || ctx == nil || !grant.ValidForCommerceGoal(f) {
		return false, aicapability.ErrInvalidInvocationUsage
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	platformAction := f.BillingMode == aicapability.ModelPlatformPoints && f.PromptKey == aicapability.CommerceDecisionSchemaV2
	payer := commercePayer(f)
	if platformAction && !r.CommercePlatformReady(ctx) {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	var acquired bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := authoritativeInvocationPrimary(tx); err != nil {
				return err
			}
			if platformAction {
				if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "model-shared-dispatch:"+payer).Error; err != nil {
					return err
				}
			}
			key, _ := json.Marshal([]string{"commerce-goal-budget-v1", f.TenantID, f.UserID, f.MemberID, f.AgentRunID})
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", string(key)).Error; err != nil {
				return err
			}
		}
		db := commerceRun(tx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
		var rows []invocationRow
		if err := db.Limit(maxCommerceRounds + 1).Find(&rows).Error; err != nil {
			return err
		}
		replay := false
		remaining := grant.MaxMicropoints
		remainingCost := grant.MaxCostMicros
		var blocked bool
		for _, row := range rows {
			old, err := validateModelFact(row)
			original, valid := decodeCommerceTaskPricing(row)
			if err != nil || !valid || original.Budget != grant || !sameCommerceGrant(old, f) {
				return errors.New("original commerce task authorization changed")
			}
			if row.InvocationID == f.InvocationID {
				replay = true
				continue
			}
			// An unknown call or pending settlement blocks further rounds
			// even if the organization has funds for another hold.
			if old.Outcome == aicapability.InvocationDispatched {
				blocked = true
				continue
			}
			if old.NotSent() {
				continue
			}
			if !old.UsageKnown || old.BillableUsage == nil {
				blocked = true
				continue
			}
			if old.BillingMode == aicapability.ModelUsageOnly {
				continue
			}
			var due struct{ Pending bool }
			if err := tx.Model(&invocationRow{}).Select("settlement_due_at IS NOT NULL AS pending").Where("tenant_id=? AND invocation_id=?", old.TenantID, old.InvocationID).Take(&due).Error; err != nil {
				return err
			}
			if due.Pending {
				blocked = true
				continue
			}
			// The owner clears due only after verifying its direct receipt.
			actual, err := old.OfficialTariff.SettlementMicropoints(*old.BillableUsage)
			if err != nil {
				return err
			}
			remaining -= min(remaining, actual)
			if platformAction {
				cost, ok := commerceReferenceCost(old, grant, true)
				if !ok {
					return aicapability.ErrInvalidInvocationUsage
				}
				remainingCost -= min(remainingCost, cost)
			}
		}
		if !replay && blocked {
			return aicapability.ErrSharedPlatformSendPending
		}
		if !replay && f.BillingMode == aicapability.ModelPlatformPoints {
			maximum, err := f.OfficialTariff.ReserveTextMicropoints(f.MaximumPromptTokens, f.MaximumCompletionTokens)
			if err != nil {
				return err
			}
			if maximum > remaining {
				return aicapability.NewError(aicapability.ErrorBudgetExceeded, "commerce_goal_task", aicapability.ErrTextBudgetInsufficient)
			}
			if platformAction {
				cost, ok := commerceReferenceCost(f, grant, false)
				if !ok || cost > remainingCost {
					return aicapability.NewError(aicapability.ErrorBudgetExceeded, "commerce_goal_task", aicapability.ErrTextBudgetInsufficient)
				}
				if err := checkCommercePayer(tx, payer, grant, maximum); err != nil {
					return err
				}
			}
		}
		if len(rows) > maxCommerceRounds || !replay && len(rows) >= maxCommerceRounds {
			return aicapability.NewError(aicapability.ErrorBudgetExceeded, "commerce_goal_rounds", aicapability.ErrTextBudgetInsufficient)
		}
		bound := *r
		bound.db = tx
		var err error
		acquired, err = bound.claimWithPrivateGrant(ctx, f, &grant)
		if err == nil && acquired && platformAction {
			result := tx.Model(&invocationRow{}).Where("tenant_id=? AND invocation_id=? AND shared_dispatch_account IS NULL", f.TenantID, f.InvocationID).
				UpdateColumn(SharedDispatchAccountColumn, payer)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return aicapability.ErrSharedPlatformSendStopped
			}
		}
		return err
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return err == nil && acquired, err
}

func sameCommerceGrant(a, b aicapability.InvocationRecord) bool {
	return a.BillingMode == b.BillingMode &&
		a.RoutingKey == b.RoutingKey && a.ProviderID == b.ProviderID && a.ModelID == b.ModelID && a.CredentialReference == b.CredentialReference &&
		a.ConfigurationVersion == b.ConfigurationVersion && a.PolicyVersion == b.PolicyVersion && a.OfficialTariff == b.OfficialTariff
}

// ReadCommerceGoalInvocations never infers absence or tenant identity from a
// caller-supplied list of invocation IDs. The caller verifies run access.
func (r *GormInvocationRecorder) ReadCommerceGoalInvocations(ctx context.Context, org, actor, member, run string) ([]aicapability.InvocationRecord, error) {
	if r == nil || r.db == nil || ctx == nil {
		return nil, errors.New("commerce invocation owner unavailable")
	}
	for _, v := range []string{org, actor, member, run} {
		if v == "" || len(v) > 128 || strings.TrimSpace(v) != v {
			return nil, errors.New("invalid commerce run scope")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var rows []invocationRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := authoritativeInvocationPrimary(tx); err != nil {
				return err
			}
		}
		return commerceRun(tx, org, actor, member, run).Order("started_at, invocation_id").Limit(maxCommerceRounds + 1).Find(&rows).Error
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	if len(rows) > maxCommerceRounds {
		return nil, errors.New("commerce run lookup exceeds authorized round limit")
	}
	var first aicapability.InvocationTaskBudget
	facts := make([]aicapability.InvocationRecord, 0, len(rows))
	for _, row := range rows {
		f, err := validateModelFact(row)
		if err != nil {
			return nil, err
		}
		private, valid := decodeCommerceTaskPricing(row)
		if !valid || len(facts) > 0 && (first != private.Budget || !sameCommerceGrant(facts[0], f)) {
			return nil, errors.New("inconsistent commerce run authorization")
		}
		first = private.Budget
		facts = append(facts, f)
	}
	return facts, nil
}

type commerceGoalSpendChecker interface {
	CheckCommerceGoalSpend(context.Context, aicapability.InvocationRecord) error
}

// CommerceGoalDirectPrepared is a wiring check only. It reads no accounts,
// credentials or balances, and must never substitute for the post-claim gate.
func (r *GormInvocationRecorder) CommerceGoalDirectPrepared() bool {
	if r == nil || !r.DirectSettlementPrepared() {
		return false
	}
	_, ok := r.usageSettler.(commerceGoalSpendChecker)
	return ok
}

// CheckCommerceGoalSpend authenticates the original Resource owner's
// dedicated pre-send check; it never acquires or releases funds.
func (r *GormInvocationRecorder) CheckCommerceGoalSpend(ctx context.Context, f aicapability.InvocationRecord) error {
	if r == nil || !r.DirectSettlementPrepared() {
		return aicapability.ErrInvalidInvocationUsage
	}
	check, ok := r.usageSettler.(commerceGoalSpendChecker)
	if !ok {
		return aicapability.ErrInvalidInvocationUsage
	}
	return check.CheckCommerceGoalSpend(ctx, f)
}

// Grants are stored only in the versioned, canonical owner envelope. The public
// Replay/FindInvocation projection never contains this authorization.
func decodeCommerceTaskPricing(row invocationRow) (commerceTaskPricing, bool) {
	var p commerceTaskPricing
	raw := row.OfficialTariffJSON
	if row.Operation != string(aicapability.OperationCommerceGoalDecision) || len(raw) > 8<<10 || json.Unmarshal([]byte(raw), &p) != nil || p.Version != commerceTaskPriceVersion {
		return p, false
	}
	canonical, err := json.Marshal(p)
	return p, err == nil && raw == string(canonical)
}

// ReadCommerceGoalGrant is a narrow internal owner proof. The exact immutable
// dispatch, including original scope, routing, price and round limits, must match.
func (r *GormInvocationRecorder) ReadCommerceGoalGrant(ctx context.Context, f aicapability.InvocationRecord) (aicapability.InvocationTaskBudget, error) {
	var zero aicapability.InvocationTaskBudget
	if r == nil || r.db == nil || ctx == nil || !f.ValidCommerceGoalBinding() {
		return zero, aicapability.ErrInvalidInvocationUsage
	}
	var row invocationRow
	db := r.InvocationTerminalDB(ctx, f.TenantID, f.InvocationID, r.db)
	if err := db.WithContext(ctx).Where("tenant_id=? AND user_id=? AND member_id=? AND agent_run_id=? AND invocation_id=? AND operation=?", f.TenantID, f.UserID, f.MemberID, f.AgentRunID, f.InvocationID, f.Operation).Take(&row).Error; err != nil {
		return zero, err
	}
	original, err := invocationRecordFromRow(row)
	if err != nil || !samePointDispatchMetadata(invocationRowFromRecord(original), invocationRowFromRecord(f)) {
		return zero, aicapability.ErrInvalidInvocationUsage
	}
	p, ok := decodeCommerceTaskPricing(row)
	if !ok || !validStoredCommerceGrant(p.Budget, f) {
		return zero, aicapability.ErrInvalidInvocationUsage
	}
	return p.Budget, nil
}

func validStoredCommerceGrant(grant aicapability.InvocationTaskBudget, f aicapability.InvocationRecord) bool {
	if !grant.ValidForCommerceGoal(f) {
		return false
	}
	if f.BillingMode == aicapability.ModelUsageOnly {
		return true
	}
	if f.PromptKey == aicapability.CommerceDecisionSchemaV2 {
		cost, ok := commerceReferenceCost(f, grant, false)
		if !ok || cost > grant.MaxCostMicros {
			return false
		}
	}
	upper, err := f.OfficialTariff.ReserveTextMicropoints(f.MaximumPromptTokens, f.MaximumCompletionTokens)
	return err == nil && upper <= grant.MaxMicropoints
}

// RetainsOwnedCommerceInvocation checks the original immutable usage-only
// owner contract, not whether a provider response was received or may be sent.
// The retained installation guard separately proves the matching stopped Run
// and that there is no due settlement or competing pending invocation.
func RetainsOwnedCommerceInvocation(f aicapability.InvocationRecord, privateGrant string) bool {
	p, ok := decodeCommerceTaskPricing(invocationRow{Operation: string(f.Operation), OfficialTariffJSON: privateGrant})
	return ok && f.BillingMode == aicapability.ModelUsageOnly && f.ValidCommerceGoalBinding() && p.Tariff == f.OfficialTariff &&
		validStoredCommerceGrant(p.Budget, f) && validateOwnedUsage(f) == nil
}
