package httpapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	wbstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
)

func normalizeChatTurn(input aiworkbench.ChatTurnInput) (aiworkbench.ChatTurnInput, error) {
	if strings.TrimSpace(input.Content) == "" || len(input.Content) > 8192 || !utf8.ValidString(input.Content) {
		return input, aiworkbench.ErrInvalid
	}
	if input.CreatorOnly && (input.Skill != nil || input.Revision != nil) {
		return input, aiworkbench.ErrInvalid
	}
	if input.Skill != nil {
		raw, err := hex.DecodeString(input.Skill.Digest)
		if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != input.Skill.Digest || (input.Skill.Version != 1 && input.Skill.Version != 2) {
			return input, aiworkbench.ErrInvalid
		}
	}
	if r := input.Revision; r != nil {
		if input.Skill == nil || input.Skill.Version != 2 || !acquisitionHTTPUUID(r.Root) || !acquisitionHTTPUUID(r.BaseRevision) {
			return input, aiworkbench.ErrInvalid
		}
		raw, err := aiworkbench.CanonicalTitleSkillSnapshot(r.Snapshot)
		if err != nil {
			return input, err
		}
		copy := *r
		copy.Snapshot = raw
		input.Revision = &copy
	}
	return input, nil
}

// One request-scoped adapter extends the existing routing owner. It does not
// create a second router, message log or recovery protocol.
type workbenchChatTurnRoutes struct{ app *aiWorkbenchApplication }
type chatTurnRepository struct {
	*wbstore.Store
	input   aiworkbench.ChatTurnInput
	general bool
}

func (s chatTurnRepository) ReplayStoreRoute(ctx context.Context, scope aiworkbench.Scope, conversation, key, member, _ string) (aiworkbench.StoreRouteCommand, bool, error) {
	c, found, err := s.ReplayChatTurn(ctx, scope, conversation, key, member, s.input)
	return c.Route, found, err
}
func (s chatTurnRepository) BeginStoreRoute(ctx context.Context, scope aiworkbench.Scope, conversation, key string, r aiworkbench.StoreRouteRequest) (aiworkbench.StoreRouteCommand, bool, error) {
	envelope := aiworkbench.ChatTurnEnvelope{Version: 1, Input: s.input, GeneralScope: s.general}
	if len(r.TurnInput) > 0 && json.Unmarshal(r.TurnInput, &envelope) != nil {
		return aiworkbench.StoreRouteCommand{}, false, aiworkbench.ErrInvalid
	}
	c, replay, err := s.BeginChatTurn(ctx, scope, conversation, key, envelope, r)
	return c.Route, replay, err
}

type chatTurnGateway struct {
	*workbenchStoreRouter
	input                 aiworkbench.ChatTurnInput
	suppressPlainDispatch bool
}

func plainChatTurn(input aiworkbench.ChatTurnInput) bool {
	return !input.CreatorOnly && input.Skill == nil && input.Revision == nil
}

func (p chatTurnGateway) ReadOnlyStoreRouteReplay(command aiworkbench.StoreRouteCommand) bool {
	return p.suppressPlainDispatch || p.workbenchStoreRouter.ReadOnlyStoreRouteReplay(command)
}

func (p chatTurnGateway) Authorize(ctx context.Context, scope aiworkbench.Scope, conversation, member string) error {
	a := p.app
	identity, err := a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatUse)
	if err != nil || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || identity.EffectiveMemberID != member {
		return aiworkbench.ErrNotFound
	}
	if err = a.store.ConversationMember(ctx, scope, conversation, member); err != nil {
		return err
	}
	row, err := a.store.Get(ctx, scope, conversation)
	if err != nil || row.Archived {
		return aiworkbench.ErrNotFound
	}
	if _, ok := a.authorizedConversation(ctx, scope, row); !ok {
		return aiworkbench.ErrNotFound
	}
	return nil
}
func (a *aiWorkbenchApplication) resolveChatTurnCreator(ctx context.Context, scope aiworkbench.Scope, conversation string) (*aiworkbench.ChatSkillReference, *aiworkbench.ChatTurnAuthoringBinding, governed.QualifiedRoute) {
	if a.authoring == nil {
		return nil, nil, governed.QualifiedRoute{}
	}
	personal, _, err := a.authoringAccess(ctx, scope, conversation, true)
	if err != nil {
		return nil, nil, governed.QualifiedRoute{}
	}
	route, err := a.authoring.routes.Resolve(personal, aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: authoringOperation})
	format := authoringProfileFormat(route.Profile)
	if err != nil || format == 0 {
		return nil, nil, governed.QualifiedRoute{}
	}
	version, versionErr := a.authoring.skills.Authoring(personal, uint64(format))
	digest, digestErr := route.Profile.Digest()
	if versionErr != nil || digestErr != nil {
		return nil, nil, governed.QualifiedRoute{}
	}
	mode := route.Profile.BillingMode
	if mode == "" {
		mode = aicapability.ModelPlatformPoints
	}
	binding := &aiworkbench.ChatTurnAuthoringBinding{ProfileDigest: digest, BillingMode: mode}
	if route.Profile.RequiresWorkbenchSkillBudget() {
		binding.EstimateDigest = workbenchSkillEstimateDigest(route, authoringOperation)
		if binding.EstimateDigest == "" {
			return nil, nil, route
		}
	}
	return &aiworkbench.ChatSkillReference{Version: uint64(format), Digest: version.Package.Digest}, binding, route
}

func sameMiniChatTurnRoute(intent, authoring aicapability.ModelProfile) bool {
	return intent.SupportsMiniTextAllocation() && authoring.SupportsMiniTextAllocation() &&
		intent.BillingMode == authoring.BillingMode && intent.Currency == authoring.Currency &&
		intent.CostPricingVersion == authoring.CostPricingVersion && sameWorkbenchTextRoute(intent, authoring) &&
		governed.ValidRouteProfile(authoring, authoringOperation)
}

func (p chatTurnGateway) Admit(ctx context.Context, scope aiworkbench.Scope, conversation, member, content string) (aiworkbench.StoreRouteRequest, error) {
	var request aiworkbench.StoreRouteRequest
	if !p.app.chatTurnsEnabled || !p.app.store.CanChatTurns(ctx) {
		return request, aiworkbench.ErrUnavailable
	}
	row, err := p.app.store.Get(ctx, scope, conversation)
	if err != nil {
		return request, err
	}
	if row.BusinessScope != nil && row.BusinessScope.Kind == "general" && plainChatTurn(p.input) && p.app.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
		return request, &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProposalStale}
	}
	creator, authoring, authoringRoute := p.app.resolveChatTurnCreator(ctx, scope, conversation)
	authoringProfile := authoringRoute.Profile
	envelope := aiworkbench.ChatTurnEnvelope{Version: 1, Input: p.input, Creator: creator, Authoring: authoring,
		GeneralScope: row.BusinessScope != nil && row.BusinessScope.Kind == "general"}
	request.Content, request.MemberID = content, member
	if p.input.Skill != nil {
		if creator == nil || *p.input.Skill != *creator {
			return request, aiworkbench.ErrProposalStale
		}
		if authoringProfile.RequiresWorkbenchSkillBudget() {
			envelope.Version = aiworkbench.ChatTurnSharedBudgetVersion
			envelope.EstimateAllocation = aicapability.WorkbenchSkillEstimateV1
			envelope.TaskBudget = textTaskBudget(p.app.agent.config.Limits, authoringProfile)
			if !envelope.ValidBudgetContract() {
				return request, aicapability.ErrTextBudgetInsufficient
			}
		}
		if authoringProfile.SupportsMiniTextAllocation() {
			envelope.Version = aiworkbench.ChatTurnSharedBudgetVersion
			envelope.TaskBudget = textTaskBudget(p.app.agent.config.Limits, authoringProfile)
			if !envelope.ValidBudgetContract() || !envelope.TaskBudget.ValidFor(authoringProfile) {
				return request, aicapability.ErrTextBudgetInsufficient
			}
		}
		request.TurnInput, err = json.Marshal(envelope)
		return request, err
	}
	if p.routes == nil {
		return request, aiworkbench.ErrUnavailable
	}
	route, err := p.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatIntent})
	if err != nil {
		return request, aiworkbench.ErrUnavailable
	}
	profile := route.Profile
	var budget aicapability.TextBudgetRequest
	if profile.SupportsMiniTextAllocation() {
		envelope.Version = aiworkbench.ChatTurnSharedBudgetVersion
		envelope.TaskBudget = textTaskBudget(p.app.agent.config.Limits, profile)
		if envelope.TaskBudget.ModelCalls < 2 || !sameMiniChatTurnRoute(profile, authoringProfile) {
			envelope.Creator, envelope.Authoring = nil, nil
		}
		task := envelope.TaskBudget
		if !task.ValidFor(profile) || !envelope.ValidBudgetContract() {
			return request, aicapability.ErrTextBudgetInsufficient
		}
		var points int64
		if profile.BillingMode != aicapability.ModelUsageOnly {
			points, err = p.app.agent.availableAgentModelPoints(ctx, agent.ExecutionIdentity{
				OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
			})
			if err != nil {
				return request, err
			}
		}
		budget = aicapability.MiniTextBudget(profile, task.Tokens, task.CostMicros, task.ModelCalls, points)
	} else if profile.RequiresWorkbenchSkillBudget() {
		if workbenchSkillEstimateDigest(route, aicapability.OperationAIWorkbenchChatIntent) == "" {
			return request, aicapability.ErrTextCapacityUnknown
		}
		envelope.Version = aiworkbench.ChatTurnSharedBudgetVersion
		envelope.EstimateAllocation = aicapability.WorkbenchSkillEstimateV1
		envelope.TaskBudget = textTaskBudget(p.app.agent.config.Limits, profile)
		if envelope.TaskBudget.ModelCalls < 2 || authoring == nil || !sameWorkbenchSkillEstimateRoute(route, authoringRoute) {
			envelope.Creator, envelope.Authoring = nil, nil
		}
		if !envelope.ValidBudgetContract() {
			return request, aicapability.ErrTextBudgetInsufficient
		}
		budget, err = p.app.workbenchSkillEstimateBudget(ctx, scope, member, envelope.TaskBudget, route, 0)
		if err != nil {
			return request, err
		}
	} else if authoring != nil && (authoring.EstimateDigest != "" || profile.RoutingPolicyVersion != authoringProfile.RoutingPolicyVersion) {
		return request, aiworkbench.ErrProposalStale
	}
	request.TurnInput, err = json.Marshal(envelope)
	if err != nil {
		return request, aiworkbench.ErrInvalid
	}
	if _, err = einorouter.PrepareChat(scope, member, "preflight", envelope, profile, budget); err != nil {
		return request, err
	}
	request.Prepare = func(invocation string) (aiworkbench.StoreRoutePrepared, error) {
		prepared, err := einorouter.PrepareChat(scope, member, invocation, envelope, profile, budget)
		if err != nil {
			return aiworkbench.StoreRoutePrepared{}, err
		}
		snapshot := aicapability.TextProfileSnapshot{Profile: profile, TaskBudget: envelope.TaskBudget, Budget: budget, AllocationVersion: budget.AllocationVersion}
		if envelope.UsesSkillEstimate() {
			snapshot.EstimateApproval = prepared.Quote.ApprovalDigest
			snapshot.EstimatedMicropoints = prepared.Quote.Estimate.EstimatedMicropoints
			snapshot.MaximumMicropoints = prepared.Quote.Estimate.CustomerMicropoints
		}
		wire, err := snapshot.Encode()
		return aiworkbench.StoreRoutePrepared{InputHash: prepared.Quote.InputHash, ModelProfile: wire, ModelTimeout: profile.DeadlineBound}, err
	}
	return request, nil
}

func (p chatTurnGateway) Decide(ctx context.Context, command aiworkbench.StoreRouteCommand) (aiworkbench.StoreRoute, error) {
	var envelope aiworkbench.ChatTurnEnvelope
	if json.Unmarshal(command.TurnInput, &envelope) != nil || !envelope.ValidBudgetContract() {
		return aiworkbench.StoreRoute{}, aiworkbench.ErrUnavailable
	}
	snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	if err != nil || snapshot.TaskBudget != envelope.TaskBudget {
		return aiworkbench.StoreRoute{}, aiworkbench.ErrUnavailable
	}
	if !p.app.chatTurnsEnabled || envelope.Version == 1 && (snapshot.Profile.SupportsMiniTextAllocation() || snapshot.Profile.RequiresWorkbenchSkillBudget()) {
		// The original routing service can only read and settle any existing invocation.
		return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
	}
	prepared, err := einorouter.PrepareChat(command.Scope, command.MemberID, command.InvocationID, envelope, snapshot.Profile, snapshot.Budget)
	if err != nil || prepared.Quote.InputHash != command.InputHash {
		return aiworkbench.StoreRoute{}, aiworkbench.ErrUnavailable
	}
	if envelope.UsesSkillEstimate() {
		if !matchesWorkbenchSkillEstimate(snapshot, prepared.Quote) {
			return aiworkbench.StoreRoute{}, aiworkbench.ErrProposalStale
		}
		prepared.Identity.EstimateApproval = snapshot.EstimateApproval
	}
	authorize := func(ctx context.Context, scope aiworkbench.Scope, conversation, member string) error {
		if !p.app.chatTurnsEnabled {
			return governed.ErrNotDispatched
		}
		if trial, err := p.app.isContentVerificationSuccessor(ctx, scope, conversation); err != nil || trial {
			return governed.ErrNotDispatched
		}
		if err := p.Authorize(ctx, scope, conversation, member); err != nil {
			return err
		}
		if envelope.GeneralScope && plainChatTurn(envelope.Input) && p.app.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
			return governed.ErrNotDispatched
		}
		if envelope.Version != 1 &&
			!textTaskBudget(p.app.agent.config.Limits, snapshot.Profile).Covers(prepared.Quote) {
			return aicapability.ErrTextBudgetInsufficient
		}
		if envelope.Version != 1 && envelope.Authoring != nil {
			creator, binding, authoring := p.app.resolveChatTurnCreator(ctx, scope, conversation)
			if creator == nil || *creator != *envelope.Creator || binding == nil || *binding != *envelope.Authoring || p.app.agent.config.Limits.ModelCalls < 2 {
				return aiworkbench.ErrProposalStale
			}
			if envelope.UsesSkillEstimate() {
				if !sameWorkbenchSkillEstimateRoute(governed.QualifiedRoute{Profile: snapshot.Profile, TextCapacity: snapshot.Budget.Capacity}, authoring) {
					return aiworkbench.ErrProposalStale
				}
			} else if !sameMiniChatTurnRoute(snapshot.Profile, authoring.Profile) {
				return aiworkbench.ErrProposalStale
			}
		}
		return nil
	}
	if err = authorize(ctx, command.Scope, command.ConversationID, command.MemberID); err != nil {
		return aiworkbench.StoreRoute{}, err
	}
	return (einorouter.Router{Text: gatedStoreRouteText{router: p.workbenchStoreRouter, command: command, authorize: authorize}}).Decide(ctx, prepared)
}

func (p workbenchChatTurnRoutes) Submit(ctx context.Context, scope aiworkbench.Scope, conversation, key, member string, input aiworkbench.ChatTurnInput) (aiworkbench.ChatTurnCommand, error) {
	input, err := normalizeChatTurn(input)
	if errors.Is(err, aiworkbench.ErrTitleSkillSnapshotTooLarge) {
		// This exact snapshot cannot have passed the admission limit.
		return aiworkbench.ChatTurnCommand{}, &aiworkbench.MessageNotAcceptedError{Cause: err}
	}
	if err != nil {
		return aiworkbench.ChatTurnCommand{}, err
	}
	if p.app.storeRoute == nil {
		return aiworkbench.ChatTurnCommand{}, aiworkbench.ErrUnavailable
	}
	base, ok := p.app.storeRoute.Gateway.(*workbenchStoreRouter)
	if !ok {
		return aiworkbench.ChatTurnCommand{}, aiworkbench.ErrUnavailable
	}
	gateway := chatTurnGateway{workbenchStoreRouter: base, input: input}
	if err = gateway.Authorize(ctx, scope, conversation, member); err != nil {
		return aiworkbench.ChatTurnCommand{}, err
	}
	row, err := p.app.store.Get(ctx, scope, conversation)
	if err != nil {
		return aiworkbench.ChatTurnCommand{}, err
	}
	general := row.BusinessScope != nil && row.BusinessScope.Kind == "general"
	if base.choiceIntentOnly {
		// Choice can only start from /intent. An existing standalone key
		// can still use the original read-only replay contract.
		if general && plainChatTurn(input) {
			_, readErr := p.app.store.ReadStandaloneStoreRoute(ctx, scope, conversation, key, member)
			if readErr == nil {
				return p.routeChoice(ctx, scope, conversation, key, member, input.Content)
			}
			if !errors.Is(readErr, aiworkbench.ErrNotFound) {
				return aiworkbench.ChatTurnCommand{}, readErr
			}
		}
		turn, found, err := p.app.store.ReplayChatTurn(ctx, scope, conversation, key, member, input)
		if err == nil && !found {
			err = aiworkbench.ErrUnavailable
		}
		return turn, err
	}
	if general && plainChatTurn(input) && !base.choiceSelected(scope.OrganizationID) {
		// A removed route cannot make a previously accepted Choice key fall
		// back to the retired classification path.
		original, readErr := p.app.store.ReadStandaloneStoreRoute(ctx, scope, conversation, key, member)
		if readErr == nil {
			if _, choice := storeRouteChoiceProfile(original); choice {
				return p.routeChoice(ctx, scope, conversation, key, member, input.Content)
			}
		} else if !errors.Is(readErr, aiworkbench.ErrNotFound) {
			return aiworkbench.ChatTurnCommand{}, readErr
		}
	}
	if general && plainChatTurn(input) && base.choiceSelected(scope.OrganizationID) {
		_, historyErr := p.app.store.ReadChatTurn(ctx, scope, conversation, key, member)
		if errors.Is(historyErr, aiworkbench.ErrNotFound) {
			return p.routeChoice(ctx, scope, conversation, key, member, input.Content)
		}
		if historyErr != nil {
			return aiworkbench.ChatTurnCommand{}, historyErr
		}
		gateway.suppressPlainDispatch = true
	}
	if !p.app.store.CanChatTurns(ctx) {
		return aiworkbench.ChatTurnCommand{}, aiworkbench.ErrUnavailable
	}
	_, found, err := p.app.store.ReplayChatTurn(ctx, scope, conversation, key, member, input)
	if err != nil {
		return aiworkbench.ChatTurnCommand{}, err
	}
	if general && plainChatTurn(input) && p.app.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
		gateway.suppressPlainDispatch = true
	}
	if !found && !p.app.chatTurnsEnabled {
		return aiworkbench.ChatTurnCommand{}, aiworkbench.ErrUnavailable
	}
	service := aiworkbench.StoreRouteService{Store: chatTurnRepository{Store: p.app.store, input: input, general: general}, Gateway: gateway}
	_, err = service.Route(ctx, scope, conversation, key, member, input.Content)
	if err != nil {
		return aiworkbench.ChatTurnCommand{}, err
	}
	return p.app.store.ReadChatTurn(ctx, scope, conversation, key, member)
}
func (p workbenchChatTurnRoutes) Read(ctx context.Context, scope aiworkbench.Scope, conversation, key, member string) (aiworkbench.ChatTurnCommand, error) {
	turn, err := p.app.store.ReadChatTurn(ctx, scope, conversation, key, member)
	if !errors.Is(err, aiworkbench.ErrNotFound) {
		return turn, err
	}
	command, err := p.app.store.ReadStandaloneStoreRoute(ctx, scope, conversation, key, member)
	if err != nil {
		return turn, err
	}
	if _, choice := storeRouteChoiceProfile(command); !choice && !p.app.storeChoiceSelected(scope.OrganizationID) {
		return turn, aiworkbench.ErrNotFound
	}
	return p.choiceTurn(ctx, command), nil
}
func (p workbenchChatTurnRoutes) Recover(ctx context.Context, scope aiworkbench.Scope, conversation, key, member string) (aiworkbench.ChatTurnCommand, error) {
	original, err := p.Read(ctx, scope, conversation, key, member)
	if err != nil {
		return original, err
	}
	if len(original.Route.TurnInput) == 0 {
		return p.routeChoice(ctx, scope, conversation, key, member, original.Route.Content)
	}
	return p.Submit(ctx, scope, conversation, key, member, original.Envelope.Input)
}

func (p workbenchChatTurnRoutes) routeChoice(ctx context.Context, scope aiworkbench.Scope, conversation, key, member, content string) (aiworkbench.ChatTurnCommand, error) {
	command, err := p.app.storeRoute.Route(ctx, scope, conversation, key, member, content)
	if err != nil && (command.InvocationID == "" || command.State != string(aiworkbench.PlanningReadyToDispatch)) {
		return aiworkbench.ChatTurnCommand{}, err
	}
	if errors.Is(err, governed.ErrOutcomeUnknown) {
		command.State = string(aiworkbench.PlanningUnknown)
	}
	return p.choiceTurn(ctx, command), nil
}

func (p workbenchChatTurnRoutes) choiceTurn(ctx context.Context, command aiworkbench.StoreRouteCommand) aiworkbench.ChatTurnCommand {
	router, ok := p.app.storeRoute.Gateway.(*workbenchStoreRouter)
	if command.State == string(aiworkbench.PlanningReadyToDispatch) && ok && router.invocationLedger != nil {
		fact, err := router.invocationLedger.ReadModelInvocation(ctx, command.Scope.OrganizationID, command.InvocationID)
		if err == nil && fact.TenantID == command.Scope.OrganizationID && fact.UserID == command.Scope.ActorID &&
			fact.InvocationID == command.InvocationID && fact.InputHash == command.InputHash && fact.MemberID == command.MemberID && fact.IsDirectStoreRouteDecision() {
			command.State = string(aiworkbench.PlanningUnknown)
		}
	}
	return aiworkbench.ChatTurnCommand{Route: command}
}

// Read the original invocation and Resource settlement before authorizing a
// second call. The two remainders keep current limits out of the frozen quote.
func (a *aiWorkbenchApplication) chatTurnAuthoringBudgets(ctx context.Context, command aiworkbench.ChatTurnCommand, authoring governed.QualifiedRoute) (frozen, current aicapability.TextTaskBudget, err error) {
	envelope, route := command.Envelope, command.Route
	profile := authoring.Profile
	estimated := envelope.UsesSkillEstimate()
	if envelope.Version == 1 {
		if profile.RequiresWorkbenchSkillBudget() {
			return frozen, current, aiworkbench.ErrProposalStale
		}
		if profile.SupportsMiniTextAllocation() {
			if envelope.Input.Skill != nil {
				return frozen, current, aiworkbench.ErrProposalStale
			}
			intent, decodeErr := aicapability.DecodeTextProfileSnapshot(route.ModelProfile)
			if decodeErr != nil || sameMiniChatTurnRoute(intent.Profile, profile) {
				return frozen, current, aiworkbench.ErrProposalStale
			}
		}
		return frozen, current, nil
	}
	if !envelope.ValidBudgetContract() || (!estimated && !profile.SupportsMiniTextAllocation()) || !governed.ValidRouteProfile(profile, authoringOperation) ||
		route.State != "COMPLETE" || route.Result != "CREATE_TITLE_SKILL" ||
		!envelope.TaskBudget.ValidFor(profile) || envelope.Creator == nil || envelope.Authoring == nil {
		return frozen, current, aiworkbench.ErrProposalStale
	}
	digest, err := profile.Digest()
	if err != nil || digest != envelope.Authoring.ProfileDigest || profile.BillingMode != envelope.Authoring.BillingMode ||
		estimated && envelope.Authoring.EstimateDigest != workbenchSkillEstimateDigest(authoring, authoringOperation) {
		return frozen, current, aiworkbench.ErrProposalStale
	}
	frozen = envelope.TaskBudget
	current = textTaskBudget(a.agent.config.Limits, profile)
	if !current.ValidFor(profile) {
		return frozen, current, aicapability.ErrTextBudgetInsufficient
	}
	if envelope.Input.Skill != nil {
		if route.InvocationID != "" || route.InputHash != "" || len(route.ModelProfile) != 0 || !route.ModelDeadline.IsZero() {
			return frozen, current, aiworkbench.ErrProposalStale
		}
		return frozen, current, nil
	}

	snapshot, err := aicapability.DecodeTextProfileSnapshot(route.ModelProfile)
	if err != nil || snapshot.TaskBudget != frozen ||
		estimated && (snapshot.AllocationVersion != aicapability.WorkbenchSkillEstimateV1 ||
			!sameWorkbenchSkillEstimateRoute(governed.QualifiedRoute{Profile: snapshot.Profile, TextCapacity: snapshot.Budget.Capacity}, authoring)) ||
		!estimated && (snapshot.AllocationVersion != aicapability.MiniTextAllocationV1 || !sameMiniChatTurnRoute(snapshot.Profile, profile)) {
		return frozen, current, aiworkbench.ErrProposalStale
	}
	prepared, err := einorouter.PrepareChat(route.Scope, route.MemberID, route.InvocationID, envelope, snapshot.Profile, snapshot.Budget)
	if err != nil || prepared.Quote.InputHash != route.InputHash || a.agent.config.Ledger == nil ||
		estimated && !matchesWorkbenchSkillEstimate(snapshot, prepared.Quote) {
		return frozen, current, aiworkbench.ErrProposalStale
	}
	var readReservation func(context.Context, string, string) (orgresourceadapter.ModelInvocationReservation, error)
	if profile.BillingMode != aicapability.ModelUsageOnly && a.agent.points != nil {
		readReservation = a.agent.points.InspectModelInvocationReservation
	}
	fact, err := settledStoreRouteInvocation(ctx, route, a.agent.config.Ledger.ReadModelInvocation, readReservation, true)
	intent := snapshot.Profile
	policy := intent.CostPricingVersion
	if intent.BillingMode == aicapability.ModelUsageOnly {
		policy = intent.UsageMappingVersion
	}
	if err != nil || fact.OutputHash == "" || fact.BillingMode != intent.BillingMode || fact.Currency != intent.Currency ||
		fact.ConfigurationVersion != intent.RoutingPolicyVersion || fact.CredentialReference != intent.CredentialVersion ||
		fact.ProviderID != intent.ProviderID || fact.ModelID != intent.ModelID || fact.OfficialTariff != intent.OfficialTariff ||
		fact.PolicyVersion != policy || fact.TotalTokens < 0 || fact.EstimatedCostMicros < 0 ||
		estimated && (fact.TextEstimate != prepared.Quote.Estimate || !a.confirmWorkbenchSkillEstimate(ctx, fact)) ||
		!estimated && (int64(fact.TotalTokens) > prepared.Quote.MaximumTokens || fact.EstimatedCostMicros > prepared.Quote.MaximumCostMicros) ||
		(fact.BillingMode == aicapability.ModelUsageOnly && (fact.EstimatedCostKnown || fact.EstimatedCostMicros != 0)) ||
		(fact.BillingMode != aicapability.ModelUsageOnly && (!fact.EstimatedCostKnown || fact.TotalTokens == 0)) {
		return frozen, current, aiworkbench.ErrUnavailable
	}

	frozen.Tokens -= int64(fact.TotalTokens)
	frozen.CostMicros -= fact.EstimatedCostMicros
	frozen.ModelCalls--
	current.Tokens -= int64(fact.TotalTokens)
	current.CostMicros -= fact.EstimatedCostMicros
	current.ModelCalls--
	if !frozen.ValidFor(profile) || !current.ValidFor(profile) {
		return frozen, current, aicapability.ErrTextBudgetInsufficient
	}
	return frozen, current, nil
}

type workbenchChatTurnSkills struct{ app *aiWorkbenchApplication }

func (p workbenchChatTurnSkills) Bind(ctx context.Context, command aiworkbench.ChatTurnCommand) (aiworkbench.ChatTurnCommand, error) {
	scope := command.Route.Scope
	fresh, member, err := p.app.authoringAccess(ctx, scope, command.Route.ConversationID, true)
	if err != nil || member != command.Route.MemberID {
		return command, aiworkbench.ErrNotFound
	}
	command, err = p.app.store.ResolveChatTurnBinding(fresh, command)
	if err != nil || command.ToolState != "PENDING" || !p.app.chatTurnsEnabled {
		return command, err
	}
	if command.Envelope.Creator == nil {
		return command, aiworkbench.ErrUnavailable
	}
	// Old unbound requests have no proof that the current selection is the
	// one originally accepted. Any previously bound child was read above.
	if command.Envelope.Authoring == nil {
		return command, nil
	}
	key, err := uuid.NewV7()
	if err != nil {
		return command, aiworkbench.ErrUnavailable
	}
	input := authoringStartInput{Requirement: command.Envelope.Input.Content, SkillVersion: command.Envelope.Creator.Version, SkillDigest: command.Envelope.Creator.Digest}
	if revision := command.Envelope.Input.Revision; revision != nil {
		input.Root, input.BaseRevision = revision.Root, revision.BaseRevision
		var snapshot titleSkillDraft
		if json.Unmarshal(revision.Snapshot, &snapshot) != nil {
			return command, aiworkbench.ErrInvalid
		}
		input.Snapshot = &snapshot
	}
	candidate, err := newAuthoringRequest(input, command.Route.ConversationID, member, key.String(), scope)
	if err == nil {
		var quote aicapability.TextQuote
		var points int64
		var identity aicapability.TextInputIdentity
		identity, quote, points, _, err = p.app.prepareSkillAuthoring(fresh, scope, candidate, &command)
		if err == nil && !command.Envelope.Authoring.Allows(quote.ProfileDigest, points) {
			err = aiworkbench.ErrProposalStale
		}
		if err == nil {
			candidate.InputHash, candidate.ProfileDigest, candidate.MaximumPoints = quote.InputHash, quote.ProfileDigest, points
			candidate.ExpiresAt, err = authoringRequestDeadline(candidate.Key)
			deadline := time.Now().UTC().Add(identity.Profile.DeadlineBound)
			candidate.Deadline = &deadline
		}
	}
	if err != nil {
		if command.Envelope.UsesSkillEstimate() && errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
			return p.app.store.RejectChatTurnAuthoringBudget(fresh, command)
		}
		original, readErr := p.app.store.ResolveChatTurnBinding(fresh, command)
		if readErr == nil && original.ToolState != "PENDING" {
			return original, nil
		}
		return command, err
	}
	return p.app.store.BindChatTurnAuthoring(fresh, command, candidate)
}
func (p workbenchChatTurnSkills) view(ctx context.Context, command aiworkbench.ChatTurnCommand, run bool) (aiworkbench.ChatTurnSkillResult, error) {
	fresh, member, err := p.app.authoringAccess(ctx, command.Route.Scope, command.Route.ConversationID, run)
	if err != nil || member != command.Route.MemberID {
		return aiworkbench.ChatTurnSkillResult{}, aiworkbench.ErrNotFound
	}
	row, err := p.app.store.AuthoringDraft(fresh, command.Route.Scope, command.Route.ConversationID, command.ToolKey)
	if err != nil || row.MemberID != member {
		return aiworkbench.ChatTurnSkillResult{}, aiworkbench.ErrNotFound
	}
	if run {
		row, err = p.app.generateSkillAuthoring(fresh, command.Route.Scope, row, &command, nil)
		if err != nil {
			return aiworkbench.ChatTurnSkillResult{}, err
		}
	}
	view, err := p.app.authoringView(fresh, command.Route.Scope, row)
	if err != nil {
		return aiworkbench.ChatTurnSkillResult{}, err
	}
	wire, err := json.Marshal(view)
	draft, hasDraft := view["draft"].(*titleSkillDraft)
	return aiworkbench.ChatTurnSkillResult{State: row.State, HasDraft: hasDraft && draft != nil, View: wire}, err
}
func (p workbenchChatTurnSkills) Run(ctx context.Context, c aiworkbench.ChatTurnCommand) (aiworkbench.ChatTurnSkillResult, error) {
	return p.view(ctx, c, true)
}
func (p workbenchChatTurnSkills) Read(ctx context.Context, c aiworkbench.ChatTurnCommand) (aiworkbench.ChatTurnSkillResult, error) {
	return p.view(ctx, c, false)
}

func (a *aiWorkbenchApplication) chatTurn(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	permission := authz.PermissionWorkbenchChatRead
	if c.Request.Method == "POST" {
		permission = authz.PermissionWorkbenchChatUse
	}
	fresh, err := a.scopeIdentity(ctx, scope, permission)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	identity, _ := authidentity.AuthenticatedIdentityFromContext(fresh)
	conversation := c.Param("conversation_id")
	row, err := a.store.Get(fresh, scope, conversation)
	if err == nil {
		if _, ok := a.authorizedConversation(fresh, scope, row); !ok {
			err = aiworkbench.ErrNotFound
		}
	}
	if err == nil && row.Archived && c.Request.Method == "POST" {
		err = aiworkbench.ErrConversationArchived
	}
	if err == nil && c.Request.URL.RawQuery != "" {
		err = aiworkbench.ErrInvalid
	}
	var result aiworkbench.ChatTurnResult
	service := aiworkbench.ChatTurnService{Routes: workbenchChatTurnRoutes{app: a}, Skills: workbenchChatTurnSkills{app: a}}
	if err == nil {
		key := c.Param("turn_key")
		switch action {
		case "chat-turn-submit":
			var input aiworkbench.ChatTurnInput
			key, err = workbenchKey(c)
			if err == nil {
				err = workbenchJSONLimit(c, &input, 96<<10)
			}
			if err == nil {
				result, err = service.Submit(fresh, scope, conversation, key, identity.EffectiveMemberID, input)
			}
		case "chat-turn-read":
			if !acquisitionHTTPUUID(key) {
				err = aiworkbench.ErrInvalid
			} else {
				result, err = service.Read(fresh, scope, conversation, key, identity.EffectiveMemberID)
			}
		case "chat-turn-recover":
			if !acquisitionHTTPUUID(key) {
				err = aiworkbench.ErrInvalid
			} else {
				err = workbenchEmptyBody(c)
			}
			if err == nil {
				result, err = service.Recover(fresh, scope, conversation, key, identity.EffectiveMemberID)
			}
		default:
			err = aiworkbench.ErrInvalid
		}
	}
	if err != nil {
		if errors.Is(err, aiworkbench.ErrNotFound) {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		} else {
			writeAIWorkbenchError(c, err)
		}
		return
	}
	workbenchReply(c, 200, result)
}
