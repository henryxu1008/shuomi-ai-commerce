package einomodel

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"
	"unicode/utf8"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/bailian"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
)

// Synthetic, anonymous content. No object store access or user files.
var probeSquare = sync.OnceValue(func() string { return probeData(512) })
var visionSwatch = sync.OnceValue(func() string { return probeData(256) })

func probeData(size int) string {
	im := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	if png.Encode(&b, im) != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func NewAbilityProbe(provider, base, model, snapshot, ability string) (PlatformTestWire, bool) {
	if !ai.ValidRegisteredPlatformTextModel(model) || base == "" || snapshot != "" && !ai.ValidRegisteredPlatformTextModel(snapshot) {
		return PlatformTestWire{}, false
	}
	w := OpenAITextProbeWire{model: model, responseModel: snapshot, ability: ability, fixedVersion: ai.TextTestVersion}
	const ask = "Which color fills the image? Reply with one English color word only."
	if ability == "vision" && provider != "openai" && provider != "bailian" {
		for _, template := range providerpreset.Templates() {
			p, ok := providerpreset.PlatformTextProfile(template)
			if !ok || p.BillingService != provider || !p.SupportsVision() || p.BaseURL() != base || snapshot != "" {
				continue
			}
			w.output, w.plain, w.preset = 32, true, template
			data := strings.TrimPrefix(visionSwatch(), "data:image/png;base64,")
			w.body = presetVisionBody(p, model, w.output, "", ask, "image/png", data)
			if len(w.body) == 0 || len(w.body) > 16384 {
				return PlatformTestWire{}, false
			}
			w.digest = wireSHA(append([]byte("vision-v1\x00"+template+"\x00"+presetEndpoint(p, model)+"\x00"), w.body...))
			return PlatformTestWire{wire: w}, true
		}
		return PlatformTestWire{}, false
	}
	sample := probeSquare()
	if sample == "" {
		return PlatformTestWire{}, false
	}
	imagePrompt, reference := "Draw a blue circle on a white background.", ""
	if ability == "editing" {
		imagePrompt, reference = "Change the red square to blue.", sample
	}
	var err error
	switch {
	case provider == "bailian" && credential.BailianResponsesBaseURL(base) == base && snapshot == "":
		w.bailianEndpoint = base
		switch ability {
		case "vision":
			w.plain, w.output = true, 32
			parts := []any{map[string]any{"type": "image_url", "image_url": map[string]string{"url": sample}}, map[string]string{"type": "text", "text": ask}}
			w.body, err = json.Marshal(map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": parts}}, "enable_thinking": false, "max_tokens": w.output})
		case "generation", "editing":
			w.bailianEndpoint, err = bailian.Endpoint(strings.TrimSuffix(base, "/compatible-mode/v1"))
			if err != nil {
				return PlatformTestWire{}, false
			}
			var images []string
			if reference != "" {
				images = []string{reference}
			}
			w.body, err = bailian.SingleImageBody(model, imagePrompt, images)
		default:
			return PlatformTestWire{}, false
		}
	case provider == "openai" && base == credential.OfficialOpenAIBaseURL && snapshot != "" && (ability == "generation" || ability == "editing"):
		w.body, err = openai.LowImageBody(snapshot, imagePrompt, reference)
	case provider == "openai" && base == credential.OfficialOpenAIBaseURL && ability == "vision":
		w.output = 32
		parts := []any{map[string]string{"type": "input_image", "image_url": sample, "detail": "low"}, map[string]string{"type": "input_text", "text": ask}}
		req := map[string]any{"model": model, "input": []any{map[string]any{"role": "user", "content": parts}}}
		w.countBody, err = json.Marshal(req)
		if err != nil {
			return PlatformTestWire{}, false
		}
		req["store"], req["max_output_tokens"], req["service_tier"] = false, w.output, "default"
		w.body, err = json.Marshal(req)
	default:
		return PlatformTestWire{}, false
	}
	if err != nil || len(w.body) > 16384 {
		return PlatformTestWire{}, false
	}
	w.digest = wireSHA(w.body)
	return PlatformTestWire{wire: w}, true
}

func observeSingleImageProbe(raw []byte, out OpenAITextProbeObservation) OpenAITextProbeObservation {
	out.Status = "probe_usage_unverified"
	var v bailian.SingleImageResponse
	var usage struct {
		Count  int `json:"image_count"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if !utf8.Valid(raw) || !decodeOfficialUsage(raw, &v) || v.Code != "" || v.RequestID == "" || len(v.RequestID) > 192 || !decodeClosedSingleImageJSON(v.Usage, &usage) || usage.Count != 1 {
		return out
	}
	out.RequestHash = wireSHA([]byte(v.RequestID))
	out.Usage = ObservedUsage{Known: true, BillableUsage: &ai.BillableModelUsage{Complete: true, MappingVersion: "qwen-image-count-v1", OutputImageItems: 1}}
	out.Status = "probe_reply_unverified"
	// Validate but never fetch or return a provider locator in a probe.
	if _, ok := v.ImageURL(true); !ok || usage.Width != 1024 || usage.Height != 1024 {
		return out
	}
	out.Passed, out.Status = true, ""
	return out
}

func observeOpenAIImageProbe(w OpenAITextProbeWire, raw []byte, out OpenAITextProbeObservation, receivedOK bool) OpenAITextProbeObservation {
	out.Status = "probe_usage_unverified"
	result, err := openai.ObserveLowImage(raw, w.responseModel, receivedOK)
	if err != nil {
		return out
	}
	u := result.Usage
	out.Usage = ObservedUsage{Known: true, PromptTokens: int(u.InputTokens), CompletionTokens: int(u.OutputTokens), TotalTokens: int(u.TotalTokens),
		BillableUsage: &ai.BillableModelUsage{Complete: true, MappingVersion: ai.OpenAIImageTokensV1,
			InputText: u.InputTextTokens, InputImage: u.InputImageTokens, OutputImage: u.OutputTokens}}
	out.Status = "probe_reply_unverified"
	if result.ResultUnavailable == "" && len(result.ImageBytes) > 0 {
		out.ResponseModel, out.Passed, out.Status = w.responseModel, true, ""
	}
	return out
}
