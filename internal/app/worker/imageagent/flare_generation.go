package imageagentworker

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/objectstore"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"
)

// Preserve the already returned bytes through the original immutable bundle.
// A storage failure never erases trustworthy usage or fabricates no-send proof.
func (f generationProviderFactory) observeFlare(ctx context.Context, input imageagent.SlotExecutionInput, o openai.FlareImageObservation, observe func(context.Context, imageagent.GenerationSuccess) error) error {
	t := o.Usage
	if t.Validate() != nil {
		return imageagent.ErrProviderContractViolation
	}
	u := aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceImagesTotalsV1, Complete: true, InputText: t.InputTextTokens, InputImage: t.InputImageTokens, OutputImage: t.OutputTokens, ReferenceImageTotals: aicapability.ReferenceImageTotals{Known: true, Input: t.InputTokens, Output: t.OutputTokens, Total: t.TotalTokens, InputTextKnown: t.InputTextKnown, InputImageKnown: t.InputImageKnown}}
	if input.Artwork != nil && input.Artwork.Quote.Protocol == d.OpenAIAbilityImageProtocol || input.Slot.Recipe != nil && input.Slot.Recipe.Quote.Protocol == d.OpenAIAbilityImageProtocol {
		if !t.InputTextKnown || !t.InputImageKnown {
			return imageagent.ErrProviderContractViolation
		}
		u.MappingVersion, u.ReferenceImageTotals = aicapability.OpenAIImageTokensV1, aicapability.ReferenceImageTotals{}
	}
	if u.Validate() != nil {
		return imageagent.ErrProviderContractViolation
	}
	proof := imageagent.GenerationSuccess{BillableUsage: u, UsageKnown: true, InputTokens: t.InputTokens, OutputTokens: t.OutputTokens, TotalTokens: t.TotalTokens, ResponseID: o.ResponseID, RequestID: o.RequestID, ResultDigest: o.ResultDigest, ResultUnavailable: o.ResultUnavailable}
	return f.observeSingleImage(ctx, input, proof, o.ImageBytes, observe)
}

func (f generationProviderFactory) observeSingleImage(ctx context.Context, input imageagent.SlotExecutionInput, proof imageagent.GenerationSuccess, data []byte, observe func(context.Context, imageagent.GenerationSuccess) error) error {
	var preserveErr error
	if proof.ResultUnavailable == "" {
		mime, w, h, err := httpimage.InspectGeneratedArtifact(data)
		if err != nil || len(data) == 0 || len(data) > productimage.MaxInlineArtifactBytes || (mime != "image/png" && mime != "image/jpeg") || (input.Artwork != nil || input.ImageSet != nil) && (w != 1024 || h != 1024) || input.Artwork != nil && len(data) > 3<<20 {
			proof.ResultUnavailable = "invalid_result"
		} else {
			proof.ResultLocatorKind = "artifact_bundle"
			id := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID}, PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt}
			asset := objectstore.ArtifactInput{Bytes: data, ContentType: mime, Width: w, Height: h, ProviderReceiptID: proof.ResultDigest, Operations: []string{productimage.SourceWhiteBackgroundOperation}}
			if input.Artwork != nil {
				var fact imageagent.GenerationFact
				fact, preserveErr = f.facts.ReadGenerationFact(ctx, id)
				if preserveErr == nil && (fact.Validate() != nil || fact.Intent.Identity != id || fact.State != imageagent.GenerationDispatchStarted && fact.State != imageagent.GenerationUnknown && fact.State != imageagent.GenerationSucceeded) {
					preserveErr = imageagent.ErrRevisionConflict
				}
				if preserveErr == nil {
					var provenance imageagent.ArtworkProvenance
					provenance, preserveErr = imageagent.NewArtworkProvenance(input, fact)
					if preserveErr == nil {
						asset.Artwork = &provenance
					}
				}
				asset.Operations = []string{"generate_artwork"}
			} else if len(input.Slot.SourceAssetIDs) > 0 {
				asset.SourceAssetID = input.Slot.SourceAssetIDs[0]
				if input.ImageSet != nil {
					asset.Operations = []string{productimage.SourceEditOperation}
				}
			} else {
				preserveErr = imageagent.ErrValidation
			}
			if preserveErr == nil {
				var prepared objectstore.PreparedSlotArtifacts
				prepared, preserveErr = f.artifacts.PrepareSlotArtifacts(objectstore.PrepareSlotArtifactsInput{Identity: id, Assets: []objectstore.ArtifactInput{asset}})
				// Pure artifact validation failure is an unusable returned image,
				// unlike a failed/ambiguous storage PUT after preparation.
				if preserveErr != nil {
					proof.ResultLocatorKind = ""
					proof.ResultUnavailable = "invalid_result"
				}
				if preserveErr == nil {
					preserveErr = f.artifacts.PreserveSlotArtifacts(ctx, id, prepared)
				}
				if preserveErr == nil {
					preserveErr = f.artifacts.EnsureStaged(ctx, prepared)
				}
			}
		}
	}
	if input.Slot.Recipe != nil && input.Slot.Recipe.Quote.UsesOwnedFlare() && proof.ResultLocatorKind == "artifact_bundle" {
		proof.ProviderImageCount = 1
	}
	if err := observe(ctx, proof); err != nil {
		return err
	}
	if proof.ResultUnavailable != "" {
		return imageagent.ErrInvalidGeneratedOutput
	}
	return preserveErr
}

func flareInputLimits(e aicapability.ReferenceImageEstimate) openai.FlareImageInputLimits {
	return openai.FlareImageInputLimits{Size: e.Size, Quality: e.Quality, AllowAutoSize: e.AllowAutoSize, MaximumPromptBytes: e.MaximumPromptBytes, MaximumReferenceImages: e.MaximumReferenceImages, MaximumReferenceBytes: e.MaximumReferenceBytes, MaximumReferencePixels: e.MaximumReferencePixels}
}
