package presetimage

import (
	"encoding/json"
	"net/http"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	strictjson "sigs.k8s.io/json"
)

func buildGRSai(p ai.PresetImage, prompt, reference string) (string, []byte, bool) {
	if p.Provider != "grsai" || !p.Valid() || providerpreset.GRSaiImageVariant(p.Model) != p.Variant ||
		(p.Ability == "editing") != (reference != "") || strings.TrimSpace(prompt) == "" {
		return "", nil, false
	}
	images := []string{}
	if reference != "" {
		if !strings.HasPrefix(reference, "data:image/png;base64,") && !strings.HasPrefix(reference, "data:image/jpeg;base64,") {
			return "", nil, false
		}
		images = append(images, reference)
	}
	body := map[string]any{"model": p.Model, "prompt": prompt, "images": images, "replyType": "json"}
	if p.Variant == providerpreset.GRSaiImageGPT {
		body["aspectRatio"] = "1024x1024"
		body["quality"] = "auto"
		if strings.HasSuffix(p.Model, "-flare") || strings.HasSuffix(p.Model, "-sunburst") || strings.HasSuffix(p.Model, "-vip") {
			body["quality"] = "low"
		}
	} else {
		body["aspectRatio"] = "1:1"
		body["imageSize"] = "1K"
	}
	raw, err := json.Marshal(body)
	return "/v1/api/generate", raw, err == nil
}

// The provider charges per invocation. Read the actual credits independently
// of HTTP success, the number of outputs and their eventual materialization.
func observeGRSai(p ai.PresetImage, raw []byte, _ http.Header, success bool) Result {
	var reply struct {
		Status string `json:"status"`
		Usage  struct {
			Credits int64 `json:"credits"`
		} `json:"usage"`
	}
	if p.Provider != "grsai" || strictjson.UnmarshalCaseSensitivePreserveInts(raw, &reply) != nil || reply.Status == "running" {
		return Result{}
	}
	cost, ok := providerpreset.GRSaiImageMicros(reply.Usage.Credits)
	if !ok {
		return Result{}
	}
	r := Result{Usage: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, ImageCostMicros: cost}}
	if reply.Status != "succeeded" {
		return r
	}
	r.Usage.OutputImageItems = 1
	var media struct {
		ID      string `json:"id"`
		Error   string `json:"error"`
		Model   string `json:"model"`
		Results []struct {
			URL string `json:"url"`
		} `json:"results"`
	}
	if !success || strictjson.UnmarshalCaseSensitivePreserveInts(raw, &media) != nil || !ai.ValidProductImageTaskID(media.ID) || media.Error != "" ||
		media.Model != "" && media.Model != p.Model || len(media.Results) != 1 || media.Results[0].URL == "" || len(media.Results[0].URL) > 4096 {
		return r
	}
	r.Valid, r.ID, r.URL = true, media.ID, media.Results[0].URL
	return r
}
