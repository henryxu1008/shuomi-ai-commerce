package httpapi

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	routeconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

const (
	imagePlanningContinuationLimit = 2 * time.Minute
	imagePlanningReceiptWriteLimit = 4 * time.Second
	// Allow the detached receipt and ledger writes to finish after the model
	// window before showing an unresolved dispatch to the user.
	imagePlanningRecoveryGrace = 20 * time.Second
)

type autonomousImageRuntime struct {
	app                  *fullImageApplication
	imagePurposes        *routeconfig.SharedModelService
	imagePurposeConsumer bool
	readExistingFill     func(context.Context, asset.SourceSelection, asset.ManualImageReference) ([]byte, error)
	// Runtime wiring leaves this unset until both image consumers are admitted.
	authorizeDirectPlanning func(context.Context, aicapability.InvocationRecord) error
	// The current route owner must explicitly supply a shared payer policy.
	sharedImagePlanningPolicy func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error)
	authorizePlanningWorker   func(context.Context, collection.Scope) error
	planningWorkerQueue       productImagePlanningQueue
	inFlight                  sync.Map
}

// The task entry and the worker are enabled together by the matching image
// runtime configuration. A prepared invocation ledger alone enables recovery.
func (r *autonomousImageRuntime) enableDirectPlanning(ctx context.Context, policy func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error)) error {
	if !r.available() || !r.app.platformDefaultEnabled {
		return aiworkbench.ErrUnavailable
	}
	product := r.app.imageTasks.agent
	ledger, ok := product.config.Ledger.(interface{ DirectSettlementPrepared() bool })
	if !ok || !ledger.DirectSettlementPrepared() {
		return aiworkbench.ErrUnavailable
	}
	if policy != nil {
		shared, ok := product.config.Ledger.(interface {
			aicapability.SharedPlatformDispatchClaimer
			SharedPlatformDispatchPrepared(context.Context) bool
		})
		if !ok || !shared.SharedPlatformDispatchPrepared(ctx) {
			return aiworkbench.ErrUnavailable
		}
	}
	r.authorizeDirectPlanning = func(ctx context.Context, fact aicapability.InvocationRecord) error {
		if !fact.AllowsDirectModelSettlement() || fact.Operation != aicapability.OperationProductImagePlanning {
			return aiworkbench.ErrUnavailable
		}
		err := product.checkAgentModelPoints(ctx, agent.ExecutionIdentity{
			OrganizationID: fact.TenantID, ActorID: fact.UserID, MemberID: fact.MemberID,
		}, 1, orgresource.ErrInsufficientBalance)
		return directImagePlanningSpendError(err)
	}
	r.sharedImagePlanningPolicy = policy
	return nil
}

func directImagePlanningSpendError(err error) error {
	switch {
	case errors.Is(err, orgresource.ErrInsufficientBalance):
		return aicapability.NewError(aicapability.ErrorOrganizationPointBalance, "authorize_image_planning", err)
	case errors.Is(err, orgresource.ErrMemberLimitExceeded), errors.Is(err, orgresource.ErrMemberLimitUnavailable):
		return aicapability.NewError(aicapability.ErrorMemberPointLimit, "authorize_image_planning", err)
	default:
		return err
	}
}

// Starting work does not depend on the browser staying open. The original
// invocation and Image Run still control whether a resumed step can send.
func (r *autonomousImageRuntime) continuePlanning(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, retry bool) bool {
	if intent.Autonomous.UsesDirectSettlement() {
		return false
	}
	if _, busy := r.inFlight.LoadOrStore(task.ID, struct{}{}); busy {
		return false
	}
	go func() {
		defer r.inFlight.Delete(task.ID)
		deadline := minImageDeadline(time.Now().Add(imagePlanningContinuationLimit), time.Unix(intent.Autonomous.ExpiresUnix, 0))
		continuation, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
		defer cancel()
		_, _, _ = r.projectAutonomousImages(continuation, task, intent, true, retry)
	}()
	return true
}

func minImageDeadline(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (r *autonomousImageRuntime) available() bool {
	return r != nil && r.app != nil && r.app.service != nil && r.app.imageTasks != nil &&
		r.app.imageTasks.agent != nil && r.app.imageTasks.agent.points != nil && r.app.imageTasks.plan != nil
}

func (r *autonomousImageRuntime) modelRoute(ctx context.Context, org string) (governed.QualifiedRoute, error) {
	if !r.available() || r.app.imageTasks.plan.routes == nil {
		return governed.QualifiedRoute{}, aiworkbench.ErrUnavailable
	}
	route, err := r.app.imageTasks.plan.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationProductImagePlanning})
	if err != nil || route.CredentialOwner != channelcredential.PlatformOwner || (!route.Profile.SupportsProductImagePlanningAllocation() && !route.Profile.ProductImageTrialProfile() && !route.Profile.GRSaiPublicProductImageProfile()) ||
		route.TextPurposeSpendLimits.MaximumCostMicros <= 0 || route.TextPurposeSpendLimits.MaximumMicropoints <= 0 {
		return governed.QualifiedRoute{}, aiworkbench.ErrUnavailable
	}
	return route, nil
}

func (r *autonomousImageRuntime) publicPlanningAvailable(ctx context.Context, organization string) bool {
	route, err := r.modelRoute(ctx, organization)
	return err == nil && route.Profile.ClientName == routeconfig.PlatformProductImagePlanningDefaultBinding
}

func (r *autonomousImageRuntime) newImageTrial(ctx context.Context, scope aiworkbench.Scope, source asset.SourceSelection) *imageagent.ProductImageTrialScope {
	trial := r.matchImageTrial(scope, source)
	if trial == nil {
		return nil
	}
	platform := r.app.imageTasks.agent.config.PlatformChannels
	if platform != nil {
		// Once a public publication exists, withdrawal, lost qualification
		// or a risk trip must never open the old trial for a new task.
		if _, err := platform.CurrentProductImagePlanningDefault(ctx); !errors.Is(err, routeconfig.ErrNotFound) {
			return nil
		}
	}
	return trial
}

func (r *autonomousImageRuntime) matchImageTrial(scope aiworkbench.Scope, source asset.SourceSelection) *imageagent.ProductImageTrialScope {
	if !r.available() {
		return nil
	}
	trial := r.app.imageTasks.agent.config.ImagePlanningTrial
	if trial == nil || !trial.Valid() || trial.OrganizationID != scope.OrganizationID || trial.ActorID != scope.ActorID ||
		trial.MemberID != source.MemberID || trial.ItemID != source.ItemID || trial.PublicationID != source.OriginalPublicationID ||
		trial.SourceVersion != source.OriginalSnapshotVersion || trial.SourceVersion != source.EffectiveCatalogVersion {
		return nil
	}
	return trial
}

func (r *autonomousImageRuntime) imageTrialContext(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) (context.Context, error) {
	if intent.Autonomous.ExpectedPlanningOutputVersion() != imageagent.ProductImageObservationPlanVersion {
		return ctx, nil
	}
	source := intent.Input.Source
	trial := r.matchImageTrial(task.Scope, asset.SourceSelection{
		MemberID: intent.MemberID, ItemID: source.ItemID, OriginalPublicationID: source.OriginalPublicationID,
		OriginalSnapshotVersion: source.OriginalSnapshotVersion, EffectiveCatalogVersion: source.EffectiveCatalogVersion,
	})
	if trial == nil || trial.TaskKey != intent.Key || time.Now().Unix() >= trial.ExpiresUnix ||
		trial.PriorPlanningTaskID != intent.Autonomous.PriorPlanningTaskID || !reflect.DeepEqual(trial.ExistingFill, intent.Autonomous.ExistingFill) {
		return nil, aiworkbench.ErrUnavailable
	}
	return context.WithValue(ctx, imagePlanningTrialContextKey{}, imagePlanningTrialRequest{scope: trial, taskID: task.ID}), nil
}

func (r *autonomousImageRuntime) prepareIntent(ctx context.Context, scope aiworkbench.Scope, source asset.SourceSelection, intent aiworkbench.ImageTaskIntent, request deliveryRequestBody) (aiworkbench.ImageTaskIntent, error) {
	trial := r.newImageTrial(ctx, scope, source)
	if !request.matchesTrial(trial) || intent.Input.Consent == nil || !matchesImagePlanningAuthorization(*intent.Input.Consent, trial) {
		return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
	}
	if trial != nil {
		if intent.Key != trial.TaskKey || intent.Input.Count != len(trial.Goals) || time.Now().Unix() >= trial.ExpiresUnix {
			return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
		}
		ctx = context.WithValue(ctx, imagePlanningTrialContextKey{}, imagePlanningTrialRequest{scope: trial})
	}
	route, err := r.modelRoute(ctx, scope.OrganizationID)
	if err != nil || intent.Input.Consent == nil {
		return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
	}
	profileDigest, err := route.Profile.Digest()
	if err != nil {
		return aiworkbench.ImageTaskIntent{}, err
	}
	agentScope := agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	mode, err := r.app.memberConfiguration.ReadExecutionMode(ctx,
		agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: source.MemberID},
		agentconfig.ResolvedModeSubject{Subject: agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.ImageAgentID},
			Definition: commercetool.AgentRef{ID: agentconfig.ImageAgentID, Version: agentconfig.ImageAgentVersion}})
	if err != nil || mode.Mode == agent.ModeReadOnly {
		return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
	}
	var fill *imageagent.ProductImageExistingFill
	if trial != nil {
		fill = trial.ExistingFill
	}
	var generation imageagent.ImageRouteSelection
	var generationKey string
	if fill != nil {
		if source.ContextKind != asset.ImageDeliveryCollectionSource || r.readExistingFill == nil ||
			route.Profile.OutputSchemaVersion != imageagent.ProductImageObservationPlanVersion {
			return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
		}
		if _, err := r.readExistingFill(ctx, source, fill.Media); err != nil {
			return aiworkbench.ImageTaskIntent{}, err
		}
	} else {
		generation, err = r.generationRoute(ctx, imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol,
			TenantID: scope.OrganizationID, UserID: scope.ActorID, MemberID: source.MemberID, BusinessTaskID: source.ItemID}, imagePlanningUsesPlatformFlare(route.Profile))
		if err != nil {
			return aiworkbench.ImageTaskIntent{}, err
		}
		key, err := uuid.NewRandom()
		if err != nil {
			return aiworkbench.ImageTaskIntent{}, err
		}
		generationKey = key.String()
	}
	goals := imageagent.FlexibleImageGoals(intent.Input.Count)
	if trial != nil {
		goals = trial.Goals
		if intent.Style != nil {
			template, err := r.exactTemplate(ctx, agentScope, *intent.Style)
			if err != nil {
				return aiworkbench.ImageTaskIntent{}, err
			}
			templateGoals := productImageTemplateGoals(template)
			for _, goal := range goals {
				if !slices.ContainsFunc(templateGoals, func(candidate imageagent.ProductImageGoal) bool {
					return candidate.ID == goal.ID && candidate.Group == goal.Group && candidate.Purpose == goal.Purpose
				}) {
					return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
				}
			}
		}
	} else if intent.Style != nil {
		template, err := r.exactTemplate(ctx, agentScope, *intent.Style)
		if err != nil {
			return aiworkbench.ImageTaskIntent{}, err
		}
		templateGoals := productImageTemplateGoals(template)
		if len(templateGoals) < intent.Input.Count {
			return aiworkbench.ImageTaskIntent{}, asset.ErrDeliveryInput
		}
		goals = templateGoals[:intent.Input.Count]
	}
	var pointCeiling int64
	if intent.Input.Consent.UseAvailablePoints {
		pointCeiling, err = r.app.imageTasks.agent.availableAgentModelPoints(ctx, agent.ExecutionIdentity{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: source.MemberID,
		})
		switch {
		case pointsUnavailable(err), err == nil && pointCeiling <= 0:
			return aiworkbench.ImageTaskIntent{}, asset.ErrDeliveryPointsInsufficient
		case err != nil:
			return aiworkbench.ImageTaskIntent{}, err
		}
	}
	direct := trial == nil && intent.Input.Consent.UseAvailablePoints && !intent.Input.Consent.ReusePriorPlanning &&
		r.supportsDirectPlanning(route.Profile, generation)
	if intent.Input.Consent.SingleFill && !direct {
		return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
	}
	if direct {
		if r.planningWorkerQueue == nil || r.authorizePlanningWorker == nil {
			return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
		}
		pointCeiling = 0
	}
	intent.Version = aiworkbench.AutonomousImageTaskIntentVersion
	if trial == nil && source.ContextKind == asset.ImageDeliveryCollectionSource {
		bound, err := r.checkNewImagePurposeRoutes(ctx, scope.OrganizationID, profileDigest, generation, direct)
		if err != nil {
			return aiworkbench.ImageTaskIntent{}, err
		}
		if bound {
			intent.Version = aiworkbench.PurposeBoundImageTaskIntentVersion
		}
	}
	intent.Autonomous = &aiworkbench.AutonomousImageExecution{PlatformPlanningDefault: route.Profile.ClientName == routeconfig.PlatformProductImagePlanningDefaultBinding, AvailablePointCeiling: pointCeiling,
		ExistingFill: fill, GenerationKey: generationKey, Goals: goals, ProfileDigest: profileDigest,
		ModeRevision: mode.Revision, Route: generation, ExpiresUnix: time.Now().Add(30 * time.Minute).Unix()}
	if direct {
		intent.Autonomous.SettlementVersion = imageagent.ImageGenerationDirectSettlementV1
	}
	if trial != nil {
		intent.Autonomous.ExpiresUnix = min(intent.Autonomous.ExpiresUnix, trial.ExpiresUnix)
	}
	if route.Profile.BailianProductVisionProfile() {
		intent.Autonomous.PlanningAdapterPolicy = route.Profile.AdapterPolicyVersion
	}
	if route.Profile.OutputSchemaVersion != aicapability.ProductImagePlanningSchemaVersion {
		intent.Autonomous.PlanningOutputVersion = route.Profile.OutputSchemaVersion
	}
	intent.Plan = asset.DeliveryReusePlan{Requested: intent.Input.Count, Slots: []asset.DeliverySlot{}}
	if trial != nil && trial.PriorPlanningTaskID != "" {
		intent.Autonomous.PriorPlanningTaskID = trial.PriorPlanningTaskID
		if _, err := r.readPriorImagePlanning(ctx, scope, intent); err != nil {
			return aiworkbench.ImageTaskIntent{}, err
		}
	}
	return intent, nil
}

func (r *autonomousImageRuntime) exactTemplate(ctx context.Context, scope agent.Scope, frozen imageagent.ProductImageStyle) (agentconfig.Template, error) {
	ref := frozen.Template
	version, err := agentconfig.ParseModeRevision(ref.Revision)
	if err != nil {
		return agentconfig.Template{}, err
	}
	template, err := r.app.memberConfiguration.ReadTemplate(ctx, scope, agentconfig.ImageAgentID, ref.TemplateID, version)
	if err != nil {
		return agentconfig.Template{}, err
	}
	style, err := imageagent.FreezeProductImageStyle(ref, template)
	if err != nil || style != frozen {
		return agentconfig.Template{}, aiworkbench.ErrUnavailable
	}
	return template, nil
}

func productImageTemplateGoals(template agentconfig.Template) []imageagent.ProductImageGoal {
	var goals []imageagent.ProductImageGoal
	for _, task := range template.Image.Carousel {
		goals = append(goals, imageagent.ProductImageGoal{ID: task.ID, Group: "carousel", Purpose: task.Purpose, Brief: task.Brief})
	}
	for _, task := range template.Image.Detail {
		goals = append(goals, imageagent.ProductImageGoal{ID: task.ID, Group: "detail", Purpose: task.Purpose, Brief: task.Brief})
	}
	return goals
}

func (r *autonomousImageRuntime) supportsDirectPlanning(profile aicapability.ModelProfile, generation imageagent.ImageRouteSelection) bool {
	return r.authorizeDirectPlanning != nil && profile.BailianProductVisionProfile() &&
		routeconfig.IsPlatformGRSaiImageBinding(generation.BindingID)
}

func (r *autonomousImageRuntime) deliveryPlanningOptions(ctx context.Context, exec imageagent.ExecutionIdentity, binding imageagent.ImageSourceBinding) (int, bool) {
	trial := r.newImageTrial(ctx, aiworkbench.Scope{OrganizationID: exec.TenantID, ActorID: exec.UserID},
		asset.SourceSelection{MemberID: exec.MemberID, ItemID: binding.OperationID, OriginalPublicationID: binding.OriginalPublicationID,
			OriginalSnapshotVersion: binding.OriginalVersion, EffectiveCatalogVersion: binding.EffectiveVersion})
	if trial != nil {
		ctx = context.WithValue(ctx, imagePlanningTrialContextKey{}, imagePlanningTrialRequest{scope: trial})
		if _, err := r.modelRoute(ctx, exec.TenantID); err != nil {
			return 0, false
		}
		if trial.ExistingFill != nil {
			if r.readExistingFill == nil || time.Now().Unix() >= trial.ExpiresUnix {
				return 0, false
			}
			return len(trial.Goals), false
		}
		if _, err := r.generationRoute(ctx, exec, true); err != nil {
			return 0, false
		}
		return len(trial.Goals), false
	}
	route, err := r.modelRoute(ctx, exec.TenantID)
	if err != nil {
		return 0, false
	}
	scope := agent.Scope{OrganizationID: exec.TenantID, ActorID: exec.UserID}
	style, err := readProductImageStyle(ctx, r.app.memberConfiguration, scope)
	if err != nil {
		return 0, false
	}
	generation, err := r.generationRoute(ctx, exec, imagePlanningUsesPlatformFlare(route.Profile))
	if err != nil {
		return 0, false
	}
	singleFill := r.supportsDirectPlanning(route.Profile, generation) && r.planningWorkerQueue != nil && r.authorizePlanningWorker != nil
	if r.imagePurposes != nil && binding.ContextKind == imageagent.ImageSourceOwnProduct {
		digest, err := route.Profile.Digest()
		if err != nil {
			return 0, false
		}
		if _, err := r.checkNewImagePurposeRoutes(ctx, exec.TenantID, digest, generation, singleFill); err != nil {
			return 0, false
		}
	}
	if style == nil {
		return asset.ImageDeliveryBatchMaxFiles, singleFill
	}
	template, err := r.exactTemplate(ctx, scope, *style)
	if err != nil {
		return 0, false
	}
	return min(len(template.Image.Carousel)+len(template.Image.Detail), asset.ImageDeliveryBatchMaxFiles), singleFill
}

func imagePlanningUsesPlatformFlare(profile aicapability.ModelProfile) bool {
	return profile.AdapterKind == aicapability.GRSaiProductVisionAdapter || profile.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy
}

func (r *autonomousImageRuntime) generationRoute(ctx context.Context, exec imageagent.ExecutionIdentity, requireGRSai bool) (imageagent.ImageRouteSelection, error) {
	if !r.imagePurposeConsumer && r.imagePurposes != nil {
		if catalog, ok := r.imagePurposes.Catalog.(interface {
			HasDedicatedGRSaiAutoFill(context.Context) (bool, error)
		}); ok {
			dedicated, err := catalog.HasDedicatedGRSaiAutoFill(ctx)
			if dedicated || err != nil {
				return imageagent.ImageRouteSelection{}, aiworkbench.ErrUnavailable
			}
		}
	}
	if requireGRSai && r.imagePurposeConsumer && r.imagePurposes != nil {
		pair, err := r.imagePurposes.ResolveImagePurposePair(ctx, exec.TenantID)
		if err != nil {
			return imageagent.ImageRouteSelection{}, err
		}
		route := imageagent.ImageRouteSelection{BindingID: pair.SingleFill.Reference.ID, RevisionID: pair.SingleFill.ProfileVersion}
		quote, err := r.app.quotes.ReadImageGenerationQuote(ctx, exec, &route)
		if err != nil || !quote.UsesPlatformGRSaiProductImage() {
			return imageagent.ImageRouteSelection{}, aiworkbench.ErrUnavailable
		}
		return route, nil
	}
	reader, ok := r.app.quotes.(imageagent.ImageGenerationOptionsReader)
	if !ok {
		return imageagent.ImageRouteSelection{}, aiworkbench.ErrUnavailable
	}
	options, err := reader.ReadImageGenerationOptions(ctx, exec)
	if err != nil {
		return imageagent.ImageRouteSelection{}, err
	}
	for _, option := range options {
		if option.Ability != "" || option.Route == nil || option.UnitVersion != aicapability.AIPointMicrounitV1 || !r.app.platformDefaultEnabled {
			continue
		}
		quote, err := r.app.quotes.ReadImageGenerationQuote(ctx, exec, option.Route)
		if err == nil && !quote.UsesProviderUsage() && quote.AllowsProductImageSlotReferences() &&
			(!requireGRSai || quote.UsesPlatformGRSaiProductImage()) {
			return *option.Route, nil
		}
	}
	return imageagent.ImageRouteSelection{}, aiworkbench.ErrUnavailable
}

func (r *autonomousImageRuntime) checkPlanning(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, retry bool) error {
	if time.Now().Unix() >= intent.Autonomous.ExpiresUnix {
		return aiworkbench.ErrUnavailable
	}
	if intent.Autonomous.UsesDirectSettlement() {
		job, ok := ctx.Value(imagePlanningWorkerJobKey{}).(imagetemporal.ProductImagePlanningJob)
		if !ok || job != productImagePlanningJob(task, intent) || retry || r.authorizePlanningWorker == nil {
			return collection.ErrForbidden
		}
		if err := r.authorizePlanningWorker(ctx, collection.Scope{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID, MemberID: intent.MemberID}); err != nil {
			return err
		}
	} else {
		authorize := r.app.imageTasks.freshWorkbenchIdentity
		if intent.Autonomous.PlatformPlanningDefault {
			authorize = r.app.imageTasks.freshImageTaskIdentity
		}
		fresh, err := authorize(ctx, authz.PermissionImageAgentWrite)
		if err != nil || fresh.TenantID != task.Scope.OrganizationID || fresh.UserID != task.Scope.ActorID || fresh.EffectiveMemberID != intent.MemberID {
			return aiworkbench.ErrUnavailable
		}
		ctx = authidentity.WithAuthenticatedIdentity(ctx, fresh)
	}
	original, err := r.app.imageTasks.store.ReadTask(ctx, task.Scope, task.ID)
	if err != nil || original.ExecutionRequestDigest != task.ExecutionRequestDigest {
		return aiworkbench.ErrUnavailable
	}
	source, err := r.app.delivery.Materials.ReadDeliverySource(ctx, intent.Input.Source)
	if err != nil || source.TenantID != task.Scope.OrganizationID || source.ActorID != task.Scope.ActorID ||
		source.MemberID != intent.MemberID || source.ProductKey != intent.ProductKey {
		return aiworkbench.ErrUnavailable
	}
	if intent.Autonomous.UsesDirectSettlement() && source.HistoricalSource {
		return asset.ErrSourceApprovalForbidden
	}
	if intent.Version == aiworkbench.PurposeBoundImageTaskIntentVersion {
		if err := r.checkImagePurposeRoutes(ctx, task.Scope.OrganizationID, intent.Autonomous.ProfileDigest, intent.Autonomous.Route); err != nil {
			return err
		}
	}
	if err := r.app.delivery.Materials.VerifyDeliveryControl(ctx, source, asset.DeliverySelection{Source: intent.Input.Source, Spec: asset.ImageDeliveryBatchSpec}); err != nil {
		return err
	}
	return r.checkPlanningConfiguration(ctx, task.Scope, intent, retry)
}

func (r *autonomousImageRuntime) checkPlanningConfiguration(ctx context.Context, taskScope aiworkbench.Scope, intent aiworkbench.ImageTaskIntent, retry bool) error {
	scope := agent.Scope{OrganizationID: taskScope.OrganizationID, ActorID: taskScope.ActorID}
	mode, err := r.app.memberConfiguration.ReadExecutionMode(ctx,
		agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: intent.MemberID},
		agentconfig.ResolvedModeSubject{Subject: agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.ImageAgentID},
			Definition: commercetool.AgentRef{ID: agentconfig.ImageAgentID, Version: agentconfig.ImageAgentVersion}})
	if err != nil || mode.Mode == agent.ModeReadOnly || mode.Revision != intent.Autonomous.ModeRevision {
		return aiworkbench.ErrUnavailable
	}
	if intent.Style != nil && (retry || intent.Autonomous.UsesDirectSettlement()) {
		_, err = r.exactTemplate(ctx, scope, *intent.Style)
	}
	return err
}

func imageTrialPlanningPoints(available, authorized, planningLimit, generationQuote int64) (int64, error) {
	budget := min(available, authorized)
	if generationQuote <= 0 || budget <= generationQuote || planningLimit <= 0 {
		return 0, aiworkbench.ErrUnavailable
	}
	return min(budget-generationQuote, planningLimit), nil
}

// Quote the actual request against live funds. A second computation only
// diagnoses a local shortage, without admitting or sending either quote.
func quoteImagePlanning(input aicapability.TextInputIdentity, policyPoints int64) (aicapability.TextQuote, error) {
	quote, err := aicapability.QuoteText(input)
	if !errors.Is(err, aicapability.ErrTextBudgetInsufficient) || input.Budget.PointsRemaining >= policyPoints {
		return quote, err
	}
	input.Budget.PointsRemaining = policyPoints
	if _, policyErr := aicapability.QuoteText(input); policyErr != nil {
		return quote, err
	}
	return quote, asset.ErrDeliveryPointsInsufficient
}

// The automatic worker uses the supplier's fixed image-planning protocol.
// Its quote still consumes the same business and route budgets. The ledger
// checks funds again under lock when it reserves the exact invocation.
func checkAutomaticPlanningQuote(q aicapability.TextQuote, task aicapability.TextTaskBudget, limits aicapability.TextPurposeSpendLimits, available int64) error {
	if !task.Covers(q) || !limits.Covers(q.MaximumCostMicros, q.EffectiveBudget.MaximumMicropoints) {
		return aicapability.ErrTextBudgetInsufficient
	}
	if available < q.EffectiveBudget.MaximumMicropoints {
		return asset.ErrDeliveryPointsInsufficient
	}
	return nil
}

func (r *autonomousImageRuntime) runPlanning(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, retry bool) error {
	if intent.Autonomous.PriorPlanningTaskID != "" || retry && (intent.Autonomous.ExistingFill != nil || intent.Autonomous.UsesDirectSettlement()) {
		return aiworkbench.ErrUnavailable
	}
	if err := r.checkPlanning(ctx, task, intent, retry); err != nil {
		return err
	}
	product := r.app.imageTasks.agent
	ledger := product.config.Ledger
	existence, ok := ledger.(interface {
		HasInvocationID(context.Context, string) (bool, error)
	})
	if !ok {
		return aiworkbench.ErrUnavailable
	}
	invocation := aiworkbench.ImagePlanningInvocationID(task.ID)
	var first aicapability.InvocationRecord
	var err error
	if retry {
		first, err = r.releasedPlanningInvocation(ctx, task, intent)
		if err != nil {
			return err
		}
		if intent.Autonomous.AllowsPublicPlanningRetry() {
			grant, err := r.publicPlanningRetryGrant(ctx, task, first)
			if err != nil || grant.ExpiresUnix != intent.Autonomous.ExpiresUnix {
				return aiworkbench.ErrUnavailable
			}
		}
		invocation = aiworkbench.ImagePlanningRetryInvocationID(task.ID)
	}
	exists, err := existence.HasInvocationID(ctx, invocation)
	if err != nil || exists {
		return governed.ErrOutcomeUnknown
	}
	ctx, err = r.imageTrialContext(ctx, task, intent)
	if err != nil {
		return err
	}
	route, err := r.modelRoute(ctx, task.Scope.OrganizationID)
	if err != nil {
		return err
	}
	profileDigest, err := route.Profile.Digest()
	if err != nil || profileDigest != intent.Autonomous.ProfileDigest || route.Profile.OutputSchemaVersion != intent.Autonomous.ExpectedPlanningOutputVersion() {
		return aiworkbench.ErrUnavailable
	}
	budget := textTaskBudget(product.config.Limits, route.Profile)
	points, err := product.availableAgentModelPoints(ctx, agent.ExecutionIdentity{OrganizationID: task.Scope.OrganizationID,
		ActorID: task.Scope.ActorID, MemberID: intent.MemberID})
	if pointsUnavailable(err) || err == nil && points <= 0 {
		return asset.ErrDeliveryPointsInsufficient
	}
	if err != nil {
		return err
	}
	authorizedPoints := intent.AuthorizedImageMicropoints()
	policyPoints := route.TextPurposeSpendLimits.MaximumMicropoints
	input := aicapability.TextInputIdentity{Operation: aicapability.OperationProductImagePlanning, BusinessTaskID: task.ID,
		OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID, MemberID: intent.MemberID,
		InvocationID: invocation, Profile: route.Profile, TaskBudget: budget,
		Budget: aicapability.TextBudgetRequest{AllocationVersion: aicapability.ProductImagePlanningAllocationV1,
			TokensRemaining: budget.Tokens, ModelCallsRemaining: 1,
			CostMicrosRemaining: min(budget.CostMicros, route.TextPurposeSpendLimits.MaximumCostMicros),
			PointsRemaining:     min(points, authorizedPoints, policyPoints)}}
	if intent.Autonomous.UsesDirectSettlement() {
		if r.authorizeDirectPlanning == nil {
			return aiworkbench.ErrUnavailable
		}
		input.DirectImagePlanning, input.TaskBinding = true, task.ExecutionRequestDigest
		input.TaskBudget, input.Budget = aicapability.TextTaskBudget{}, aicapability.TextBudgetRequest{}
	}
	if route.Profile.GRSaiPublicProductImageProfile() {
		input.TaskBinding = task.ExecutionRequestDigest
		input.Budget.AllocationVersion = aicapability.GRSaiPublicProductImageAllocationV1
		input.Budget.Capacity = route.TextCapacity
	}
	if route.Profile.ProductImageTrialProfile() {
		input.TaskBinding = task.ExecutionRequestDigest
		input.Budget.AllocationVersion = aicapability.ProductImageTrialAllocationV1
		input.Budget.Capacity = route.TextCapacity
		if intent.Autonomous.ExistingFill == nil {
			exec := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: task.Scope.OrganizationID,
				UserID: task.Scope.ActorID, MemberID: intent.MemberID, BusinessTaskID: task.ID}
			generation, err := r.app.quotes.ReadImageGenerationQuote(ctx, exec, &intent.Autonomous.Route)
			if err != nil || !generation.UsesPlatformGRSaiProductImage() {
				return aiworkbench.ErrUnavailable
			}
			input.Budget.PointsRemaining, err = imageTrialPlanningPoints(points, authorizedPoints, policyPoints, generation.Points)
			if err != nil {
				if min(points, authorizedPoints) <= generation.Points {
					return asset.ErrDeliveryPointsInsufficient
				}
				return err
			}
		}
	}
	materials, ok := r.app.delivery.Materials.(imageapp.DeliveryMaterials)
	if !ok {
		return aiworkbench.ErrUnavailable
	}
	prepared, err := materials.PrepareProductImagePlanning(ctx, imageapp.ProductImagePlanningRequest{Source: intent.Input.Source,
		ProductKey: intent.ProductKey, Goals: intent.Autonomous.Goals, Style: intent.Style, Brief: intent.Input.Consent.Brief,
		SingleFill: intent.Input.Consent.SingleFill}, input)
	if err != nil {
		return err
	}
	if fill := intent.Autonomous.ExistingFill; fill != nil && !slices.Equal(fill.OriginalSHA256, prepared.SourceContentSHA256) {
		return aiworkbench.ErrUnavailable
	}
	input = prepared.Input
	quote, err := quoteImagePlanning(input, policyPoints)
	if err != nil {
		return err
	}
	if input.DirectImagePlanning {
		if err := checkAutomaticPlanningQuote(quote, budget, route.TextPurposeSpendLimits, points); err != nil {
			return err
		}
	}
	if quote.Estimate != (aicapability.TextEstimate{}) {
		input.EstimateApproval = quote.ApprovalDigest
	}
	if retry && first.InputHash != quote.InputHash {
		return aiworkbench.ErrUnavailable
	}
	receiptInvocationID := ""
	if retry {
		receiptInvocationID = invocation
	}
	ctx = withPlatformImageInvocation(ctx, task, intent, invocation)
	if retry && intent.Autonomous.AllowsPublicPlanningRetry() {
		ctx = withPlatformImageRetryInvocation(ctx, task, intent)
	}
	check := func(gateCtx context.Context) error {
		if _, err := r.imageTrialContext(gateCtx, task, intent); err != nil {
			return err
		}
		return r.checkPlanning(gateCtx, task, intent, retry)
	}
	if input.DirectImagePlanning {
		ctx = context.WithValue(ctx, imagePlanningHoldKey{}, imagePlanningHold{
			owner: product.points, inputHash: quote.InputHash, check: check,
			invocation: platformImageInvocation{scope: task.Scope, member: intent.MemberID,
				task: task.ID, invocation: aiworkbench.ImagePlanningInvocationID(task.ID)},
		})
	}
	executor := governed.Executor{Ledger: ledger, Resolve: r.app.imageTasks.plan.routes.Resolve, Admission: product.textAdmission,
		BaseTransport: product.config.TextTransport, Logger: product.config.TextLogger,
		Authorize:                    func(gateCtx context.Context, _ aicapability.TextInputIdentity) error { return check(gateCtx) },
		AuthorizeDirectImagePlanning: r.authorizeDirectPlanning}
	if input.DirectImagePlanning && input.Profile.BailianProductVisionProfile() {
		executor.SharedImagePlanningPolicy = r.sharedImagePlanningPolicy
	}
	callbackReached := false
	output, err := executor.GenerateWithGates(ctx, input, quote, func(output string) error {
		callbackReached = true
		receipt := aiworkbench.ImagePlanningReceipt{Version: aiworkbench.ImagePlanningReceiptVersion,
			InvocationID: receiptInvocationID, InputHash: quote.InputHash, IntentHash: task.ExecutionRequestDigest,
			Basis: prepared.Basis, Output: output, SourceContentSHA256: prepared.SourceContentSHA256}
		if quote.Estimate != (aicapability.TextEstimate{}) {
			return persistImagePlanningReceipt(ctx, r.app.imageTasks.store, task, receipt)
		}
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		err := r.app.imageTasks.store.BindImagePlanningReceipt(writeCtx, task, receipt)
		if input.DirectImagePlanning && err != nil {
			logImagePlanningReceiptFailure(ctx, product.config.TextLogger, task.ID, invocation, err)
		}
		return err
	}, check, func(gateCtx context.Context) (func(), error) {
		return func() {}, check(gateCtx)
	})
	if input.DirectImagePlanning && !callbackReached && errors.Is(err, governed.ErrObservedInvalidSettled) {
		reason := "invalid_response"
		if output.FinishReason == "length" {
			reason = "incomplete_response"
		}
		logImagePlanningDiagnostic(ctx, product.config.TextLogger, task.ID, invocation, "response", "", reason, 0)
	}
	return err
}

type imagePlanningReceiptStore interface {
	BindImagePlanningReceipt(context.Context, aiworkbench.BusinessTask, aiworkbench.ImagePlanningReceipt) error
	ReadImagePlanningReceipt(context.Context, aiworkbench.BusinessTask) (aiworkbench.ImagePlanningReceipt, error)
}

// Retry only the immutable Workbench write, using the same task and payload.
// Read back once if the retry itself might have committed without an ACK.
func persistImagePlanningReceipt(ctx context.Context, store imagePlanningReceiptStore, task aiworkbench.BusinessTask, receipt aiworkbench.ImagePlanningReceipt) error {
	detached := context.WithoutCancel(ctx)
	write := func() error {
		writeCtx, cancel := context.WithTimeout(detached, imagePlanningReceiptWriteLimit)
		defer cancel()
		return store.BindImagePlanningReceipt(writeCtx, task, receipt)
	}
	retryable := func(err error) bool {
		return errors.Is(err, aiworkbench.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded)
	}
	if err := write(); !retryable(err) {
		return err
	}
	err := write()
	if !retryable(err) {
		return err
	}
	readCtx, cancel := context.WithTimeout(detached, imagePlanningReceiptWriteLimit)
	defer cancel()
	saved, readErr := store.ReadImagePlanningReceipt(readCtx, task)
	if readErr != nil {
		return err
	}
	if !reflect.DeepEqual(saved, receipt) {
		return aiworkbench.ErrIdempotencyConflict
	}
	return nil
}

func (r *autonomousImageRuntime) settledPlanning(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, receipt aiworkbench.ImagePlanningReceipt) (int64, error) {
	invocationID := aiworkbench.ImagePlanningInvocationID(task.ID)
	if receipt.InvocationID != "" {
		first, err := r.confirmPlanningRelease(ctx, task, intent)
		if err != nil || first.InputHash != receipt.InputHash || receipt.InvocationID != aiworkbench.ImagePlanningRetryInvocationID(task.ID) {
			return 0, aiworkbench.ErrUnavailable
		}
		if intent.Autonomous.AllowsPublicPlanningRetry() {
			if _, err := r.publicPlanningRetryGrant(ctx, task, first); err != nil {
				return 0, err
			}
			ctx = withPlatformImageRetryInvocation(ctx, task, intent)
		}
		invocationID = receipt.InvocationID
	}
	if intent.Autonomous.UsesDirectSettlement() {
		fact, ok := r.imagePlanningInvocation(ctx, task, intent, invocationID)
		if !ok || fact.SettlementVersion != aicapability.InvocationDirectSettlementV1 {
			return 0, aiworkbench.ErrUnavailable
		}
	}
	ctx = withPlatformImageInvocation(ctx, task, intent, invocationID)
	return r.app.imageTasks.agent.points.ReadProductImagePlanningSettlement(ctx, task.Scope.OrganizationID, task.Scope.ActorID,
		intent.MemberID, task.ID, invocationID, receipt.InputHash, receipt.OutputDigest())
}

func (r *autonomousImageRuntime) confirmPlanningRelease(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) (aicapability.InvocationRecord, error) {
	if intent.Autonomous == nil {
		return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
	}
	invocation := aiworkbench.ImagePlanningInvocationID(task.ID)
	if intent.Autonomous.AllowsPublicPlanningRetry() {
		if err := r.app.imageTasks.agent.points.ConfirmProductImagePlanningRejectedSettlement(ctx, task.Scope.OrganizationID, task.Scope.ActorID,
			intent.MemberID, task.ID, invocation); err != nil {
			return aicapability.InvocationRecord{}, err
		}
		fact, valid := r.imagePlanningInvocation(ctx, task, intent, invocation)
		if !valid || fact.ProviderRejectionProof == nil || fact.ProviderRejectionProof.Version != aicapability.GRSaiPublicVisionRejectionProofV1 {
			return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
		}
		return fact, nil
	}
	if intent.Autonomous.ExpectedPlanningOutputVersion() != imageagent.ProductImageObservationPlanVersion {
		return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
	}
	if err := r.app.imageTasks.agent.points.ConfirmProductImagePlanningNoDispatchRelease(ctx, task.Scope.OrganizationID, task.Scope.ActorID, intent.MemberID, task.ID, invocation); err != nil {
		return aicapability.InvocationRecord{}, err
	}
	return r.app.imageTasks.agent.config.Ledger.ReadModelInvocation(ctx, task.Scope.OrganizationID, invocation)
}

func (r *autonomousImageRuntime) releasedPlanningInvocation(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) (aicapability.InvocationRecord, error) {
	if _, err := r.imageTrialContext(ctx, task, intent); err != nil {
		return aicapability.InvocationRecord{}, err
	}
	return r.confirmPlanningRelease(ctx, task, intent)
}

func (r *autonomousImageRuntime) planningRetryAvailable(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) bool {
	if intent.Autonomous.ExistingFill != nil || intent.Autonomous.PriorPlanningTaskID != "" {
		return false
	}
	first, err := r.releasedPlanningInvocation(ctx, task, intent)
	if err != nil {
		return false
	}
	if intent.Autonomous.AllowsPublicPlanningRetry() {
		grant, err := r.publicPlanningRetryGrant(ctx, task, first)
		if err == nil && time.Now().Unix() >= grant.ExpiresUnix || err != nil && !errors.Is(err, aiworkbench.ErrNotFound) {
			return false
		}
	}
	ledger, ok := r.app.imageTasks.agent.config.Ledger.(interface {
		HasInvocationID(context.Context, string) (bool, error)
	})
	if !ok {
		return false
	}
	exists, err := ledger.HasInvocationID(ctx, aiworkbench.ImagePlanningRetryInvocationID(task.ID))
	return err == nil && !exists
}

func (r *autonomousImageRuntime) AuthorizeAutonomousImageRun(ctx context.Context, identity imageagent.ExecutionIdentity, run imageagent.RunProjection) error {
	if !r.available() || run.Plan.Set == nil || run.Plan.Set.Autonomous == nil {
		return imageagent.ErrCommandBlocked
	}
	binding := run.Plan.Set.Autonomous
	task, err := r.app.imageTasks.store.ReadTask(ctx, aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, binding.TaskID)
	if err != nil || task.ExecutionRequestDigest != binding.IntentDigest {
		return imageagent.ErrCommandBlocked
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	source := run.Plan.Set.Source
	if err == nil && intent.Autonomous != nil && intent.Autonomous.AllowsPublicPlanningRetry() && binding.ExpiresUnix != intent.Autonomous.ExpiresUnix {
		intent = r.readPublicPlanningRetryIntent(ctx, task, intent)
	}
	if err != nil || intent.Autonomous == nil || intent.Autonomous.ExistingFill != nil || intent.MemberID != identity.MemberID || intent.ProductKey != source.ProductID ||
		intent.Input.Source != (asset.SourceSelectionRequest{ContextKind: string(source.ContextKind), ItemID: source.OperationID,
			OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalVersion, EffectiveCatalogVersion: source.EffectiveVersion,
			ApplyReceiptID: source.ApplyReceiptID, TargetPlatform: run.Plan.Set.Target.Platform}) ||
		binding.PlatformTrial != (intent.Autonomous.ExpectedPlanningOutputVersion() == imageagent.ProductImageObservationPlanVersion) ||
		binding.GenerationKey != intent.Autonomous.GenerationKey || binding.SettlementVersion != intent.Autonomous.SettlementVersion ||
		binding.ExpiresUnix != intent.Autonomous.ExpiresUnix || run.Plan.Set.Route == nil || *run.Plan.Set.Route != intent.Autonomous.Route {
		return imageagent.ErrCommandBlocked
	}
	if _, err := r.imageTrialContext(ctx, task, intent); err != nil {
		return err
	}
	if intent.Version == aiworkbench.PurposeBoundImageTaskIntentVersion {
		if err := r.checkImagePurposeRoutes(ctx, task.Scope.OrganizationID, intent.Autonomous.ProfileDigest, intent.Autonomous.Route); err != nil {
			return err
		}
	}
	if intent.Autonomous.PlatformPlanningDefault {
		route, err := r.modelRoute(ctx, task.Scope.OrganizationID)
		if err != nil {
			return imageagent.ErrCommandBlocked
		}
		digest, err := route.Profile.Digest()
		if err != nil || digest != intent.Autonomous.ProfileDigest {
			return imageagent.ErrCommandBlocked
		}
	}
	receipt, err := r.readImagePlanningForTask(ctx, task, intent)
	if err != nil || receipt.OutputDigest() != binding.PlanOutputDigest {
		return imageagent.ErrCommandBlocked
	}
	spent, err := r.imagePlanningCostForTask(ctx, task, intent, receipt)
	if err != nil {
		return imageagent.ErrCommandBlocked
	}
	if !binding.UsesDirectSettlement() {
		authorizedPoints := intent.AuthorizedImageMicropoints()
		remaining, err := imageagent.AutonomousRemainingImageBudget(authorizedPoints, authorizedPoints, spent, true)
		if err != nil || remaining != binding.RemainingMicropoints {
			return imageagent.ErrCommandBlocked
		}
	}
	plan, err := receipt.DecodePlan(*intent.Autonomous)
	if err != nil {
		return err
	}
	if err = intent.CheckAuthorizedSingleFill(plan); err != nil {
		return imageagent.ErrCommandBlocked
	}
	var parameterDigest string
	if intent.Style != nil {
		parameterDigest = intent.Style.TemplateDigest
	} else {
		_, parameterDigest, err = plan.DerivedParameters(binding.PlanOutputDigest)
		if err != nil {
			return err
		}
	}
	if run.Plan.Set.ParametersDigest != parameterDigest {
		return imageagent.ErrRevisionConflict
	}
	content := make(map[string]string, len(receipt.Basis.Originals))
	for i, original := range receipt.Basis.Originals {
		content[original.ID] = receipt.SourceContentSHA256[i]
	}
	return matchAutonomousMissingImages(plan, run.Plan, content)
}

func matchAutonomousMissingImages(plan imageagent.ProductImagePlan, run imageagent.Plan, content map[string]string) error {
	missing := plan.GenerationSlots()
	if len(missing) != len(run.Slots) {
		return imageagent.ErrRevisionConflict
	}
	for i, expect := range missing {
		actual := run.Slots[i]
		if actual.ID != expect.GoalID || actual.Recipe == nil ||
			actual.Recipe.Composition != expect.Composition || !slices.Equal(actual.SourceAssetIDs, expect.References) ||
			len(actual.Recipe.References) != len(expect.References) {
			return imageagent.ErrRevisionConflict
		}
		for j, ref := range actual.Recipe.References {
			if ref.AssetID != expect.References[j] || ref.SHA256 == "" || content[ref.AssetID] != ref.SHA256 {
				return imageagent.ErrRevisionConflict
			}
		}
	}
	return nil
}

func (r *autonomousImageRuntime) planningStopped(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) bool {
	if time.Now().Unix() >= intent.Autonomous.ExpiresUnix {
		return true
	}
	invocation := aiworkbench.ImagePlanningInvocationID(task.ID)
	if !intent.Autonomous.UsesDirectSettlement() {
		if _, err := r.releasedPlanningInvocation(ctx, task, intent); err == nil {
			invocation = aiworkbench.ImagePlanningRetryInvocationID(task.ID)
		}
	}
	fact, valid := r.imagePlanningInvocation(ctx, task, intent, invocation)
	return valid && (fact.NotSent() || fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.UsageKnown ||
		imagePlanningWaitEnded(fact, time.Now()))
}

func (r *autonomousImageRuntime) imagePlanningInvocation(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, invocation string) (aicapability.InvocationRecord, bool) {
	fact, err := r.app.imageTasks.agent.config.Ledger.ReadModelInvocation(ctx, task.Scope.OrganizationID, invocation)
	return fact, err == nil && fact.TenantID == task.Scope.OrganizationID && fact.UserID == task.Scope.ActorID &&
		fact.MemberID == intent.MemberID && fact.BusinessTaskID == task.ID && fact.InvocationID == invocation &&
		fact.Operation == aicapability.OperationProductImagePlanning
}

func imagePlanningWaitEnded(fact aicapability.InvocationRecord, now time.Time) bool {
	return fact.Outcome == aicapability.InvocationDispatched &&
		(fact.SettlementVersion == aicapability.InvocationDirectSettlementV1 ||
			fact.TextEstimate.AllocationVersion == aicapability.ProductImageTrialAllocationV1 ||
			fact.TextEstimate.AllocationVersion == aicapability.GRSaiPublicProductImageAllocationV1) &&
		!fact.StartedAt.IsZero() && !now.Before(fact.StartedAt.Add(imagePlanningContinuationLimit+imagePlanningRecoveryGrace))
}

func (r *autonomousImageRuntime) startMissingImages(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, receipt aiworkbench.ImagePlanningReceipt, spent int64) (imageagent.RunProjection, error) {
	var empty imageagent.RunProjection
	if intent.Autonomous.ExistingFill != nil {
		return empty, imageagent.ErrCommandBlocked
	}
	var remaining int64
	if !intent.Autonomous.UsesDirectSettlement() {
		authorizedPoints := intent.AuthorizedImageMicropoints()
		var err error
		remaining, err = imageagent.AutonomousRemainingImageBudget(authorizedPoints, authorizedPoints, spent, true)
		if err != nil {
			if intent.Input.Consent.UseAvailablePoints && spent >= authorizedPoints {
				return empty, asset.ErrDeliveryPointsInsufficient
			}
			return empty, err
		}
	}
	grant := imageagent.AutonomousImageGrant{PlatformTrial: intent.Autonomous.ExpectedPlanningOutputVersion() == imageagent.ProductImageObservationPlanVersion,
		TaskID: task.ID, GenerationKey: intent.Autonomous.GenerationKey, IntentDigest: task.ExecutionRequestDigest, PlanOutputDigest: receipt.OutputDigest(),
		RemainingMicropoints: remaining, ExpiresUnix: intent.Autonomous.ExpiresUnix, SettlementVersion: intent.Autonomous.SettlementVersion}
	p, err := r.app.service.GetPreparedImageSet(ctx, imageagent.ImageSourceContextKind(intent.Input.Source.ContextKind), intent.Input.Source.ItemID, grant.RequestID())
	var prepared imageagent.PreparedImageSet
	if err == nil {
		prepared, err = imageagent.PreparedImageSetFromProjection(p)
	} else if errors.Is(err, imageagent.ErrRunNotFound) {
		var template *agentconfig.TemplateRef
		if intent.Style != nil {
			template = &intent.Style.Template
		}
		prepared, err = r.app.service.PrepareAutonomousImageSet(ctx, imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceContextKind(intent.Input.Source.ContextKind),
			ContextID: intent.Input.Source.ItemID, Target: imageagent.ImageTargetSelection{Platform: "product"}, Route: &intent.Autonomous.Route,
			ExpectedModeRevision: intent.Autonomous.ModeRevision, Template: template,
			EffectiveCatalogVersion: intent.Input.Source.EffectiveCatalogVersion, ApplyReceiptID: intent.Input.Source.ApplyReceiptID},
			grant, []byte(receipt.Output), receipt.Basis, intent.Autonomous.ExpectedPlanningOutputVersion())
	}
	if err != nil {
		return empty, err
	}
	if prepared.Projection.Plan.Set.Autonomous == nil || *prepared.Projection.Plan.Set.Autonomous != grant {
		return empty, imageagent.ErrRevisionConflict
	}
	if !grant.UsesDirectSettlement() && intent.Input.Consent.UseAvailablePoints && prepared.Projection.Run.ImageAdmission == nil {
		member := agent.ExecutionIdentity{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID, MemberID: intent.MemberID}
		if err := r.app.imageTasks.agent.checkAgentModelPoints(ctx, member, prepared.Points, orgresource.ErrInsufficientBalance); err != nil {
			return empty, err
		}
	}
	return r.app.service.ConfirmAutonomousImagePlan(ctx, prepared)
}
