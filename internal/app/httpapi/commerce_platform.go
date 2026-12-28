package httpapi

import (
	"context"
	"math/big"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// The existing Chat purpose and runtime ceilings both apply to the entire
// run. Convert down, never up. One micropoint is 10^-8 CNY.
func commercePlatformLimits(l agent.Limits, p ai.ModelProfile) (agent.Limits, int64) {
	fx, cap := p.CommerceUSDExchange(), p.PlatformTextLimits
	if fx <= 0 || !l.Valid() || cap.MaximumCostMicros <= 0 || cap.MaximumMicropoints < 0 {
		return l, 0
	}
	cost := big.NewInt(l.CostMicros)
	switch l.Currency {
	case "USD":
	case "CNY":
		cost.Mul(cost, big.NewInt(1_000_000)).Quo(cost, big.NewInt(fx))
	default:
		return l, 0
	}
	if !cost.IsInt64() || cost.Sign() <= 0 {
		return l, 0
	}
	l.Currency, l.CostMicros = "USD", min(cost.Int64(), cap.MaximumCostMicros)
	points := new(big.Int).Mul(big.NewInt(l.CostMicros), big.NewInt(fx))
	points.Quo(points, big.NewInt(10_000))
	if !points.IsInt64() {
		return l, 0
	}
	n := points.Int64()
	if cap.MaximumMicropoints > 0 {
		n = min(n, cap.MaximumMicropoints)
	}
	return l, n
}

type platformActionLedger interface {
	CommercePlatformReady(context.Context) bool
	AdmitCommerceGoalSend(context.Context, string, string, string, string, string, ai.InvocationTaskBudget) error
}

type retainedCommerceRisk struct{ ledger platformActionLedger }

func (r retainedCommerceRisk) AllowCommerceGoalRoute(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) error {
	if r.ledger == nil || !id.Valid() || id.OrganizationID == credential.PlatformOwner || !p.Valid() || p.CredentialOwner != credential.PlatformOwner ||
		!p.Model.CountedCommerceAction() || !p.Model.PlatformEnterpriseText() || !r.ledger.CommercePlatformReady(ctx) {
		return agent.ErrUnavailable
	}
	limits, points := commercePlatformLimits(p.Limits, p.Model)
	if limits != p.Limits || p.MaxMicropoints <= 0 || p.MaxMicropoints > points {
		return agent.ErrUnavailable
	}
	return nil
}

func (r retainedCommerceRisk) AdmitCommerceGoalSend(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, run, invocation string) (func(), error) {
	if err := r.AllowCommerceGoalRoute(ctx, id, p); err != nil {
		return nil, err
	}
	grant := ai.InvocationTaskBudget{Qualification: p.Qualification, MaxMicropoints: p.MaxMicropoints, MaxCostMicros: p.Limits.CostMicros, CommerceFXMicros: p.Model.CommerceFXMicros, CommerceFXVersion: p.Model.CommerceFXVersion}
	if err := r.ledger.AdmitCommerceGoalSend(ctx, id.OrganizationID, id.ActorID, id.MemberID, run, invocation, grant); err != nil {
		return nil, err
	}
	// Only terminal evidence and verified settlement release the SQL claim.
	return func() {}, nil
}
