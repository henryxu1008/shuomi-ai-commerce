package httpapi

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

// checkAgentModelPoints reads funds for the already-authorized execution member.
// Only the model invocation owner can reserve and settle the quoted amount.
func (a *productAgentApplication) checkAgentModelPoints(ctx context.Context, identity agent.ExecutionIdentity, required int64, missingBalance error) error {
	if required <= 0 {
		return agent.ErrUnavailable
	}
	repo, err := resourceadapter.NewGormRepository(a.config.PointAccountingDB, resourceadapter.TransactionConfig{})
	if err != nil {
		return agent.ErrUnavailable
	}
	balances, err := repo.ReadBalances(ctx, identity.OrganizationID)
	if err != nil || balances.OrganizationID != identity.OrganizationID {
		return agent.ErrUnavailable
	}
	funded := false
	for _, balance := range balances.Resources {
		if balance.ResourceType != orgresource.ResourceAIPoint {
			continue
		}
		if balance.UnitVersion != orgresource.AIPointQuantityUnitV1 {
			return agent.ErrUnavailable
		}
		if balance.State == "not_recorded" && balance.Available == nil {
			return missingBalance
		}
		if balance.State != "recorded" || balance.Available == nil {
			return agent.ErrUnavailable
		}
		amount, err := orgresource.ParseAIPointQuantity(*balance.Available)
		if err != nil {
			return agent.ErrUnavailable
		}
		funded = amount.Micropoints >= required
		break
	}
	if !funded {
		return orgresource.ErrInsufficientBalance
	}
	limits, err := resourceadapter.NewGormMemberLimitRepository(a.config.PointAccountingDB, resourceadapter.TransactionConfig{})
	if err != nil {
		return agent.ErrUnavailable
	}
	limit, err := limits.ReadMonthlyLimit(ctx, identity.OrganizationID, identity.MemberID)
	if errors.Is(err, orgresource.ErrMemberLimitUnavailable) {
		return orgresource.ErrMemberLimitUnavailable
	}
	if err != nil || limit.UnitVersion != orgresource.AIPointQuantityUnitV1 || limit.OrganizationID != identity.OrganizationID ||
		limit.MemberID != identity.MemberID || limit.MonthlyLimit < 0 || limit.Consumed < 0 || limit.Reserved < 0 {
		return agent.ErrUnavailable
	}
	if limit.Consumed > limit.MonthlyLimit || limit.Reserved > limit.MonthlyLimit-limit.Consumed ||
		required > limit.MonthlyLimit-limit.Consumed-limit.Reserved {
		return orgresource.ErrMemberLimitExceeded
	}
	return nil
}
