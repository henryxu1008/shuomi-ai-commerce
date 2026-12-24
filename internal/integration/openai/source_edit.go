package openai

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"
)

func (a *SourceImageAdapter) EditSources(ctx context.Context, request productimage.SourceEditRequest) (productimage.Candidate, error) {
	if a == nil || !a.supportsSourceEdit() {
		return productimage.Candidate{}, productimage.ErrCapabilityUnsupported
	}
	cloned, err := productimage.CloneSourceEditRequest(request)
	if err != nil {
		return productimage.Candidate{}, err
	}
	if err := a.authorize(cloned.Authorization, productimage.SourceEditOperation, 1); err != nil {
		return productimage.Candidate{}, err
	}
	zero := 0
	input := &imagecontract.ImageEditRequest{Model: a.config.ImageModel, Prompt: cloned.Prompt, Image: cloned.ReferenceBytes[0], ImageContentType: cloned.Sources[0].MediaType, MaxRetries: &zero, N: 1, Size: "1024x1024", Quality: a.sourceEditQuality(), ResponseFormat: "url"}
	if a.isFlareImageRoute() || a.config.singleImageEdit() {
		input.ResponseFormat = ""
	}
	for i := 1; i < len(cloned.Sources); i++ {
		input.ReferenceImages = append(input.ReferenceImages, imagecontract.ImageInlineReference{Bytes: cloned.ReferenceBytes[i], MediaType: cloned.Sources[i].MediaType})
	}
	response, err := a.editImage(ctx, input)
	if err != nil {
		return productimage.Candidate{}, err
	}
	candidates, err := a.imageCandidates(ctx, response, cloned.Sources[0], productimage.RoleScene, productimage.SourceEditOperation, 1)
	if err != nil {
		return productimage.Candidate{}, err
	}
	if len(candidates) != 1 {
		return productimage.Candidate{}, productimage.ErrOutputValidation
	}
	candidate := candidates[0]
	if candidate.Asset.Width != 1024 || candidate.Asset.Height != 1024 {
		if a.config.DiagnoseOutputDimensions != nil {
			a.config.DiagnoseOutputDimensions(1024, 1024, candidate.Asset.Width, candidate.Asset.Height)
		}
		return productimage.Candidate{}, productimage.ErrOutputValidation
	}
	candidate.Metadata.PromptVersion = cloned.PromptVersion
	return candidate, nil
}

func (a *SourceImageAdapter) supportsSourceEdit() bool {
	if a.config.singleImageEdit() {
		return true
	}
	if a.config.BailianEdit {
		return a.config.Provider == "bailian"
	}
	return a.isFlareImageRoute() || a.config.Provider == "grsai" && (a.config.ImageModel == "gpt-image-2.5" || a.config.ImageModel == "gpt-image-2-vip") || a.config.Provider == "bailian" && (a.config.ImageModel == "qwen-image-3.0" || a.config.ImageModel == "qwen-image-3.0-pro")
}

func (a *SourceImageAdapter) isFlareImageRoute() bool {
	return !a.config.singleImageEdit() && a.config.Provider == "openai" && a.config.ImageModel == FlareImageModel
}

func (a *SourceImageAdapter) sourceEditQuality() string {
	if a.config.singleImageEdit() {
		return "low"
	}
	if a.isVIPImageRoute() {
		return "medium"
	}
	return "auto"
}

func (a *SourceImageAdapter) isVIPImageRoute() bool {
	return !a.config.PresetImageEdit && a.config.Provider == "grsai" && a.config.ImageModel == "gpt-image-2-vip"
}
