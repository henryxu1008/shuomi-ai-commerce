package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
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
	return choice || p.managedStoreIntent(command.Scope.OrganizationID) || p.choiceSelected(command.Scope.OrganizationID)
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

// Startup reads the platform owner's current approval for the standalone
// route. It never publishes an approval or derives one from a text route.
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
	if p.choice == nil || p.choiceExecutor == nil || p.pointAccountingDB == nil {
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
			if p.app.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
				return governed.ErrNotDispatched
			}
			points, err := availableModelPoints(ctx, p.pointAccountingDB, agent.ExecutionIdentity{
				OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: command.MemberID,
			})
			if err != nil || points <= 0 {
				return governed.ErrNotDispatched
			}
			return nil
		},
		BeforeSend: func(ctx context.Context) error {
			if p.app.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
				return governed.ErrNotDispatched
			}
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
	if p.points == nil {
		return aiworkbench.ErrUnavailable
	}
	_, err := p.points.ReadStoreRouteDecisionSettlement(ctx, command.Scope.OrganizationID,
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

// StoreRouteChoiceRuntimeDependencies supplies the existing application owners
// when Chat intent classification runs without Product Agent execution.
type StoreRouteChoiceRuntimeDependencies struct {
	Ledger           ProductAgentInvocationLedger
	PlatformChannels *qualified.PlatformChannels
}

type storeRouteResourceAuthorizer struct{ app *aiWorkbenchApplication }

func (a storeRouteResourceAuthorizer) AuthorizeModelInvocation(ctx context.Context, fact aicapability.InvocationRecord) error {
	identity, err := a.app.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatUse)
	if err != nil || !fact.IsDirectStoreRouteDecision() || identity.TenantID != fact.TenantID ||
		identity.UserID != fact.UserID || identity.EffectiveMemberID != fact.MemberID {
		return aiworkbench.ErrNotFound
	}
	return nil
}

func (p *workbenchStoreRouter) configureIntentOnlyChoice(cfg AIWorkbenchDependencies) error {
	owners := cfg.StoreRouteChoiceRuntime
	if owners.Ledger == nil || owners.PlatformChannels == nil || cfg.storeRouteChoiceAccountingDB == nil {
		return aiworkbench.ErrUnavailable
	}
	points, err := resourceadapter.NewGormModelInvocationRepository(cfg.storeRouteChoiceAccountingDB,
		resourceadapter.TransactionConfig{}, owners.Ledger, storeRouteResourceAuthorizer{app: p.app})
	if err != nil {
		return err
	}
	p.invocationLedger, p.points, p.pointAccountingDB = owners.Ledger, points, cfg.storeRouteChoiceAccountingDB
	if err := p.configureChoice(cfg, owners.PlatformChannels, governed.NewBoundedAdmission()); err != nil {
		return err
	}
	owners.Ledger.SetUsageSettler(points)
	return nil
}

func (p *workbenchStoreRouter) configureChoice(cfg AIWorkbenchDependencies, channels *qualified.PlatformChannels, admission *governed.BoundedAdmission) error {
	if cfg.StoreRouteChoice != nil {
		binding := *cfg.StoreRouteChoice
		if !binding.Valid() {
			return aiworkbench.ErrUnavailable
		}
		// Keep the configured scope selected even if its sender is unavailable.
		p.choiceOrganizations = agentconfig.OrganizationSet(binding.Organizations)
		if p.choiceOrganizations == nil {
			return aiworkbench.ErrUnavailable
		}
		for org := range p.choiceOrganizations {
			if !slices.Contains(cfg.AllowedOrganizationIDs, org) {
				return aiworkbench.ErrUnavailable
			}
		}
		transport := cfg.storeRouteChoiceOfflineTransport
		authorize := cfg.AuthorizeBailianStoreRouteChoice
		if binding.SystemOne != nil {
			evidence := *binding.SystemOne
			binding.SystemOne = &evidence
			if cfg.StoreRouteChoiceRuntime != nil {
				authorize = func(ctx context.Context, org string, _ qualified.BailianSystemOneChoiceEvidence) error {
					return channels.AuthorizeBailianStoreRouteChoice(ctx, org, binding)
				}
			}
			if authorize != nil {
				transport = governed.NewRegisteredChannelTransport()
			}
		}
		p.choice = func(ctx context.Context, org string) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
			if binding.SystemOne != nil && authorize != nil {
				if err := authorize(ctx, org, *binding.SystemOne); err != nil {
					return governed.QualifiedRoute{}, aicapability.SharedPlatformSendPolicy{}, err
				}
			}
			return channels.QualifyStoreRouteChoice(ctx, org, binding)
		}
		if transport != nil {
			p.choiceExecutor = &governed.Executor{
				Ledger: p.invocationLedger, Admission: admission, BaseTransport: transport,
			}
		}
	}
	return nil
}
