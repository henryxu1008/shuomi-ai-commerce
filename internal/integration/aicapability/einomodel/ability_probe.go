package einomodel

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/bailian"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
)

// Synthetic, anonymous content. No object store access or user files.
var probeSquare = sync.OnceValue(func() string {
	im := image.NewRGBA(image.Rect(0, 0, 512, 512))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	if png.Encode(&b, im) != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
})

func NewAbilityProbe(provider, base, model, snapshot, ability string) (PlatformTestWire, bool) {
	if !ai.ValidRegisteredPlatformTextModel(model) || base == "" || snapshot != "" && !ai.ValidRegisteredPlatformTextModel(snapshot) {
		return PlatformTestWire{}, false
	}
	w := OpenAITextProbeWire{model: model, responseModel: snapshot, ability: ability, fixedVersion: ai.TextTestVersion}
	const ask = "Which color fills the image? Reply with one English color word only."
	sample := probeSquare()
	if sample == "" {
		return PlatformTestWire{}, false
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
			prompt := "Draw a blue circle on a white background."
			var images []string
			if ability == "editing" {
				prompt = "Change the red square to blue."
				images = []string{sample}
			}
			w.body, err = bailian.SingleImageBody(model, prompt, images)
		default:
			return PlatformTestWire{}, false
		}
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
	var v struct {
		Request string          `json:"request_id"`
		Code    string          `json:"code"`
		Usage   json.RawMessage `json:"usage"`
		Output  struct {
			Task     string `json:"task_id"`
			Finished *bool  `json:"finished"`
			Choices  []struct {
				Finish  string `json:"finish_reason"`
				Message struct {
					Role    string `json:"role"`
					Content []struct {
						Image string `json:"image"`
						Text  string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		} `json:"output"`
	}
	var usage struct {
		Count  int `json:"image_count"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if !utf8.Valid(raw) || !decodeOfficialUsage(raw, &v) || v.Code != "" || v.Request == "" || len(v.Request) > 192 || !decodeClosedSingleImageJSON(v.Usage, &usage) || usage.Count != 1 {
		return out
	}
	out.RequestHash = wireSHA([]byte(v.Request))
	out.Usage = ObservedUsage{Known: true, BillableUsage: &ai.BillableModelUsage{Complete: true, MappingVersion: "qwen-image-count-v1", OutputImageItems: 1}}
	out.Status = "probe_reply_unverified"
	if usage.Width != 1024 || usage.Height != 1024 || v.Output.Task != "" || v.Output.Finished != nil && !*v.Output.Finished || len(v.Output.Choices) != 1 {
		return out
	}
	c := v.Output.Choices[0]
	if c.Finish != "stop" || c.Message.Role != "assistant" || len(c.Message.Content) != 1 || c.Message.Content[0].Text != "" {
		return out
	}
	rawURL := c.Message.Content[0].Image
	// The diagnostic never follows or returns a signed image URL.
	u, err := url.Parse(rawURL)
	if err != nil || len(rawURL) > 4096 || u.User != nil || u.Fragment != "" || u.Path == "" || u.Host != u.Hostname() || !strings.HasSuffix(u.Host, ".aliyuncs.com") || !strings.HasPrefix(u.Host, "dashscope-result-") {
		return out
	}
	if _, err := httpimage.ValidatePublicHTTPSURL(rawURL); err != nil {
		return out
	}
	out.Passed, out.Status = true, ""
	return out
}
