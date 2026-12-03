package imageagentworker

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"

	"golang.org/x/image/draw"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/imagex"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"

	"github.com/sirupsen/logrus"
)

// No credential resolver, current price, provider client or source fetch is
// reachable from this GET-only recovery closure.
func generationOutputRecovery(fetch func(context.Context, string) ([]byte, error), logger *logrus.Logger) imageagent.GenerationOutputRecovery {
	if fetch == nil {
		fetch = func(ctx context.Context, raw string) ([]byte, error) {
			return httpimage.Download(ctx, httpimage.NewPublicImageHTTPClient(), raw, productimage.MaxInlineArtifactBytes)
		}
	}
	return func(ctx context.Context, input imageagent.SlotExecutionInput, fact imageagent.GenerationFact) (imageagent.SlotGeneratedOutput, error) {
		bad := func(stage string) (imageagent.SlotGeneratedOutput, error) {
			logOutputRecoveryFailure(logger, input.RunID, stage, imageagent.ErrValidation)
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrValidation
		}
		id := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID}, PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt}
		if fact.Validate() != nil || fact.State != imageagent.GenerationSucceeded || fact.Intent.Identity != id || fact.Intent.MemberID != input.OrganizationIdentity.MemberID || fact.Intent.CatalogHash != input.AssetCatalog.Manifest.Hash || input.Artwork == nil && len(input.Slot.SourceAssetIDs) < 1 {
			return bad("validate_input")
		}
		operation := productimage.SourceWhiteBackgroundOperation
		var artwork *imageagent.ArtworkProvenance
		if input.Artwork != nil {
			provenance, err := imageagent.NewArtworkProvenance(input, fact)
			if err != nil {
				return bad("validate_input")
			}
			artwork = &provenance
			operation = "generate_artwork"
		} else if input.ImageSet != nil || input.Slot.Recipe != nil || fact.Intent.InputProtocol != "" {
			digest, err := imageagent.ImageSlotGenerationInputDigest(input)
			if err != nil || fact.Intent.InputProtocol != imageagent.ImageSetSchema || fact.Intent.InputDigest != digest || fact.Intent.SourceDigest != imageagent.ImageSourceBundleDigest(input.Slot.Recipe.References) || fact.Intent.PromptVersion != input.Slot.Recipe.PromptVersion {
				return bad("validate_input")
			}
			operation = productimage.SourceEditOperation
		} else if input.Slot.Role != imageagent.SlotRoleMain || len(input.Slot.SourceAssetIDs) != 1 {
			return bad("validate_input")
		}
		var sourceURL, sourceID string
		if artwork == nil {
			sourceID = input.Slot.SourceAssetIDs[0]
			var err error
			sourceURL, err = generationOutputSourceURL(input, fact.Intent, sourceID)
			if err != nil {
				return bad("validate_source")
			}
		}
		if _, err := imageagent.ValidateSafeImageURL(fact.Success.ResultURL); err != nil || fact.Success.ResultUnavailable != "" {
			if fact.Success.ResultLocatorKind == "artifact_bundle" {
				return bad("read_recovery_bundle")
			}
			logOutputRecoveryFailure(logger, input.RunID, "validate_result", imageagent.ErrValidation)
			// Only after binding the immutable success to this original input
			// may an unusable locator close the charged image-set failure.
			if input.ImageSet != nil || input.Artwork != nil {
				return imageagent.SlotGeneratedOutput{}, imageagent.ErrInvalidGeneratedOutput
			}
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrValidation
		}
		data, err := fetch(ctx, fact.Success.ResultURL)
		if err != nil {
			logOutputRecoveryFailure(logger, input.RunID, "download_result", err)
			var response *httpimage.HTTPStatusError
			// This is the original success's fixed public URL; no alternate
			// credentials or replacement locator are part of this recovery.
			if errors.Is(err, httpimage.ErrBodyTooLarge) || errors.As(err, &response) && (response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusGone) {
				return imageagent.SlotGeneratedOutput{}, imageagent.ErrInvalidGeneratedOutput
			}
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrValidation
		}
		if len(data) == 0 || len(data) > productimage.MaxInlineArtifactBytes {
			logOutputRecoveryFailure(logger, input.RunID, "inspect_result", imageagent.ErrInvalidGeneratedOutput)
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrInvalidGeneratedOutput
		}
		contentType, width, height, err := httpimage.InspectGeneratedArtifact(data)
		if err != nil {
			logOutputRecoveryFailure(logger, input.RunID, "inspect_result", imageagent.ErrInvalidGeneratedOutput)
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrInvalidGeneratedOutput
		}
		if fact.Intent.BillingMode == aicapability.ModelUsageOnly && aicapability.OwnedProductImageQuality(fact.Intent.Provider, fact.Intent.Model, fact.Intent.Protocol) != "" {
			data, err = normalizeOwnedProductImagePNG(data, contentType, width, height)
			if err != nil {
				logOutputRecoveryFailure(logger, input.RunID, "inspect_result", err)
				return imageagent.SlotGeneratedOutput{}, err
			}
			width, height = 1024, 1024
		}
		if (input.ImageSet != nil || input.Artwork != nil || fact.Intent.Provider == "grsai" && fact.Intent.Model == "gpt-image-2-vip") && (width != 1024 || height != 1024) {
			if logger != nil {
				imageDimensionsDiagnostic(logrus.NewEntry(logger), fact.Intent.Provider, fact.Intent.Model)(1024, 1024, width, height)
			}
			logOutputRecoveryFailure(logger, input.RunID, "inspect_result", imageagent.ErrInvalidGeneratedOutput)
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrInvalidGeneratedOutput
		}
		info, err := imagex.Inspect(data)
		if err != nil || info.Width != width || info.Height != height {
			logOutputRecoveryFailure(logger, input.RunID, "inspect_result", imageagent.ErrInvalidGeneratedOutput)
			return imageagent.SlotGeneratedOutput{}, imageagent.ErrInvalidGeneratedOutput
		}
		return imageagent.SlotGeneratedOutput{SlotID: input.Slot.ID, Attempt: input.Attempt, SourceAssetID: sourceID, Assets: []imageagent.GeneratedAsset{{Bytes: append([]byte(nil), data...), ContentType: contentType, Width: width, Height: height, SourceURL: sourceURL, Operations: []string{operation}, ProviderReceiptID: fact.Success.RequestID, Artwork: artwork}}}, nil
	}
}

func generationOutputSourceURL(input imageagent.SlotExecutionInput, intent imageagent.GenerationIntent, sourceID string) (string, error) {
	catalog, err := imageagent.NormalizeAssetCatalog(input.AssetCatalog)
	if err != nil || catalog.Manifest.Hash != intent.CatalogHash {
		return "", imageagent.ErrValidation
	}
	for _, asset := range catalog.Assets {
		if asset.ID != sourceID || asset.Type != imageagent.AuthorizedAssetSource {
			continue
		}
		if asset.ManagedProductOriginalDigest() != "" {
			// The original remains private. Candidate provenance uses the
			// source ID in the frozen, reauthorized catalog.
			if input.ImageSet == nil || !input.ImageSet.PerSlotReferences ||
				input.ImageSet.Source.CatalogHash != catalog.Manifest.Hash || input.Slot.Recipe == nil ||
				!intent.UsesProviderUsage() || intent.Provider != "grsai" ||
				!input.Slot.Recipe.Quote.MatchesGenerationIntent(intent) {
				return "", imageagent.ErrValidation
			}
			return "", nil
		}
		return imageagent.ValidateSafeImageURL(asset.SourceURL)
	}
	return "", imageagent.ErrValidation
}

func normalizeOwnedProductImagePNG(data []byte, contentType string, width, height int) ([]byte, error) {
	if contentType != "image/png" || width != height || width < 1 || width > 2048 {
		return nil, imageagent.ErrInvalidGeneratedOutput
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil || decoded.Bounds().Dx() != width || decoded.Bounds().Dy() != height {
		return nil, imageagent.ErrInvalidGeneratedOutput
	}
	if width == 1024 {
		return data, nil
	}
	output := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	draw.CatmullRom.Scale(output, output.Bounds(), decoded, decoded.Bounds(), draw.Src, nil)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, output); err != nil || encoded.Len() > productimage.MaxInlineArtifactBytes {
		return nil, imageagent.ErrInvalidGeneratedOutput
	}
	return encoded.Bytes(), nil
}

// Only immutable route identity and measured dimensions reach the log. Neither
// prompts nor provider result URLs belong in a dimension diagnostic.
func imageDimensionsDiagnostic(logger *logrus.Entry, provider, model string) func(int, int, int, int) {
	if logger == nil {
		return nil
	}
	return func(expectedWidth, expectedHeight, actualWidth, actualHeight int) {
		logger.WithFields(logrus.Fields{"provider": provider, "model": model, "expected_width": expectedWidth, "expected_height": expectedHeight, "actual_width": actualWidth, "actual_height": actualHeight}).Warn("Generated image output dimensions mismatch")
	}
}
