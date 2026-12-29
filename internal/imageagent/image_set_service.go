package imageagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

// The transport supplies identities only. URLs, dimensions, prompt, quote and
// requirement claims are resolved by the existing source/config/rule owners.
var ErrImageRouteChanged = errors.New("selected image route version is unavailable")

type PrepareImageSetInput struct {
	Gallery                                                   *GalleryStage `json:"gallery,omitempty"`
	OriginalCatalogVersion                                    uint64        `json:",omitempty"`
	autonomous                                                *AutonomousImageGrant
	autonomousComposition                                     map[string]string
	autonomousParameters                                      *agentconfig.DerivedImageParameters
	ListManagedOriginals                                      bool                     `json:"-"`
	DescribeOriginalSource                                    bool                     `json:"-"`
	PerSlot                                                   *ImageSetSlotReferences  `json:",omitempty"`
	ColorImages                                               *ColorImageSelection     `json:",omitempty"`
	ColorRework                                               *ColorImageReworkRequest `json:",omitempty"`
	Route                                                     *ImageRouteSelection     `json:",omitempty"`
	Text                                                      *ImageTextSelection      `json:",omitempty"`
	Method                                                    *agent.SkillVersionRef   `json:",omitempty"`
	ExpectedModeRevision                                      string
	ContextKind                                               ImageSourceContextKind `json:"-"`
	RequestID, ContextID                                      string
	Template                                                  *agentconfig.TemplateRef
	Target                                                    ImageTargetSelection
	SharedOriginalIDs, CarouselOriginalIDs, DetailOriginalIDs []string
	OfficialPlacements                                        map[string]OfficialImagePlacement `json:",omitempty"`
	EffectiveCatalogVersion                                   uint64                            `json:",omitempty"`
	ApplyReceiptID                                            string                            `json:",omitempty"`
	SelectedTaskIDs                                           []string                          `json:",omitempty"`
	RegenerateFromRunID                                       string                            `json:",omitempty"`
}

type ImageTargetSelection struct {
	Platform, StoreID, Site string
	CategoryID              int64
	RecordID                string `json:",omitempty"`
}

type ImageSetPreparation struct {
	HistoricalSource       bool
	ColorOptions           []ImageColorOption `json:"-"`
	OriginalPositions      map[string]int     `json:"-"`
	OwnProduct             bool               `json:"-"`
	EffectivePublicationID string             `json:"-"`
	GeneratedArtwork       bool               `json:"-"`
	Source                 ImageSourceBinding
	Target                 ImageTarget
	Catalog                AssetCatalog
	Observations           []ImageSourceObservation
	Evidence               map[string]string
	OfficialPlacements     map[string]OfficialImagePlacement
}

type ImageSetContextReader interface {
	ResolveImageSet(context.Context, ExecutionIdentity, PrepareImageSetInput) (ImageSetPreparation, error)
	RevalidateImageSet(context.Context, ExecutionIdentity, RunProjection) error
}

// Dispatch checks current source ownership and references. Exact input bytes
// are separately copied and verified by the generation effect owner.
type ImageSetSourceGuard interface {
	AuthorizeImageSetSource(context.Context, ExecutionIdentity, RunProjection) error
}

type ManagedImageSetSourceReader interface {
	ReadManagedImageSetSource(context.Context, SlotExecutionInput, AuthorizedAsset) ([]byte, error)
}

type ImageSetQuoteReader interface {
	ReadImageGenerationQuote(context.Context, ExecutionIdentity, *ImageRouteSelection) (ImageGenerationQuote, error)
}

// Member-facing projection excludes endpoints and credential references.
type ImageGenerationOption struct {
	Ability                   string               `json:"ability,omitempty"`
	ChannelName               string               `json:"channelName,omitempty"`
	RecommendedForPlan        bool                 `json:"recommendedForPlan,omitempty"`
	EditingDefaultUnavailable bool                 `json:"editingDefaultUnavailable,omitempty"`
	ReferencePriceVersion     string               `json:"referencePriceVersion,omitempty"`
	UnitVersion               string               `json:"unitVersion"`
	Route                     *ImageRouteSelection `json:"route,omitempty"`
	Model                     string               `json:"model"`
	Provider                  string               `json:"provider,omitempty"`
	Quality                   string               `json:"quality"`
	Resolution                string               `json:"resolution"`
	Points                    int64                "json:\"points,string\""
	MaximumReferences         int                  `json:"maximumReferences,omitempty"`
}
type ImageGenerationOptionsReader interface {
	ReadImageGenerationOptions(context.Context, ExecutionIdentity) ([]ImageGenerationOption, error)
}

type ImageSetDependencies struct {
	PlatformDefaultEnabled bool
	ConfigurationCapacity  ImageConfigurationCapacity
	ConfirmedCopy          ImageTextReviewReader
	Configuration          agentconfig.ImageConfigurationRepository
	Contexts               ImageSetContextReader
	Quotes                 ImageSetQuoteReader
	ColorReworkInventory   productasset.ImageSetInventoryReader
	ColorReworkApprovals   productasset.ApprovalCommitReader
	HardLimits             agentconfig.ImageRunLimits
	Now                    func() time.Time
}

func (s *Service) imageSetStartAllowed(ctx context.Context, org string, route *ImageRouteSelection, kind ImageSourceContextKind, target string) bool {
	if s.restrictedOrganization != "" && s.restrictedOrganization != org {
		return false
	}
	if route != nil && d.IsPlatformProductImageBinding(route.BindingID) {
		return s.imageSets.PlatformDefaultEnabled && org != "" && kind.SupportsProductDelivery() && target == "product"
	}
	return s.tenantStartAllowed(ctx, org)
}

func WithImageSetDependencies(d ImageSetDependencies) ServiceOption {
	return func(s *Service) error {
		if d.Configuration == nil || d.Contexts == nil || d.Quotes == nil || !d.HardLimits.Valid() {
			return ErrValidation
		}
		if d.Now == nil {
			d.Now = time.Now
		}
		s.imageSets = &d
		return nil
	}
}

type PreparedImageSet struct {
	Projection              RunProjection
	PlanDigest, QuoteDigest string
	Images                  int
	Points                  int64 "json:\",string\""
}

type ConfirmImagePlanInput struct {
	CheckGallery                             func(context.Context, ExecutionIdentity, *GalleryStage, ImageSourceBinding) bool `json:"-"`
	RunID, ActionID, PlanDigest, QuoteDigest string
	ExpectedRevision                         int64
}

func imageSetRunID(identity ExecutionIdentity, input PrepareImageSetInput) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(generationHash(struct{ OrganizationID, ActorID, ContextKind, ContextID, RequestID string }{identity.TenantID, identity.UserID, string(input.ContextKind), input.ContextID, input.RequestID}))).String()
}

func (s *Service) GetPreparedImageSet(ctx context.Context, kind ImageSourceContextKind, contextID, requestID string) (RunProjection, error) {
	if _, err := s.executionIdentity(ctx); err != nil {
		return RunProjection{}, err
	}
	if !s.organizationScope {
		return RunProjection{}, ErrValidation
	}
	return (&RunReader{repository: s.repository}).GetPreparedImageSet(ctx, kind, contextID, requestID)
}

func validPrepareImageSetInput(input PrepareImageSetInput) bool {
	if input.Gallery != nil && !input.Gallery.valid(input) {
		return false
	}
	if input.Route != nil && !input.Route.Valid() {
		return false
	}
	if !input.Text.Valid() {
		return false
	}
	if input.Method != nil && !(ImageMethodBinding{Skill: *input.Method, PolicyVersion: ImageMethodPolicyVersion}).Valid() {
		return false
	}
	if _, err := agentconfig.ParseModeRevision(input.ExpectedModeRevision); err != nil {
		return false
	}
	if !input.ContextKind.Valid() {
		return false
	}
	if r := input.ColorRework; r != nil {
		return input.ContextKind.SupportsProductDelivery() && input.Target == (ImageTargetSelection{Platform: "product"}) &&
			agentconfig.UUID(input.RequestID) && canonicalImageValue(input.ContextID) && agentconfig.UUID(input.RegenerateFromRunID) &&
			agentconfig.UUID(r.SlotID) && agentconfig.UUID(r.Head.ActionID) && r.Head.Valid() && validImageComposition(r.Composition) &&
			(r.OriginalID == "" && r.OriginalIDs == nil || validImageSetOriginals(r.OriginalID, r.OriginalIDs)) &&
			input.Text != nil && input.Text.Mode == "none" && input.Template != nil && input.Route != nil &&
			input.EffectiveCatalogVersion > 0 && input.EffectiveCatalogVersion <= 1<<63-1 &&
			(input.ApplyReceiptID == "" || agentconfig.UUID(input.ApplyReceiptID)) &&
			input.PerSlot == nil && input.ColorImages == nil && len(input.SelectedTaskIDs)+len(input.OfficialPlacements)+
			len(input.SharedOriginalIDs)+len(input.CarouselOriginalIDs)+len(input.DetailOriginalIDs) == 0
	}
	if len(input.SelectedTaskIDs) > MaxPlanSlots || input.RegenerateFromRunID != "" && (!agentconfig.UUID(input.RegenerateFromRunID) || len(input.SelectedTaskIDs) == 0) {
		return false
	}
	seenTasks := map[string]bool{}
	for _, id := range input.SelectedTaskIDs {
		if !canonicalImageValue(id) || seenTasks[id] {
			return false
		}
		seenTasks[id] = true
	}
	if input.EffectiveCatalogVersion > 1<<63-1 || input.ApplyReceiptID != "" && (!agentconfig.UUID(input.ApplyReceiptID) || input.EffectiveCatalogVersion == 0) {
		return false
	}
	if len(input.OfficialPlacements) > MaxPlanSlots || input.Target.Platform == "product" && len(input.OfficialPlacements) != 0 {
		return false
	}
	for id, position := range input.OfficialPlacements {
		if !canonicalImageValue(id) || position.Site != input.Target.Site || position.Group != "spu" && position.Group != "skc" && position.Group != "sku" && position.Group != "detail" || position.SKC < 0 || position.SKU < 0 || position.Type < 1 || position.Sort < 1 || position.Sort > 100 {
			return false
		}
	}
	if !agentconfig.UUID(input.RequestID) || !canonicalImageValue(input.ContextID) || input.Target.Platform != "product" && (!agentconfig.Platform(input.Target.Platform) || !canonicalImageValue(input.Target.RecordID) || !canonicalImageValue(input.Target.StoreID) || !canonicalImageValue(input.Target.Site) || input.Target.CategoryID <= 0) || input.Target.Platform == "product" && input.Target != (ImageTargetSelection{Platform: "product"}) {
		return false
	}
	if input.Template != nil {
		version, err := strconv.ParseUint(input.Template.Revision, 10, 63)
		if !agentconfig.UUID(input.Template.TemplateID) || err != nil || version == 0 || strconv.FormatUint(version, 10) != input.Template.Revision {
			return false
		}
	}
	for _, group := range [][]string{input.SharedOriginalIDs, input.CarouselOriginalIDs, input.DetailOriginalIDs} {
		if len(group) > agentconfig.MaxSetSourceReferences {
			return false
		}
		seen := map[string]bool{}
		for _, id := range group {
			if !canonicalImageValue(id) || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	if input.PerSlot != nil {
		return input.PerSlot.valid() && input.ColorImages == nil && input.Route != nil && input.ContextKind.AllowsOwnedGeneration(input.autonomous != nil) &&
			input.Target.Platform == "product" && len(input.SharedOriginalIDs)+len(input.CarouselOriginalIDs)+len(input.DetailOriginalIDs) == 0 &&
			(input.PerSlot.ColorOption == "" || input.Template != nil && input.Text != nil && input.Text.Mode == "none" && input.RegenerateFromRunID == "")
	}
	if input.ColorImages != nil {
		return input.ColorImages.Valid() && input.ContextKind == ImageSourceListing && input.Target.Platform == "product" &&
			input.Route != nil && input.Template != nil && input.Text != nil && input.Text.Mode == "none" && input.RegenerateFromRunID == "" &&
			(input.SelectedTaskIDs == nil || len(input.SelectedTaskIDs) > 0) &&
			len(input.SharedOriginalIDs)+len(input.CarouselOriginalIDs)+len(input.DetailOriginalIDs) == 0
	}
	if len(input.SharedOriginalIDs) > 0 {
		return len(input.CarouselOriginalIDs)+len(input.DetailOriginalIDs) == 0
	}
	return len(input.CarouselOriginalIDs)+len(input.DetailOriginalIDs) > 0
}

func PreparedImageSetFromProjection(projection RunProjection) (PreparedImageSet, error) {
	if projection.Plan.Set == nil {
		return PreparedImageSet{}, ErrValidation
	}
	digest, err := ImageSetPlanDigest(projection.Plan)
	if err != nil {
		return PreparedImageSet{}, err
	}
	return PreparedImageSet{Projection: projection, PlanDigest: digest, QuoteDigest: projection.Plan.Set.QuoteDigest, Images: len(projection.Plan.Slots), Points: projection.Plan.Set.MaxPoints}, nil
}

// ImageQuoteFitsRunCeiling is a read-only preflight, not spending authority.
// PrepareImageSet still checks the actual plan and its resolved snapshot limits.
func (s *Service) ImageQuoteFitsRunCeiling(unit string, images int, points int64) bool {
	if s == nil || s.imageSets == nil {
		return false
	}
	ceiling := s.imageSets.HardLimits
	return (agentconfig.ImageRunLimits{UnitVersion: unit, Images: images, Points: points, ElapsedSeconds: ceiling.ElapsedSeconds}).Within(ceiling)
}

func (s *Service) PrepareImageSet(ctx context.Context, input PrepareImageSetInput) (PreparedImageSet, error) {
	identity, err := s.executionIdentity(ctx)
	if err != nil {
		return PreparedImageSet{}, err
	}
	if !s.organizationScope || s.imageSets == nil || !validPrepareImageSetInput(input) {
		return PreparedImageSet{}, ErrValidation
	}
	if input.ColorRework != nil {
		rework := *input.ColorRework
		rework.Composition = strings.TrimSpace(rework.Composition)
		input.ColorRework = &rework
	}
	identity.BusinessTaskID = input.ContextID
	runID := imageSetRunID(identity, input)
	scope := RunScope{TenantID: identity.TenantID, OwnerUserID: identity.UserID, RunID: runID}
	inputDigest := generationHash(input)
	if input.Method != nil {
		inputDigest = generationHash(struct {
			Input        PrepareImageSetInput
			MethodPolicy string
		}{input, ImageMethodPolicyVersion})
	}
	if input.autonomous != nil {
		inputDigest = generationHash(struct {
			InputDigest string
			Grant       *AutonomousImageGrant
			Composition map[string]string
		}{inputDigest, input.autonomous, input.autonomousComposition})
	}
	if current, readErr := s.repository.GetProjection(ctx, scope); readErr == nil {
		if current.Plan.Set == nil || current.Plan.Set.InputDigest != inputDigest || current.Run.IdempotencyKey != input.RequestID {
			return PreparedImageSet{}, ErrRevisionConflict
		}
		if identity, err = s.identityForRun(identity, current.Run); err != nil {
			return PreparedImageSet{}, err
		}
		if err = s.imageSets.Contexts.RevalidateImageSet(ctx, identity, current); err != nil {
			return PreparedImageSet{}, err
		}
		return PreparedImageSetFromProjection(current)
	} else if !errors.Is(readErr, ErrRunNotFound) {
		return PreparedImageSet{}, readErr
	}
	if !s.imageSetStartAllowed(ctx, identity.TenantID, input.Route, input.ContextKind, input.Target.Platform) {
		return PreparedImageSet{}, ErrCommandBlocked
	}
	var rework colorImageReworkPreparation
	if input.ColorRework != nil {
		rework, err = s.prepareColorImageRework(ctx, identity, &input)
		if err != nil {
			return PreparedImageSet{}, err
		}
		parentSnapshot, err := s.imageSets.Configuration.LoadImageConfiguration(ctx, agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, rework.parent.Plan.Set.Configuration)
		if err != nil {
			return PreparedImageSet{}, err
		}
		if parentSnapshot.Ref() != rework.parent.Plan.Set.Configuration || parentSnapshot.Template != *input.Template {
			return PreparedImageSet{}, ErrRevisionConflict
		}
	}
	resolved, err := s.imageSets.Contexts.ResolveImageSet(ctx, identity, input)
	if err != nil {
		return PreparedImageSet{}, err
	}
	resolved.Catalog, err = NormalizeAssetCatalog(resolved.Catalog)
	if err != nil {
		return PreparedImageSet{}, err
	}
	product := resolved.Catalog.ProductContext
	if product.ProductID == "" || product.ProductID != resolved.Source.ProductID || product.SourceSnapshotVersion == 0 || product.SourceSnapshotVersion != resolved.Source.EffectiveVersion {
		return PreparedImageSet{}, ErrRevisionConflict
	}
	var method *ImageMethodBinding
	var methodText string
	if input.Method != nil {
		method = &ImageMethodBinding{Skill: *input.Method, PolicyVersion: ImageMethodPolicyVersion}
		methodIdentity := identity
		methodIdentity.RunID = runID
		text, release, err := AcquireImageMethod(ctx, s.imageMethods, methodIdentity, method)
		if err != nil {
			return PreparedImageSet{}, err
		}
		release()
		methodText = text
	}
	if resolved.Source.ContextKind != input.ContextKind || resolved.Source.OperationID != input.ContextID || resolved.Source.CatalogHash != resolved.Catalog.Manifest.Hash || resolved.Target.Platform != input.Target.Platform || resolved.Target.StoreID != input.Target.StoreID || resolved.Target.Site != input.Target.Site || resolved.Target.CategoryID != input.Target.CategoryID || resolved.Target.RecordID != input.Target.RecordID {
		return PreparedImageSet{}, ErrRevisionConflict
	}
	if resolved.Source.ApplyReceiptID != input.ApplyReceiptID || input.EffectiveCatalogVersion > 0 && resolved.Source.EffectiveVersion != input.EffectiveCatalogVersion || input.EffectiveCatalogVersion == 0 && resolved.Source.EffectiveVersion != resolved.Source.OriginalVersion {
		return PreparedImageSet{}, ErrRevisionConflict
	}
	selected := selectedImageOriginals(input)
	if len(resolved.Observations) != len(selected) || len(resolved.Catalog.Assets) != len(selected) {
		return PreparedImageSet{}, ErrRevisionConflict
	}
	quote, err := s.imageSets.Quotes.ReadImageGenerationQuote(ctx, identity, input.Route)
	if err != nil {
		return PreparedImageSet{}, err
	}
	if input.PerSlot != nil && (!quote.AllowsProductImageSlotReferences() || !input.PerSlot.MatchesColors(resolved.ColorOptions)) {
		return PreparedImageSet{}, ErrValidation
	}
	if input.PerSlot == nil && input.ColorImages != nil && (!quote.UsesProviderUsage() || !input.ColorImages.Matches(resolved.ColorOptions)) {
		return PreparedImageSet{}, ErrValidation
	}
	if quote.UsesAbilityImage() && (input.autonomous != nil || input.Gallery != nil || input.Route == nil || d.ImageBindingAbility(input.Route.BindingID) != "editing") {
		return PreparedImageSet{}, ErrValidation
	}
	if quote.UsesOwnedFlare() && (input.ContextKind != ImageSourceListing || input.autonomous != nil || input.Route == nil) {
		return PreparedImageSet{}, ErrValidation
	}
	if quote.isProductRoute() {
		if !resolved.OwnProduct || !input.ContextKind.AllowsOwnedGeneration(input.autonomous != nil) || input.Target.Platform != "product" ||
			len(input.SharedOriginalIDs) > 1 || len(input.CarouselOriginalIDs) > 1 || len(input.DetailOriginalIDs) > 1 {
			return PreparedImageSet{}, ErrValidation
		}
		resolved.Source.OwnProduct = true
	}
	if input.Gallery != nil {
		if !resolved.Source.OwnProduct || !quote.UsesProviderUsage() {
			return PreparedImageSet{}, ErrValidation
		}
		if err = s.checkGalleryPreview(ctx, identity, input.Gallery, resolved.Source, input.Route); err != nil {
			return PreparedImageSet{}, err
		}
	}
	var regeneration *ImageSetRegeneration
	if input.RegenerateFromRunID != "" && input.ColorRework == nil {
		if regeneration, err = s.validateImageSetRegeneration(ctx, identity, input, resolved); err != nil {
			return PreparedImageSet{}, err
		}
	}
	byID := map[string]ImageSourceObservation{}
	for _, ref := range resolved.Observations {
		if _, exists := byID[ref.AssetID]; exists {
			return PreparedImageSet{}, ErrRevisionConflict
		}
		byID[ref.AssetID] = ref
	}
	ordered := make([]ImageSourceObservation, 0, len(selected))
	for _, id := range selected {
		ref, ok := byID[id]
		if !ok || !authorizedSetOriginal(resolved.Catalog, id) {
			return PreparedImageSet{}, ErrRevisionConflict
		}
		if quote.Provider == aicapability.ToAPIsProductImageProvider {
			if _, err := ToAPIsImageSetSource(resolved.Catalog, id); err != nil {
				return PreparedImageSet{}, err
			}
		}
		ordered = append(ordered, ref)
	}
	sourceDigest := ImageSourceObservationsDigest(resolved.Source, ordered)
	configCtx, cancelConfig := context.WithTimeout(ctx, time.Second)
	snapshot, err := s.imageSets.Configuration.PrepareImageConfiguration(configCtx, agentconfig.ImageStartCommand{ExpectedModeRevision: input.ExpectedModeRevision, Scope: agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, MemberID: identity.MemberID, RequestKey: input.RequestID, ContextID: input.ContextID, RunID: runID, TargetPlatform: input.Target.Platform, SourceDigest: sourceDigest, InputDigest: inputDigest, Template: input.Template, HardLimits: s.imageSets.HardLimits, ImageSkillRef: input.Method, Derived: input.autonomousParameters})
	cancelConfig()
	if err != nil {
		return PreparedImageSet{}, err
	}
	if snapshot.Scope != (agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}) || snapshot.RunID != runID || snapshot.MemberID != identity.MemberID || snapshot.SourceDigest != sourceDigest || snapshot.InputDigest != inputDigest || snapshot.TargetPlatform != input.Target.Platform || snapshot.Parameters.Validate() != nil || !snapshot.HardLimits.Valid() {
		return PreparedImageSet{}, ErrRevisionConflict
	}
	textBinding, err := s.resolveImageText(ctx, identity, input.Text, resolved, snapshot.Parameters.Language)
	if err != nil {
		return PreparedImageSet{}, err
	}
	var plan Plan
	if input.ColorRework != nil {
		plan, err = rework.build(input, resolved, snapshot, quote, method, textBinding)
	} else {
		plan, err = buildImageSetPlan(input, resolved, snapshot, quote, selected, byID, identity.UserID, method, textBinding, regeneration)
	}
	if err != nil {
		return PreparedImageSet{}, err
	}
	if regeneration != nil {
		plan.Set.Regeneration = regeneration
	}
	matchedTextTasks := map[string]bool{}
	for i := range plan.Slots {
		slot := &plan.Slots[i]
		matchedTextTasks[slot.ID] = true
	}
	for _, id := range textBinding.TaskIDs {
		if !matchedTextTasks[id] {
			return PreparedImageSet{}, ErrValidation
		}
	}
	for _, slot := range plan.Slots {
		prompt := slot.Recipe.Prompt
		if method != nil {
			prompt, err = ComposeImageMethodPrompt(prompt, methodText)
			if err != nil {
				return PreparedImageSet{}, err
			}
		}
		if d.SynchronousImage(quote.Protocol) && validateOpenAIAbilityEdit(prompt, slot.Recipe.References) != nil {
			return PreparedImageSet{}, ErrValidation
		}
		if quote.UsesPlatformProductImageDefault() && len(slot.Recipe.References) > 1 && len(prompt) > quote.Billing.ReferenceEstimate.MaximumPromptBytes {
			return PreparedImageSet{}, ErrValidation
		}
	}
	plan.Set.ModeSnapshotRef = snapshot.ModeSnapshotRef
	if !plan.Set.ModeSnapshotRef.Valid() {
		return PreparedImageSet{}, ErrCommandBlocked
	}
	plan.Set.QuoteDigest, err = ImageSetQuoteDigest(plan)
	if err != nil {
		return PreparedImageSet{}, err
	}
	if err = ValidateImageSetPlan(plan); err != nil {
		return PreparedImageSet{}, err
	}
	if input.ColorRework != nil {
		if err = ValidateInitialSubmittedPlan(plan); err != nil {
			return PreparedImageSet{}, err
		}
		if err = ValidatePlanAgainstCatalog(plan, resolved.Catalog); err != nil {
			return PreparedImageSet{}, err
		}
	}
	encodedPlan, encodeErr := json.Marshal(plan)
	if encodeErr != nil || len(encodedPlan) > 2<<20 {
		return PreparedImageSet{}, ErrValidation
	}
	limits := imageSetLimits(plan, snapshot.HardLimits.ElapsedSeconds)
	if !limits.Within(snapshot.HardLimits) || !limits.Within(s.imageSets.HardLimits) {
		return PreparedImageSet{}, ErrCommandBlocked
	}
	run := Run{ScopeProtocol: identity.ScopeProtocol, ID: runID, BusinessTaskID: input.ContextID, TargetPlatform: input.Target.Platform, TenantID: identity.TenantID, UserID: identity.UserID, MemberID: identity.MemberID, Mode: RunModeManual, IdempotencyKey: input.RequestID, Status: RunStatusAwaitingPlanApproval, CurrentNode: "confirm_plan", Version: 1, ActivePlanRevision: 1, Budget: ImageSetBudget(limits), MaxConcurrentSlots: DefaultMaxConcurrentSlots}
	if plan.Set.Autonomous != nil {
		authority, _ := s.imageSets.Contexts.(AutonomousImageRunAuthorizer)
		boundIdentity := identity
		boundIdentity.RunID = runID
		if err = CheckAutonomousImageRun(ctx, authority, boundIdentity, RunProjection{Run: run, Plan: plan}, s.imageSets.Now()); err != nil {
			return PreparedImageSet{}, err
		}
	}
	projection, err := s.repository.InitializeRun(ctx, ProjectionInitialization{Scope: scope, Run: run, Plan: plan, Catalog: resolved.Catalog, Snapshot: RunProjection{Run: run, Plan: plan}, CommitID: "prepare:" + input.RequestID, EventType: "run.prepared", EventPayload: json.RawMessage(`{}`)})
	if err != nil {
		return PreparedImageSet{}, err
	}
	return PreparedImageSetFromProjection(projection)
}

func selectedImageOriginals(input PrepareImageSetInput) []string {
	if input.PerSlot != nil {
		return input.PerSlot.SourceIDs()
	}
	if input.ColorImages != nil && input.ColorRework == nil {
		ids := input.ColorImages.SourceIDs()
		sort.Strings(ids)
		return ids
	}
	seen := map[string]bool{}
	for _, group := range [][]string{input.SharedOriginalIDs, input.CarouselOriginalIDs, input.DetailOriginalIDs} {
		for _, id := range group {
			seen[id] = true
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func buildImageSetPlan(input PrepareImageSetInput, resolved ImageSetPreparation, snapshot agentconfig.ImageConfigurationSnapshot, quote ImageGenerationQuote, sources []string, observations map[string]ImageSourceObservation, actor string, method *ImageMethodBinding, text *ImageTextBinding, regeneration *ImageSetRegeneration) (Plan, error) {
	template := snapshot.Parameters
	if input.Gallery != nil && !reflect.DeepEqual(template, *agentconfig.GalleryInput().Image) {
		return Plan{}, ErrValidation
	}
	if g := input.Gallery; g != nil && g.Expansion != nil {
		var ok bool
		template.Carousel, template.Detail, ok = g.Expansion.tasks(g.Shots)
		if !ok || !g.valid(input) {
			return Plan{}, ErrValidation
		}
	}
	if len(input.SelectedTaskIDs) > 0 {
		selected := map[string]bool{}
		for _, id := range input.SelectedTaskIDs {
			selected[id] = true
		}
		filter := func(tasks []agentconfig.ContentTask) []agentconfig.ContentTask {
			result := []agentconfig.ContentTask{}
			for _, task := range tasks {
				if selected[task.ID] {
					result = append(result, task)
					delete(selected, task.ID)
				}
			}
			return result
		}
		template.Carousel = filter(template.Carousel)
		template.Detail = filter(template.Detail)
		if len(selected) > 0 {
			return Plan{}, ErrValidation
		}
	}
	if resolved.Target.Platform != "product" && (len(input.OfficialPlacements) != len(template.Carousel)+len(template.Detail) || len(resolved.OfficialPlacements) != len(input.OfficialPlacements)) {
		return Plan{}, ErrRevisionConflict
	}
	if input.PerSlot == nil && template.ShareOriginals != (len(input.SharedOriginalIDs) > 0 || input.ColorImages != nil) {
		return Plan{}, fmt.Errorf("%w: choose originals matching the template sharing mode", ErrValidation)
	}
	plan := Plan{Revision: 1, IdempotencyKey: input.RequestID, CreatedBy: actor, SourceAssetIDs: sources, Set: &ImageSetPlan{Gallery: input.Gallery.clone(), Autonomous: input.autonomous, Method: method, Schema: ImageSetSchema, Source: resolved.Source, Target: resolved.Target, Configuration: snapshot.Ref(), ConfigurationEpoch: snapshot.Epoch, ParametersDigest: snapshot.ParametersDigest, InputDigest: snapshot.InputDigest}}
	picks := make(map[imageSetSlotReferenceKey][]string)
	if input.PerSlot != nil {
		plan.Set.PerSlotReferences = true
		if input.Gallery != nil {
			plan.Set.Regeneration = regeneration
		}
		for _, pick := range input.PerSlot.Selections {
			picks[imageSetSlotReferenceKey{pick.TaskID, pick.Color}] = pick.orderedIDs()
		}
		if input.PerSlot.ColorOption != "" {
			input.ColorImages = &ColorImageSelection{Option: input.PerSlot.ColorOption}
			for _, option := range resolved.ColorOptions {
				if option.Name == input.PerSlot.ColorOption {
					for _, group := range option.Groups {
						input.ColorImages.Groups = append(input.ColorImages.Groups, ColorImageOriginal{Color: group.Value})
					}
					break
				}
			}
		}
	}
	if input.ColorImages != nil {
		count := len(template.Carousel) + len(template.Detail)
		if count == 0 || count*len(input.ColorImages.Groups) > MaxPlanSlots {
			return Plan{}, fmt.Errorf("%w: choose at most %d total images across all colors", ErrValidation, MaxPlanSlots)
		}
	}
	plan.Set.ColorImages = input.ColorImages
	plan.Set.Text = CloneImageTextBinding(text)
	plan.Set.Route = CloneImageRoute(input.Route)
	promptVersion := ImageSetSchema
	if input.Gallery != nil {
		promptVersion = galleryMarksPromptV1
	} else if resolved.Target.Platform == "product" {
		promptVersion = imageSetCompositionPromptV2
	}
	for index, tasks := range [][]agentconfig.ContentTask{template.Carousel, template.Detail} {
		group, ids := "carousel", input.CarouselOriginalIDs
		if index == 1 {
			group, ids = "detail", input.DetailOriginalIDs
		}
		if template.ShareOriginals {
			ids = input.SharedOriginalIDs
		}
		if input.PerSlot == nil && input.ColorImages == nil && (len(tasks) > 0 && len(ids) == 0 || len(tasks) == 0 && len(ids) > 0 && !template.ShareOriginals) {
			return Plan{}, ErrValidation
		}
		groups := []ColorImageOriginal{{}}
		if input.ColorImages != nil {
			groups = input.ColorImages.Groups
		}
		for groupIndex, color := range groups {
			groupIDs := ids
			if color.Color != "" {
				groupIDs = []string{color.OriginalID}
			}
			for order, task := range tasks {
				slotIDs := groupIDs
				if input.PerSlot != nil {
					key := imageSetSlotReferenceKey{task.ID, color.Color}
					originals, ok := picks[key]
					if !ok {
						return Plan{}, ErrValidation
					}
					delete(picks, key)
					slotIDs = originals
					if color.Color != "" && input.ColorImages.Groups[groupIndex].OriginalID == "" {
						input.ColorImages.Groups[groupIndex].OriginalID = originals[0]
					}
				}
				if color.Color != "" {
					task.ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(task.ID+"\x00"+color.Color)).String()
				}
				recipe := &ImageSlotRecipe{Purpose: task.Purpose, Background: template.Background, Language: template.Language, Placement: ImagePlacement{Group: group, Order: order + 1, Color: color.Color}, PromptVersion: promptVersion, Quote: quote}
				if resolved.Target.Platform != "product" {
					placement, ok := resolved.OfficialPlacements[task.ID]
					if !ok {
						return Plan{}, fmt.Errorf("%w: target position for %s is unavailable", ErrValidation, task.ID)
					}
					requested, selected := input.OfficialPlacements[task.ID]
					if !selected || requested != placement {
						return Plan{}, ErrRevisionConflict
					}
					recipe.OfficialPlacement = &placement
				}
				for _, id := range slotIDs {
					recipe.References = append(recipe.References, observations[id])
				}
				if promptVersion == imageSetCompositionPromptV2 && input.PerSlot != nil && len(recipe.References) > 1 {
					recipe.PromptVersion = imageSetCompositionPromptV3
				}
				key := agentconfig.RequiredTaskEvidence(task.Purpose)
				if key != "" {
					fact := resolved.Evidence[key]
					if fact == "" {
						return Plan{}, fmt.Errorf("%w: supplement or deselect %s: %s evidence is required", ErrValidation, task.ID, key)
					}
					recipe.EvidenceDigest = generationHash(struct {
						Source     ImageSourceBinding
						Key, Value string
					}{resolved.Source, key, fact})
				}
				recipe.TaskEvidence = resolved.Evidence[agentconfig.RequiredTaskEvidence(task.Purpose)]
				recipe.VisibleText = imageTextLines(text, task.ID)
				recipe.Composition = input.autonomousComposition[task.ID]
				recipe.Prompt = imageTextPrompt(resolved.Catalog.ProductContext, task.Brief, recipe)
				plan.Slots = append(plan.Slots, Slot{ID: task.ID, Role: SlotRoleForImagePurpose(task.Purpose), SourceAssetIDs: append([]string(nil), slotIDs...), Brief: task.Brief, IdempotencyKey: task.ID, Status: SlotStatusPending, Recipe: recipe})
			}
		}
	}
	if len(picks) != 0 {
		return Plan{}, ErrValidation
	}
	var err error
	plan.Set.MaxPoints, err = ImageSetPoints(plan)
	if err != nil {
		return Plan{}, err
	}
	plan.Set.QuoteDigest, err = ImageSetQuoteDigest(plan)
	if err != nil {
		return Plan{}, err
	}
	if err = ValidateInitialSubmittedPlan(plan); err != nil {
		return Plan{}, err
	}
	if err = ValidatePlanAgainstCatalog(plan, resolved.Catalog); err != nil {
		return Plan{}, err
	}
	encoded, err := json.Marshal(plan)
	if err != nil || len(encoded) > 2<<20 {
		return Plan{}, fmt.Errorf("%w: image set plan exceeds the byte limit", ErrValidation)
	}
	return plan, nil
}

func (s *Service) validateImageSetRegeneration(ctx context.Context, identity ExecutionIdentity, input PrepareImageSetInput, resolved ImageSetPreparation) (*ImageSetRegeneration, error) {
	parent, err := s.repository.GetProjection(ctx, RunScope{TenantID: identity.TenantID, OwnerUserID: identity.UserID, RunID: input.RegenerateFromRunID})
	if err != nil {
		return nil, err
	}
	if identity, err = s.identityForRun(identity, parent.Run); err != nil {
		return nil, err
	}
	if parent.Plan.Set == nil || parent.Plan.Set.ColorImages != nil || parent.PendingCommand != nil || parent.Run.BusinessTaskID != input.ContextID || ValidateImageSetAdmission(parent.Run, parent.Plan) != nil {
		return nil, ErrCommandBlocked
	}
	if (input.Gallery != nil) != (parent.Plan.Set.Gallery != nil) {
		return nil, ErrCommandBlocked
	}
	if g := input.Gallery; g != nil {
		if !matchesRedoParent(parent, g, identity, resolved.Source, input.Route, false) {
			return nil, ErrRevisionConflict
		}
		if err = s.checkGalleryGroup(ctx, identity, parent); err != nil {
			return nil, err
		}
		snapshot, err := s.imageSets.Configuration.LoadImageConfiguration(ctx, agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, parent.Plan.Set.Configuration)
		if err != nil {
			return nil, err
		}
		if snapshot.Ref() != parent.Plan.Set.Configuration || snapshot.Template != *input.Template {
			return nil, ErrRevisionConflict
		}
		if err = s.imageSets.Contexts.RevalidateImageSet(ctx, identity, parent); err != nil {
			return nil, err
		}
	}
	if !ImageSetClosedRunStatus(parent.Run.Status) {
		return nil, ErrCommandBlocked
	}
	digest, err := ImageSetClosedEffectsDigest(parent.Plan, parent.Slots, parent.RecoverableEffects)
	if err != nil || digest == "" || parent.ResultDigest != "" && digest != parent.ResultDigest {
		return nil, ErrCommandBlocked
	}
	if !SameImageSetRegenerationContext(parent.Plan.Set.Source, resolved.Source, parent.Plan.Set.Target, resolved.Target) {
		return nil, ErrRevisionConflict
	}
	tasks := map[string]bool{}
	for _, slot := range parent.Plan.Slots {
		tasks[slot.ID] = true
	}
	for _, id := range input.SelectedTaskIDs {
		if !tasks[id] {
			return nil, ErrValidation
		}
	}
	return &ImageSetRegeneration{RunID: parent.Run.ID, ClosedEffectsDigest: digest, ResultDigest: parent.ResultDigest}, nil
}

func authorizedSetOriginal(catalog AssetCatalog, id string) bool {
	for _, asset := range catalog.Assets {
		if asset.ID == id {
			return asset.Type == AuthorizedAssetSource
		}
	}
	return false
}

func (s *Service) ConfirmImagePlan(ctx context.Context, input ConfirmImagePlanInput) (RunProjection, error) {
	return s.confirmImagePlan(ctx, input, false)
}

func (s *Service) confirmImagePlan(ctx context.Context, input ConfirmImagePlanInput, autonomous bool) (RunProjection, error) {
	identity, err := s.executionIdentity(ctx)
	if err != nil {
		return RunProjection{}, err
	}
	if !s.organizationScope || s.imageSets == nil || !agentconfig.UUID(input.ActionID) || !agentconfig.UUID(input.RunID) || input.ExpectedRevision <= 0 || !agentconfig.ImageDigest(input.PlanDigest) || !agentconfig.ImageDigest(input.QuoteDigest) {
		return RunProjection{}, ErrValidation
	}
	scope := RunScope{TenantID: identity.TenantID, OwnerUserID: identity.UserID, RunID: input.RunID}
	current, err := s.repository.GetProjection(ctx, scope)
	if err != nil {
		return RunProjection{}, err
	}
	identity, err = s.identityForRun(identity, current.Run)
	if err != nil {
		return RunProjection{}, err
	}
	if current.Plan.Set == nil || current.Plan.Revision != input.ExpectedRevision || current.Run.ActivePlanRevision != input.ExpectedRevision || current.Plan.Set.QuoteDigest != input.QuoteDigest {
		return RunProjection{}, ErrRevisionConflict
	}
	if stage := current.Plan.Set.Gallery; stage != nil && input.ActionID != stage.action() {
		return RunProjection{}, ErrCommandBlocked
	}
	grant := current.Plan.Set.Autonomous
	if autonomous != (grant != nil) || (grant != nil && grant.ConfirmActionID() != input.ActionID) {
		return RunProjection{}, ErrCommandBlocked
	}
	digest, err := ImageSetPlanDigest(current.Plan)
	if err != nil || digest != input.PlanDigest {
		return RunProjection{}, ErrRevisionConflict
	}
	if current.Run.ImageAdmission != nil {
		if err = ValidateImageSetAdmission(current.Run, current.Plan); err != nil || current.Run.ImageAdmission.Command.ConfirmActionID != input.ActionID {
			return RunProjection{}, ErrRevisionConflict
		}
		if current.Run.Status == RunStatusCompleted || current.Run.Status == RunStatusCancelled {
			return current, nil
		}
		if ImageSetClosedRunStatus(current.Run.Status) {
			return current, nil
		}
		// Re-deliver only the original workflow input. Its immutable deadline
		// prevents new dispatch and lets the original owner persist expiration.
		if err = s.workflows.StartManual(ctx, WorkflowStart{Run: current.Run, Plan: current.Plan, Identity: identity, AssetCatalog: current.AssetCatalog, MaxConcurrentSlots: current.Run.MaxConcurrentSlots}); err != nil {
			return current, err
		}
		return current, nil
	}
	if grant != nil {
		authority, _ := s.imageSets.Contexts.(AutonomousImageRunAuthorizer)
		if err = CheckAutonomousImageRun(ctx, authority, identity, current, s.imageSets.Now()); err != nil {
			return RunProjection{}, err
		}
	}
	if current.Run.Status != RunStatusAwaitingPlanApproval {
		return RunProjection{}, ErrCommandBlocked
	}
	if rework := current.Plan.Set.ColorImageRework(); rework != nil {
		if _, err = s.readColorImageReworkBaseline(ctx, identity.TenantID, current.Plan.Set.Source, rework.Head); err != nil {
			return RunProjection{}, err
		}
	}
	limits := imageSetLimits(current.Plan, int64(current.Run.Budget.MaxElapsed/time.Second))
	command := agentconfig.ImageRunAdmissionCommand{Scope: agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, Snapshot: current.Plan.Set.Configuration, MemberID: identity.MemberID, RunID: input.RunID, ConfirmActionID: input.ActionID, SourceDigest: ImageSetSourceDigest(current.Plan.Set.Source, current.Plan), InputDigest: current.Plan.Set.InputDigest, PlanDigest: input.PlanDigest, QuoteDigest: input.QuoteDigest, Limits: limits}
	connections := int64(1)
	if current.Plan.Set.Method != nil {
		connections = 2
	}
	releaseCapacity, err := s.imageSets.ConfigurationCapacity.Acquire(ctx, connections)
	if err != nil {
		return current, err
	}
	defer releaseCapacity()
	releaseMethod := func() {}
	defer func() { releaseMethod() }()
	readAdmission := func() (agentconfig.ImageRunAdmissionReceipt, error) {
		readCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		return s.imageSets.Configuration.ReadImageRunAdmission(readCtx, command.Scope, command.Snapshot)
	}
	receipt, err := readAdmission()
	if errors.Is(err, agentconfig.ErrNotFound) {
		// Source access gates NEW admission. Restoring an original receipt must
		// reach its workflow so dispatch checks can close revoked sources.
		if err = s.imageSets.Contexts.RevalidateImageSet(ctx, identity, current); err != nil {
			return RunProjection{}, err
		}
		if err = s.checkGalleryPreview(ctx, identity, current.Plan.Set.Gallery, current.Plan.Set.Source, current.Plan.Set.Route); err != nil {
			return RunProjection{}, err
		}
		if gallery := current.Plan.Set.Gallery; gallery != nil && (input.CheckGallery == nil || !input.CheckGallery(ctx, identity, gallery, current.Plan.Set.Source)) {
			return RunProjection{}, ErrCommandBlocked
		}
		if err = s.checkAlternative(ctx, identity, current); err != nil {
			return RunProjection{}, err
		}
		if !s.imageSetStartAllowed(ctx, identity.TenantID, current.Plan.Set.Route, current.Plan.Set.Source.ContextKind, current.Plan.Set.Target.Platform) {
			return RunProjection{}, ErrCommandBlocked
		}
		// Only a new admission is gated. An exact original receipt above
		// restores its original CAS/workflow even after method revocation.
		if err = ValidateImageMethodDispatch(current.Plan.Set.Method); err != nil {
			return RunProjection{}, err
		}
		_, release, methodErr := AcquireImageMethod(ctx, s.imageMethods, identity, current.Plan.Set.Method)
		if methodErr != nil {
			return RunProjection{}, methodErr
		}
		releaseMethod = release
		// Only a new admission consumes the current quote. A durable original
		// receipt remains authoritative after ImageDB persistence/ACK loss.
		quote, err := s.imageSets.Quotes.ReadImageGenerationQuote(ctx, identity, current.Plan.Set.Route)
		if err != nil {
			return RunProjection{}, err
		}
		for _, slot := range current.Plan.Slots {
			if slot.Recipe == nil || slot.Recipe.Quote != quote {
				return RunProjection{}, ErrRevisionConflict
			}
		}
		configCtx, cancelConfig := context.WithTimeout(ctx, time.Second)
		receipt, err = s.imageSets.Configuration.AdmitImageRun(configCtx, command, s.imageSets.HardLimits)
		cancelConfig()
		if err != nil {
			originalErr := err
			receipt, err = readAdmission()
			if err != nil {
				return current, originalErr
			}
		}
	} else if err != nil {
		return current, err
	}
	if !reflect.DeepEqual(receipt.Command, command) {
		return current, ErrCommandBlocked
	}
	next := current
	next.Run.ImageAdmission, next.Run.StartedAt = CloneImageAdmission(&receipt), receipt.AdmittedAt
	next.Run.Status, next.Run.CurrentNode, next.Run.Version = RunStatusExecuting, "execute_slots", current.Run.Version+1
	if err = ValidateImageSetAdmission(next.Run, next.Plan); err != nil {
		return current, err
	}
	confirmed, err := s.repository.CommitProjection(ctx, ProjectionCommit{Scope: scope, CommitID: "confirm:" + input.ActionID, ExpectedProjectionVersion: current.ProjectionVersion, ExpectedRunVersion: current.Run.Version, Snapshot: next, RunMutation: &RunMutation{ImageAdmission: &receipt, Status: next.Run.Status, CurrentNode: next.Run.CurrentNode, ActivePlanRevision: input.ExpectedRevision}, EventType: "run.confirmed", EventPayload: json.RawMessage(`{}`)})
	releaseMethod()
	releaseMethod = func() {}
	releaseCapacity()
	if errors.Is(err, ErrColorImageReworkConfirmed) {
		return s.confirmedColorImageRework(ctx, identity, current)
	}
	if err != nil {
		return current, err
	}
	if err = s.workflows.StartManual(ctx, WorkflowStart{Run: confirmed.Run, Plan: confirmed.Plan, Identity: identity, AssetCatalog: confirmed.AssetCatalog, MaxConcurrentSlots: confirmed.Run.MaxConcurrentSlots}); err != nil {
		return confirmed, err
	}
	return confirmed, nil
}
