package orgresourceadapter

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
)

// CheckCommerceGoalSpend is read-only. Only the winner of the original
// Run-scoped claim can reach the provider. The current call's own hold is
// already reflected in both available balance and monthly headroom.
func (r *GormModelInvocationRepository) CheckCommerceGoalSpend(ctx context.Context, f aicapability.InvocationRecord) error {
	if r == nil || r.db == nil || ctx == nil || !f.ValidCommerceGoalBinding() || f.BillingMode != aicapability.ModelPlatformPoints || f.Outcome != aicapability.InvocationDispatched {
		return orgresource.ErrInvalidOwnerProof
	}
	original, err := r.readFact(ctx, f.TenantID, f.InvocationID)
	if err != nil {
		return err
	}
	if f.CacheStatus == "" {
		f.CacheStatus = aicapability.CacheStatusNotApplicable
	}
	if original.Outcome != aicapability.InvocationDispatched || modelPointFingerprint(original) != modelPointFingerprint(f) {
		return orgresource.ErrInvalidOwnerProof
	}
	if _, err = r.originalCommerceGrant(ctx, original); err != nil {
		return err
	}
	if err = r.authorizer.AuthorizeModelInvocation(ctx, original); err != nil {
		return err
	}
	now := r.now()
	if !orgresource.AIPointMonthStart(now).Equal(orgresource.AIPointMonthStart(f.StartedAt)) {
		return orgresource.ErrMemberLimitVersionConflict
	}
	var bucket organizationResourceBucketRow
	if err = r.db.WithContext(ctx).Where("organization_id=? AND resource_type=?", f.TenantID, orgresource.ResourceAIPoint).Take(&bucket).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return orgresource.ErrInsufficientBalance
	} else if err != nil {
		return err
	}
	if err = validResourceQuantityUnit(string(orgresource.ResourceAIPoint), bucket.QuantityUnit); err != nil {
		return err
	}
	var hold int64
	if original.ReserveBeforeSend {
		view, e := inspectModelPointReservation(r.db.WithContext(ctx), original)
		if e != nil {
			return e
		}
		if view.State != string(orgresource.ReservationReserved) || view.SettledAt != nil || view.SettlementOperationID != nil || view.Quantity <= 0 {
			return orgresource.ErrInvalidOwnerProof
		}
		hold = view.Quantity
	}
	if bucket.Available < 0 || bucket.Reserved < hold || hold == 0 && bucket.Available == 0 {
		return aicapability.NewError(aicapability.ErrorOrganizationPointBalance, "commerce_goal_send", orgresource.ErrInsufficientBalance)
	}
	limits := &GormMemberLimitRepository{runner: r.runner, now: func() time.Time { return now }}
	limit, err := limits.ReadMonthlyLimit(ctx, f.TenantID, f.MemberID)
	if err != nil {
		return err
	}
	if limit.UnitVersion != orgresource.AIPointQuantityUnitV1 || limit.Consumed < 0 || limit.Reserved < 0 {
		return orgresource.ErrInvalidOwnerProof
	}
	if limit.Reserved < hold || limit.MonthlyLimit < limit.Consumed || limit.MonthlyLimit-limit.Consumed < limit.Reserved ||
		hold == 0 && limit.MonthlyLimit-limit.Consumed == limit.Reserved {
		return aicapability.NewError(aicapability.ErrorMemberPointLimit, "commerce_goal_send", orgresource.ErrMemberLimitExceeded)
	}
	return nil
}

// ReadCommerceGoalUsage projects verified direct receipts, not the user's
// current spend permissions or balance. A missing receipt remains pending.
func (r *GormModelInvocationRepository) ReadCommerceGoalUsage(ctx context.Context, org, actor, member, run string) (aicapability.CommerceGoalUsage, error) {
	var usage aicapability.CommerceGoalUsage
	if r == nil || r.db == nil || ctx == nil {
		return usage, orgresource.ErrInvalidInput
	}
	reader, ok := r.owner.(interface {
		ReadCommerceGoalInvocations(context.Context, string, string, string, string) ([]aicapability.InvocationRecord, error)
	})
	if !ok {
		return usage, orgresource.ErrInvalidOwnerProof
	}
	facts, err := reader.ReadCommerceGoalInvocations(ctx, org, actor, member, run)
	if err != nil {
		return usage, err
	}
	for _, f := range facts {
		if !f.ValidCommerceGoalBinding() || f.TenantID != org || f.UserID != actor || f.MemberID != member || f.AgentRunID != run || usage.Rounds > 0 && usage.BillingMode != f.BillingMode {
			return aicapability.CommerceGoalUsage{}, orgresource.ErrInvalidOwnerProof
		}
		usage.Rounds++
		usage.BillingMode = f.BillingMode
		switch {
		case f.NotSent():
			usage.KnownRounds++
			usage.NotSentRounds++
			if f.CommerceCountWithoutGeneration() {
				usage.CountWithoutGenerationRounds++
			}
		case f.Outcome == aicapability.InvocationDispatched:
			usage.PendingRounds++
		case f.BillableUsage == nil || !f.UsageKnown:
			usage.PendingRounds++
		case f.BillingMode == aicapability.ModelUsageOnly:
			usage.KnownRounds++
			usage.ConfirmedIDs = append(usage.ConfirmedIDs, f.InvocationID)
		default:
			receipt, err := r.readDirectModelSettlement(ctx, f)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				usage.PendingRounds++
				usage.AwaitingSettlementRounds++
				continue
			}
			if err != nil {
				return aicapability.CommerceGoalUsage{}, err
			}
			if receipt.Actual > math.MaxInt64-usage.ActualMicropoints || receipt.Charged > math.MaxInt64-usage.SettledMicropoints || receipt.Platform > math.MaxInt64-usage.PlatformMicropoints {
				return aicapability.CommerceGoalUsage{}, orgresource.ErrInvalidOwnerProof
			}
			usage.ActualMicropoints += receipt.Actual
			usage.SettledMicropoints += receipt.Charged
			usage.PlatformMicropoints += receipt.Platform
			usage.KnownRounds++
			usage.ConfirmedIDs = append(usage.ConfirmedIDs, f.InvocationID)
		}
	}
	return usage, nil
}

func (r *GormModelInvocationRepository) originalCommerceGrant(ctx context.Context, f aicapability.InvocationRecord) (aicapability.InvocationTaskBudget, error) {
	var empty aicapability.InvocationTaskBudget
	owner, ok := r.owner.(interface {
		ReadCommerceGoalGrant(context.Context, aicapability.InvocationRecord) (aicapability.InvocationTaskBudget, error)
	})
	if !ok {
		return empty, orgresource.ErrInvalidOwnerProof
	}
	grant, err := owner.ReadCommerceGoalGrant(ctx, f)
	if err != nil {
		return empty, err
	}
	if f.BillingMode != aicapability.ModelPlatformPoints || !grant.ValidForCommerceGoal(f) {
		return empty, orgresource.ErrInvalidOwnerProof
	}
	return grant, nil
}

// Preserve all legacy receipt fingerprints. Only this new commercial operation
// additionally commits the original private grant in its own debit proof.
func (r *GormModelInvocationRepository) directDebitProof(ctx context.Context, f aicapability.InvocationRecord, base string) (string, *int64, error) {
	if f.Operation != aicapability.OperationCommerceGoalDecision {
		return base, nil, nil
	}
	grant, err := r.originalCommerceGrant(ctx, f)
	if err != nil {
		return "", nil, err
	}
	bound, err := f.OfficialTariff.ReserveTextMicropoints(f.MaximumPromptTokens, f.MaximumCompletionTokens)
	if err != nil || bound > grant.MaxMicropoints {
		return "", nil, orgresource.ErrInvalidOwnerProof
	}
	return modelPointHash(struct {
		Terminal string
		Grant    aicapability.InvocationTaskBudget
	}{base, grant}), &bound, nil
}
