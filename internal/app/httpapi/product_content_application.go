package httpapi

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	skillstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillsandbox"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
)

// Only application objects are distinct. Durable runs, configuration, Review,
// Catalog and the invocation/point owners are the current injected instances.
func buildContentProductApplication(ctx context.Context, parent *productAgentApplication, reader catalog.VersionedSnapshotReader, source review.SourcePublicationGateway, repository review.Store, deps commercetool.InvocationDependencies, contexts []texteino.KnowledgeContext) (*productAgentApplication, error) {
	if len(parent.config.ContentTextPolicies) == 0 || configstore.VerifyContentConfigurationSchema(ctx, parent.config.RunDB) != nil {
		return nil, nil
	}
	copy := *parent
	a := &copy
	a.content = nil
	if skillstore.VerifySchema(ctx, parent.config.RunDB) == nil {
		var err error
		a.skills, err = skillstore.New(parent.config.RunDB)
		if err != nil {
			return nil, err
		}
	}
	definition, definitions := contentagent.Registration()
	a.definition = definition
	principal, ok := deps.PrincipalResolver.(productAgentPrincipal)
	if !ok {
		return nil, agent.ErrUnavailable
	}
	deps.PrincipalResolver = productAgentPrincipal{application: a, request: principal.request}
	a.scriptDependencies = deps
	if a.config.ScriptSandbox != nil {
		worker, err := skillsandbox.New(*a.config.ScriptSandbox)
		if err != nil {
			return nil, err
		}
		a.script, a.scriptDescriptor = worker, worker.Descriptor()
	}
	var err error
	a.canonical, err = canonicalinspect.NewInvoker(reader, definition, deps)
	if err != nil {
		return nil, err
	}
	a.sources, err = sourceevidenceinspect.NewInvoker(reader, productAgentSourceGateway{application: a, request: source}, definition, deps)
	if err != nil {
		return nil, err
	}
	a.assets, a.readiness = nil, nil
	policies := make(map[governed.RouteKey]governed.RoutePolicy, len(a.config.ContentTextPolicies))
	for org, policy := range a.config.ContentTextPolicies {
		policies[governed.RouteKey{OrganizationID: org, Operation: aicapability.OperationProductContentDecision}] = policy
	}
	routes, err := newProductTextRouteResolver(a.config, policies)
	if err != nil {
		return nil, err
	}
	a.titleRoutes = routes
	a.selectTitleProfile = func(ctx context.Context, org string) (aicapability.ModelProfile, error) {
		purpose, _ := ctx.Value(contentProfilePurpose{}).(string)
		route, err := routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationProductContentDecision, ModelPurpose: purpose})
		return route.Profile, err
	}
	executor := &governed.Executor{Ledger: a.config.Ledger, AuthorizeInvocation: a.AuthorizeModelInvocation, Logger: a.config.TextLogger, Admission: a.textAdmission, Resolve: func(ctx context.Context, input aicapability.TextInputIdentity) (governed.QualifiedRoute, error) {
		if a.platformTextTitleSelected(input.OrganizationID) && agentconfig.BailianNativeTitleProfile(input.Profile) {
			return a.config.PlatformChannels.ResolvePlatformTextTitle(ctx, input, a.config.ChannelCredentials)
		}
		if a.platformTextDescriptionSelected(input.OrganizationID) && platformTextDescriptionProfile(input.Profile) {
			return a.config.PlatformChannels.ResolvePlatformTextDescription(ctx, input, a.config.ChannelCredentials)
		}
		if a.platformTextSellingPointsSelected(input.OrganizationID) && platformTextSellingPointsProfile(input.Profile) {
			return a.config.PlatformChannels.ResolvePlatformTextSellingPoints(ctx, input, a.config.ChannelCredentials)
		}
		route, err := routes.Resolve(ctx, input)
		if err == nil && a.formalTitleSelected(input.OrganizationID) && agentconfig.BailianNativeTitleProfile(input.Profile) {
			if route.CredentialOwner != credential.PlatformOwner || route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) {
				return governed.QualifiedRoute{}, agent.ErrUnavailable
			}
			route.Profile, _, err = a.qualifiesFormalTitle(ctx, input.OrganizationID, route.Profile)
		} else if err == nil && a.isolatedNativeAvailable(a.config.nativeTitle) && agentconfig.BailianNativeTitleProfile(input.Profile) {
			route.Profile = nativeTitleExecutionProfile(route.Profile)
		} else if err == nil && agentconfig.NativeTextWorkbenchProfile(input.Profile) &&
			(input.Profile.PromptVersion == agentconfig.NativeSellingPointsPromptVersion && a.isolatedNativeAvailable(a.config.nativeSellingPoints) ||
				input.Profile.PromptVersion == agentconfig.NativeDescriptionPromptVersion && a.isolatedNativeAvailable(a.config.nativeDescription)) {
			route.Profile = nativeTextExecutionProfile(route.Profile, input.Profile.PromptVersion)
		} else if err == nil && (input.Profile.PromptVersion == agentconfig.ScopedContentPromptVersion ||
			input.Profile.PromptVersion == agentconfig.BailianScopedContentPromptVersion ||
			agentconfig.IsBailianProjectSellingPointsPrompt(input.Profile.PromptVersion)) {
			route.Profile = agentconfig.ScopedContentProfileForPrompt(route.Profile, input.Profile.PromptVersion)
		}
		return route, err
	}, BaseTransport: a.config.TextTransport, PresetTransport: a.config.PlatformChannels.PresetTextTransport(), OwnedPresetTransport: a.config.PlatformChannels.OwnedPresetTransport(), Authorize: func(ctx context.Context, input aicapability.TextInputIdentity) error {
		if scheduledExecutionContext(ctx) {
			return a.authorizeScheduledSend(ctx, input)
		}
		if listingAgentContext(ctx) {
			return a.authorizeListingModel(ctx, input.OrganizationID, input.ActorID, input.MemberID)
		}
		identity, err := a.freshIdentity(ctx)
		if err != nil || identity.TenantID != input.OrganizationID || identity.UserID != input.ActorID || identity.EffectiveMemberID != input.MemberID {
			return review.ErrForbidden
		}
		return nil
	}}
	model, err := texteino.NewContentAgentTextModel(executor, a.configuration, a.selectTitleProfile, func(ctx context.Context, org string) texteino.TextRouteReadiness {
		return texteino.TextRouteReadiness(a.contentReadiness(ctx, org))
	}, contentagent.ModelTools(), a.freshIdentity, contexts...)
	if err != nil {
		return nil, err
	}
	model, err = model.WithExecutionResolver(a.resolveExecutionIdentity)
	if err != nil {
		return nil, err
	}
	if a.skills != nil {
		model, err = model.WithSkillContext(productSkillContext{application: a})
		if err != nil {
			return nil, err
		}
	}
	model.WithWorkbenchContext(a.readContentWorkbenchContext)
	model.WithProjectSellingPointsProfile(a.projectSellingPointsProfile)
	model.WithContentPurposeProfile(a.selectedProfile)
	model.WithDynamicTextPoints(a.availableAgentModelPoints)
	a.model = model
	a.reviews.WithWorkbenchAccess(a.authorizeWorkbenchReview)
	a.policyAdoption, err = review.NewPolicyAdoptionService(reader, source, repository, a.authorizer, a.titlePolicyScope, a.resolveTitlePolicy)
	if err != nil {
		return nil, err
	}
	a.policyAdoption.WithWorkbenchAccess(a.authorizeWorkbenchReview)
	a.policyAdoption.WithExecutionGate(a.acquireSkillReview)
	guard, err := configstore.NewGuard(a.config.RunDB, a.configuration, a.store, func(id, version string) (agent.Limits, error) {
		if id != definition.ID || version != definition.Version {
			return agent.Limits{}, agentconfig.ErrDefinition
		}
		return a.config.Limits, nil
	}, a.currentModeIdentity)
	if err != nil {
		return nil, err
	}
	if a.skills != nil {
		guard, err = guard.WithSkillGuard(a.checkSkillClaim)
		if err != nil {
			return nil, err
		}
	}
	validator := contentagent.Validator{Authorization: a, Configuration: a.configuration, Identity: a.currentModeIdentity, Observed: contentCandidateEvidenceObserved, Review: func(ctx context.Context, input review.ContentValidationInput) (reviewproposal.Proposal, error) {
		if scheduledExecutionContext(ctx) {
			if a.scheduledReviews == nil {
				return reviewproposal.Proposal{}, agent.ErrUnavailable
			}
			return a.scheduledReviews.ValidateContentCandidate(ctx, input)
		}
		if listingAgentContext(ctx) {
			if a.executionReviews == nil {
				return reviewproposal.Proposal{}, agent.ErrUnavailable
			}
			return a.executionReviews.ValidateContentCandidate(ctx, input)
		}
		identity, err := a.freshIdentity(ctx)
		if err != nil {
			return reviewproposal.Proposal{}, err
		}
		return a.reviews.ValidateContentCandidate(authidentity.WithAuthenticatedIdentity(ctx, identity), input)
	}}
	// Keep the application port available for exact old receipt reads even if
	// the deployment profile is closed. Prepare refuses every new script intent
	// without an admitted executor, before Quote/Claim/model dispatch.
	runtimeConfig := einoruntime.Config{Script: a, Definition: definition, Tools: definitions, Model: model, Gateway: a, Validator: validator, Authorizer: a, Store: guard}
	a.runtime, err = einoruntime.New(runtimeConfig)
	if err != nil {
		return nil, err
	}
	if a.hasFormalTitleAssembly() || a.config.nativeTitle != nil || a.config.nativeSellingPoints != nil || a.config.nativeDescription != nil {
		for _, isolated := range []*isolatedNativeContentConfig{a.config.nativeTitle, a.config.nativeSellingPoints, a.config.nativeDescription} {
			if isolated != nil && !a.isolatedNativeAvailable(isolated) {
				return nil, fmt.Errorf("isolated native content requires the shared platform send gate: %w", agent.ErrUnavailable)
			}
		}
		native := runtimeConfig
		native.Model, native.Script = nil, nil
		native.PreReadTools = []commercetool.ToolRef{canonicalinspect.Definition().Ref}
		native.ADKSourceTool = sourceevidenceinspect.Definition().Ref
		native.NativeTitleContext = a.nativeTitleWorkbenchInput
		native.NativeContentSkills = make(map[string]einoruntime.NativeContentSkill)
		if a.hasFormalTitleAssembly() || a.config.nativeTitle != nil {
			native.NativeContentSkills[agentconfig.ScopedContentPromptVersion] = einoruntime.WorkbenchTitleSkill(a.nativeTitleWorkbenchInput, agentconfig.NativeTitleWorkbenchRequest)
		}
		if a.config.nativeSellingPoints != nil || a.config.platformTextSellingPoints {
			native.NativeContentSkills[agentconfig.NativeSellingPointsPromptVersion] =
				einoruntime.WorkbenchSellingPointsSkill(a.nativeTitleWorkbenchInput, agentconfig.NativeSellingPointsWorkbenchRequest)
		}
		if a.config.nativeDescription != nil || a.config.platformTextDescription {
			native.NativeContentSkills[agentconfig.NativeDescriptionPromptVersion] =
				einoruntime.WorkbenchDescriptionSkill(a.nativeTitleWorkbenchInput, agentconfig.NativeDescriptionWorkbenchRequest)
		}
		native.NativeContent = func(ctx context.Context, in agent.ModelInput, round einoruntime.NativeContentRound) (*schema.Message, error) {
			if agentconfig.IsNativeTextWorkbenchPrompt(in.PromptVersion) {
				if len(round.Tools) != 0 {
					return nil, agent.ErrModelNotDispatched
				}
				skill, ok := native.NativeContentSkills[in.PromptVersion]
				if !ok {
					return nil, agent.ErrModelNotDispatched
				}
				return a.generateNativeContent(ctx, executor, in, round.Messages, nil, func(content string) bool {
					_, err := skill.Decode(in, content)
					return err == nil
				})
			}
			// The admitted OpenAI adapter binds the same fixed definition on
			// its follow-up wire. The ADK only permits one actual source read.
			source := einoruntime.NativeContentSourceInfo()
			if len(round.Tools) == 1 {
				source = round.Tools[0]
			}
			return a.generateNativeContent(ctx, executor, in, round.Messages, source, einoruntime.ValidNativeTitleTerminal)
		}
		a.nativeWorkbenchTitle, err = einoruntime.New(native)
		if err != nil {
			return nil, err
		}
	}
	directTitle := runtimeConfig
	directTitle.SingleCallReadOnly = true
	directTitle.Script = nil
	directTitle.PreReadTools = []commercetool.ToolRef{
		canonicalinspect.Definition().Ref,
		sourceevidenceinspect.Definition().Ref,
	}
	a.directOwnTitle, err = einoruntime.New(directTitle)
	if err != nil {
		return nil, err
	}
	if a.config.PlatformChannels != nil {
		boundedContent := runtimeConfig
		boundedContent.PreReadTools = []commercetool.ToolRef{canonicalinspect.Definition().Ref}
		boundedContent.StopOnInvalidCandidate = func(request agent.Request) bool {
			policy := agentconfig.BailianProjectSellingPointsPolicyForPrompt(request.PromptVersion)
			return agentconfig.DirectWorkbenchContent(request) || agentconfig.SharedProjectSellingPoints(request) ||
				aicapability.BailianShortSellingPointsCount(policy) != 0
		}
		boundedContent.BlockDynamicADKTools = boundedContent.StopOnInvalidCandidate
		boundedContent.ADKSourceTool = sourceevidenceinspect.Definition().Ref
		a.bailianContentPreRead, err = einoruntime.New(boundedContent)
		if err != nil {
			return nil, err
		}
	}
	if a.config.PlatformChannels != nil && a.config.PlatformChannels.DescriptionPilot != nil {
		runtimeConfig.Script = nil
		runtimeConfig.SingleCallReadOnly = true
		runtimeConfig.PreReadTools = []commercetool.ToolRef{canonicalinspect.Definition().Ref}
		a.descriptionPilotFixed, err = einoruntime.New(runtimeConfig)
	}
	return a, err
}

func (a *productAgentApplication) projectSellingPointsProfile(ctx context.Context, org, prompt string) (aicapability.ModelProfile, error) {
	if a.titleRoutes == nil {
		return aicapability.ModelProfile{}, agent.ErrUnavailable
	}
	route, err := a.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: org,
		Operation: aicapability.OperationProductContentDecision, ModelPurpose: aicapability.ContentSellingPoints, Profile: aicapability.ModelProfile{
			PromptVersion: prompt, OutputSchemaVersion: aicapability.ProjectSellingPointsContentSchemaVersion,
		}})
	return route.Profile, err
}

// The shared agent profile callback also serves non-content agents. Only the
// content resolver consumes this server-derived business selection.
type contentProfilePurpose struct{}

func (a *productAgentApplication) selectedProfile(ctx context.Context, org, purpose string) (aicapability.ModelProfile, error) {
	if purpose != "" {
		if aicapability.PurposeOperation(purpose) != aicapability.OperationProductContentDecision {
			return aicapability.ModelProfile{}, agent.ErrUnavailable
		}
		ctx = context.WithValue(ctx, contentProfilePurpose{}, purpose)
	}
	return a.selectTitleProfile(ctx, org)
}

func (a *productAgentApplication) currentWorkbenchExecutionProfile(ctx context.Context, org, prompt string, ref agent.WorkbenchContextRef, purpose string) (aicapability.ModelProfile, error) {
	if aicapability.IsProjectSellingPointsContentPrompt(prompt) {
		return a.projectSellingPointsProfile(ctx, org, prompt)
	}
	profile, err := a.selectedProfile(ctx, org, purpose)
	if !ref.Absent() {
		profile = agentconfig.ScopedContentProfileForPrompt(profile, prompt)
	}
	return profile, err
}

func (a *productAgentApplication) workbenchContentRuntime(request agent.Request) *einoruntime.Runtime {
	if request.RuntimeVersion.UsesNativeContentADK() {
		return a.nativeWorkbenchTitle
	}
	if request.PromptVersion == agentconfig.ShortDescriptionPilotPromptVersion {
		return a.descriptionPilotFixed
	}
	if request.EstimatedTextApproval != "" || agentconfig.UsesFixedContentPreRead(request) {
		return a.bailianContentPreRead
	}
	return a.runtime
}

// This is only the entry hint. Each proposal and send resolves the selected fields again.
func (a *productAgentApplication) contentReadiness(ctx context.Context, org string) governed.RouteReadiness {
	return a.contentReadinessWithPlanner(ctx, org, nil)
}

func (a *productAgentApplication) contentReadinessWithPlanner(ctx context.Context, org string, planning func(string) governed.RouteReadiness) governed.RouteReadiness {
	status := governed.RouteNeedsConfiguration
	for _, purpose := range aicapability.OperationPurposes(aicapability.OperationProductContentDecision) {
		if a.config.ContentTitleOnly && purpose != aicapability.ContentTitle {
			continue
		}
		current := a.titleRoutes.Readiness(ctx, aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationProductContentDecision, ModelPurpose: purpose})
		if current == governed.RouteAvailable && planning != nil {
			current = planning(purpose)
		}
		if current == governed.RouteAvailable {
			return current
		}
		if current == governed.RouteUnavailable {
			status = current
		}
	}
	return status
}
