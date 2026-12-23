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
	Version string                            `json:"version"`
	Tariff  aicapability.OfficialModelTariff  `json:"tariff"`
	Budget  aicapability.InvocationTaskBudget `json:"budget"`
}

func commerceRun(tx *gorm.DB, org, actor, member, run string) *gorm.DB {
	return tx.Where("tenant_id=? AND user_id=? AND member_id=? AND agent_run_id=? AND operation=?", org, actor, member, run, aicapability.OperationCommerceGoalDecision)
}

// The first immutable claim pins the run grant, not the caller of a later
// round. Serialize first-claim races even when no invocation row exists.
func (r *GormInvocationRecorder) claimCommerceGoal(ctx context.Context, f aicapability.InvocationRecord) (bool, error) {
	if r == nil || r.db == nil || ctx == nil || !f.ValidCommerceGoalBinding() {
		return false, aicapability.ErrInvalidInvocationUsage
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var acquired bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := authoritativeInvocationPrimary(tx); err != nil {
				return err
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
		remaining := f.TaskBudget.MaxMicropoints
		var blocked bool
		for _, row := range rows {
			old, err := validateModelFact(row)
			if err != nil || !sameCommerceGrant(old, f) {
				return errors.New("original commerce task authorization changed")
			}
			if row.InvocationID == f.InvocationID {
				replay = true
				continue
			}
			// No financial hold. An earlier unknown call (or a lost debit
			// receipt) serializes this Run until its own fact is resolved.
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
		}
		if len(rows) > maxCommerceRounds || !replay && len(rows) >= maxCommerceRounds {
			return aicapability.NewError(aicapability.ErrorBudgetExceeded, "commerce_goal_rounds", aicapability.ErrTextBudgetInsufficient)
		}
		bound := *r
		bound.db = tx
		var err error
		acquired, err = bound.claimInvocation(ctx, f)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return err == nil && acquired, err
}

func sameCommerceGrant(a, b aicapability.InvocationRecord) bool {
	return a.TaskBudget != nil && b.TaskBudget != nil && *a.TaskBudget == *b.TaskBudget && a.BillingMode == b.BillingMode &&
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
	facts := make([]aicapability.InvocationRecord, 0, len(rows))
	for _, row := range rows {
		f, err := validateModelFact(row)
		if err != nil {
			return nil, err
		}
		if len(facts) > 0 && !sameCommerceGrant(facts[0], f) {
			return nil, errors.New("inconsistent commerce run authorization")
		}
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
