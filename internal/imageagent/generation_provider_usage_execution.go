package imageagent

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

type ProviderUsageImageResult struct {
	TaskID, Status, ResultURL, Digest string
}

type ProviderUsageImageTasks interface {
	StartProductImage(context.Context, string, ...[]byte) (string, error)
	LookupProductImage(context.Context, string) (ProviderUsageImageResult, error)
}

func (m GenerationProviderMetadata) ImageQuote() ImageGenerationQuote {
	quality := GenerationRouteQuality(m.Provider, m.Model, m.Protocol)
	if m.BillingMode != "" && m.Protocol != d.AbilityImageProtocol && m.Protocol != d.OpenAIAbilityImageProtocol {
		quality = aicapability.OwnedProductImageQuality(m.Provider, m.Model, m.Protocol, m.ConfiguredMaximumReferences)
	}
	return ImageGenerationQuote{Billing: m.Billing, Provider: m.Provider, Model: m.Model, Protocol: m.Protocol,
		Resolution: "1024x1024", Quality: quality, PriceVersion: m.PriceVersion, Points: m.Points,
		RouteReference: m.RouteReference, CredentialReference: m.CredentialReference, ConfigurationVersion: m.ConfigurationVersion,
		BillingMode: m.BillingMode, ConnectionID: m.ConnectionID, ConfiguredMaximumReferences: m.ConfiguredMaximumReferences}
}

func quoteProviderUsageImage(p PreparedGenerationProvider, input SlotExecutionInput) (SlotUsageQuote, SlotUsageQuote, error) {
	q := p.Metadata.ImageQuote()
	slot := input.Slot
	if p.ProviderUsage == nil || !q.Valid() || !q.UsesAsyncProductImage() || input.Artwork != nil || input.ImageSet == nil ||
		!input.ImageSet.Source.OwnProduct || !input.ImageSet.Source.ContextKind.AllowsOwnedGeneration(input.ImageSet.Autonomous != nil && q.UsesPlatformGRSaiProductImage()) ||
		input.TargetPlatform != "product" || input.ImageSet.Target.Platform != "product" || input.ImageSet.Route == nil ||
		(q.UsesProviderUsage() && input.ImageSet.MaxPoints != 0 || !q.UsesProviderUsage() && input.ImageSet.MaxPoints < q.Points) || slot.Recipe == nil || slot.Recipe.Quote != q ||
		len(slot.SourceAssetIDs) == 0 || len(slot.SourceAssetIDs) > q.ProductImageReferenceLimit() ||
		len(slot.Recipe.References) != len(slot.SourceAssetIDs) {
		return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
	}
	for i, ref := range slot.Recipe.References {
		if ref.AssetID != slot.SourceAssetIDs[i] || !validProviderUsageSource(ref) {
			return SlotUsageQuote{}, SlotUsageQuote{}, ErrBudgetQuoteUnavailable
		}
	}
	maximum := UsageVector{Images: 1, ModelCalls: 1}
	if q.UsesPlatformGRSaiProductImage() && (input.ImageSet.Autonomous == nil || !input.ImageSet.Autonomous.UsesDirectSettlement()) {
		maximum.CostMicros = aicapability.ReferenceImageCNYMicros(q.Points)
	}
	fingerprint := generationHash(struct {
		Quote ImageGenerationQuote
		Input string
	}{q, SlotExecutionFingerprint(input)})
	operation := SlotUsageOperation{Name: "render_source_edit", Provider: q.Provider, Model: q.Model,
		Fingerprint: fingerprint, Maximum: maximum, MaximumOutputs: 1}
	quote := SlotUsageQuote{Maximum: maximum, Fingerprint: fingerprint, Operations: []SlotUsageOperation{operation}}
	return quote, quote, nil
}

func validProviderUsageSource(ref ImageSourceObservation) bool {
	return ref.Bytes > 0 && ref.Bytes <= aicapability.GRSaiProductImageMaxSourceBytes &&
		(ref.MediaType == "image/jpeg" || ref.MediaType == "image/png")
}

func (e *GenerationExecution) generateProviderUsage(ctx context.Context, input SlotExecutionInput, intent GenerationIntent, p PreparedGenerationProvider) (SlotGeneratedOutput, error) {
	prompt := input.Slot.Recipe.Prompt
	if input.ImageMethodText != "" {
		var err error
		prompt, err = ComposeImageMethodPrompt(prompt, input.ImageMethodText)
		if err != nil {
			return e.recordProviderUsagePreflightFailure(ctx, intent, err)
		}
	}
	id, err := p.ProviderUsage.StartProductImage(ctx, prompt, input.SourceReferences...)
	if err != nil {
		if ProviderDispatchStateOf(err) == ProviderRejectedBeforeEffect {
			return e.recordProviderUsagePreflightFailure(ctx, intent, err)
		}
		return e.markProviderUsageUnknown(ctx, intent, err)
	}
	facts := e.dependencies.Facts.(GenerationProviderTaskRepository)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	fact, err := facts.RecordGenerationProviderTask(saveCtx, intent, id, time.Now().UTC())
	cancel()
	if err != nil {
		return e.markProviderUsageUnknown(ctx, intent, err)
	}
	for attempt := 0; attempt < 12; attempt++ {
		if attempt > 0 {
			delay := time.NewTimer(5 * time.Second)
			select {
			case <-ctx.Done():
				delay.Stop()
				return e.markProviderUsageUnknown(ctx, intent, ctx.Err())
			case <-delay.C:
			}
		}
		fact, err = e.lookupProviderUsage(ctx, input, fact, p)
		if err != nil {
			return e.markProviderUsageUnknown(ctx, intent, err)
		}
		switch fact.State {
		case GenerationSucceeded:
			output, err := e.ReadGenerationOutput(ctx, input, fact)
			if err != nil {
				return generationUnknown(err)
			}
			output.UsageReceipt, err = fact.AsyncProductImageUsageReceipt()
			if err != nil {
				return generationUnknown(err)
			}
			return output, nil
		case GenerationSupplierFailed:
			return generationUnknown(ErrCommandBlocked)
		}
	}
	return e.markProviderUsageUnknown(ctx, intent, ErrCommandBlocked)
}

func (e *GenerationExecution) recordProviderUsagePreflightFailure(ctx context.Context, intent GenerationIntent, cause error) (SlotGeneratedOutput, error) {
	recorder, ok := e.dependencies.Facts.(GenerationRejectionRecorder)
	if !ok {
		return e.markProviderUsageUnknown(ctx, intent, cause)
	}
	finalCtx, cancel := generationFinalizationContext(ctx)
	defer cancel()
	proof := GenerationRejection{Kind: "source_edit_preflight", Digest: generationHash([]string{intent.Protocol, intent.InputDigest, "preflight"})}
	_, err := recorder.RecordGenerationRejection(finalCtx, intent, proof)
	if err != nil {
		return generationUnknown(err)
	}
	if err := e.finalize(finalCtx, intent); err != nil {
		return generationUnknown(err)
	}
	return SlotGeneratedOutput{}, &ProviderDispatchError{State: ProviderRejectedBeforeEffect, Err: cause}
}

// ReadGenerationOutput shares output inspection between the initial execution
// and GET-only recovery. Record definitive failures before closing unused storage.
func (e *GenerationExecution) ReadGenerationOutput(ctx context.Context, input SlotExecutionInput, fact GenerationFact) (SlotGeneratedOutput, error) {
	if fact.ProviderOutputInvalid {
		return SlotGeneratedOutput{}, ErrInvalidGeneratedOutput
	}
	output, err := e.dependencies.ReadProviderOutput(ctx, input, fact)
	if !fact.Intent.UsesAsyncProductImage() || !errors.Is(err, ErrInvalidGeneratedOutput) {
		return output, err
	}
	repository, ok := e.dependencies.Facts.(GenerationProviderTaskRepository)
	if !ok {
		return SlotGeneratedOutput{}, ErrCommandBlocked
	}
	finalCtx, cancel := generationFinalizationContext(ctx)
	defer cancel()
	invalid, err := repository.RecordInvalidGenerationProviderOutput(finalCtx, fact.Intent, fact.TerminalProofDigest())
	if err != nil {
		return SlotGeneratedOutput{}, err
	}
	if err := closeGenerationCapacity(finalCtx, e.dependencies.StorageCapacity, invalid); err != nil {
		return SlotGeneratedOutput{}, err
	}
	return SlotGeneratedOutput{}, ErrInvalidGeneratedOutput
}

// RecoverProviderUsage only queries a previously accepted task. The worker
// invokes it after restoring and checking the original live execution identity.
func (e *GenerationExecution) RecoverProviderUsage(ctx context.Context, input SlotExecutionInput, fact GenerationFact) (GenerationFact, error) {
	if e == nil || !fact.Intent.UsesAsyncProductImage() || fact.ProviderTask.ID == "" || fact.TerminalProofDigest() != "" {
		return fact, nil
	}
	// The accepted autonomous request has already frozen the original bytes.
	// Its platform lookup validates the exact persisted task and input digest;
	// it can settle that request after a product edit without sending an image.
	if !acceptedOwnProductGeneration(input, fact) {
		if err := e.authorize(ctx, input); err != nil {
			return fact, err
		}
		if _, err := e.readSetSourceReferences(ctx, input); err != nil {
			return fact, err
		}
	}
	if fact.Intent.ConfiguredMaximumReferences > 0 {
		if e.dependencies.ReadAcceptedGRSaiImage == nil || input.Slot.Recipe == nil {
			return fact, ErrCommandBlocked
		}
		return e.readProviderUsage(ctx, input, fact, input.Slot.Recipe.Quote, func(ctx context.Context, taskID string) (ProviderUsageImageResult, error) {
			return e.dependencies.ReadAcceptedGRSaiImage(ctx, fact.Intent, taskID)
		})
	}
	p, err := e.dependencies.PrepareProvider(ctx, input, func(context.Context, GenerationSuccess) error { return ErrProviderContractViolation })
	if err != nil {
		return fact, err
	}
	return e.lookupProviderUsage(ctx, input, fact, p)
}

func acceptedOwnProductGeneration(input SlotExecutionInput, fact GenerationFact) bool {
	return input.ImageSet != nil && input.ImageSet.Source.ContextKind == ImageSourceOwnProduct &&
		input.ImageSet.Autonomous != nil && fact.Intent.UsesPlatformGRSaiProductImage() && fact.ProviderTask.ID != ""
}

func (e *GenerationExecution) lookupProviderUsage(ctx context.Context, input SlotExecutionInput, fact GenerationFact, p PreparedGenerationProvider) (GenerationFact, error) {
	if p.ProviderUsage == nil {
		return fact, ErrRevisionConflict
	}
	return e.readProviderUsage(ctx, input, fact, p.Metadata.ImageQuote(), func(ctx context.Context, taskID string) (ProviderUsageImageResult, error) {
		if fact.Intent.UsesPlatformGRSaiProductImage() {
			if e.dependencies.ReadAcceptedGRSaiImage == nil {
				return ProviderUsageImageResult{}, ErrCommandBlocked
			}
			return e.dependencies.ReadAcceptedGRSaiImage(ctx, fact.Intent, taskID)
		}
		if err := e.dependencies.RevalidateProvider(ctx, input, p.Metadata); err != nil {
			return ProviderUsageImageResult{}, err
		}
		result, err := p.ProviderUsage.LookupProductImage(ctx, taskID)
		if err != nil {
			return ProviderUsageImageResult{}, ErrProviderContractViolation
		}
		return result, nil
	})
}

func (e *GenerationExecution) readProviderUsage(ctx context.Context, input SlotExecutionInput, fact GenerationFact, quote ImageGenerationQuote, lookup func(context.Context, string) (ProviderUsageImageResult, error)) (GenerationFact, error) {
	digest, err := ImageSlotGenerationInputDigest(input)
	if err != nil || fact.Validate() != nil || !fact.Intent.UsesAsyncProductImage() || fact.Intent.InputDigest != digest ||
		!quote.MatchesGenerationIntent(fact.Intent) ||
		fact.ProviderTask.ID == "" || !time.Now().Before(fact.ProviderTask.AcceptedAt.Add(2*time.Hour)) {
		return fact, ErrRevisionConflict
	}
	if err := e.authorizeProviderLookup(ctx, input, fact); err != nil {
		return fact, err
	}
	result, err := lookup(ctx, fact.ProviderTask.ID)
	if err != nil {
		return fact, err
	}
	if result.TaskID != fact.ProviderTask.ID {
		return fact, ErrProviderContractViolation
	}
	finalCtx, cancel := generationFinalizationContext(ctx)
	defer cancel()
	switch result.Status {
	case "running":
		return e.dependencies.Facts.ReadGenerationFact(finalCtx, fact.Intent.Identity)
	case "succeeded":
		success := GenerationSuccess{ResponseID: result.TaskID, RequestID: result.TaskID,
			ResultDigest: result.Digest, ProviderImageCount: 1}.WithResultLocator(result.ResultURL, "")
		if fact.Intent.UsesPlatformGRSaiProductImage() {
			success.ProviderImageCount = 0
			success.BillableUsage = aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1}
		}
		fact, err = e.dependencies.Facts.RecordGenerationSuccess(finalCtx, fact.Intent, success)
	case "failed", "violation":
		if fact.Intent.UsesPlatformGRSaiProductImage() && result.ResultURL != "" {
			return fact, ErrProviderContractViolation
		}
		repository, ok := e.dependencies.Facts.(GenerationProviderTaskRepository)
		if !ok {
			return fact, ErrCommandBlocked
		}
		fact, err = repository.RecordGenerationProviderFailure(finalCtx, fact.Intent, result.TaskID, result.Status, result.Digest)
	default:
		return fact, ErrProviderContractViolation
	}
	if err != nil {
		return fact, err
	}
	if fact.Intent.UsesPlatformGRSaiProductImage() {
		if err := e.finalize(finalCtx, fact.Intent); err != nil {
			return fact, err
		}
		return e.dependencies.Facts.ReadGenerationFact(finalCtx, fact.Intent.Identity)
	}
	return fact, closeGenerationCapacity(finalCtx, e.dependencies.StorageCapacity, fact)
}

func (e *GenerationExecution) authorizeProviderLookup(ctx context.Context, input SlotExecutionInput, fact GenerationFact) error {
	if !acceptedOwnProductGeneration(input, fact) {
		return e.authorize(ctx, input)
	}
	if err := validateGenerationExecutionIdentity(input); err != nil {
		return err
	}
	authority, ok := e.dependencies.Authorizer.(interface {
		AuthorizeAcceptedImageLookup(context.Context, SlotExecutionInput, GenerationFact) error
	})
	if !ok {
		return ErrCommandBlocked
	}
	return authority.AuthorizeAcceptedImageLookup(ctx, input, fact)
}

func (e *GenerationExecution) markProviderUsageUnknown(ctx context.Context, intent GenerationIntent, cause error) (SlotGeneratedOutput, error) {
	finalCtx, cancel := generationFinalizationContext(ctx)
	defer cancel()
	if _, err := e.dependencies.Facts.MarkGenerationUnknown(finalCtx, intent); err != nil {
		return generationUnknown(err)
	}
	return generationUnknown(cause)
}
