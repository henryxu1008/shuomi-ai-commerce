package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
)

const storeRouteChoiceSnapshotVersion = "store-route-choice-profile-v1"

type storeRouteChoiceResolver func(context.Context, string) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error)

type storeRouteChoiceSnapshot struct {
	Version string
	Profile aicapability.ModelProfile
}

func storeRouteChoiceProfile(command aiworkbench.StoreRouteCommand) (aicapability.ModelProfile, bool) {
	var snapshot storeRouteChoiceSnapshot
	if len(command.TurnInput) != 0 || json.Unmarshal(command.ModelProfile, &snapshot) != nil ||
		snapshot.Version != storeRouteChoiceSnapshotVersion {
		return aicapability.ModelProfile{}, false
	}
	return snapshot.Profile, true
}

func (p *workbenchStoreRouter) ReadOnlyStoreRouteReplay(command aiworkbench.StoreRouteCommand) bool {
	if len(command.TurnInput) != 0 {
		return false
	}
	_, choice := storeRouteChoiceProfile(command)
	return choice || p.choiceSelected(command.Scope.OrganizationID)
}

func (p *workbenchStoreRouter) choiceSelected(org string) bool {
	if p.choiceOrganizations != nil {
		return p.choiceOrganizations[org]
	}
	return p.choice != nil
}

func (a *aiWorkbenchApplication) storeChoiceSelected(org string) bool {
	if a.storeRoute == nil {
		return false
	}
	router, ok := a.storeRoute.Gateway.(*workbenchStoreRouter)
	return ok && router.choiceSelected(org)
}

// The existing application can supply an admitted isolated route. Startup
// does not publish a production Choice route or derive one from a text route.
func (p *workbenchStoreRouter) resolveStoreRouteChoice(ctx context.Context, organization string) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
	if p.choice == nil || !p.choiceSelected(organization) || p.choiceExecutor == nil || p.choiceExecutor.Admission == nil ||
		!p.app.admittedOrganization(organization) {
		return governed.QualifiedRoute{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	ledger, ok := p.choiceExecutor.Ledger.(interface{ SharedPlatformDispatchPrepared(context.Context) bool })
	if !ok || !ledger.SharedPlatformDispatchPrepared(ctx) {
		return governed.QualifiedRoute{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	route, policy, err := p.choice(ctx, organization)
	if err != nil || !policy.Valid() || route.Profile.ClientName == "" ||
		!route.Profile.OfficialTariff.MatchesStoreRouteChoice(route.Profile.ProviderID, route.Profile.ModelID) ||
		route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) {
		return governed.QualifiedRoute{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	return route, policy, nil
}

func (p *workbenchStoreRouter) admitStoreRouteChoice(ctx context.Context, scope aiworkbench.Scope, member, content string) (aiworkbench.StoreRouteRequest, error) {
	route, _, err := p.resolveStoreRouteChoice(ctx, scope.OrganizationID)
	if err != nil {
		return aiworkbench.StoreRouteRequest{}, err
	}
	profile := route.Profile
	snapshot, err := json.Marshal(storeRouteChoiceSnapshot{Version: storeRouteChoiceSnapshotVersion, Profile: profile})
	if err != nil {
		return aiworkbench.StoreRouteRequest{}, err
	}
	prepare := func(invocation string) (aiworkbench.StoreRoutePrepared, error) {
		identity, err := einorouter.PrepareStoreDecision(scope, member, invocation, content, profile)
		if err != nil {
			return aiworkbench.StoreRoutePrepared{}, err
		}
		hash, err := governed.PrepareStoreRouteChoice(identity, route.Endpoint)
		return aiworkbench.StoreRoutePrepared{InputHash: hash, ModelProfile: snapshot, ModelTimeout: profile.DeadlineBound}, err
	}
	if _, err := prepare("preflight"); err != nil {
		return aiworkbench.StoreRouteRequest{}, err
	}
	return aiworkbench.StoreRouteRequest{Content: content, MemberID: member, Prepare: prepare}, nil
}

func (p *workbenchStoreRouter) decideStoreRouteChoice(ctx context.Context, command aiworkbench.StoreRouteCommand, profile aicapability.ModelProfile) (aiworkbench.StoreRoute, error) {
	if p.choice == nil || p.choiceExecutor == nil || p.app.agent == nil {
		return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
	}
	scope := command.Scope
	identity, err := einorouter.PrepareStoreDecision(scope, command.MemberID, command.InvocationID, command.Content, profile)
	if err != nil {
		return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
	}
	answer, err := p.choiceExecutor.GenerateStoreRouteChoice(ctx, identity, command.InputHash, governed.StoreRouteChoiceAdmission{
		Resolve: func(ctx context.Context) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
			return p.resolveStoreRouteChoice(ctx, scope.OrganizationID)
		},
		Authorize: func(ctx context.Context) error {
			if err := p.Authorize(ctx, scope, command.ConversationID, command.MemberID); err != nil {
				return err
			}
			points, err := p.app.agent.availableAgentModelPoints(ctx, agent.ExecutionIdentity{
				OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: command.MemberID,
			})
			if err != nil || points <= 0 {
				return governed.ErrNotDispatched
			}
			return nil
		},
		BeforeSend: func(ctx context.Context) error {
			return p.app.store.VerifyStoreRouteDispatch(ctx, command)
		},
		OutputDigest: func(answer aicapability.DecisionChoiceAnswer) (string, error) {
			_, digest, err := einorouter.NormalizeStoreDecision(answer)
			return digest, err
		},
	})
	if err != nil {
		return aiworkbench.StoreRoute{}, err
	}
	decision, _, err := einorouter.NormalizeStoreDecision(answer)
	return decision, err
}

func (p *workbenchStoreRouter) confirmStoreRouteChoice(ctx context.Context, command aiworkbench.StoreRouteCommand, outputHash string) error {
	if p.app.agent.points == nil {
		return aiworkbench.ErrUnavailable
	}
	_, err := p.app.agent.points.ReadStoreRouteDecisionSettlement(ctx, command.Scope.OrganizationID,
		command.Scope.ActorID, command.MemberID, command.InvocationID, command.InputHash, outputHash)
	return err
}

func (p *workbenchStoreRouter) verifyStoreRouteChoice(ctx context.Context, command aiworkbench.StoreRouteCommand, result aiworkbench.StoreRoute) error {
	verified, err := aiworkbench.ParseStoreRoute([]byte(result.RawOutput))
	if err != nil || result.Kind != verified.Kind || result.Status != verified.Status {
		return aiworkbench.ErrUnavailable
	}
	hash := sha256.Sum256([]byte(result.RawOutput))
	return p.confirmStoreRouteChoice(ctx, command, hex.EncodeToString(hash[:]))
}
