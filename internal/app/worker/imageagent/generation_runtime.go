package imageagentworker

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imageagenttemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/imagex"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"
)

type generationResourceAuthorizer struct {
	repository imageagent.Repository
	authorizer imageagent.ExecutionAuthorizer
}

func (a generationResourceAuthorizer) AuthorizeImageGeneration(ctx context.Context, intent imageagent.GenerationIntent) error {
	projection, err := a.repository.GetProjection(ctx, intent.Identity.RunScope)
	if err != nil {
		return imageagent.ErrIdentityRequired
	}
	run := projection.Run
	platformTrial := projection.Plan.Set != nil && projection.Plan.Set.Autonomous != nil && projection.Plan.Set.Autonomous.PlatformTrial
	if intent.PlatformTrial != platformTrial || platformTrial &&
		(intent.Identity.Attempt != 1 || len(projection.Plan.Slots) != 1 || time.Now().Unix() >= projection.Plan.Set.Autonomous.ExpiresUnix) {
		return imageagent.ErrCommandBlocked
	}
	if run.ScopeProtocol != imageagent.OrganizationScopeProtocol || run.MemberID != intent.MemberID || run.TenantID != intent.Identity.TenantID || run.UserID != intent.Identity.OwnerUserID || run.ID != intent.Identity.RunID {
		return imageagent.ErrIdentityRequired
	}
	return a.authorizer.AuthorizeExecution(ctx, imageagent.ExecutionIdentity{ScopeProtocol: run.ScopeProtocol, RunID: run.ID, TenantID: run.TenantID, UserID: run.UserID, MemberID: run.MemberID, BusinessTaskID: run.BusinessTaskID})
}

func buildOrganizationGeneration(cfg config.ImageAgentGenerationConfig, db, commercial *gorm.DB, repository imageagent.Repository, authorizer imageagent.ExecutionAuthorizer, logger *logrus.Logger, sourceContexts ...imageagent.ImageSetContextReader) (*imageagent.GenerationExecution, imageagent.GenerationRecovery, error) {
	return buildOrganizationGenerationWithCurrent(cfg, db, commercial, repository, authorizer, logger, nil, nil, nil, sourceContexts...)
}
func buildOrganizationGenerationWithCurrent(cfg config.ImageAgentGenerationConfig, db, commercial *gorm.DB, repository imageagent.Repository, authorizer imageagent.ExecutionAuthorizer, logger *logrus.Logger, current d.SharedCategoryReader, credentials credential.SecretReader, artifacts imageagenttemporal.DurableArtifactStore, sourceContexts ...imageagent.ImageSetContextReader) (*imageagent.GenerationExecution, imageagent.GenerationRecovery, error) {
	if len(sourceContexts) > 1 {
		return nil, nil, imageagent.ErrValidation
	}
	facts, ok := repository.(imageagent.GenerationFactRepository)
	if !ok || db == nil || commercial == nil || authorizer == nil {
		return nil, nil, imageagent.ErrValidation
	}
	executionAuthorizer := imageSetGenerationAuthorizer{repository: repository, live: authorizer}
	var colorReworkInventory productasset.ImageSetInventoryReader
	var managedSources imageagent.ManagedImageSetSourceReader
	if len(sourceContexts) == 1 {
		guard, ok := sourceContexts[0].(imageagent.ImageSetSourceGuard)
		if !ok {
			return nil, nil, imageagent.ErrCommandBlocked
		}
		executionAuthorizer.sources = guard
		colorReworkInventory, _ = sourceContexts[0].(productasset.ImageSetInventoryReader)
		managedSources, _ = sourceContexts[0].(imageagent.ManagedImageSetSourceReader)
	}
	resources, err := resourceadapter.NewGormImageGenerationRepository(commercial, resourceadapter.TransactionConfig{}, facts, generationResourceAuthorizer{repository, executionAuthorizer})
	if err != nil {
		return nil, nil, err
	}
	recovery, err := imageagent.NewGenerationRecovery(facts, resources)
	if err != nil {
		return nil, nil, err
	}
	// Removing a current price disables NEW work, never settlement of an
	// existing immutable price/proof. Ordinary startup does not install schema.
	if cfg == (config.ImageAgentGenerationConfig{}) {
		return nil, recovery, nil
	}
	if !cfg.Configured() {
		return nil, nil, imageagent.ErrBudgetQuoteUnavailable
	}
	limits, err := resourceadapter.NewGormMemberLimitRepository(commercial, resourceadapter.TransactionConfig{})
	if err != nil {
		return nil, nil, err
	}
	profile, err := loadEmbeddedImagePolicyResolver()
	if err != nil {
		return nil, nil, err
	}
	var componentLogger *logrus.Entry
	if logger != nil {
		componentLogger = logrus.NewEntry(logger).WithField("component", "image-agent-generation")
	}
	platformStop, _ := repository.(imageagent.PlatformProductImageStopReader)
	factory := generationProviderFactory{current: current, credentials: organizationCredentialAdmission{resolver: credentials}, price: cfg, profile: profile, logger: componentLogger, facts: facts, artifacts: artifacts, platformStop: platformStop,
		authorizeAutoFill: executionAuthorizer.authorizeAutoFillSlot}
	authorizeDirect := func(ctx context.Context, intent imageagent.GenerationIntent) error {
		if !cfg.PlatformImageActualUsageDebit || !cfg.PlatformDefaultProductImage || !intent.UsesDirectSettlement() {
			return imageagent.ErrCommandBlocked
		}
		projection, err := repository.GetProjection(ctx, intent.Identity.RunScope)
		if err != nil {
			return err
		}
		set := projection.Plan.Set
		if set == nil || set.Autonomous == nil || !set.Autonomous.UsesDirectSettlement() ||
			projection.Run.MemberID != intent.MemberID || projection.Run.IdempotencyKey != set.Autonomous.RequestID() ||
			projection.Run.ActivePlanRevision != intent.Identity.PlanRevision ||
			intent.Identity.Attempt != 1 || time.Now().Unix() >= set.Autonomous.ExpiresUnix ||
			imageagent.ValidateImageSetAdmission(projection.Run, projection.Plan) != nil ||
			projection.Run.ImageAdmission.Command.ConfirmActionID != set.Autonomous.ConfirmActionID() {
			return imageagent.ErrCommandBlocked
		}
		return resources.CheckGenerationDirectSpend(ctx, intent)
	}
	executor, err := imageagent.NewGenerationExecution(imageagent.GenerationExecutionDependencies{Facts: facts, Resources: resources, Authorizer: executionAuthorizer, MaxSourceBytes: productimage.MaxInlineArtifactBytes, ColorReworkInventory: colorReworkInventory,
		PrepareProvider: factory.prepare, RevalidateProvider: factory.revalidate, ReadAcceptedGRSaiImage: factory.readAcceptedGRSaiImage,
		ReadProviderOutput: generationOutputRecovery(nil, logger), AuthorizeDirectImageGeneration: authorizeDirect,
		ReadMemberLimit: func(ctx context.Context, org, member string) (imageagent.GenerationMemberLimit, error) {
			read, err := limits.ReadMonthlyLimit(ctx, org, member)
			return imageagent.GenerationMemberLimit{Version: read.Version, MonthStart: read.MonthStart}, err
		},
		ReadSourceBytes: func(ctx context.Context, input imageagent.SlotExecutionInput) ([]byte, error) {
			catalog, err := repository.GetAssetCatalog(ctx, imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID})
			if err != nil {
				return nil, err
			}
			if err := validateGenerationSourceCatalog(catalog, input.AssetCatalog); err != nil {
				return nil, err
			}
			if len(input.Slot.SourceAssetIDs) == 1 {
				for _, asset := range catalog.Assets {
					if asset.ID != input.Slot.SourceAssetIDs[0] || asset.ManagedProductOriginalDigest() == "" {
						continue
					}
					if managedSources == nil {
						return nil, imageagent.ErrCommandBlocked
					}
					return managedSources.ReadManagedImageSetSource(ctx, input, asset)
				}
			}
			return readGenerationSource(ctx, input)
		},
	})
	return executor, recovery, err
}

func validateGenerationSourceCatalog(persisted, supplied imageagent.AssetCatalog) error {
	canonical, err := imageagent.NormalizeAssetCatalog(supplied)
	// The content hash binds every asset and product input. CreatedAt is
	// bookkeeping: PostgreSQL stores fewer fractional digits than Temporal JSON.
	if err != nil || persisted.Manifest.Version != canonical.Manifest.Version || persisted.Manifest.Hash != canonical.Manifest.Hash {
		return imageagent.ErrRevisionConflict
	}
	return nil
}

func revalidateGenerationImageSet(ctx context.Context, repository imageagent.Repository, contexts imageagent.ImageSetSourceGuard, input imageagent.SlotExecutionInput) error {
	if input.ImageSet == nil && input.Artwork == nil {
		return nil
	}
	if contexts == nil {
		return imageagent.ErrCommandBlocked
	}
	projection, err := repository.GetProjection(ctx, imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(projection.Plan.Set, input.ImageSet) {
		return imageagent.ErrRevisionConflict
	}
	if projection.Plan.Artwork != nil || input.Artwork != nil {
		guard, ok := contexts.(imageagent.ArtworkSourceGuard)
		if !ok || !reflect.DeepEqual(projection.Plan.Artwork, input.Artwork) || imageagent.ValidateArtworkAdmission(projection.Run, projection.Plan) != nil {
			return imageagent.ErrCommandBlocked
		}
		return guard.AuthorizeArtworkExecution(ctx, input.OrganizationIdentity, projection)
	}
	if err := contexts.AuthorizeImageSetSource(ctx, input.OrganizationIdentity, projection); err != nil {
		return err
	}
	authority, _ := contexts.(imageagent.AutonomousImageRunAuthorizer)
	return imageagent.CheckAutonomousImageRun(ctx, authority, input.OrganizationIdentity, projection, time.Now())
}

type imageSetGenerationAuthorizer struct {
	repository imageagent.Repository
	live       imageagent.ExecutionAuthorizer
	sources    imageagent.ImageSetSourceGuard
}

func (a imageSetGenerationAuthorizer) AuthorizeExecution(ctx context.Context, id imageagent.ExecutionIdentity) error {
	if err := a.live.AuthorizeExecution(ctx, id); err != nil {
		return err
	}
	projection, err := a.repository.GetProjection(ctx, imageagent.RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: id.RunID})
	if err != nil {
		return err
	}
	if projection.Plan.Set == nil && projection.Plan.Artwork == nil {
		return nil
	}
	return revalidateGenerationImageSet(ctx, a.repository, a.sources, imageagent.SlotExecutionInput{RunID: id.RunID, TenantID: id.TenantID, UserID: id.UserID, OrganizationIdentity: id, ImageSet: projection.Plan.Set, Artwork: projection.Plan.Artwork})
}

func (a imageSetGenerationAuthorizer) authorizeAutoFillSlot(ctx context.Context, input imageagent.SlotExecutionInput) error {
	id := input.OrganizationIdentity
	caller, verified := authidentity.AuthenticatedIdentityFromContext(ctx)
	route := selectedImageRoute(input)
	if !verified || caller.TenantID != id.TenantID || caller.EffectiveOrganizationID != id.TenantID ||
		caller.UserID != id.UserID || caller.EffectiveMemberID != id.MemberID ||
		a.sources == nil || imageagent.ValidateOrganizationExecution(id, input.RunID) != nil ||
		id.TenantID != input.TenantID || id.UserID != input.UserID || input.Attempt != 1 || input.Artwork != nil ||
		route == nil || route.BindingID != d.PlatformGRSaiAutoFillBinding ||
		input.ImageSet == nil || input.ImageSet.Autonomous == nil || !input.ImageSet.Autonomous.UsesDirectSettlement() {
		return imageagent.ErrCommandBlocked
	}
	if err := a.live.AuthorizeExecution(ctx, id); err != nil {
		return err
	}
	scope := imageagent.RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: id.RunID}
	p, err := a.repository.GetProjection(ctx, scope)
	if err != nil {
		return err
	}
	if p.StopsOwnProductImageDispatch(input.PlanRevision) {
		return imageagent.ErrCommandBlocked
	}
	if err := imageagent.ValidatePersistedImageSetSlot(input, p); err != nil {
		return err
	}
	if err := a.sources.AuthorizeImageSetSource(ctx, id, p); err != nil {
		return err
	}
	authority, _ := a.sources.(imageagent.AutonomousImageRunAuthorizer)
	return imageagent.CheckAutonomousImageRun(ctx, authority, id, p, time.Now())
}

// AuthorizeAcceptedImageLookup only admits a previously accepted platform
// request for reconciliation. Dispatch still uses AuthorizeExecution.
func (a imageSetGenerationAuthorizer) AuthorizeAcceptedImageLookup(ctx context.Context, input imageagent.SlotExecutionInput, fact imageagent.GenerationFact) error {
	id := input.OrganizationIdentity
	if err := a.live.AuthorizeExecution(ctx, id); err != nil {
		return err
	}
	if input.ImageSet == nil || input.ImageSet.Source.ContextKind != imageagent.ImageSourceOwnProduct || input.ImageSet.Autonomous == nil ||
		!fact.Intent.UsesPlatformGRSaiProductImage() || fact.ProviderTask.ID == "" || fact.TerminalProofDigest() != "" {
		return imageagent.ErrCommandBlocked
	}
	scope := imageagent.RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: id.RunID}
	identity := fact.Intent.Identity
	if identity.RunScope != scope || fact.Intent.MemberID != id.MemberID || identity.PlanRevision != input.PlanRevision ||
		identity.SlotID != input.Slot.ID || identity.Attempt != input.Attempt {
		return imageagent.ErrRevisionConflict
	}
	p, err := a.repository.GetProjection(ctx, scope)
	if err != nil {
		return err
	}
	if p.Run.MemberID != id.MemberID || p.Run.BusinessTaskID != id.BusinessTaskID || p.Run.ActivePlanRevision != input.PlanRevision ||
		!reflect.DeepEqual(p.Plan.Set, input.ImageSet) || imageagent.ValidateImageSetAdmission(p.Run, p.Plan) != nil {
		return imageagent.ErrRevisionConflict
	}
	facts, ok := a.repository.(imageagent.GenerationFactRepository)
	if !ok {
		return imageagent.ErrCommandBlocked
	}
	current, err := facts.ReadGenerationFact(ctx, identity)
	if err != nil {
		return err
	}
	if current.IntentID != fact.IntentID || current.Fingerprint != fact.Fingerprint ||
		current.ProviderTask.ID != fact.ProviderTask.ID || !current.ProviderTask.AcceptedAt.Equal(fact.ProviderTask.AcceptedAt) ||
		current.TerminalProofDigest() != "" {
		return imageagent.ErrRevisionConflict
	}
	return nil
}

func readGenerationSource(ctx context.Context, input imageagent.SlotExecutionInput) ([]byte, error) {
	if len(input.Slot.SourceAssetIDs) != 1 || input.AssetCatalog.Manifest.Hash == "" {
		return nil, imageagent.ErrValidation
	}
	catalog, err := imageagent.NormalizeAssetCatalog(input.AssetCatalog)
	if err != nil {
		return nil, imageagent.ErrValidation
	}
	for _, asset := range catalog.Assets {
		if asset.ID != input.Slot.SourceAssetIDs[0] || asset.Type != imageagent.AuthorizedAssetSource {
			continue
		}
		client := httpimage.NewPublicImageHTTPClient()
		maxBytes := int64(productimage.MaxInlineArtifactBytes)
		if input.Slot.Recipe != nil && input.Slot.Recipe.Quote.Provider == aicapability.ToAPIsProductImageProvider {
			if _, err := imageagent.ToAPIsImageSetSource(catalog, asset.ID); err != nil {
				return nil, err
			}
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			maxBytes = aicapability.GRSaiProductImageMaxSourceBytes
		}
		data, err := httpimage.Download(ctx, client, asset.URL, maxBytes)
		if err != nil {
			return nil, errors.New("source image is unavailable")
		}
		if _, err = imagex.Inspect(data); err != nil {
			return nil, imageagent.ErrValidation
		}
		return data, nil
	}
	return nil, imageagent.ErrValidation
}
