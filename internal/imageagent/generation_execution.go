package imageagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"reflect"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

// These ports belong only to the current single-source generation owner.
// Runtime callbacks resolve credentials, fetch public source bytes and build
// the pinned provider; they do not choose reservation or terminal outcomes.
type GenerationMemberLimit struct {
	Version    int64
	MonthStart time.Time
}
type GenerationProviderMetadata struct {
	Billing                                                                                ImageBilling
	Provider, Model, Protocol                                                              string
	RouteReference, CredentialReference, ConfigurationVersion, PromptVersion, PriceVersion string
	Points                                                                                 int64                         "json:\",string\""
	BillingMode                                                                            aicapability.ModelBillingMode `json:",omitempty"`
	ConnectionID                                                                           string                        `json:",omitempty"`
	ConfiguredMaximumReferences                                                            int                           `json:",omitempty"`
}
type PreparedGenerationProvider struct {
	Metadata      GenerationProviderMetadata
	Executor      BudgetedStagedSlotExecutor
	Rejection     func(error) (GenerationRejection, bool)
	ProviderUsage ProviderUsageImageTasks
}
type GenerationExecutionDependencies struct {
	ColorReworkInventory productasset.ImageSetInventoryReader
	Methods              ImageMethodContext
	StorageCapacity      storagecapacity.Writer
	MaxStorageBytes      int64
	Facts                GenerationFactRepository
	Resources            GenerationResources
	Authorizer           ExecutionAuthorizer
	ReadMemberLimit      func(context.Context, string, string) (GenerationMemberLimit, error)
	ReadSourceBytes      func(context.Context, SlotExecutionInput) ([]byte, error)
	PrepareProvider      func(context.Context, SlotExecutionInput, func(context.Context, GenerationSuccess) error) (PreparedGenerationProvider, error)
	RevalidateProvider   func(context.Context, SlotExecutionInput, GenerationProviderMetadata) error
	// Direct generation requires an explicitly supplied final admission check.
	AuthorizeDirectImageGeneration func(context.Context, GenerationIntent) error
	ReadAcceptedGRSaiImage         func(context.Context, GenerationIntent, string) (ProviderUsageImageResult, error)
	MaxSourceBytes                 int
	ReadProviderOutput             GenerationOutputRecovery
}
type GenerationExecution struct {
	dependencies GenerationExecutionDependencies
}

func (e *GenerationExecution) WithImageMethodContext(methods ImageMethodContext) *GenerationExecution {
	e.dependencies.Methods = methods
	return e
}

func NewGenerationExecution(d GenerationExecutionDependencies) (*GenerationExecution, error) {
	if d.Facts == nil || d.Resources == nil || d.Authorizer == nil || d.ReadMemberLimit == nil || d.ReadSourceBytes == nil || d.PrepareProvider == nil || d.RevalidateProvider == nil || d.MaxSourceBytes <= 0 {
		return nil, ErrValidation
	}
	return &GenerationExecution{dependencies: d}, nil
}
func (e *GenerationExecution) QuoteSlot(ctx context.Context, input SlotExecutionInput, policy BudgetPolicy) (SlotUsageQuote, error) {
	if err := e.authorize(ctx, input); err != nil {
		return SlotUsageQuote{}, err
	}
	preparedInput, release, methodErr := e.prepareImageMethod(ctx, input)
	if methodErr != nil {
		return SlotUsageQuote{}, methodErr
	}
	release()
	input = preparedInput
	provider, err := e.dependencies.PrepareProvider(ctx, input, func(context.Context, GenerationSuccess) error { return ErrProviderContractViolation })
	if err != nil {
		return SlotUsageQuote{}, err
	}
	_, quote, err := quoteGenerationProvider(ctx, provider, input, policy)
	return quote, err
}

// readSetSourceReferences uses the frozen slot order for both generation and
// original-task recovery. Each read still runs through the source owner.
func (e *GenerationExecution) readSetSourceReferences(ctx context.Context, input SlotExecutionInput) ([][]byte, error) {
	references := make([][]byte, 0, len(input.Slot.SourceAssetIDs))
	for _, id := range input.Slot.SourceAssetIDs {
		narrowed := input
		narrowed.Slot.SourceAssetIDs = []string{id}
		data, err := e.dependencies.ReadSourceBytes(ctx, narrowed)
		if err != nil {
			return nil, err
		}
		if len(data) == 0 || len(data) > e.dependencies.MaxSourceBytes {
			return nil, ErrValidation
		}
		references = append(references, append([]byte(nil), data...))
	}
	if err := ValidateImageSourceBytes(input.Slot.Recipe, references, e.dependencies.MaxSourceBytes); err != nil {
		return nil, err
	}
	return references, nil
}

func (e *GenerationExecution) GenerateQuotedSlot(ctx context.Context, input SlotExecutionInput, expected SlotUsageQuote) (SlotGeneratedOutput, error) {
	reject := func(err error) (SlotGeneratedOutput, error) {
		return SlotGeneratedOutput{}, &ProviderDispatchError{State: ProviderRejectedBeforeEffect, Err: err}
	}
	if err := e.authorize(ctx, input); err != nil {
		return reject(err)
	}
	id := SlotExternalEffectIdentity{RunScope: RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID}, PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt}
	// Existing attempts are exclusively reconciled by the effect recovery owner.
	// A readback (including a prepared row) can never grant a new POST permit.
	if fact, err := e.dependencies.Facts.ReadGenerationFact(ctx, id); err == nil {
		if fact.State == GenerationNoEffect {
			return reject(ErrCommandBlocked)
		}
		return generationUnknown(ErrRevisionConflict)
	} else if !errors.Is(err, ErrRunNotFound) {
		return generationUnknown(err)
	}
	preparedInput, release, methodErr := e.prepareImageMethod(ctx, input)
	if methodErr != nil {
		return reject(methodErr)
	}
	defer release()
	input = preparedInput
	var intent GenerationIntent
	provider, err := e.dependencies.PrepareProvider(ctx, input, func(observeCtx context.Context, success GenerationSuccess) error {
		finalCtx, cancel := generationFinalizationContext(observeCtx)
		defer cancel()
		if _, err := e.dependencies.Facts.RecordGenerationSuccess(finalCtx, intent, success); err != nil {
			return err
		}
		return e.finalize(finalCtx, intent)
	})
	if err != nil {
		return reject(err)
	}
	base, quote, err := quoteGenerationProvider(ctx, provider, input, BudgetPolicy{})
	if err != nil {
		return reject(err)
	}
	if !reflect.DeepEqual(quote, expected) {
		return reject(ErrRevisionConflict)
	}
	var data []byte
	var references [][]byte
	var sourceDigest string
	if input.Artwork != nil {
		sourceDigest, err = ArtworkGenerationInputDigest(input)
		if err != nil {
			return reject(err)
		}
	} else if input.ImageSet != nil {
		references, err = e.readSetSourceReferences(ctx, input)
		if err != nil {
			return reject(err)
		}
		data = references[0]
		sourceDigest = ImageSourceBundleDigest(input.Slot.Recipe.References)
	} else {
		data, err = e.dependencies.ReadSourceBytes(ctx, input)
		if err != nil {
			return reject(err)
		}
		if len(data) == 0 || len(data) > e.dependencies.MaxSourceBytes {
			return reject(ErrValidation)
		}
		data = append([]byte(nil), data...)
		sum := sha256.Sum256(data)
		sourceDigest = hex.EncodeToString(sum[:])
	}
	m := provider.Metadata
	var limit GenerationMemberLimit
	if m.BillingMode != aicapability.ModelUsageOnly {
		limit, err = e.dependencies.ReadMemberLimit(ctx, input.TenantID, input.OrganizationIdentity.MemberID)
		if err != nil {
			return reject(err)
		}
	}
	intent = GenerationIntent{Billing: m.Billing, Identity: id, MemberID: input.OrganizationIdentity.MemberID, CatalogHash: input.AssetCatalog.Manifest.Hash, SourceDigest: sourceDigest, PromptVersion: m.PromptVersion, RouteReference: m.RouteReference, CredentialReference: m.CredentialReference, ConfigurationVersion: m.ConfigurationVersion, Provider: m.Provider, Model: m.Model, Protocol: m.Protocol, Resolution: "1024x1024", Quality: GenerationRouteQuality(m.Provider, m.Model, m.Protocol), PriceVersion: m.PriceVersion, Points: m.Points, LimitVersion: limit.Version, MonthStart: limit.MonthStart}
	intent.BillingMode, intent.ConnectionID = m.BillingMode, m.ConnectionID
	intent.ConfiguredMaximumReferences = m.ConfiguredMaximumReferences
	if m.ImageQuote().UsesAsyncProductImage() {
		intent.Quality = m.ImageQuote().Quality
		if _, ok := e.dependencies.Facts.(GenerationProviderTaskRepository); !ok || e.dependencies.ReadProviderOutput == nil {
			return reject(ErrBudgetQuoteUnavailable)
		}
	}
	if input.Artwork != nil {
		intent.InputProtocol, intent.InputDigest, intent.PromptVersion = ArtworkSchema, sourceDigest, input.Artwork.PromptVersion
	} else if input.ImageSet != nil {
		grant := input.ImageSet.Autonomous
		if grant != nil {
			intent.PlatformTrial = grant.PlatformTrial
			if grant.UsesDirectSettlement() {
				if !grant.valid() || e.dependencies.AuthorizeDirectImageGeneration == nil {
					return reject(ErrCommandBlocked)
				}
				intent.SettlementVersion = grant.SettlementVersion
			}
		}
		intent.InputDigest, err = ImageSlotGenerationInputDigest(input)
		if err != nil {
			return reject(err)
		}
		intent.InputProtocol = ImageSetSchema
		intent.PromptVersion = input.Slot.Recipe.PromptVersion
	}
	if _, err = NewGenerationFact(intent); err != nil {
		return reject(err)
	}
	if _, err = e.dependencies.Facts.PrepareGenerationIntent(ctx, intent); err != nil {
		return generationUnknown(err)
	}
	// Once the intent exists, even reserve ACK loss must be closed by its
	// durable no-generation proof and the commercial operation fence.
	closeBeforeDispatch := func(cause error) (SlotGeneratedOutput, error) {
		finalCtx, cancel := generationFinalizationContext(ctx)
		defer cancel()
		reason := ""
		if errors.Is(cause, ErrAutonomousImagePointsInsufficient) {
			reason = SlotPointsInsufficientCode
		}
		if _, err := e.dependencies.Facts.RecordGenerationNoEffect(finalCtx, intent, reason); err != nil {
			return generationUnknown(err)
		}
		if err := e.finalize(finalCtx, intent); err != nil {
			return generationUnknown(err)
		}
		return reject(cause)
	}
	var capacityReservation storagecapacity.Reservation
	if e.dependencies.StorageCapacity != nil {
		fact, factErr := NewGenerationFact(intent)
		if factErr != nil {
			return closeBeforeDispatch(factErr)
		}
		capacityReservation, err = e.dependencies.StorageCapacity.ReserveWrite(ctx, storagecapacity.WriteIntent{OrganizationID: id.TenantID, Owner: "image_agent", OperationID: StorageGenerationOperation(id), Fingerprint: fact.Fingerprint, MaxBytes: e.dependencies.MaxStorageBytes, MaxObjects: 1})
		if err != nil {
			return closeBeforeDispatch(err)
		}
	}
	if !intent.UsesProviderUsage() && !intent.UsesDirectSettlement() {
		receipt, err := e.dependencies.Resources.ReserveImageGeneration(ctx, id)
		if err != nil {
			return closeBeforeDispatch(err)
		}
		if _, err = e.dependencies.Facts.BindGenerationReservation(ctx, intent, receipt); err != nil {
			return closeBeforeDispatch(err)
		}
	}
	if err = e.authorize(ctx, input); err != nil {
		return closeBeforeDispatch(err)
	}
	if err = e.dependencies.RevalidateProvider(ctx, input, m); err != nil {
		return closeBeforeDispatch(err)
	}
	if rework := input.ImageSet.ColorImageRework(); rework != nil {
		if _, err = readColorReworkInventory(ctx, e.dependencies.ColorReworkInventory, input.TenantID, input.ImageSet.Source, rework.Head); err != nil {
			return closeBeforeDispatch(err)
		}
	}
	if err = ctx.Err(); err != nil {
		return closeBeforeDispatch(err)
	}
	if e.dependencies.StorageCapacity != nil {
		if err = e.dependencies.StorageCapacity.ClaimDispatch(ctx, id.TenantID, capacityReservation.ID); err != nil {
			return closeBeforeDispatch(err)
		}
	}
	if intent.UsesDirectSettlement() {
		if err := e.dependencies.AuthorizeDirectImageGeneration(ctx, intent); err != nil {
			return closeBeforeDispatch(err)
		}
	}
	_, won, err := e.dependencies.Facts.BeginGenerationDispatch(ctx, intent)
	if err != nil {
		if errors.Is(err, ErrReferenceImageBindingStopped) {
			return closeBeforeDispatch(err)
		}
		return generationUnknown(err)
	}
	if !won {
		return generationUnknown(ErrRevisionConflict)
	}
	input.SourceBytes = data
	input.SourceDigest = intent.SourceDigest
	input.SourceReferences = references
	if intent.UsesAsyncProductImage() {
		return e.generateProviderUsage(ctx, input, intent, provider)
	}
	output, dispatchErr := provider.Executor.GenerateQuotedSlot(ctx, input, base)
	finalCtx, cancel := generationFinalizationContext(ctx)
	defer cancel()
	fact, readErr := e.dependencies.Facts.ReadGenerationFact(finalCtx, id)
	if readErr != nil {
		return generationUnknown(readErr)
	}
	if fact.State != GenerationSucceeded {
		if provider.Rejection != nil && dispatchErr != nil {
			if proof, known := provider.Rejection(dispatchErr); known {
				if recorder, ok := e.dependencies.Facts.(GenerationRejectionRecorder); ok {
					if _, err := recorder.RecordGenerationRejection(finalCtx, intent, proof); err != nil {
						return generationUnknown(err)
					}
					if err := e.finalize(finalCtx, intent); err != nil {
						return generationUnknown(err)
					}
					return reject(dispatchErr)
				}
			}
		}
		if _, err := e.dependencies.Facts.MarkGenerationUnknown(finalCtx, intent); err != nil {
			return generationUnknown(err)
		}
		if dispatchErr == nil {
			dispatchErr = ErrProviderContractViolation
		}
		return generationUnknown(dispatchErr)
	}
	// Success is charged before output validation/download. Losing the output
	// never turns that irreversible effect into a refundable no-generation.
	if err := e.finalize(finalCtx, intent); err != nil {
		return generationUnknown(err)
	}
	if dispatchErr != nil {
		return generationUnknown(dispatchErr)
	}
	if intent.Billing.OfficialTariff.IsReferenceImageEstimate() {
		settled, err := e.dependencies.Facts.ReadGenerationFact(finalCtx, id)
		if err != nil {
			return generationUnknown(err)
		}
		output.UsageReceipt, err = settled.ProjectReferenceImageCost(output.UsageReceipt)
		if err != nil {
			return generationUnknown(err)
		}
	}
	if input.Artwork != nil {
		if output.SlotID != input.Slot.ID || output.Attempt != input.Attempt || output.SourceAssetID != "" || len(output.Assets) != 1 || !reflect.DeepEqual(output.Assets[0].Operations, []string{"generate_artwork"}) {
			return generationUnknown(ErrProviderContractViolation)
		}
		provenance, err := NewArtworkProvenance(input, fact)
		if err != nil {
			return generationUnknown(err)
		}
		// Source-free provenance is minted by this fact owner, never accepted
		// as provider-supplied authority or substituted for an original image.
		output.Assets[0].Artwork = &provenance
	}
	return output, nil
}

func (e *GenerationExecution) authorize(ctx context.Context, input SlotExecutionInput) error {
	if err := validateGenerationExecutionIdentity(input); err != nil {
		return err
	}
	return e.dependencies.Authorizer.AuthorizeExecution(ctx, input.OrganizationIdentity)
}

func validateGenerationExecutionIdentity(input SlotExecutionInput) error {
	identity := input.OrganizationIdentity
	if ValidateOrganizationExecution(identity, input.RunID) != nil || identity.MemberID == "" || identity.TenantID != input.TenantID || identity.UserID != input.UserID {
		return ErrIdentityRequired
	}
	if input.PlanRevision <= 0 || input.Attempt <= 0 || input.Slot.ID == "" {
		return ErrValidation
	}
	if input.Artwork != nil {
		if err := ValidateArtworkExecution(input); err != nil {
			return err
		}
	} else if input.ImageSet != nil || input.Slot.Recipe != nil {
		if err := ValidateImageSetExecution(input); err != nil {
			return err
		}
	} else if input.Slot.Role != SlotRoleMain || len(input.Slot.SourceAssetIDs) != 1 || len(input.Slot.StyleReferenceIDs) != 0 || input.TargetPlatform != "product" || input.ImagePolicyContext == nil || *input.ImagePolicyContext != (ImagePolicyContext{Country: "zz", Family: "default", SceneCategory: "general"}) {
		return ErrValidation
	}
	return nil
}
func quoteGenerationProvider(ctx context.Context, p PreparedGenerationProvider, input SlotExecutionInput, policy BudgetPolicy) (SlotUsageQuote, SlotUsageQuote, error) {
	m := p.Metadata
	if m.ImageQuote().UsesAsyncProductImage() {
		return quoteProviderUsageImage(p, input)
	}
	q := m.ImageQuote()
	if q.UsesAbilityImage() {
		if p.Executor == nil || p.ProviderUsage != nil || !q.ValidAbilityInput(input) {
			return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
		}
	} else if q.UsesOwnedFlare() {
		if p.Executor == nil || p.ProviderUsage != nil || !q.Valid() || input.ImageSet == nil || input.Artwork != nil || input.ImageSet.Autonomous != nil || input.ImageSet.Route == nil ||
			input.ImageSet.Source.ContextKind != ImageSourceListing || !input.ImageSet.Source.OwnProduct || input.TargetPlatform != "product" || input.ImageSet.Target.Platform != "product" || input.ImageSet.MaxPoints != 0 || input.Slot.Recipe == nil || input.Slot.Recipe.Quote != q ||
			input.ImageSet.Route.BindingID != q.RouteReference || input.ImageSet.Route.RevisionID != q.ConfigurationVersion {
			return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
		}
	} else if p.Executor == nil || !validImageBilling(m.Billing, m.Model, m.PriceVersion, m.Points) || !validGenerationRoute(m.Provider, m.Model, m.Protocol) || m.Points <= 0 || m.PriceVersion == "" || m.RouteReference == "" || m.CredentialReference == "" || m.ConfigurationVersion == "" || m.PromptVersion == "" {
		return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
	}
	if err := validateGenerationRouteInput(m, input); err != nil {
		return SlotUsageQuote{}, SlotUsageQuote{}, err
	}
	base, err := p.Executor.QuoteSlot(ctx, input, policy)
	if err != nil {
		return SlotUsageQuote{}, SlotUsageQuote{}, err
	}
	if ValidateSlotUsageQuote(base) != nil || len(base.Operations) != 1 || base.Maximum.Images != 1 || base.Maximum.ModelCalls != 1 {
		return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
	}
	op := base.Operations[0]
	operation := "render_source_white_background"
	var inputQuote *ImageGenerationQuote
	if input.Artwork != nil {
		operation = "generate_artwork"
		inputQuote = &input.Artwork.Quote
	} else if input.ImageSet != nil {
		operation = "render_source_edit"
		inputQuote = &input.Slot.Recipe.Quote
	}
	if inputQuote != nil {
		q := *inputQuote
		if !q.Valid() || q.Billing != m.Billing || q.Provider != m.Provider || q.Model != m.Model || q.Protocol != m.Protocol || q.PriceVersion != m.PriceVersion || q.Points != m.Points || q.RouteReference != m.RouteReference || q.CredentialReference != m.CredentialReference || q.ConfigurationVersion != m.ConfigurationVersion {
			return SlotUsageQuote{}, SlotUsageQuote{}, ErrRevisionConflict
		}
	}
	if q.UsesProviderUsage() && (base.Maximum.CostMicros != 0 || base.PricingVersion != "" || op.PricingVersion != "") {
		return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
	}
	if op.Name != operation || op.Provider != m.Provider || op.Model != m.Model || op.MaximumOutputs != 1 {
		return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
	}
	quote := base
	quote.Fingerprint = generationHash(struct {
		Quote    SlotUsageQuote
		Metadata GenerationProviderMetadata
		Method   *ImageMethodBinding `json:",omitempty"`
	}{Quote: base, Metadata: m, Method: func() *ImageMethodBinding {
		if input.ImageSet != nil {
			return input.ImageSet.Method
		}
		return nil
	}()})
	return base, quote, nil
}

func (e *GenerationExecution) prepareImageMethod(ctx context.Context, input SlotExecutionInput) (SlotExecutionInput, func(), error) {
	if input.ImageSet == nil || input.ImageSet.Method == nil {
		return input, func() {}, nil
	}
	if err := ValidateImageMethodDispatch(input.ImageSet.Method); err != nil {
		return input, nil, err
	}
	text, release, err := AcquireImageMethod(ctx, e.dependencies.Methods, input.OrganizationIdentity, input.ImageSet.Method)
	if err != nil {
		return input, nil, err
	}
	if _, err = ComposeImageMethodPrompt(input.Slot.Recipe.Prompt, text); err != nil {
		release()
		return input, nil, err
	}
	input.ImageMethodText = text
	return input, release, nil
}
func (e *GenerationExecution) finalize(ctx context.Context, intent GenerationIntent) error {
	if intent.UsesProviderUsage() {
		fact, err := e.dependencies.Facts.ReadGenerationFact(ctx, intent.Identity)
		if err != nil {
			return err
		}
		return closeGenerationCapacity(ctx, e.dependencies.StorageCapacity, fact)
	}
	receipt, err := e.dependencies.Resources.FinalizeImageGeneration(ctx, intent.Identity)
	if err != nil {
		return err
	}
	_, err = e.dependencies.Facts.BindGenerationSettlement(ctx, intent, receipt)
	if err == nil && e.dependencies.StorageCapacity != nil {
		fact, readErr := e.dependencies.Facts.ReadGenerationFact(ctx, intent.Identity)
		if readErr != nil {
			return readErr
		}
		return closeGenerationCapacity(ctx, e.dependencies.StorageCapacity, fact)
	}
	return err
}
func generationUnknown(err error) (SlotGeneratedOutput, error) {
	return SlotGeneratedOutput{}, &ProviderDispatchError{State: ProviderDispatchedUnknown, Err: err}
}
func generationFinalizationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
}
