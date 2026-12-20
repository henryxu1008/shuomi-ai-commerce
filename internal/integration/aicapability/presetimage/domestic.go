package presetimage

import (
	"encoding/base64"
	"encoding/json"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"net/http"
	strictjson "sigs.k8s.io/json"
	"strings"
)

// Shared by probes and business runs. Provider defaults keep their watermarks.
// Never import a remote source URL, request intermediate frames or enable tools.
func buildDomestic(p ai.PresetImage, prompt, reference string) (string, []byte, bool) {
	editing := p.Ability == "editing"
	if !p.Valid() || strings.TrimSpace(prompt) == "" || editing != (reference != "") {
		return "", nil, false
	}
	if editing && !strings.HasPrefix(reference, "data:image/png;base64,") && !strings.HasPrefix(reference, "data:image/jpeg;base64,") {
		return "", nil, false
	}
	body := map[string]any{"model": p.Model, "prompt": prompt}
	path := "/v1/images/generations"
	switch p.Provider {
	case "minimax":
		body["size"], body["response_format"], body["n"] = "1024x1024", "b64_json", 1
		if editing {
			path = "/v1/images/edits"
			body["images"] = []map[string]string{{"image_url": reference}}
		} else {
			body["disable_prompt_enhanced"] = true
		}
	case "volcengine":
		path = "/api/v3/images/generations"
		// Omitted sequential_image_generation defaults to disabled. Some models
		// reject the parameter itself. Omit layer decomposition for the same reason.
		body["size"], body["response_format"] = "1024x1024", "b64_json"
		if editing {
			body["image"] = reference
		}
	case "siliconflow":
		if editing {
			body["images"] = []map[string]string{{"url": reference}}
		} else {
			body["image_size"] = "1024x1024"
		}
	case "zhipu":
		path = "/api/paas/v4/images/generations"
		body["size"] = "1024x1024"
	default:
		return "", nil, false
	}
	raw, e := json.Marshal(body)
	return path, raw, e == nil
}

// Parse metering before delivery. An invalid image, error response or failed
// download must not erase known billable counts. URL fetches run separately.
func observeDomestic(p ai.PresetImage, raw []byte, _ http.Header, success bool) Result {
	var body struct {
		Error  json.RawMessage `json:"error"`
		Code   json.RawMessage `json:"code"`
		Model  string          `json:"model"`
		Usage  json.RawMessage `json:"usage"`
		Data   json.RawMessage `json:"data"`
		Images json.RawMessage `json:"images"`
	}
	if err := strictjson.UnmarshalCaseSensitivePreserveInts(raw, &body); err != nil {
		return Result{}
	}
	// A different model cannot settle against the selected tariff.
	if body.Model != "" && body.Model != p.Model || p.Provider == "volcengine" && body.Model == "" {
		return Result{}
	}
	success = success && len(body.Error) == 0 && len(body.Code) == 0
	switch p.Provider {
	case "zhipu", "siliconflow":
		if !success || len(body.Usage) > 0 {
			return Result{}
		}
		if p.Provider == "zhipu" && len(body.Images) == 0 {
			return domesticLinks(body.Data, true)
		}
		if p.Provider == "siliconflow" && len(body.Data) == 0 {
			return domesticLinks(body.Images, false)
		}
		return Result{}
	case "minimax", "volcengine":
		var r Result
		var single bool
		if p.Provider == "minimax" {
			r.Usage, single = miniMaxUsage(body.Usage, p.Ability == "editing")
		} else {
			r.Usage, single = arkUsage(p, body.Usage)

		}
		if !single || !success || len(body.Images) > 0 {
			return r
		}
		var data []struct {
			B64    string          `json:"b64_json"`
			Size   string          `json:"size"`
			URL    json.RawMessage `json:"url"`
			Error  json.RawMessage `json:"error"`
			Layers json.RawMessage `json:"layers"`
		}
		if strictjson.UnmarshalCaseSensitivePreserveInts(body.Data, &data) != nil || len(data) != 1 {
			return r
		}
		item := data[0]
		if item.Size != "1024x1024" || item.B64 == "" || len(item.Error)+len(item.Layers)+len(item.URL) != 0 {
			return r
		}
		image, err := base64.StdEncoding.Strict().DecodeString(item.B64)
		if err == nil && len(image) > 0 {
			r.Image, r.Valid = image, true
		}
		return r
	}
	return Result{}
}

func domesticLinks(raw []byte, perRequest bool) Result {
	var rows []struct {
		URL   string          `json:"url"`
		Error json.RawMessage `json:"error"`
		B64   json.RawMessage `json:"b64_json"`
	}
	if strictjson.UnmarshalCaseSensitivePreserveInts(raw, &rows) != nil || len(rows) == 0 {
		return Result{}
	}
	for _, row := range rows {
		if row.URL == "" || len(row.Error)+len(row.B64) != 0 {
			return Result{}
		}
	}
	count := int64(len(rows))
	if perRequest {
		count = 1
	}
	r := Result{Usage: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: count}}
	if len(rows) == 1 {
		r.URL, r.Valid = rows[0].URL, true
	}
	return r
}

func arkUsage(p ai.PresetImage, raw []byte) (ai.BillableModelUsage, bool) {
	var ack struct {
		Count        *int64 `json:"generated_images"`
		Input        *int64 `json:"input_images"`
		OutputTokens *int64 `json:"output_tokens"`
		TotalTokens  *int64 `json:"total_tokens"`
	}
	issues, err := strictjson.UnmarshalStrict(raw, &ack, strictjson.DisallowUnknownFields, strictjson.DisallowDuplicateFields)
	if err != nil || len(issues) > 0 || ack.Count == nil || *ack.Count < 0 {
		return ai.BillableModelUsage{}, false
	}
	expected := int64(0)
	if p.Ability == "editing" {
		expected = 1
	}
	if ack.Input != nil && *ack.Input != expected {
		return ai.BillableModelUsage{}, false
	}
	u := ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: *ack.Count}
	if p.Variant == "ark-paid-input-v1" {
		if ack.Input == nil || expected != 1 {
			return ai.BillableModelUsage{}, false
		}
		u.InputImage = *ack.Input
	}
	if u.Validate() != nil {
		return ai.BillableModelUsage{}, false
	}
	return u, *ack.Count == 1
}

func miniMaxUsage(raw []byte, editing bool) (ai.BillableModelUsage, bool) {
	var ack struct {
		Generated *int64 `json:"generated_images"`
		Total     *int64 `json:"total_tokens"`
		Input     *int64 `json:"input_tokens"`
		Output    *int64 `json:"output_tokens"`
		In        struct {
			Text  *int64 `json:"text_tokens"`
			Image *int64 `json:"image_tokens"`
		} `json:"input_tokens_details"`
		Out struct {
			Image *int64 `json:"image_tokens"`
		} `json:"output_tokens_details"`
	}
	issues, err := strictjson.UnmarshalStrict(raw, &ack, strictjson.DisallowUnknownFields, strictjson.DisallowDuplicateFields)
	if err != nil || len(issues) > 0 || ack.Total == nil || ack.Input == nil || ack.Output == nil || ack.In.Text == nil || ack.In.Image == nil || ack.Out.Image == nil {
		return ai.BillableModelUsage{}, false
	}
	u := ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageTokensV1,
		InputText: *ack.In.Text, InputImage: *ack.In.Image, OutputImage: *ack.Out.Image}
	if u.Validate() != nil || *ack.Input != u.InputText+u.InputImage || *ack.Output != u.OutputImage || *ack.Total != *ack.Input+*ack.Output {
		return ai.BillableModelUsage{}, false
	}
	return u, ack.Generated != nil && *ack.Generated == 1 && u.InputText > 0 && u.OutputImage > 0 && editing == (u.InputImage > 0)
}
