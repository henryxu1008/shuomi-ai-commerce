package httpapi

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

func pointsUnavailable(err error) bool {
	return errors.Is(err, orgresource.ErrInsufficientBalance) || errors.Is(err, orgresource.ErrMemberLimitExceeded) || errors.Is(err, orgresource.ErrMemberLimitUnavailable)
}

// checkAgentModelPoints reads funds for the already-authorized execution member.
// Only the model invocation owner can reserve and settle the quoted amount.
func (a *productAgentApplication) checkAgentModelPoints(ctx context.Context, identity agent.ExecutionIdentity, required int64, missingBalance error) error {
	if required <= 0 {
		return agent.ErrUnavailable
	}
	balance, err := agentModelOrgPoints(ctx, a.config.PointAccountingDB, identity, missingBalance)
	if err != nil {
		return err
	}
	if balance < required {
		return orgresource.ErrInsufficientBalance
	}
	member, err := agentModelMemberPoints(ctx, a.config.PointAccountingDB, identity)
	if err != nil {
		return err
	}
	if member < required {
		return orgresource.ErrMemberLimitExceeded
	}
	return nil
}

func (a *productAgentApplication) availableAgentModelPoints(ctx context.Context, identity agent.ExecutionIdentity) (int64, error) {
	return availableModelPoints(ctx, a.config.PointAccountingDB, identity)
}

func availableModelPoints(ctx context.Context, db *gorm.DB, identity agent.ExecutionIdentity) (int64, error) {
	balance, err := agentModelOrgPoints(ctx, db, identity, orgresource.ErrInsufficientBalance)
	if err != nil {
		return 0, err
	}
	member, err := agentModelMemberPoints(ctx, db, identity)
	return min(balance, member), err
}

func agentModelOrgPoints(ctx context.Context, db *gorm.DB, identity agent.ExecutionIdentity, missingBalance error) (int64, error) {
	repo, err := resourceadapter.NewGormRepository(db, resourceadapter.TransactionConfig{})
	if err != nil {
		return 0, agent.ErrUnavailable
	}
	balances, err := repo.ReadBalances(ctx, identity.OrganizationID)
	if err != nil || balances.OrganizationID != identity.OrganizationID {
		return 0, agent.ErrUnavailable
	}
	for _, balance := range balances.Resources {
		if balance.ResourceType != orgresource.ResourceAIPoint {
			continue
		}
		if balance.UnitVersion != orgresource.AIPointQuantityUnitV1 {
			return 0, agent.ErrUnavailable
		}
		if balance.State == "not_recorded" && balance.Available == nil {
			return 0, missingBalance
		}
		if balance.State != "recorded" || balance.Available == nil {
			return 0, agent.ErrUnavailable
		}
		amount, err := orgresource.ParseAIPointQuantity(*balance.Available)
		if err != nil {
			return 0, agent.ErrUnavailable
		}
		return amount.Micropoints, nil
	}
	return 0, orgresource.ErrInsufficientBalance
}

func agentModelMemberPoints(ctx context.Context, db *gorm.DB, identity agent.ExecutionIdentity) (int64, error) {
	limits, err := resourceadapter.NewGormMemberLimitRepository(db, resourceadapter.TransactionConfig{})
	if err != nil {
		return 0, agent.ErrUnavailable
	}
	limit, err := limits.ReadMonthlyLimit(ctx, identity.OrganizationID, identity.MemberID)
	if errors.Is(err, orgresource.ErrMemberLimitUnavailable) {
		return 0, orgresource.ErrMemberLimitUnavailable
	}
	if err != nil || limit.UnitVersion != orgresource.AIPointQuantityUnitV1 || limit.OrganizationID != identity.OrganizationID ||
		limit.MemberID != identity.MemberID || limit.MonthlyLimit < 0 || limit.Consumed < 0 || limit.Reserved < 0 {
		return 0, agent.ErrUnavailable
	}
	if limit.Consumed > limit.MonthlyLimit || limit.Reserved > limit.MonthlyLimit-limit.Consumed {
		return 0, orgresource.ErrMemberLimitExceeded
	}
	return limit.MonthlyLimit - limit.Consumed - limit.Reserved, nil
}
